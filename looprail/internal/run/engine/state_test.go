package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

const stateDecls = `
[state.errors]
type = "list"
description = "The open errors."
items = { file = { type = "string" } }

[state.passes]
type = "int"
description = "How many checks ran."

[state.ready]
type = "bool"
description = "Whether the work is ready."
`

func loadState(t *testing.T, text string) *spec.File {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.4.0\"\nname = \"t\"\n"+stateDecls+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type stateSeen struct {
	mu   sync.Mutex
	list []map[string]any
}

func (s *stateSeen) Changed(Event, []StepState) {}

func (s *stateSeen) StateChanged(st map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, st)
}

func (s *stateSeen) last() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list[len(s.list)-1]
}

// resolve is what a reference resolves to, or why it does not. It runs in
// a worker, so it reports through its value rather than t.
func resolve(r tmpl.Resolver, ref string) any {
	v, ok, err := r.Resolve(tmpl.Ref{Parts: strings.Split(ref, ".")})
	if err != nil || !ok {
		return fmt.Sprintf("%s does not resolve: %v, %v", ref, ok, err)
	}
	return v
}

func TestStepsChangeAndReadTheState(t *testing.T) {
	f := loadState(t, shell("check", "")+shell("fix", `needs = ["check"]`)+shell("after", `needs = ["fix"]
when = "{{ state.ready }}"`))
	fk := newFake()
	fk.fn["check"] = func(_ context.Context, tk *Task, _ int) Result {
		if err := tk.State.Append("errors", []any{map[string]any{"file": "a.go"}, map[string]any{"file": "b.go"}}); err != nil {
			return Result{Err: err}
		}
		if err := tk.State.Set("passes", int64(1)); err != nil {
			return Result{Err: err}
		}
		if got := resolve(tk.Scope, "state.passes"); got != int64(1) {
			return Result{Err: errors.New("the step does not see its own change")}
		}
		return Result{}
	}
	var fixSaw any
	fk.fn["fix"] = func(_ context.Context, tk *Task, _ int) Result {
		fixSaw = resolve(tk.Scope, "state.errors")
		if err := tk.State.Set("errors", []any{}); err != nil {
			return Result{Err: err}
		}
		return Result{Err: tk.State.Set("ready", true)}
	}
	seen := &stateSeen{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, Observer: seen, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if want := []any{map[string]any{"file": "a.go"}, map[string]any{"file": "b.go"}}; !reflect.DeepEqual(fixSaw, want) {
		t.Errorf("fix saw errors %v, want %v", fixSaw, want)
	}
	if fk.calls["after"] != 1 {
		t.Errorf("after ran %d times; its when reads state.ready, which fix set", fk.calls["after"])
	}
	want := map[string]any{"errors": []any{}, "passes": int64(1), "ready": true}
	if got := seen.last(); !reflect.DeepEqual(got, want) {
		t.Errorf("last state %v, want %v", got, want)
	}
	if first := seen.list[0]; !reflect.DeepEqual(first, map[string]any{"errors": []any{}, "passes": int64(0), "ready": false}) {
		t.Errorf("the observer first heard %v, want the defaults", first)
	}
}

func TestAStepSeesTheStateAsItStarted(t *testing.T) {
	f := loadState(t, shell("a", "")+shell("b", "")+shell("c", `needs = ["a", "b"]`))
	fk := newFake()
	set := make(chan struct{})
	fk.fn["a"] = func(_ context.Context, tk *Task, _ int) Result {
		defer close(set)
		return Result{Err: tk.State.Set("passes", int64(7))}
	}
	var bSaw, cSaw any
	fk.fn["b"] = func(_ context.Context, tk *Task, _ int) Result {
		<-set
		bSaw, _ = tk.State.Get("passes")
		return Result{Err: tk.State.Append("errors", []any{map[string]any{"file": "b"}})}
	}
	fk.fn["c"] = func(_ context.Context, tk *Task, _ int) Result {
		cSaw = tk.State.All()
		return Result{}
	}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if bSaw != int64(0) {
		t.Errorf("b saw passes %v, want 0: a set it after b started", bSaw)
	}
	want := map[string]any{"errors": []any{map[string]any{"file": "b"}}, "passes": int64(7), "ready": false}
	if !reflect.DeepEqual(cSaw, want) {
		t.Errorf("c saw %v, want both changes %v", cSaw, want)
	}
}

func TestAChangeThatBreaksTheDeclarationChangesNothing(t *testing.T) {
	f := loadState(t, shell("a", "")+shell("b", `needs = ["a"]`))
	fk := newFake()
	var errs []error
	fk.fn["a"] = func(_ context.Context, tk *Task, _ int) Result {
		errs = append(errs,
			tk.State.Set("errors", "oops"),
			tk.State.Append("errors", []any{map[string]any{"line": 1}}),
			tk.State.Append("passes", []any{int64(1)}),
			tk.State.Set("nope", 1),
		)
		return Result{}
	}
	var bSaw map[string]any
	fk.fn["b"] = func(_ context.Context, tk *Task, _ int) Result {
		bSaw = tk.State.All()
		return Result{}
	}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	for i, want := range []string{`state errors is a list: "oops" is not a list`, "state errors is a list: item 0 has no file", "state passes is an int, and only a list takes append", "state nope is not declared"} {
		if errs[i] == nil || !strings.Contains(errs[i].Error(), want) {
			t.Errorf("change %d: %v, want %q", i, errs[i], want)
		}
	}
	if want := f.InitialState(); !reflect.DeepEqual(bSaw, want) {
		t.Errorf("b saw %v, want the defaults %v", bSaw, want)
	}
}

func TestGatesCannotChangeTheState(t *testing.T) {
	f := loadState(t, shell("a", "")+"\n[[step.g]]\nkind = \"shell-gate\"\ndescription = \"Gates.\"\nneeds = [\"a\"]\nrun = [\"true\"]\naccept_exit = [0]\n")
	fk := newFake()
	var gateErr error
	fk.fn["g"] = func(_ context.Context, tk *Task, _ int) Result {
		gateErr = tk.State.Set("ready", true)
		if tk.State.Writable() {
			return Result{Err: errors.New("the gate's state is writable")}
		}
		return Result{Accepted: true}
	}
	seen := &stateSeen{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk, spec.KindShellGate: fk}, Observer: seen, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !errors.Is(gateErr, ErrStateReadOnly) {
		t.Errorf("the gate's set: %v, want ErrStateReadOnly", gateErr)
	}
	if seen.last()["ready"] != false {
		t.Errorf("the gate changed the state: %v", seen.last())
	}
}

func TestOnFailKeepsTheState(t *testing.T) {
	f := loadState(t, shell("check", "")+"\n[[step.g]]\nkind = \"shell-gate\"\ndescription = \"Gates.\"\nneeds = [\"check\"]\nrun = [\"true\"]\naccept_exit = [0]\non_fail = \"check\"\n")
	fk := newFake()
	fk.fn["check"] = func(_ context.Context, tk *Task, _ int) Result {
		n, _ := tk.State.Get("passes")
		return Result{Err: tk.State.Set("passes", n.(int64)+1)}
	}
	fk.fn["g"] = func(_ context.Context, tk *Task, _ int) Result {
		if n, _ := tk.State.Get("passes"); n.(int64) < 3 {
			return Result{Err: errors.New("not yet"), Rejected: true}
		}
		return Result{Accepted: true}
	}
	seen := &stateSeen{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk, spec.KindShellGate: fk}, Observer: seen, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := seen.last()["passes"]; got != int64(3) || fk.calls["check"] != 3 {
		t.Errorf("passes %v after %d checks, want 3 after 3: on_fail must not reset the state", got, fk.calls["check"])
	}
}

func TestTheCheckpointKeepsTheState(t *testing.T) {
	f := loadState(t, shell("a", "")+shell("b", `needs = ["a"]`))
	fk := newFake()
	fk.fn["a"] = func(_ context.Context, tk *Task, _ int) Result {
		return Result{Err: tk.State.Set("passes", int64(5))}
	}
	fk.fn["b"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("broke"), Stop: true} }
	sv, _, code := runResume(t, f, fk, nil)
	if code == 0 {
		t.Fatal("the run passed; b fails")
	}
	if got := sv.last.State["passes"]; got != int64(5) {
		t.Fatalf("checkpoint state %v, want passes 5", sv.last.State)
	}

	again := newFake()
	var saw map[string]any
	again.fn["b"] = func(_ context.Context, tk *Task, _ int) Result {
		saw = tk.State.All()
		return Result{}
	}
	if _, _, code := runResume(t, f, again, &sv.last); code != 0 {
		t.Fatalf("continue: exit %d", code)
	}
	if again.calls["a"] != 0 || saw["passes"] != int64(5) {
		t.Errorf("continued run: a ran %d times, b saw %v; want a kept and passes 5", again.calls["a"], saw)
	}

	fresh := newFake()
	fresh.fn["b"] = again.fn["b"]
	if _, _, code := runResume(t, f, fresh, nil); code != 0 {
		t.Fatalf("fresh: exit %d", code)
	}
	if saw["passes"] != int64(0) {
		t.Errorf("a fresh run's b saw %v, want the default passes 0: its a set none", saw)
	}
}

func TestAKeptValueThatNoLongerFitsStartsFromTheDefault(t *testing.T) {
	f := loadState(t, shell("a", ""))
	resume := &Checkpoint{Steps: map[string]*StepCheckpoint{}, State: map[string]any{"passes": "many", "ready": true, "gone": int64(1)}}
	got := initialState(f, resume.of(f))
	want := map[string]any{"errors": []any{}, "passes": int64(0), "ready": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("initial state %v, want %v", got, want)
	}
}

func TestAFileWithNoStateRunsAsBefore(t *testing.T) {
	f := load(t, shell("a", ""))
	fk := newFake()
	fk.fn["a"] = func(_ context.Context, tk *Task, _ int) Result {
		if len(tk.State.Declared()) != 0 || len(tk.State.All()) != 0 {
			return Result{Err: errors.New("a file with no [state] has state")}
		}
		return Result{}
	}
	seen := &stateSeen{}
	sv := &saves{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, Observer: seen, RunDir: t.TempDir(), Checkpoints: sv}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(seen.list) != 0 || len(sv.last.State) != 0 {
		t.Errorf("a file with no [state]: observer heard %v, checkpoint state %v", seen.list, sv.last.State)
	}
}
