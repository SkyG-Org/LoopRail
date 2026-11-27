package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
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

func runResume(t *testing.T, f *spec.File, fk *fake, resume *Checkpoint) (*saves, *events, int) {
	t.Helper()
	sv := &saves{}
	ev := &events{}
	e := &Engine{
		File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk},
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

func TestAResetOfAUnitsCommandsLeavesOnlyWhatComesAfter(t *testing.T) {
	f := load(t, shell("a", ""))
	fk := newFake()
	sv := &saves{}
	var mid *UnitProgress
	fk.fn["a"] = func(_ context.Context, task *Task, _ int) Result {
		task.CommandDone(0, "x=0\n")
		task.CommandDone(1, "x=0\ny=1\n")
		task.CommandsReset()
		task.CommandDone(0, "x=2\n")
		sv.mu.Lock()
		mid = sv.last.Steps["a"].Units["step"]
		sv.mu.Unlock()
		return Result{}
	}
	e := &Engine{
		File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk},
		Observer: &events{}, RunDir: t.TempDir(), Checkpoints: sv,
	}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if mid == nil || !reflect.DeepEqual(mid.Commands, []int{0}) || mid.Outputs != "x=2\n" {
		t.Errorf("after the reset the checkpoint holds %+v, want only command 0 and its outputs", mid)
	}
}

// everySave keeps every checkpoint saved.
type everySave struct {
	mu  sync.Mutex
	all []Checkpoint
}

func (s *everySave) Save(cp Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all = append(s.all, cp)
	return nil
}

func TestAContinuedRunAppliesEachUpdateOnce(t *testing.T) {
	const update = `state_update = { append = [{ errors = "{{ outputs.found }}" }] }`
	out := "\n[step.%s.outputs]\nfound = " + fileList
	f := loadUpdates(t, shell("a", update+fmt.Sprintf(out, "a"))+shell("b", "needs = [\"a\"]\n"+update+fmt.Sprintf(out, "b")))
	fk := newFake()
	fk.fn["a"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"found": files("a.go")}}
	}
	fk.fn["b"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("broke"), Stop: true} }
	sv := &everySave{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir(), Checkpoints: sv}
	if code := e.Run(context.Background()); code == 0 {
		t.Fatal("the run passed; b fails")
	}
	for i, cp := range sv.all {
		kept, _ := cp.State["errors"].([]any)
		if passed := cp.Steps["a"].Finished(); passed != (len(kept) == 1) {
			t.Errorf("save %d: a finished %v, errors %v; want a and its update in the same save", i, passed, kept)
		}
	}
	last := sv.all[len(sv.all)-1]

	again := newFake()
	again.fn["b"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"found": files("b.go")}}
	}
	seen := &stateSeen{}
	e = &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: again}, Observer: seen, RunDir: t.TempDir(), Resume: &last, Checkpoints: &saves{}}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("continue: exit %d", code)
	}
	if got := seen.last()["errors"]; again.calls["a"] != 0 || !reflect.DeepEqual(got, files("a.go", "b.go")) {
		t.Errorf("continued run: a ran %d times, errors %v; want a's update kept once and b's applied", again.calls["a"], got)
	}
}
