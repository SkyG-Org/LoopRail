package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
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

// eachChild is a step a that lists two items and a looprail step w that runs
// a child on each.
const eachChild = "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Lists.\"\nrun = [\"true\"]\n" +
	"[step.a.outputs]\nitems = { description = \"The items.\", schema = { type = \"array\" } }\n" +
	"\n[[step.w]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\nneeds = [\"a\"]\nfor_each = \"{{ steps.a.outputs.items }}\"\n"

// runAnswering runs f, with w's units handled by w, answering each failure
// question with the answers in turn, and stop past them.
func runAnswering(t *testing.T, f *spec.File, w func(*Task) Result, resume *Checkpoint, answers ...string) (*saves, int, string) {
	t.Helper()
	fk := newFake()
	fk.fn["a"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"items": []any{"x", "y"}}}
	}
	fk.fn["w"] = func(_ context.Context, task *Task, _ int) Result { return w(task) }
	fk.fn["s"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("no")} }
	ask := askFunc(func(context.Context, Question) (string, error) {
		if len(answers) == 0 {
			return ActionStop, nil
		}
		a := answers[0]
		answers = answers[1:]
		return a, nil
	})
	sv, dir := &saves{}, t.TempDir()
	e := &Engine{
		File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk, spec.KindLooprail: fk},
		RunDir: dir, Resume: resume, Checkpoints: sv, Attention: ask, Output: io.Discard,
	}
	return sv, e.Run(context.Background()), dir
}

// wTasks keeps the tasks of w's units, and fails item 1 while failing says.
type wTasks struct {
	mu      sync.Mutex
	tasks   []Task
	failing int
}

func (w *wTasks) run(t *Task) Result {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tasks = append(w.tasks, *t)
	if t.Index == 1 && w.failing > 0 {
		w.failing--
		return Result{Err: errors.New("the child failed")}
	}
	return Result{}
}

func TestAFailedShellStepSettlesInactive(t *testing.T) {
	sv, code, _ := runAnswering(t, load(t, shell("s", "")), nil, nil, ActionStop)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if s := sv.last.Steps["s"]; s == nil || s.Active || s.Status != Pending || s.Loops != 1 || s.Retry != 0 {
		t.Errorf("the failed shell step saved as %+v", s)
	}
}

func TestAFailedLooprailStepContinuesInItsLoop(t *testing.T) {
	f := load(t, eachChild)
	w := &wTasks{failing: 1}
	sv, code, _ := runAnswering(t, f, w.run, nil, ActionStop)
	if code != 1 {
		t.Fatalf("stopped: exit %d", code)
	}
	saved := sv.last.Steps["w"]
	if saved == nil || !saved.Active || saved.Status != Pending || saved.Loops != 1 || saved.Retry != 0 || len(saved.Items) != 1 || saved.Items["0"].Status != Passed {
		t.Fatalf("the failed looprail step saved as %+v", saved)
	}

	w = &wTasks{}
	_, code, dir := runAnswering(t, f, w.run, &sv.last)
	if code != 0 {
		t.Fatalf("continued: exit %d", code)
	}
	if len(w.tasks) != 1 {
		t.Fatalf("the continued run ran %d units of w, want item 1 alone", len(w.tasks))
	}
	if got := w.tasks[0]; got.Index != 1 || !got.Resume || got.Retry != nil || got.Dir != filepath.Join(dir, "steps", "w", "1", "items", "1") {
		t.Errorf("item 1 ran with index %d, resume %v, retry %v in %s", got.Index, got.Resume, got.Retry, got.Dir)
	}
}

func TestARetryOfALooprailStepRunsEveryItemAfresh(t *testing.T) {
	w := &wTasks{failing: 1}
	sv, code, dir := runAnswering(t, load(t, eachChild), w.run, nil, ActionRetry)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(w.tasks) != 4 {
		t.Fatalf("w ran %d units, want each item twice", len(w.tasks))
	}
	retried := 0
	for _, got := range w.tasks {
		if got.Retry == nil {
			continue
		}
		retried++
		if got.Resume || got.Dir != filepath.Join(dir, "steps", "w", "1", "retry-1", "items", fmt.Sprint(got.Index)) {
			t.Errorf("the retry of item %d ran with resume %v in %s", got.Index, got.Resume, got.Dir)
		}
	}
	if retried != 2 {
		t.Errorf("%d items ran in the retry, want both", retried)
	}
	if s := sv.last.Steps["w"]; s.Status != Passed || s.Active || s.Retry != 0 {
		t.Errorf("w saved as %+v", s)
	}
}
