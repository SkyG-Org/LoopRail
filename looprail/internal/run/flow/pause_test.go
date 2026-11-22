package flow

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

// pauseFront is a childFront that hears the run's pause state.
type pauseFront struct {
	childFront
	said []string
}

func (f *pauseFront) Paused(state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.said = append(f.said, state)
}

// stepRunner stands in for the shell kind, running each step's fn.
type stepRunner struct {
	mu    sync.Mutex
	calls map[string]int
	fn    map[string]func(context.Context) engine.Result
}

func (a *stepRunner) Run(ctx context.Context, t *engine.Task) engine.Result {
	a.mu.Lock()
	a.calls[t.Step.Name]++
	fn := a.fn[t.Step.Name]
	a.mu.Unlock()
	if fn == nil {
		return engine.Result{}
	}
	return fn(ctx)
}

// The gate a run is given holds the steps of the looprails it runs too: a
// pause while a nested step runs starts no nested step after it, the run's
// record and front end hear the pause, and the run ends once resumed.
func TestAPauseHoldsTheNestedSteps(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("child.toml", `[metadata]
spec_version = "0.1.0"
name = "child"
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
run = ["true"]
`)
	parent := write("parent.toml", `[metadata]
spec_version = "0.1.0"
name = "parent"
[[step.w]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
`)
	f, err := spec.Load(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	shells := &stepRunner{calls: map[string]int{}, fn: map[string]func(context.Context) engine.Result{
		"a": func(ctx context.Context) engine.Result {
			close(entered)
			<-release
			return engine.Result{}
		},
	}}
	front := &pauseFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}
	g := &engine.Gate{}
	runDir := filepath.Join(dir, "run")
	done := make(chan int)
	go func() {
		code, err := Run(context.Background(), Config{
			File: f, Static: map[string]any{}, Dir: runDir, Mode: Fresh, Front: front, Output: io.Discard,
			runners: map[string]engine.Runner{spec.KindShell: shells}, Gate: g,
		})
		if err != nil {
			t.Error(err)
		}
		done <- code
	}()
	<-entered
	g.Pause()
	if g.State() != engine.Pausing {
		t.Errorf("a run whose nested step runs is %q", g.State())
	}
	close(release)
	waitfor.WaitFor(t, "the run to be paused", func() bool { return g.State() == engine.Paused })
	waitfor.WaitFor(t, "the record to say paused", func() bool {
		st, err := rundir.Read(runDir)
		return err == nil && st.Pause == engine.Paused
	})
	shells.mu.Lock()
	ran := shells.calls["b"]
	shells.mu.Unlock()
	if ran != 0 {
		t.Error("the nested step b started while the run was paused")
	}
	g.Resume()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
	if shells.calls["b"] != 1 {
		t.Errorf("after the resume: %v", shells.calls)
	}
	st, err := rundir.Read(runDir)
	if err != nil || st.Pause != "" {
		t.Errorf("the finished record says pause %q, %v", st.Pause, err)
	}
	front.mu.Lock()
	defer front.mu.Unlock()
	if len(front.said) < 3 || front.said[len(front.said)-1] != "" {
		t.Errorf("the front end heard %q", front.said)
	}
}
