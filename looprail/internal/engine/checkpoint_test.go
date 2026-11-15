package engine

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

type saves struct {
	mu   sync.Mutex
	last Checkpoint
	n    int
}

func (s *saves) Save(cp Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last, s.n = cp, s.n+1
	return nil
}

func runResume(t *testing.T, f *looprail.File, fk *fake, resume *Checkpoint) (*saves, *events, int) {
	t.Helper()
	sv := &saves{}
	ev := &events{}
	e := &Engine{
		File: f, Inputs: map[string]any{}, Runners: map[string]Runner{looprail.KindShell: fk},
		Observer: ev, RunDir: t.TempDir(), Resume: resume, Checkpoints: sv,
	}
	return sv, ev, e.Run(context.Background())
}

func TestResumeSkipsFinishedAndRerunsTheSameLoop(t *testing.T) {
	f := load(t, shell("a", "")+shell("b", `needs = ["a"]`))
	fk := newFake()
	var got *Task
	fk.fn["b"] = func(_ context.Context, task *Task, _ int) Result {
		got = task
		task.CommandDone(1, "x=1\n")
		return Result{}
	}
	resume := &Checkpoint{Steps: map[string]*StepCheckpoint{
		"a": {Status: Passed, Loops: 1, Outputs: map[string]any{"k": "v"}},
		"b": {Status: Pending, Loops: 2, Returns: 1, Active: true, Units: map[string]*UnitProgress{"step": {Commands: []int{0}, Outputs: "x=0\n"}}},
	}}
	sv, ev, code := runResume(t, f, fk, resume)
	if code != 0 || fk.calls["a"] != 0 || fk.calls["b"] != 1 {
		t.Fatalf("exit %d, calls %v", code, fk.calls)
	}
	if !reflect.DeepEqual(got.Done, []int{0}) || got.Prefill != "x=0\n" {
		t.Errorf("task done %v prefill %q", got.Done, got.Prefill)
	}
	if want := []string{Passed}; !reflect.DeepEqual(ev.statuses("a"), want) {
		t.Errorf("a events %v", ev.statuses("a"))
	}
	b := sv.last.Steps["b"]
	if b.Status != Passed || b.Loops != 2 || b.Returns != 1 || b.Active {
		t.Errorf("b saved as %+v", b)
	}
}

func TestResetDropsProgressButKeepsLoops(t *testing.T) {
	f := load(t, shell("a", "")+shell("b", "needs = [\"a\"]\non_fail = \"a\"\nmax_loops = 1"))
	fk := newFake()
	fk.fn["b"] = func(_ context.Context, task *Task, call int) Result {
		task.CommandDone(0, "")
		if call == 1 {
			return Result{Err: errors.New("no")}
		}
		return Result{}
	}
	sv, _, code := runResume(t, f, fk, nil)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if a, b := sv.last.Steps["a"], sv.last.Steps["b"]; a.Loops != 2 || b.Loops != 2 || b.Returns != 1 || len(b.Units) > 0 {
		t.Errorf("a %+v b %+v", a, b)
	}
}
