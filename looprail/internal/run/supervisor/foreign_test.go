package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
	if all, err := s.Runs(""); err != nil || len(all) != 0 {
		t.Fatalf("before the run: %v, %v", all, err)
	}
	started := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	dir, _ := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: started})

	all, err := s.Runs("")
	if err != nil || len(all) != 1 || all[0].ID != "code-1" {
		t.Fatalf("listing: %+v, %v", all, err)
	}
	for _, id := range []string{"code-1", dir, filepath.Join("..", filepath.Base(runs), "code-1")} {
		all, err := s.Runs(id)
		if err != nil || len(all) != 1 {
			t.Fatalf("the run named %s: %+v, %v", id, all, err)
		}
		f := all[0]
		if f.ID != "code-1" || !f.Live || !f.Foreign || f.PID != os.Getpid() || f.Resumable || f.Events != dir || f.File != filepath.Join(project, "code.toml") || !f.Started.Equal(started) {
			t.Errorf("%s: %+v", id, f)
		}
		if !strings.Contains(f.Note, fmt.Sprintf("process %d", os.Getpid())) {
			t.Errorf("%s: note %q does not name the process", id, f.Note)
		}
	}
}

// The note of a live run another process runs says what the server does
// with it: it answers the run, and only that process cancels or resumes it,
// though the run has a checkpoint.
func TestTheNoteOfARunAnotherProcessRunsSaysTheServerAnswersIt(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	all, err := s.Runs("code-1")
	if err != nil || len(all) != 1 || !all[0].Live || !all[0].Foreign {
		t.Fatalf("%+v, %v", all, err)
	}
	want := fmt.Sprintf("run by process %d, which this server did not start: it reports and answers the run, and only that process can cancel or resume it", os.Getpid())
	if all[0].Note != want {
		t.Errorf("note %q, want %q", all[0].Note, want)
	}
}

func TestAFolderOutsideTheRunsFolderIsNoRun(t *testing.T) {
	s, project, _ := foreignSupervisor(t)
	other := stoppedRun(t, t.TempDir(), "x-1", rundir.State{Looprail: "x", Project: project}, "")
	if _, err := s.Runs(other); err == nil || !strings.Contains(err.Error(), "not a run folder") {
		t.Errorf("a folder elsewhere: %v", err)
	}
}

func TestARunAnotherProcessRunsIsNeverControlled(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ctx := context.Background()
	foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if _, err := s.Runs("code-1"); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"cancel": func() error { _, err := s.Cancel(ctx, "code-1"); return err }(),
		"resume": func() error { _, err := s.Resume(ctx, "code-1", false); return err }(),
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

func TestARunOfAnotherProcessThatDiedIsNoLongerForeign(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	_, claim := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if all, _ := s.Runs("code-1"); !all[0].Live {
		t.Fatalf("%+v", all)
	}
	claim.Release()
	all, err := s.Runs("code-1")
	if err != nil {
		t.Fatal(err)
	}
	if f := all[0]; f.Live || f.Foreign || !f.Resumable || f.PID != 0 || !strings.Contains(f.Note, "resume_looprail continues it") {
		t.Errorf("after its process died: %+v", f)
	}
}

// A run whose record says it finished may still be owned while its
// operator writes its last notes: it stays foreign, though not live, until
// its process lets go of its folder.
func TestARunThatFinishedButIsStillOwnedStaysForeignUntilItIsReleased(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC().Add(-time.Minute)}
	dir, claim := foreignRun(t, runs, "code-1", st)
	if _, err := s.Runs("code-1"); err != nil {
		t.Fatal(err)
	}
	now, exit := time.Now().UTC(), 0
	st.Finished, st.Exit, st.End = &now, &exit, rundir.EndPassed
	stoppedRun(t, runs, "code-1", st, "")
	os.Remove(filepath.Join(dir, rundir.CheckpointFile))
	all, err := s.Runs("code-1")
	if err != nil || all[0].Live || !all[0].Foreign || all[0].Finished == nil {
		t.Fatalf("after it finished: %+v, %v", all, err)
	}
	claim.Release()
	all, err = s.Runs("code-1")
	if err != nil || all[0].Foreign || all[0].Live || all[0].Resumable {
		t.Fatalf("after release: %+v, %v", all, err)
	}
}

func TestChangedClosesWhenARunAnotherProcessRunsChanges(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()}
	_, claim := foreignRun(t, runs, "code-1", st)
	if all, err := s.Runs(""); err != nil || len(all) != 1 || !all[0].Foreign {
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
	waitfor.WaitFor(t, "the run to stop being foreign", func() bool { return !s.Known()[0].Foreign })
}

func TestTheFollowerStopsWhenNoRunIsForeignAndAtShutdown(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	dir, claim := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if _, err := s.Runs("code-1"); err != nil {
		t.Fatal(err)
	}
	if !following(s) || !s.Watching() {
		t.Fatal("no follower while a run is foreign")
	}

	// Its process dies, so no run is foreign.
	claim.Release()
	waitfor.WaitFor(t, "the follower to stop", func() bool { return !following(s) })
	if all, _ := s.Runs("code-1"); all[0].Foreign || all[0].Live || s.Watching() {
		t.Errorf("after its process died: %+v", all[0])
	}

	// Another process resumes it, so the follower starts again, and Shutdown
	// waits for it to stop.
	again, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { again.Release() })
	if all, _ := s.Runs("code-1"); !all[0].Foreign || !all[0].Live {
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

	if all, err := s.Runs(""); err != nil || len(all) != 1 || all[0].ID != "stopped-1" {
		t.Fatalf("first listing: %+v, %v", all, err)
	}
	reads, probes := s.counts.reads.Load(), s.counts.probes.Load()
	if all, err := s.Runs(""); err != nil || len(all) != 1 || all[0].ID != "stopped-1" {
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
	if _, err := s.Runs(""); err != nil {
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
	ended := time.Now().UTC().Add(-time.Hour)
	dir := stoppedRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: ended.Add(-time.Minute), Finished: &ended, End: rundir.EndCancelled}, `{}`)
	// A time ahead of the clock keeps the folder from settling however slowly
	// the test runs.
	ahead := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, rundir.StateFile), ahead, ahead); err != nil {
		t.Fatal(err)
	}
	if all, err := s.Runs(""); err != nil || len(all) != 1 || all[0].Finished == nil {
		t.Fatalf("first listing: %+v, %v", all, err)
	}
	reads, probes := s.counts.reads.Load(), s.counts.probes.Load()
	s.Runs("")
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
	dir, _ := foreignRun(t, runs, "code-1", rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()})
	if all, err := s.Runs("code-1"); err != nil || !all[0].Foreign || !following(s) {
		t.Fatalf("while it runs: %+v, %v, following %v", all, err, following(s))
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the follower to stop", func() bool { return !following(s) })
	all := s.Known()
	if f := all[0]; f.Foreign || f.Live || f.Resumable || !strings.Contains(f.Note, "is gone") {
		t.Errorf("after its folder went: %+v", all)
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
	ended := time.Now().UTC().Add(-time.Hour)
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: ended.Add(-time.Minute), Finished: &ended, End: rundir.EndCancelled}
	dir := stoppedRun(t, runs, "code-1", st, `{}`)
	age(t, dir)
	if all, err := s.Runs(""); err != nil || len(all) != 1 || all[0].Live || all[0].Foreign {
		t.Fatalf("before: %+v, %v", all, err)
	}
	probes := s.counts.probes.Load()
	s.Runs("")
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
	all, err := s.Runs("")
	if err != nil || len(all) != 1 || !all[0].Live || !all[0].Foreign || all[0].PID != os.Getpid() || all[0].Finished != nil {
		t.Fatalf("after another process resumed it: %+v, %v", all, err)
	}
}

// What this server's own runner left of an earlier attempt goes once
// another process resumes the run.
func TestARunKnownHereThatAnotherProcessResumesDropsWhatItsLastAttemptLeft(t *testing.T) {
	s, project, runs := foreignSupervisor(t)
	ended := time.Now().UTC().Add(-time.Hour)
	st := rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: ended.Add(-time.Minute), Finished: &ended, End: rundir.EndFailed}
	dir := stoppedRun(t, runs, "code-1", st, `{}`)
	age(t, dir)
	if all, err := s.Runs(""); err != nil || len(all) != 1 {
		t.Fatalf("found at start: %+v, %v", all, err)
	}
	s.mu.Lock()
	r := s.runs["code-1"]
	r.addError("the step failed")
	r.addOutput("stderr")
	r.exit, r.exitErr, r.events = ptr(1), "exit status 1", "/start"
	s.mu.Unlock()

	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	st.Finished, st.End = nil, ""
	stoppedRun(t, runs, "code-1", st, "")
	all, err := s.Runs("code-1")
	if err != nil || len(all) != 1 {
		t.Fatalf("after another process resumed it: %+v, %v", all, err)
	}
	if f := all[0]; !f.Live || !f.Foreign || len(f.Errors) != 0 || len(f.Output) != 0 || f.Exit != nil || f.ExitErr != "" || f.Events != dir {
		t.Errorf("after another process resumed it: %+v", f)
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
