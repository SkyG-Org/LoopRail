package supervisor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// stoppedRun writes the folder of a run that stopped under runs: its
// state.json, and its checkpoint.json when checkpoint is not empty.
func stoppedRun(t *testing.T, runs, id string, st rundir.State, checkpoint string) string {
	t.Helper()
	dir := filepath.Join(runs, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if checkpoint != "" {
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(checkpoint), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestResumeRefusesARunItCannotContinue(t *testing.T) {
	project, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	stoppedRun(t, runs, "x-nofile", rundir.State{Looprail: "x", Project: project}, `{}`)
	stoppedRun(t, runs, "x-badcheckpoint", rundir.State{Looprail: "x", File: "x.toml", Project: project}, `{"inputs":`)
	gone := stoppedRun(t, runs, "x-nocheckpoint", rundir.State{Looprail: "x", File: "x.toml", Project: project}, `{}`)

	s := New(Config{Scope: project, Cwd: project, Command: []string{"false"}})
	s.Discover()
	// Discover adopts only a run with a checkpoint, so this one loses its
	// checkpoint after.
	if err := os.Remove(filepath.Join(gone, rundir.CheckpointFile)); err != nil {
		t.Fatal(err)
	}
	live := newRun("x-live", filepath.Join(runs, "x-live"), filepath.Join(project, "x.toml"))
	live.proc, live.state = &proc{pid: 1}, NeedsInput
	s.mu.Lock()
	s.add(live)
	s.mu.Unlock()

	for _, tc := range []struct{ id, want string }{
		{"x-none", `no run has the id "x-none"`},
		{"x-live", "run x-live is still needs_input"},
		{"x-nofile", "run x-nofile does not record its looprail file"},
		{"x-nocheckpoint", "run x-nocheckpoint has no checkpoint to continue from"},
		{"x-badcheckpoint", rundir.CheckpointFile},
	} {
		st, err := s.Resume(context.Background(), tc.id, false)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("resume %s: %v, want an error with %q", tc.id, err, tc.want)
		}
		if st.ID != "" {
			t.Errorf("resume %s returned the status of %s", tc.id, st.ID)
		}
	}
	for _, id := range []string{"x-nofile", "x-nocheckpoint", "x-badcheckpoint"} {
		if r := s.runs[id]; r.proc != nil || r.state != Interrupted || len(r.errors) != 0 {
			t.Errorf("%s after a refused resume: %s, errors %q", id, r.state, r.errors)
		}
	}
}

func TestResumeContinuesAStoppedRunInItsOwnFolder(t *testing.T) {
	project, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	wf := filepath.Join(project, "x.toml")
	if err := os.WriteFile(wf, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := stoppedRun(t, runs, "x-1", rundir.State{Looprail: "x", File: "x.toml", Project: project, End: rundir.EndCancelled},
		`{"loop":"x","inputs":{"who":"ari","n":2}}`)
	opts := filepath.Join(project, "runner.opts")
	// The runner is a shell that writes its options and exits, whatever
	// arguments follow it.
	s := New(Config{Scope: project, Cwd: project, Command: []string{"sh", "-c", `head -n 1 > "$0"`, opts}})
	// Shutdown stops a runner that outlives the test and waits for it,
	// before the test's folders go.
	t.Cleanup(s.Shutdown)

	st, err := s.Resume(context.Background(), "x-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if st.ID != "x-1" || st.Dir != dir || st.File != wf {
		t.Errorf("resume returned the status of %s in %s for %s", st.ID, st.Dir, st.File)
	}
	s.wg.Wait()

	var got runner.Options
	if b, err := os.ReadFile(opts); err != nil || json.Unmarshal(b, &got) != nil {
		t.Fatalf("the runner's options: %v\n%s", err, b)
	}
	var inputs map[string]any
	if err := json.Unmarshal([]byte(got.Inputs), &inputs); err != nil {
		t.Fatalf("the runner's inputs %q: %v", got.Inputs, err)
	}
	if got.Dir != dir || got.Mode != flow.Continue || got.Path != wf || inputs["who"] != "ari" || inputs["n"] != 2.0 || len(inputs) != 2 || got.Unattended {
		t.Errorf("the runner's options %+v, inputs %v", got, inputs)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.runs["x-1"]; r.proc != nil || r.given != got.Inputs || r.discovered {
		t.Errorf("after the resumed runner exited: proc %v, given %q, discovered %v", r.proc, r.given, r.discovered)
	}
}

func TestResumeFailsTheRunWhenItsRunnerCannotStart(t *testing.T) {
	project, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	stoppedRun(t, runs, "x-1", rundir.State{Looprail: "x", File: "x.toml", Project: project}, `{"inputs":{}}`)
	s := New(Config{Scope: project, Cwd: project, Command: []string{filepath.Join(project, "no-looprail")}})
	// Shutdown stops a runner that outlives the test and waits for it,
	// before the test's folders go.
	t.Cleanup(s.Shutdown)

	if _, err := s.Resume(context.Background(), "x-1", false); err == nil || !strings.Contains(err.Error(), "starting looprail run") {
		t.Fatalf("resume with a runner that cannot start: %v", err)
	}
	all, err := s.Status(context.Background(), "x-1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if st := all[0]; st.State != Failed || len(st.Errors) != 1 || !strings.Contains(st.Errors[0], "starting looprail run") || st.PID != 0 {
		t.Errorf("after the failed resume: %s, pid %d, errors %q", st.State, st.PID, st.Errors)
	}
	if changes, _, _ := s.Changes(0); len(changes) != 1 || changes[0].State != Failed {
		t.Errorf("changes %+v, want the run entering failed", changes)
	}
}

func TestResumeRefusesOnceTheServerShutsDown(t *testing.T) {
	project, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	stoppedRun(t, runs, "x-1", rundir.State{Looprail: "x", File: "x.toml", Project: project}, `{"inputs":{}}`)
	opts := filepath.Join(project, "runner.opts")
	s := New(Config{Scope: project, Cwd: project, Command: []string{"sh", "-c", `head -n 1 > "$0"`, opts}})
	s.Discover()
	s.Shutdown()

	if _, err := s.Resume(context.Background(), "x-1", false); err == nil || !strings.Contains(err.Error(), "the server is shutting down") {
		t.Fatalf("resume after shutdown: %v", err)
	}
	if _, err := os.Stat(opts); err == nil {
		t.Error("a runner started after the server shut down")
	}
	if r := s.runs["x-1"]; r.state != Interrupted || r.proc != nil {
		t.Errorf("after the refused resume: %s", r.state)
	}
}
