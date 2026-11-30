package engine

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// held blocks each step it runs until the test lets that step go.
type held struct {
	entered map[string]chan struct{}
	release map[string]chan struct{}
}

func newHeld(steps ...string) *held {
	h := &held{entered: map[string]chan struct{}{}, release: map[string]chan struct{}{}}
	for _, s := range steps {
		h.entered[s], h.release[s] = make(chan struct{}), make(chan struct{})
	}
	return h
}

func (h *held) fn(out map[string]any) func(context.Context, *Task, int) Result {
	return func(ctx context.Context, t *Task, _ int) Result {
		close(h.entered[t.Step.Name])
		select {
		case <-h.release[t.Step.Name]:
		case <-ctx.Done():
			return Result{Err: ctx.Err()}
		}
		return Result{Outputs: out}
	}
}

type pauseLog struct {
	mu   sync.Mutex
	said []string
}

func (l *pauseLog) observe(state string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.said = append(l.said, state)
}

func (l *pauseLog) list() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.said)
}

// A pause lets the steps that run finish and holds every new step and
// for_each item until the run resumes, and the run then ends as an unpaused
// one does.
func TestGateHoldsNewUnitsUntilResume(t *testing.T) {
	f := load(t, shell("a", "[step.a.outputs]\nitems = { description = \"The items.\", schema = { type = \"array\" } }")+
		shell("slow", "")+
		shell("b", `needs = ["a"]`)+
		shell("each", "needs = [\"a\"]\nfor_each = \"{{ steps.a.outputs.items }}\""))
	fk := newFake()
	h := newHeld("a", "slow")
	fk.fn["a"] = h.fn(map[string]any{"items": []any{"x", "y"}})
	fk.fn["slow"] = h.fn(nil)
	g := &Gate{}
	said := &pauseLog{}
	g.Observe(said.observe)
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir(), Gate: g}
	done := make(chan int)
	go func() { done <- e.Run(context.Background()) }()
	<-h.entered["a"]
	<-h.entered["slow"]
	if !g.Pause() || g.Pause() {
		t.Fatal("Pause did not report the first pause alone")
	}
	if g.State() != Pausing {
		t.Errorf("a run with steps running is %q", g.State())
	}
	close(h.release["a"])
	if g.State() != Pausing {
		t.Errorf("a run with slow still running is %q", g.State())
	}
	close(h.release["slow"])
	// The gate tells its observer after slow counted out: wait for it to say
	// paused, or the resume can come first and the observer never sees it.
	waitfor.WaitFor(t, "the gate to say the run is paused", func() bool { return slices.Contains(said.list(), Paused) })
	if g.State() != Paused {
		t.Errorf("a run with no unit running is %q", g.State())
	}
	fk.mu.Lock()
	ran := fk.calls["b"] + fk.calls["each"]
	fk.mu.Unlock()
	if ran != 0 {
		t.Errorf("%d units started while the run was paused", ran)
	}
	if !g.Resume() || g.Resume() {
		t.Fatal("Resume did not report the first resume alone")
	}
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
	if fk.calls["b"] != 1 || fk.calls["each"] != 2 {
		t.Errorf("after the resume: %v", fk.calls)
	}
	if got, want := said.list(), []string{"", Pausing, Paused, ""}; !slices.Equal(got, want) {
		t.Errorf("the gate said %q, want %q", got, want)
	}
}

// A kill ends a paused run at once: the step held at the gate never starts.
func TestKillEndsAPausedRun(t *testing.T) {
	f := load(t, shell("a", "")+shell("b", `needs = ["a"]`))
	fk := newFake()
	g := &Gate{}
	g.Pause()
	ctx, kill := context.WithCancelCause(context.Background())
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir(), Gate: g}
	done := make(chan int)
	go func() { done <- e.Run(ctx) }()
	kill(ErrKilled)
	if code := <-done; code != 1 {
		t.Errorf("a killed run exits %d", code)
	}
	if len(fk.calls) != 0 {
		t.Errorf("steps ran in a paused run: %v", fk.calls)
	}
	if !Killed(ctx) {
		t.Error("Killed does not report the kill")
	}
}

// A killed run kills its agent sessions, with no grace to close.
func TestAKilledRunKillsItsSessions(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("a", ""))
	ctx, kill := context.WithCancelCause(context.Background())
	p.runner.fn["a"] = func(ctx context.Context, _ *Task, _ int) Result {
		kill(ErrKilled)
		return Result{Err: ctx.Err()}
	}
	if code := p.e.Run(ctx); code != 1 {
		t.Errorf("a killed run exits %d", code)
	}
	if len(p.runner.sessions) != 1 {
		t.Fatalf("%d sessions started, want 1", len(p.runner.sessions))
	}
	if s := p.runner.sessions[0]; !s.killed.Load() || s.closed.Load() {
		t.Errorf("the session was killed %v, closed %v", s.killed.Load(), s.closed.Load())
	}
}

// The nil gate never pauses, and Wait gives back the context's error.
func TestNilGate(t *testing.T) {
	var g *Gate
	if g.State() != "" {
		t.Errorf("a nil gate is %q", g.State())
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := g.Wait(ctx); err != nil {
		t.Errorf("Wait: %v", err)
	}
	cancel()
	if err := g.Wait(ctx); err == nil {
		t.Error("Wait of a cancelled context returned no error")
	}
	if _, ok := g.enter(true); !ok {
		t.Error("a nil gate held a unit")
	}
}
