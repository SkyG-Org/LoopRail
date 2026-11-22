package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }
func (brokenPipe) Close() error              { return nil }

func TestProvideKeepsTheRequestWhenTheWriteFails(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	s.discover.Do(func() {})
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{cmd: &exec.Cmd{Process: &os.Process{Pid: 1}}, stdin: brokenPipe{}}
	s.add(r)
	feed(t, r,
		`{"event":"question","id":"q1","step":"a","ask":"a?"}`,
		`{"event":"question","id":"q2","step":"b","ask":"b?"}`,
	)
	text := "yes"
	if _, err := s.Provide(context.Background(), r.id, "q1", nil, &text, nil, nil); err == nil || !strings.Contains(err.Error(), "broken pipe") {
		t.Fatalf("provide: %v", err)
	}
	if len(r.pending) != 2 || r.pending[0].ID != "q1" || r.state != NeedsInput {
		t.Errorf("after a failed answer: %s %+v", r.state, r.pending)
	}
	r.pending = nil
	feed(t, r, `{"event":"inputs","fields":[]}`, `{"event":"error","error":"bad input","field":"who","message":"is required"}`)
	if _, err := s.Provide(context.Background(), r.id, "", map[string]any{"who": "x"}, nil, nil, nil); err == nil {
		t.Fatal("inputs over a broken pipe")
	}
	if len(r.pending) != 1 || len(r.pending[0].Errors) != 1 || r.state != AwaitingInputs {
		t.Errorf("after failed inputs: %s %+v", r.state, r.pending)
	}
}

func TestQuestionsGoWhenTheirStepEnds(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{cmd: &exec.Cmd{Process: &os.Process{Pid: 1}}}
	feed(t, r,
		`{"event":"question","id":"q1","step":"review","item":0,"ask":"a?"}`,
		`{"event":"question","id":"q2","step":"review","item":1,"ask":"b?"}`,
		`{"event":"question","id":"q3","step":"ship","ask":"c?"}`,
		`{"event":"step","step":"review","item":0,"status":"running"}`,
		`{"event":"step","step":"review","item":1,"status":"failed"}`,
	)
	if len(r.pending) != 2 || r.pending[0].ID != "q1" || r.pending[1].ID != "q3" {
		t.Fatalf("after item 1 ended: %+v", r.pending)
	}
	feed(t, r, `{"event":"step","step":"ship","status":"failed","error":"timed out"}`, `{"event":"step","step":"review","status":"passed"}`)
	if len(r.pending) != 0 || r.state != Running {
		t.Errorf("after both steps ended: %s %+v", r.state, r.pending)
	}
}

func TestChangesLogEachStateOnce(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{cmd: &exec.Cmd{Process: &os.Process{Pid: 1}}}
	r.state = Running
	s.mu.Lock()
	s.add(r)
	s.notify()
	s.notify()
	r.state = NeedsInput
	s.notify()
	s.mu.Unlock()
	all, seq, _ := s.Changes(0)
	if seq != 2 || len(all) != 2 || all[0].State != Running || all[1].State != NeedsInput || all[1].Run != "x-1" {
		t.Fatalf("changes %+v, seq %d", all, seq)
	}
	if later, _, _ := s.Changes(1); len(later) != 1 || later[0].Seq != 2 {
		t.Errorf("after 1: %+v", later)
	}
	if none, _, _ := s.Changes(2); len(none) != 0 {
		t.Errorf("after 2: %+v", none)
	}
}

func TestDiscoverResumesSharedRunsInTheirOwnProject(t *testing.T) {
	shared, a, b, home := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	for id, project := range map[string]string{"x-a": a, "x-b": b} {
		dir := filepath.Join(shared, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, _ := json.Marshal(rundir.State{Looprail: "x", File: "looprails/x.toml", Project: project})
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), st, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	own := New(Config{Scope: b, Cwd: b})
	own.Discover()
	if len(own.runs) != 1 || own.runs["x-b"] == nil {
		t.Fatalf("a project's server adopted %v, want only x-b", own.order)
	}
	if r := own.runs["x-b"]; r.file != filepath.Join(b, "looprails/x.toml") || r.project != b {
		t.Errorf("x-b: file %s in %s", r.file, r.project)
	}

	global := New(Config{Scope: home, Cwd: b})
	global.Discover()
	r := global.runs["x-a"]
	if len(global.runs) != 2 || r == nil {
		t.Fatalf("the global server adopted %v, want both", global.order)
	}
	if r.file != filepath.Join(a, "looprails/x.toml") || r.project != a {
		t.Errorf("x-a: file %s in %s, want it in %s", r.file, r.project, a)
	}
}

func TestSpawnTellsTheChildItRunsForMCP(t *testing.T) {
	project := t.TempDir()
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	t.Setenv(telemetry.EnvVia, "")
	env := filepath.Join(project, "child.env")
	wf := filepath.Join(project, "wf.toml")
	if err := os.WriteFile(wf, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The child is a shell that writes its env and exits, whatever run
	// arguments follow it.
	s := New(Config{Scope: project, Cwd: project, Command: []string{"sh", "-c", `env > "$0"`, env}})
	if _, err := s.Start(context.Background(), wf, nil, Fresh); err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	got, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(got), "\n")
	if !slices.Contains(lines, telemetry.EnvVia+"=mcp") || !slices.Contains(lines, EnvKillAfter+"="+killAfter.String()) {
		t.Errorf("the child's env holds no %s=mcp beside %s:\n%s", telemetry.EnvVia, EnvKillAfter, got)
	}
}

func TestDiscoverKeepsHowTheRunEnded(t *testing.T) {
	scope, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	one, cancelled := 1, 130
	finished := time.Now().UTC()
	for id, st := range map[string]rundir.State{
		"failed":    {Looprail: "x", File: "x.toml", Finished: &finished, Exit: &one},
		"cancelled": {Looprail: "x", File: "x.toml", Finished: &finished, Exit: &cancelled, End: rundir.EndCancelled},
		"died":      {Looprail: "x", File: "x.toml"},
	} {
		dir := filepath.Join(runs, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(st)
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := New(Config{Scope: scope, Cwd: scope})
	all, err := s.Status(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, st := range all {
		got[st.ID] = st
		if !strings.Contains(st.Note, "found in "+runs+" when the server started") || !st.Resumable {
			t.Errorf("%s: note %q, resumable %v", st.ID, st.Note, st.Resumable)
		}
	}
	if st := got["failed"]; st.State != Failed || st.Exit == nil || *st.Exit != 1 || len(st.Errors) != 1 || !strings.Contains(st.Errors[0], "exited 1") {
		t.Errorf("failed: %s exit %v errors %q", st.State, st.Exit, st.Errors)
	}
	if st := got["cancelled"]; st.State != Cancelled || st.Exit == nil || *st.Exit != 130 || len(st.Errors) != 0 {
		t.Errorf("cancelled: %s exit %v errors %q", st.State, st.Exit, st.Errors)
	}
	if st := got["died"]; st.State != Interrupted || st.Exit != nil {
		t.Errorf("died: %s exit %v", st.State, st.Exit)
	}
}

func TestARunStoppedFromOutsideEndsCancelled(t *testing.T) {
	for _, tc := range []struct {
		end  string
		want State
	}{{rundir.EndCancelled, Cancelled}, {rundir.EndInterrupted, Interrupted}, {rundir.EndFailed, Failed}, {"", Failed}} {
		s := New(Config{Scope: t.TempDir()})
		s.discover.Do(func() {})
		lock, err := os.Create(filepath.Join(t.TempDir(), "lock"))
		if err != nil {
			t.Fatal(err)
		}
		r := newRun("x-1", t.TempDir(), "/wf.toml")
		p := &proc{cmd: &exec.Cmd{Process: &os.Process{Pid: 1}}, stdin: brokenPipe{}, lock: lock, exited: make(chan struct{})}
		r.proc = p
		s.add(r)
		feed(t, r, `{"event":"done","exit":1,"end":"`+tc.end+`"}`)
		s.exited(r, p, nil, nil)
		if r.state != tc.want {
			t.Errorf("end %q: %s, want %s", tc.end, r.state, tc.want)
		}
	}
}

func TestChangedClosesOnTheNextChange(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	ch := s.Changed()
	select {
	case <-ch:
		t.Fatal("closed before any change")
	default:
	}
	s.mu.Lock()
	s.add(newRun("x-1", t.TempDir(), "/wf.toml"))
	s.runs["x-1"].state = Running
	s.notify()
	s.mu.Unlock()
	select {
	case <-ch:
	default:
		t.Fatal("still open after a change")
	}
	if next := s.Changed(); next == ch {
		t.Error("Changed returned the closed channel")
	}
}
