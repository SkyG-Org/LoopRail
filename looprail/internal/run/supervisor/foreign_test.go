package supervisor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// foreignRun writes the folder of a run another process runs: its record,
// its checkpoint and the lock that process holds, which the test's process
// holds for it.
func foreignRun(t *testing.T, runs, id string, st rundir.State) (dir string, claim *rundir.Claim) {
	t.Helper()
	dir = stoppedRun(t, runs, id, st, `{}`)
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	return dir, claim
}

func foreignSupervisor(t *testing.T) (s *Supervisor, project, runs string) {
	t.Helper()
	project, runs = t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	s = New(Config{Scope: project, Cwd: project, Command: []string{"false"}})
	s.pollEvery = 10 * time.Millisecond
	return s, project, runs
}

func TestARunAnotherProcessStartedIsReportedWhileItRuns(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	if all, err := s.Status(ctx, "", 0); err != nil || len(all) != 0 {
		t.Fatalf("before the run: %v, %v", all, err)
	}

	started := time.Now().UTC().Add(-time.Minute)
	dir, _ := foreignRun(t, runs, "code-1", rundir.State{
		Looprail: "code", File: "code.toml", Project: project, Started: started,
		Steps: []engine.StepState{
			{Name: "build", Kind: "shell", Status: engine.Passed, Loops: 1, Accepted: true},
			{Name: "code", Kind: "agent", Status: engine.Running, Loops: 1, Model: "claude", Tokens: &engine.Tokens{In: 100, Out: 20}, Changes: &engine.Changes{Added: 3}},
		},
		Changes:  &engine.Changes{Added: 3, FilesEdited: 1},
		Operator: &rundir.OperatorState{State: rundir.OperatorRunning, Note: "Going well.", Notes: map[string]string{"code": "Slow step."}},
	})

	all, err := s.Status(ctx, "", 0)
	if err != nil || len(all) != 1 || all[0].ID != "code-1" {
		t.Fatalf("listing: %+v, %v", all, err)
	}
	for _, id := range []string{"code-1", dir, filepath.Join("..", filepath.Base(runs), "code-1")} {
		all, err := s.Status(ctx, id, 0)
		if err != nil || len(all) != 1 {
			t.Fatalf("status of %s: %+v, %v", id, all, err)
		}
		st := all[0]
		if st.ID != "code-1" || st.State != Running || !st.Foreign || st.PID != os.Getpid() || st.Resumable || len(st.Errors) != 0 {
			t.Errorf("%s: id %s, state %s, foreign %v, pid %d, resumable %v, errors %q", id, st.ID, st.State, st.Foreign, st.PID, st.Resumable, st.Errors)
		}
		if !strings.Contains(st.Note, fmt.Sprintf("process %d", os.Getpid())) {
			t.Errorf("%s: note %q does not name the process", id, st.Note)
		}
		if len(st.Steps) != 2 || st.Steps[1].Tokens == nil || st.Steps[1].Tokens.In != 100 || st.Steps[1].OperatorNote != "Slow step." || st.Steps[1].Model != "claude" {
			t.Errorf("%s: steps %+v", id, st.Steps)
		}
		if st.Changes == nil || st.Changes.Added != 3 || st.Operator == nil || st.Operator.Note != "Going well." {
			t.Errorf("%s: changes %v, operator %+v", id, st.Changes, st.Operator)
		}
	}
}

func TestAFolderOutsideTheRunsFolderIsNoRun(t *testing.T) {
	s, project, _ := foreignSupervisor(t)
	other := stoppedRun(t, t.TempDir(), "x-1", rundir.State{Looprail: "x", Project: project}, "")
	if _, err := s.Status(context.Background(), other, 0); err == nil || !strings.Contains(err.Error(), "not a run folder") {
		t.Errorf("a folder elsewhere: %v", err)
	}
}

func TestARunAnotherProcessRunsIsNeverControlled(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if _, err := s.Status(ctx, "code-1", 0); err != nil {
		t.Fatal(err)
	}
	text := "x"
	for name, err := range map[string]error{
		"cancel":  func() error { _, err := s.Cancel(ctx, "code-1"); return err }(),
		"resume":  func() error { _, err := s.Resume(ctx, "code-1", false); return err }(),
		"provide": func() error { _, err := s.Provide(ctx, "code-1", "", Answer{Text: &text}); return err }(),
	} {
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("process %d", os.Getpid())) || !strings.Contains(err.Error(), "did not start") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Starting again with mode continue never resumes it either.
	if id := s.latestResumable(filepath.Join(project, "code.toml"), nil); id != "" {
		t.Errorf("latestResumable chose the live run %s", id)
	}
}

func TestALongPollEndsWhenTheRunAnotherProcessRunsChanges(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC().Add(-time.Minute),
		Steps: []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Running}}}
	dir, claim := foreignRun(t, runs, "code-1", st)
	if all, err := s.Status(ctx, "code-1", 0); err != nil || all[0].State != Running {
		t.Fatalf("%+v, %v", all, err)
	}

	go func() {
		time.Sleep(50 * time.Millisecond)
		now, exit := time.Now().UTC(), 0
		st.Finished, st.Exit, st.End = &now, &exit, rundir.EndPassed
		st.Steps = []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Passed, Accepted: true}}
		stoppedRun(t, runs, "code-1", st, "")
		os.Remove(filepath.Join(dir, rundir.CheckpointFile))
		claim.Release()
	}()
	start := time.Now()
	all, err := s.Status(ctx, "code-1", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second {
		t.Error("the long poll waited for its whole time")
	}
	// The poll ends on the final state, which can land just before the other
	// process lets go of its claim, so wait for the claim to go.
	waitfor.WaitFor(t, "the run to stop being foreign", func() bool {
		now, err := s.Status(ctx, "code-1", 0)
		if err != nil {
			t.Fatal(err)
		}
		all = now
		return !now[0].Foreign
	})
	if got := all[0]; got.State != Passed || got.Foreign || got.PID != 0 || got.Resumable || got.Steps[0].Status != engine.Passed {
		t.Errorf("after it ended: state %s, foreign %v, pid %d, resumable %v, steps %+v", got.State, got.Foreign, got.PID, got.Resumable, got.Steps)
	}
	// It stays in the listing once it ended.
	if all, _ := s.Status(ctx, "", 0); len(all) != 1 || all[0].State != Passed {
		t.Errorf("listing: %+v", all)
	}
}

func TestALongPollOfEveryRunWaitsOnARunAnotherProcessRuns(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if all, err := s.Status(ctx, "", 30*time.Second); err != nil || len(all) != 1 || all[0].State != Running {
		t.Fatalf("%+v, %v", all, err)
	}
	if time.Since(start) < 90*time.Millisecond {
		t.Error("the listing answered at once, with a live run in it")
	}
}

func TestARunOfAnotherProcessThatDiedIsInterrupted(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	dir, claim := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	ctx := context.Background()
	if all, _ := s.Status(ctx, "code-1", 0); all[0].State != Running {
		t.Fatalf("%+v", all)
	}
	claim.Release()
	all, err := s.Status(ctx, "code-1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := all[0]; got.State != Interrupted || got.Foreign || !got.Resumable {
		t.Errorf("after its process died: %s, foreign %v, resumable %v, in %s", got.State, got.Foreign, got.Resumable, dir)
	}
}

func TestARunThatFinishedButIsStillOwnedIsReadAgainUntilItIsReleased(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC().Add(-time.Minute),
		Steps: []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Running}}}
	dir, claim := foreignRun(t, runs, "code-1", st)
	if _, err := s.Status(ctx, "code-1", 0); err != nil {
		t.Fatal(err)
	}

	// The record says the run ended, and its operator still writes.
	now, exit := time.Now().UTC(), 0
	st.Finished, st.Exit, st.End = &now, &exit, rundir.EndPassed
	st.Steps = []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Passed, Accepted: true}}
	stoppedRun(t, runs, "code-1", st, "")
	os.Remove(filepath.Join(dir, rundir.CheckpointFile))
	all, err := s.Status(ctx, "code-1", 0)
	if err != nil || all[0].State != Passed || !all[0].Foreign {
		t.Fatalf("after Ended: %+v, %v", all, err)
	}

	st.Operator = &rundir.OperatorState{State: rundir.OperatorStopped, Note: "All done."}
	stoppedRun(t, runs, "code-1", st, "")
	os.Remove(filepath.Join(dir, rundir.CheckpointFile))
	all, err = s.Status(ctx, "code-1", 0)
	if err != nil || all[0].Operator == nil || all[0].Operator.Note != "All done." || !all[0].Foreign {
		t.Fatalf("operator note while owned: %+v, %v", all, err)
	}

	st.Operator.Note = "Final."
	stoppedRun(t, runs, "code-1", st, "")
	os.Remove(filepath.Join(dir, rundir.CheckpointFile))
	claim.Release()
	all, err = s.Status(ctx, "code-1", 0)
	if err != nil || all[0].Operator == nil || all[0].Operator.Note != "Final." || all[0].Foreign || all[0].State != Passed {
		t.Fatalf("after release: %+v, %v", all, err)
	}
}

func TestALongPollWaitsOnARunAnotherProcessRunsThatAsksForAnAnswer(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	dir, _ := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := l.Run(nil)
	run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "ci", Text: "Go on?", Data: logs.QuestionData{ID: "1-1"}})
	run.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"code-1", ""} {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		start := time.Now()
		all, err := s.Status(ctx, id, 30*time.Second)
		cancel()
		if err != nil || len(all) != 1 || all[0].State != NeedsInput || !all[0].Foreign || len(all[0].Pending) != 1 {
			t.Fatalf("id %q: %+v, %v", id, all, err)
		}
		if time.Since(start) < 90*time.Millisecond {
			t.Errorf("id %q: the long poll answered at once, though only a person can answer the run", id)
		}
	}
}
