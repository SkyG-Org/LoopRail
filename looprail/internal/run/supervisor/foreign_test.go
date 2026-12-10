package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	// Shutdown stops the follower before the test's folders go.
	t.Cleanup(s.Shutdown)
	return s, project, runs
}

// polled is what a long poll answered.
type polled struct {
	all []Status
	err error
}

// poll starts a long poll of id, whose answer comes on the channel it returns.
func poll(ctx context.Context, s *Supervisor, id string) <-chan polled {
	ch := make(chan polled, 1)
	go func() {
		all, err := s.Status(ctx, id, 30*time.Second)
		ch <- polled{all, err}
	}()
	return ch
}

// answer is the answer of the long poll on ch. The test fails when it takes
// longer than the poll's own wait would allow.
func answer(t *testing.T, ch <-chan polled) polled {
	t.Helper()
	select {
	case p := <-ch:
		return p
	case <-time.After(20 * time.Second):
		t.Fatal("the long poll did not answer")
	}
	return polled{}
}

// refreshed waits until refresh has run n more times than when the test
// called it.
func refreshed(t *testing.T, s *Supervisor, n int64) {
	t.Helper()
	from := s.counts.refreshes.Load()
	waitfor.WaitFor(t, fmt.Sprintf("%d more reads of the run folders", n), func() bool {
		return s.counts.refreshes.Load() >= from+n
	})
}

// unanswered fails the test when the long poll on ch has already answered.
func unanswered(t *testing.T, ch <-chan polled, what string) {
	t.Helper()
	select {
	case p := <-ch:
		t.Fatalf("%s: the long poll answered while nothing changed: %+v, %v", what, p.all, p.err)
	default:
	}
}

// age sets the times of the record and run lock of the run folder dir an
// hour back, so refresh trusts their stamp.
func age(t *testing.T, dir string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	for _, name := range []string{rundir.StateFile, rundir.RunLock} {
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
}

// following says the follower runs.
func following(s *Supervisor) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.following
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
		Changes: &engine.Changes{Added: 3, FilesEdited: 1},
		Operator: &rundir.OperatorState{State: rundir.OperatorRunning, Note: "Going well.", Notes: map[string]string{"code": "Slow step."},
			Status: &engine.StatusUpdate{Posted: started, Headline: "Coding", Confidence: "high"}},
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
		if st.Changes == nil || st.Changes.Added != 3 || st.Operator == nil || st.Operator.Note != "Going well." ||
			st.Operator.Status == nil || st.Operator.Status.Headline != "Coding" || st.Operator.Status.Confidence != "high" {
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

	// The poll may start before the run ends or after it: either way it
	// answers with how the run ended.
	answered := poll(ctx, s, "code-1")
	now, exit := time.Now().UTC(), 0
	st.Finished, st.Exit, st.End = &now, &exit, rundir.EndPassed
	st.Steps = []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Passed, Accepted: true}}
	stoppedRun(t, runs, "code-1", st, "")
	os.Remove(filepath.Join(dir, rundir.CheckpointFile))
	claim.Release()
	p := answer(t, answered)
	if p.err != nil || len(p.all) != 1 || p.all[0].State != Passed {
		t.Fatalf("the long poll: %+v, %v", p.all, p.err)
	}
	// The poll ends on the final state, which can land just before the other
	// process lets go of its claim, so wait for the claim to go.
	all := p.all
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answered := poll(ctx, s, "")
	// The poll's own read, then two of its ticks or the follower's.
	refreshed(t, s, 3)
	unanswered(t, answered, "a listing with a live run in it")
	cancel()
	if p := answer(t, answered); p.err != nil || len(p.all) != 1 || p.all[0].State != Running {
		t.Fatalf("%+v, %v", p.all, p.err)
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
		ctx, cancel := context.WithCancel(context.Background())
		answered := poll(ctx, s, id)
		refreshed(t, s, 3)
		unanswered(t, answered, fmt.Sprintf("id %q, a run only a person can answer", id))
		cancel()
		p := answer(t, answered)
		if p.err != nil || len(p.all) != 1 || p.all[0].State != NeedsInput || !p.all[0].Foreign || len(p.all[0].Pending) != 1 {
			t.Fatalf("id %q: %+v, %v", id, p.all, p.err)
		}
	}
}

func TestChangedClosesWhenARunAnotherProcessRunsChanges(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()}
	_, claim := foreignRun(t, runs, "code-1", st)
	if all, err := s.Status(context.Background(), "", 0); err != nil || len(all) != 1 || !all[0].Foreign {
		t.Fatalf("%+v, %v", all, err)
	}
	changed := s.Changed()
	now, exit := time.Now().UTC(), 1
	st.Finished, st.Exit, st.End = &now, &exit, rundir.EndFailed
	stoppedRun(t, runs, "code-1", st, "")
	claim.Release()
	// No call is made: the follower reads the folder.
	select {
	case <-changed:
	case <-time.After(20 * time.Second):
		t.Fatal("Changed did not close when the run of another process ended")
	}
	changes, _, _ := s.Changes(0)
	if last := changes[len(changes)-1]; last.Run != "code-1" || last.State != Failed {
		t.Errorf("changes %+v", changes)
	}
}

func TestTheFollowerStopsWhenNoRunIsForeignAndAtShutdown(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	dir, claim := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if _, err := s.Status(ctx, "code-1", 0); err != nil {
		t.Fatal(err)
	}
	if !following(s) {
		t.Fatal("no follower while a run is foreign")
	}

	// Its process dies, so no run is foreign.
	claim.Release()
	waitfor.WaitFor(t, "the follower to stop", func() bool { return !following(s) })
	if all, _ := s.Status(ctx, "code-1", 0); all[0].Foreign || all[0].State != Interrupted {
		t.Errorf("after its process died: %+v", all[0])
	}

	// Another process resumes it, so the follower starts again, and Shutdown
	// waits for it to stop.
	again, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { again.Release() })
	if all, _ := s.Status(ctx, "code-1", 0); !all[0].Foreign {
		t.Fatalf("after another process resumed it: %+v", all[0])
	}
	if !following(s) {
		t.Fatal("no follower once the run is foreign again")
	}
	s.Shutdown()
	if following(s) {
		t.Error("Shutdown returned while the follower ran")
	}
}

func TestAListingReadsAgainOnlyTheFoldersThatChanged(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	started := time.Now().UTC().Add(-time.Hour)
	ended := started.Add(time.Minute)
	dirs := []string{
		// A run of another project, in the shared runs folder.
		stoppedRun(t, runs, "other-1", rundir.State{Looprail: "x", File: "x.toml", Project: t.TempDir(), Started: started}, `{}`),
		// A run that died before it saved anything.
		stoppedRun(t, runs, "unsaved-1", rundir.State{Looprail: "x", File: "x.toml", Project: project, Started: started}, ""),
		// A run that ended with nothing to continue.
		stoppedRun(t, runs, "ended-1", rundir.State{Looprail: "x", File: "x.toml", Project: project, Started: started, Finished: &ended, End: rundir.EndFailed}, ""),
		// A stopped run the listing holds.
		stoppedRun(t, runs, "stopped-1", rundir.State{Looprail: "x", File: "x.toml", Project: project, Started: started, Finished: &ended, End: rundir.EndCancelled}, `{}`),
	}
	broken := filepath.Join(runs, "broken-1")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, rundir.StateFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range append(dirs, broken) {
		age(t, dir)
	}

	if all, err := s.Status(ctx, "", 0); err != nil || len(all) != 1 || all[0].ID != "stopped-1" {
		t.Fatalf("first listing: %+v, %v", all, err)
	}
	reads, probes := s.counts.reads.Load(), s.counts.probes.Load()
	if all, err := s.Status(ctx, "", 0); err != nil || len(all) != 1 || all[0].ID != "stopped-1" {
		t.Fatalf("second listing: %+v, %v", all, err)
	}
	if r, p := s.counts.reads.Load()-reads, s.counts.probes.Load()-probes; r != 0 || p != 0 {
		t.Errorf("the second listing read %d records and probed %d folders, none of which changed", r, p)
	}

	// The stamps of the folders that go are forgotten.
	for _, dir := range []string{dirs[0], broken} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Status(ctx, "", 0); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	kept := slices.Sorted(maps.Keys(s.stamps))
	s.mu.Unlock()
	if !slices.Equal(kept, []string{"ended-1", "stopped-1", "unsaved-1"}) {
		t.Errorf("stamps kept once two folders went: %q", kept)
	}
}

func TestAFolderReadBeforeItSettledIsNotReadAgainUntilItSettles(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	ended := time.Now().UTC().Add(-time.Hour)
	dir := stoppedRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: ended.Add(-time.Minute), Finished: &ended, End: rundir.EndCancelled}, `{}`)
	// A time ahead of the clock keeps the folder from settling however slowly
	// the test runs.
	ahead := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, rundir.StateFile), ahead, ahead); err != nil {
		t.Fatal(err)
	}
	if all, err := s.Status(ctx, "", 0); err != nil || len(all) != 1 || all[0].State != Cancelled {
		t.Fatalf("first listing: %+v, %v", all, err)
	}
	reads, probes := s.counts.reads.Load(), s.counts.probes.Load()
	s.Status(ctx, "", 0)
	if r, p := s.counts.reads.Load()-reads, s.counts.probes.Load()-probes; r != 0 || p != 0 {
		t.Errorf("a folder that did not change was read %d times and probed %d times before it settled", r, p)
	}
}

func TestAFolderIsReadAgainOnceItSettles(t *testing.T) {
	a := stamp{state: fileStamp{mtime: time.Unix(100, 0), size: 10, ino: 1}}
	b := a
	b.lock = fileStamp{mtime: time.Unix(101, 0), size: 4, ino: 2}
	for _, c := range []struct {
		name      string
		last      seen
		now       stamp
		settled   bool
		unchanged bool
	}{
		{"settled and the same", seen{a, true}, a, true, true},
		{"not settled yet and the same", seen{a, false}, a, false, true},
		// A claim of run.lock in the tick refresh probed it can leave the same
		// stamp, so the first read after the folder settles reads it again.
		{"settled since a read made before", seen{a, false}, a, true, false},
		{"changed", seen{a, true}, b, true, false},
		{"changed before it settled", seen{a, false}, b, false, false},
	} {
		if got := c.last.unchanged(c.now, c.settled); got != c.unchanged {
			t.Errorf("%s: unchanged %v", c.name, got)
		}
	}
}

func TestAForeignRunWhoseFolderGoesStopsBeingFollowed(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	dir, _ := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if all, err := s.Status(ctx, "code-1", 0); err != nil || !all[0].Foreign || !following(s) {
		t.Fatalf("while it runs: %+v, %v, following %v", all, err, following(s))
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the follower to stop", func() bool { return !following(s) })
	all, err := s.Status(ctx, "code-1", 0)
	if err != nil || all[0].Foreign || all[0].State != Interrupted || all[0].Resumable || !strings.Contains(all[0].Note, "is gone") {
		t.Errorf("after its folder went: %+v, %v", all, err)
	}
	s.mu.Lock()
	_, stamped := s.stamps["code-1"]
	s.mu.Unlock()
	if stamped {
		t.Error("the stamp of a folder that went is kept")
	}
}

func TestARunAnotherProcessResumesIsSeenAgain(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	ended := time.Now().UTC().Add(-time.Hour)
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: ended.Add(-time.Minute), Finished: &ended, End: rundir.EndCancelled}
	dir := stoppedRun(t, runs, "code-1", st, `{}`)
	age(t, dir)
	if all, err := s.Status(ctx, "", 0); err != nil || len(all) != 1 || all[0].State != Cancelled || all[0].Foreign {
		t.Fatalf("before: %+v, %v", all, err)
	}
	probes := s.counts.probes.Load()
	s.Status(ctx, "", 0)
	if p := s.counts.probes.Load() - probes; p != 0 {
		t.Errorf("a stopped run nothing touched was probed %d times", p)
	}

	// Another process resumes it: it claims run.lock and rewrites the record.
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	st.Finished, st.End = nil, ""
	stoppedRun(t, runs, "code-1", st, "")
	all, err := s.Status(ctx, "", 0)
	if err != nil || len(all) != 1 || all[0].State != Running || !all[0].Foreign || all[0].PID != os.Getpid() {
		t.Fatalf("after another process resumed it: %+v, %v", all, err)
	}
}

func TestStartContinueResumesARunAnotherProcessStoppedAfterTheFirstScan(t *testing.T) {
	project, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	wf := filepath.Join(project, "x.toml")
	if err := os.WriteFile(wf, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The runner is a shell that reads its options and exits.
	s := New(Config{Scope: project, Cwd: project, Command: []string{"sh", "-c", "head -n 1 >/dev/null"}})
	s.pollEvery = 10 * time.Millisecond
	t.Cleanup(s.Shutdown)
	ctx := context.Background()
	started := time.Now().UTC().Add(-time.Hour)
	ended := started.Add(time.Minute)

	// The first scan finds a stopped run of x, which another process then
	// resumes, so it is the latest run of x but not one to continue.
	latest := rundir.State{Looprail: "x", File: "x.toml", Project: project, Started: started.Add(30 * time.Minute), Finished: &ended, End: rundir.EndCancelled}
	live := stoppedRun(t, runs, "x-live", latest, `{}`)
	s.Discover()
	claim, err := rundir.ClaimRun(live)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	latest.Finished, latest.End = nil, ""
	stoppedRun(t, runs, "x-live", latest, "")
	// Another process stops a run of x after the first scan.
	stoppedRun(t, runs, "x-1", rundir.State{Looprail: "x", File: "x.toml", Project: project, Started: started, Finished: &ended, End: rundir.EndCancelled}, `{"inputs":{}}`)

	st, err := s.Start(ctx, wf, nil, Continue, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.ID != "x-1" {
		t.Errorf("continue started %s, not the run another process stopped", st.ID)
	}
}

func TestARunFoundAtStartIsReportedAsARefreshReadsIt(t *testing.T) {
	project, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	started := time.Now().UTC().Add(-time.Hour)
	ended, exit := started.Add(time.Minute), 1
	dir := stoppedRun(t, runs, "code-1", rundir.State{
		Looprail: "code", File: "code.toml", Project: project, Started: started, Finished: &ended, Exit: &exit, End: rundir.EndFailed,
		Title: "Ship it", TitleBy: rundir.TitleByPerson,
		Steps: []engine.StepState{
			{Name: "each", Kind: "agent", Status: engine.Passed, Loops: 1, Accepted: true, Items: []engine.ItemState{{Status: engine.Passed}, {Index: 1, Status: engine.Failed}}},
			{Name: "code", Kind: "agent", Status: engine.Failed, Loops: 2, Model: "claude", Tokens: &engine.Tokens{In: 100, Out: 20},
				Outcome: engine.Limited, Error: "rate limit", Retry: 1, Feedback: "try again"},
		},
		Operator: &rundir.OperatorState{State: rundir.OperatorStopped, Note: "Stuck.", Notes: map[string]string{"code": "Slow step."}},
	}, `{}`)
	age(t, dir)
	ctx := context.Background()

	// One server finds it at start; another, whose start found nothing, reads
	// it in a refresh.
	atStart := New(Config{Scope: project, Cwd: project})
	t.Cleanup(atStart.Shutdown)
	later := New(Config{Scope: project, Cwd: project})
	t.Cleanup(later.Shutdown)
	later.discover.Do(func() {})
	found, err := atStart.Status(ctx, "", 0)
	if err != nil || len(found) != 1 {
		t.Fatalf("at start: %+v, %v", found, err)
	}
	read, err := later.Status(ctx, "", 0)
	if err != nil || len(read) != 1 {
		t.Fatalf("in a refresh: %+v, %v", read, err)
	}
	a, b := found[0], read[0]
	if !strings.Contains(a.Note, "when the server started") || !strings.Contains(b.Note, "started outside this server") {
		t.Errorf("notes %q and %q", a.Note, b.Note)
	}
	a.Note, b.Note, a.Version, b.Version = "", "", 0, 0
	if !reflect.DeepEqual(a, b) {
		t.Errorf("found at start:\n%+v\nread in a refresh:\n%+v", a, b)
	}
	code := a.Steps[1]
	if a.State != Failed || a.Title != "Ship it" || a.Operator == nil || a.Operator.Note != "Stuck." || len(a.Errors) != 1 ||
		!slices.Equal(a.Limited, []string{"code"}) || a.Steps[0].Items[engine.Failed] != 1 ||
		code.Model != "claude" || code.Tokens == nil || code.Tokens.In != 100 || code.OperatorNote != "Slow step." || !slices.Equal(code.Retries, []string{"try again"}) {
		t.Errorf("found at start: %+v, steps %+v", a, a.Steps)
	}
}

func TestARunAnotherProcessEndedFailedShowsAnError(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC().Add(-time.Minute)}
	_, claim := foreignRun(t, runs, "code-1", st)
	if all, err := s.Status(ctx, "code-1", 0); err != nil || all[0].State != Running || len(all[0].Errors) != 0 {
		t.Fatalf("while it runs: %+v, %v", all, err)
	}
	now, exit := time.Now().UTC(), 1
	st.Finished, st.Exit, st.End = &now, &exit, rundir.EndFailed
	stoppedRun(t, runs, "code-1", st, "")
	for _, owned := range []bool{true, false} {
		if !owned {
			claim.Release()
		}
		all, err := s.Status(ctx, "code-1", 0)
		if err != nil || all[0].State != Failed || all[0].Foreign != owned || len(all[0].Errors) != 1 || !strings.Contains(all[0].Errors[0], "exited 1") {
			t.Errorf("owned %v: %+v, %v", owned, all, err)
		}
	}
}

func TestARunKnownHereThatAnotherProcessResumesDropsWhatItsLastAttemptSaid(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	ended, exit := time.Now().UTC().Add(-time.Hour), 1
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: ended.Add(-time.Minute), Finished: &ended, Exit: &exit, End: rundir.EndFailed,
		Steps: []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Failed, Outcome: engine.Limited}}}
	dir := stoppedRun(t, runs, "code-1", st, `{}`)
	age(t, dir)
	all, err := s.Status(ctx, "", 0)
	if err != nil || len(all) != 1 || all[0].State != Failed || len(all[0].Errors) != 1 || len(all[0].Limited) != 1 {
		t.Fatalf("found at start: %+v, %v", all, err)
	}
	// What this server's own child said of the attempt, had it run it.
	s.mu.Lock()
	r := s.runs["code-1"]
	r.addError("the step failed")
	feed(t, r, `{"event":"step","step":"code","status":"failed","outcome":"limited"}`)
	r.addOutput("stderr")
	s.mu.Unlock()

	// Another process resumes it.
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	st.Finished, st.Exit, st.End = nil, nil, ""
	st.Steps = []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Running}}
	stoppedRun(t, runs, "code-1", st, "")
	all, err = s.Status(ctx, "code-1", 0)
	if err != nil || len(all) != 1 {
		t.Fatalf("after another process resumed it: %+v, %v", all, err)
	}
	if got := all[0]; got.State != Running || !got.Foreign || len(got.Errors) != 0 || len(got.Limited) != 0 || got.Events != 0 || len(got.Output) != 0 {
		t.Errorf("after another process resumed it: state %s, foreign %v, errors %q, limited %q, events %d, output %q",
			got.State, got.Foreign, got.Errors, got.Limited, got.Events, got.Output)
	}
	if d, err := s.Detail("code-1", 10); err != nil || len(d.Events) != 0 {
		t.Errorf("detail after another process resumed it: %d events, %v", len(d.Events), err)
	}
}

func TestARunAnotherProcessRunsThatOnlyWaitsShowsItsWaitApart(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	dir, _ := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC(),
		Steps: []engine.StepState{{Name: "devqueue", Kind: "wait", Status: engine.Running, Loops: 1}}})
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := l.Run(nil)
	since := time.Now().UTC().Truncate(time.Second)
	run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindWait, Step: "devqueue", Text: "the device test", Data: logs.WaitData{ID: "1-1", Until: "file", Since: since}})
	run.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	all, err := s.Status(context.Background(), "code-1", 0)
	if err != nil || len(all) != 1 {
		t.Fatalf("status: %+v, %v", all, err)
	}
	st := all[0]
	if st.State != Waiting || len(st.Pending) != 0 || len(st.Waiting) != 1 {
		t.Fatalf("state %s, pending %+v, waiting %+v", st.State, st.Pending, st.Waiting)
	}
	if w := st.Waiting[0]; w.ID != "1-1" || w.Step != "devqueue" || w.Description != "the device test" || w.Until != "file" || w.Since == nil || !w.Since.Equal(since) {
		t.Errorf("wait %+v", w)
	}
}
