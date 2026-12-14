package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// A kill the run refuses, as it takes no control yet, interrupts its
// runner.
func TestARefusedKillInterrupts(t *testing.T) {
	dir := t.TempDir()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	// The runner is a process of a group of its own, which SIGINT ends.
	cmd := exec.Command("sleep", "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	t.Cleanup(func() { cmd.Process.Kill() })
	s := New(Config{Scope: t.TempDir()})
	r := newRun("x-1", dir, "/wf.toml")
	p := &proc{pid: cmd.Process.Pid, runner: &runner.Process{Dir: dir}, exited: make(chan struct{})}
	r.proc = p
	s.mu.Lock()
	s.killReply(r, p)
	s.mu.Unlock()
	var id string
	waitfor.WaitFor(t, "the kill reply", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
		var line struct {
			ID      string `json:"id"`
			Control string `json:"control"`
		}
		for raw := range bytes.Lines(b) {
			if json.Unmarshal(raw, &line) == nil && line.Control == events.ControlKill {
				id = line.ID
			}
		}
		return id != ""
	})
	w.Write([]byte(`{"event":"error","error":"not waiting","message":"the run takes no control now","reply":"` + id + `"}`))
	select {
	case err := <-waited:
		if ee, ok := err.(*exec.ExitError); !ok || ee.Sys().(syscall.WaitStatus).Signal() != syscall.SIGINT {
			t.Errorf("the runner ended with %v, want SIGINT", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the refused kill did not interrupt the runner")
	}
	close(p.exited)
	s.wg.Wait()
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

// A project reached through a symlink is the same project as its real path,
// whichever spelling the run recorded and the server runs in.
func TestDiscoverAdoptsAProjectThroughASymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ recorded, cwd string }{{link, real}, {real, link}} {
		shared := t.TempDir()
		t.Setenv(rundir.RunDirEnv, shared)
		dir := filepath.Join(shared, "x-1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, _ := json.Marshal(rundir.State{Looprail: "x", File: "looprails/x.toml", Project: c.recorded})
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), st, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
		s := New(Config{Scope: c.cwd, Cwd: c.cwd})
		s.Discover()
		if r := s.runs["x-1"]; r == nil || r.project != c.recorded {
			t.Errorf("a server in %s did not adopt the run recorded in %s as its own: %v", c.cwd, c.recorded, s.order)
		}
	}
}

func TestSpawnTellsTheRunnerItRunsForMCP(t *testing.T) {
	project := t.TempDir()
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	t.Setenv(telemetry.EnvVia, "")
	env := filepath.Join(project, "runner.env")
	wf := filepath.Join(project, "wf.toml")
	if err := os.WriteFile(wf, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The runner is a shell that writes its env and its options and exits,
	// whatever arguments follow it.
	s := New(Config{Scope: project, Cwd: project, Command: []string{"sh", "-c", `env > "$0"; head -n 1 > "$0.opts"`, env}, KindLimits: map[string]int{"agent": 2}})
	st, err := s.Start(context.Background(), wf, nil, Fresh, true)
	if err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	got, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(string(got), "\n"); !slices.Contains(lines, telemetry.EnvVia+"=mcp") || !slices.Contains(lines, EnvKillAfter+"="+killAfter.String()) {
		t.Errorf("the runner's env holds no %s=mcp beside %s:\n%s", telemetry.EnvVia, EnvKillAfter, got)
	}
	var opts runner.Options
	if b, err := os.ReadFile(env + ".opts"); err != nil || json.Unmarshal(b, &opts) != nil {
		t.Fatalf("the runner's options: %v\n%s", err, b)
	}
	if opts.Via != telemetry.ViaMCP || opts.Path != wf || opts.Dir != st.Dir || opts.Mode != flow.Fresh || opts.Kinds["agent"] != 2 || opts.Parent != os.Getpid() || !opts.Unattended {
		t.Errorf("the runner's options %+v", opts)
	}
}

// A run found when the server started says where it was found, when it
// ended and that resume_looprail continues it; what it did is in its
// events, which a front end follows.
func TestDiscoverKeepsWhenTheRunEnded(t *testing.T) {
	scope, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	finished := time.Now().UTC().Truncate(time.Second)
	for id, st := range map[string]rundir.State{
		"ended": {Looprail: "x", File: "x.toml", Finished: &finished, End: rundir.EndCancelled},
		"died":  {Looprail: "x", File: "x.toml"},
	} {
		stoppedRun(t, runs, id, st, `{}`)
	}
	s := New(Config{Scope: scope, Cwd: scope})
	all, err := s.Runs("")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Run{}
	for _, f := range all {
		got[f.ID] = f
		if !strings.Contains(f.Note, "found in "+runs+" when the server started") || !f.Resumable || !f.Checkpoint || f.Live || f.Foreign || f.Events != f.Dir {
			t.Errorf("%s: %+v", f.ID, f)
		}
	}
	if f := got["ended"]; f.Finished == nil || !f.Finished.Equal(finished) {
		t.Errorf("ended: finished %v", f.Finished)
	}
	if f := got["died"]; f.Finished != nil || f.Exit != nil {
		t.Errorf("died: finished %v, exit %v", f.Finished, f.Exit)
	}
}

// A runner that ended leaves how it exited, and the run folder as where
// its events are.
func TestARunnerThatEndedLeavesHowItExited(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	s.discover.Do(func() {})
	lock, err := os.Create(filepath.Join(t.TempDir(), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.events, r.gen = "/start", 1
	p := &proc{pid: 1, lock: lock, exited: make(chan struct{}), cancelled: true}
	r.proc = p
	s.add(r)
	s.exited(r, p, errSignal)
	s.mu.Lock()
	f := r.facts()
	s.mu.Unlock()
	if f.Live || f.Exit == nil || *f.Exit != -1 || !f.Cancelled || f.ExitErr != errSignal.Error() || f.Finished == nil || f.Events != f.Dir || f.Gen != 1 {
		t.Errorf("facts %+v", f)
	}
}

var errSignal = &os.SyscallError{Syscall: "wait", Err: syscall.EINTR}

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

func ptr[T any](v T) *T { return &v }

// A line of the runner's stderr longer than lineMax bytes is cut before a
// character the limit falls inside, so last_output stays valid UTF-8.
func TestALongOutputLineIsCutOnACharacter(t *testing.T) {
	var r run
	r.addOutput(strings.Repeat("a", lineMax-1) + "é and more")
	r.addOutput(strings.Repeat("b", lineMax+10))
	r.addOutput("short")
	want := []string{strings.Repeat("a", lineMax-1) + "…", strings.Repeat("b", lineMax) + "…", "short"}
	if !slices.Equal(r.output, want) {
		t.Errorf("output %q, want %q", r.output, want)
	}
	for _, line := range r.output {
		if !utf8.ValidString(line) {
			t.Errorf("%q is not valid UTF-8", line)
		}
	}
}
