package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

const stateDecls = `
[state.errors]
description = "The open errors."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[state.passes]
description = "How many checks ran."
schema = { type = "integer" }

[state.ready]
description = "Whether the work is ready."
schema = { type = "boolean" }
`

func loadState(t *testing.T, text string) *spec.File {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+stateDecls+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

var _ StateObserver = (*stateSeen)(nil)

type stateSeen struct {
	mu     sync.Mutex
	list   []map[string]any
	by     []*StateChange
	events []Event
}

func (s *stateSeen) Changed(ev Event, _ []StepState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
}

func (s *stateSeen) StateChanged(st map[string]any, by *StateChange) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, st)
	s.by = append(s.by, by)
}

// startStates are the StartState of every event of step, item nil for the
// step's own, in order, the empty ones left out.
func (s *stateSeen) startStates(step string, item *int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, ev := range s.events {
		if ev.Step == step && (ev.Item == nil) == (item == nil) && (item == nil || *ev.Item == *item) && ev.StartState != "" {
			out = append(out, ev.StartState)
		}
	}
	return out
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
	for i, want := range []string{`state errors is an array: "oops" is not an array`, "state errors is an array: [0]: has no file", "state passes is a whole number, and only a list takes append", "state nope is not declared"} {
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

func TestACommandsChangesAreSavedWithItsRecord(t *testing.T) {
	f := loadState(t, shell("a", ""))
	fk := newFake()
	sv := &everySave{}
	var got []string
	fk.fn["a"] = func(_ context.Context, tk *Task, _ int) Result {
		saved := func() string {
			sv.mu.Lock()
			defer sv.mu.Unlock()
			cp := sv.all[len(sv.all)-1]
			var cmds []int
			if u := cp.Steps["a"].Units["step"]; u != nil {
				cmds = u.Commands
			}
			return fmt.Sprintf("%d saves: passes %v ready %v, commands %v", len(sv.all), cp.State["passes"], cp.State["ready"], cmds)
		}
		n, err := tk.State.CommandDone(0, "", []StateOp{{Op: spec.StateSet, Name: "passes", Value: int64(1)}, {Op: spec.StateSet, Name: "ready", Value: true}})
		got = append(got, fmt.Sprintf("%d %v: %s", n, err, saved()))
		n, err = tk.State.CommandDone(1, "", []StateOp{{Op: spec.StateSet, Name: "passes", Value: int64(2)}, {Op: spec.StateSet, Name: "ready", Value: "no"}})
		got = append(got, fmt.Sprintf("%d %v: %s", n, err != nil, saved()))
		return Result{}
	}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir(), Checkpoints: sv}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{
		"2 <nil>: 1 saves: passes 1 ready true, commands [0]",
		"1 true: 2 saves: passes 2 ready true, commands [0]",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q: a command's changes and its record go in one save, and a change that fails keeps those before it and records nothing", got, want)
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
	if _, err := os.Stat(filepath.Join(e.RunDir, "steps", "a", "1", StartStateFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a file with no [state] wrote %s: %v", StartStateFile, err)
	}
	if got := seen.startStates("a", nil); len(got) != 0 {
		t.Errorf("a file with no [state]: events name start states %v", got)
	}
}

// readStartState is the StartStateFile at rel in the run folder dir.
func readStartState(t *testing.T, dir, rel string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return got
}

func TestEachUnitKeepsTheStateItStartedWith(t *testing.T) {
	f := loadState(t, shell("a", "[step.a.outputs]\nlist = { description = \"The list.\", schema = { type = \"array\" } }")+
		shell("e", "needs = [\"a\"]\nfor_each = \"{{ steps.a.outputs.list }}\""))
	fk := newFake()
	fk.fn["a"] = func(_ context.Context, tk *Task, _ int) Result {
		if err := tk.State.Append("errors", []any{map[string]any{"file": "a.go"}}); err != nil {
			return Result{Err: err}
		}
		if err := tk.State.Set("passes", int64(1)); err != nil {
			return Result{Err: err}
		}
		return Result{Outputs: map[string]any{"list": []any{"x", "y"}}}
	}
	fk.fn["e"] = func(_ context.Context, tk *Task, _ int) Result {
		if tk.Index == 1 {
			return Result{Err: tk.State.Set("ready", true)}
		}
		return Result{}
	}
	seen := &stateSeen{}
	dir := t.TempDir()
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, Observer: seen, RunDir: dir}
	before := time.Now()
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}

	aStart := "steps/a/1/" + StartStateFile
	if got := seen.startStates("a", nil); len(got) == 0 || slices.ContainsFunc(got, func(p string) bool { return p != aStart }) {
		t.Errorf("a's events name start states %v, want %s", got, aStart)
	}
	if got, want := readStartState(t, dir, aStart), map[string]any{"errors": []any{}, "passes": float64(0), "ready": false}; !reflect.DeepEqual(got, want) {
		t.Errorf("a's start state %v, want the defaults %v: a changed the state after it started", got, want)
	}
	if got := seen.startStates("e", nil); len(got) != 0 {
		t.Errorf("the for_each step's own events name start states %v; its items each have their own", got)
	}
	for i := range 2 {
		at := fmt.Sprintf("steps/e/1/items/%d/%s", i, StartStateFile)
		if got := seen.startStates("e", &i); len(got) == 0 || got[len(got)-1] != at {
			t.Errorf("item %d's events name start states %v, want %s", i, got, at)
		}
		want := map[string]any{"errors": []any{map[string]any{"file": "a.go"}}, "passes": float64(1), "ready": false}
		if got := readStartState(t, dir, at); !reflect.DeepEqual(got, want) {
			t.Errorf("item %d's start state %v, want %v", i, got, want)
		}
	}

	one := 1
	want := []*StateChange{nil,
		{Step: "a", Loop: 1, Op: spec.StateAppend, Name: "errors"},
		{Step: "a", Loop: 1, Op: spec.StateSet, Name: "passes"},
		{Step: "e", Loop: 1, Item: &one, Op: spec.StateSet, Name: "ready"},
	}
	if len(seen.by) != len(want) {
		t.Fatalf("heard %d states, want %d", len(seen.by), len(want))
	}
	if seen.by[0] != nil {
		t.Errorf("the first state came with %+v, want nil as the run starts", seen.by[0])
	}
	for i, w := range want[1:] {
		got := seen.by[i+1]
		if got == nil {
			t.Errorf("change %d came with no change", i+1)
			continue
		}
		if got.At.Before(before) || got.At.Location() != time.UTC {
			t.Errorf("change %d at %v, want a UTC time after the run started", i+1, got.At)
		}
		c := *got
		c.At = time.Time{}
		if !reflect.DeepEqual(&c, w) {
			t.Errorf("change %d: %+v, want %+v", i+1, c, *w)
		}
	}
}

// loadUpdates loads a file of this spec with stateDecls, as a step with a
// state_update needs.
func loadUpdates(t *testing.T, text string) *spec.File {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+stateDecls+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const fileList = `{ description = "Files.", schema = { type = "array", items = { type = "object", required = ["file"], properties = { file = { type = "string" } } } } }`

// files is a list of the items {file: name}, one per name.
func files(names ...string) []any {
	out := []any{}
	for _, n := range names {
		out = append(out, map[string]any{"file": n})
	}
	return out
}

// gateStep is a shell-gate step name with body after its own fields and an
// output findings, a list of files.
func gateStep(name, body string) string {
	return "\n[[step." + name + "]]\nkind = \"shell-gate\"\ndescription = \"Gates.\"\nrun = [\"true\"]\naccept_exit = [0]\n" + body +
		"\n[step." + name + ".outputs]\nfindings = " + fileList + "\n"
}

func rejected(found ...string) Result {
	return Result{Err: errors.New("exit 1 is not in accept_exit"), Rejected: true, Outputs: map[string]any{"findings": files(found...)}}
}

func accepted(found ...string) Result {
	return Result{Accepted: true, Outputs: map[string]any{"findings": files(found...)}}
}

// changes are the changes the observer heard, their times dropped.
func (s *stateSeen) changes() []StateChange {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []StateChange
	for _, by := range s.by {
		if by != nil {
			c := *by
			c.At = time.Time{}
			out = append(out, c)
		}
	}
	return out
}

// stateRecords are the texts of the state records of the run folder dir, as
// step~loop: text, or step~loop~item: text.
func stateRecords(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, r := range unitRecords(t, dir) {
		if r.Kind != logs.KindState {
			continue
		}
		at := fmt.Sprintf("%s~%d", r.Step, r.Loop)
		if r.Item != nil {
			at += fmt.Sprintf("~%d", *r.Item)
		}
		out = append(out, at+": "+r.Text)
	}
	return out
}

func TestAPassingStepPutsItsOutputsInTheState(t *testing.T) {
	f := loadUpdates(t, shell("check", `state_update = { set = { errors = "{{ outputs.checks }}", passes = "{{ outputs.count }}" }, append = [{ errors = "{{ outputs.tests }}" }] }
[step.check.outputs]
checks = `+fileList+`
tests = `+fileList+`
count = { description = "How many ran.", schema = { type = "integer" } }`)+shell("after", `needs = ["check"]`))
	fk := newFake()
	fk.fn["check"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"checks": files("a.go"), "tests": files("a_test.go"), "count": int64(2)}}
	}
	var afterSaw map[string]any
	fk.fn["after"] = func(_ context.Context, tk *Task, _ int) Result {
		afterSaw = tk.State.All()
		return Result{}
	}
	seen := &stateSeen{}
	sv := &saves{}
	dir := t.TempDir()
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, Observer: seen, RunDir: dir, Checkpoints: sv}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := map[string]any{"errors": files("a.go", "a_test.go"), "passes": int64(2), "ready": false}
	if !reflect.DeepEqual(afterSaw, want) {
		t.Errorf("after saw %v, want %v: set first, then append", afterSaw, want)
	}
	if !reflect.DeepEqual(sv.last.State, want) {
		t.Errorf("the checkpoint holds %v, want %v", sv.last.State, want)
	}
	wantBy := []StateChange{
		{Step: "check", Loop: 1, Op: spec.StateSet, Name: "errors"},
		{Step: "check", Loop: 1, Op: spec.StateSet, Name: "passes"},
		{Step: "check", Loop: 1, Op: spec.StateAppend, Name: "errors"},
	}
	if got := seen.changes(); !reflect.DeepEqual(got, wantBy) {
		t.Errorf("heard the changes %+v, want %+v", got, wantBy)
	}
	if len(seen.list) != 4 || !reflect.DeepEqual(seen.list[1]["errors"], files("a.go")) {
		t.Errorf("the observer heard %v; want each change with the state it left", seen.list)
	}
	wantLog := []string{`check~1: set errors [{"file":"a.go"}]`, "check~1: set passes 2", `check~1: append errors [{"file":"a_test.go"}]`}
	if got := stateRecords(t, dir); !reflect.DeepEqual(got, wantLog) {
		t.Errorf("state records %q, want %q", got, wantLog)
	}
}

func TestARejectedGateUpdatesTheStateBeforeOnFailSendsTheRunBack(t *testing.T) {
	f := loadUpdates(t, shell("code", "")+gateStep("review", `needs = ["code"]
on_fail = "code"
max_loops = 2
state_update = { set = { errors = "{{ outputs.findings }}" } }`))
	fk := newFake()
	var saw []any
	fk.fn["code"] = func(_ context.Context, tk *Task, _ int) Result {
		v, _ := tk.State.Get("errors")
		saw = append(saw, v)
		return Result{}
	}
	fk.fn["review"] = func(_ context.Context, _ *Task, call int) Result {
		if call == 1 {
			return rejected("a.go")
		}
		return accepted()
	}
	seen := &stateSeen{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk, spec.KindShellGate: fk}, Observer: seen, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if want := []any{files(), files("a.go")}; !reflect.DeepEqual(saw, want) {
		t.Errorf("code saw errors %v, want %v: the rejection's findings, then", saw, want)
	}
	if got := seen.last()["errors"]; !reflect.DeepEqual(got, files()) {
		t.Errorf("errors %v at the end, want the passing review's none", got)
	}
	if got := len(seen.changes()); got != 2 {
		t.Errorf("heard %d changes, want one per review", got)
	}
}

func TestAGateSendingItsRejectionAheadUpdatesTheState(t *testing.T) {
	f := loadUpdates(t, gateStep("review", `on_fail = "fix"
max_loops = 1
state_update = { append = [{ errors = "{{ outputs.findings }}" }] }`)+shell("fix", `needs = ["review"]`))
	fk := newFake()
	var saw []any
	fk.fn["fix"] = func(_ context.Context, tk *Task, _ int) Result {
		v, _ := tk.State.Get("errors")
		saw = append(saw, v)
		return Result{}
	}
	fk.fn["review"] = func(_ context.Context, _ *Task, call int) Result {
		if call == 1 {
			return rejected("a.go")
		}
		return accepted("b.go")
	}
	h := &harness{t: t, f: f, fake: fk, ev: &events{}}
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if want := []any{files("a.go"), files("a.go", "b.go")}; !reflect.DeepEqual(saw, want) {
		t.Errorf("fix saw errors %v, want %v", saw, want)
	}
}

func TestAnUpdateThatBreaksTheStateFailsTheStepAndChangesNothing(t *testing.T) {
	const update = `state_update = { set = { passes = "{{ outputs.count }}" }, append = [{ errors = "{{ outputs.findings }}" }] }`
	const count = `count = { description = "How many ran.", schema = { type = "integer" } }`
	bad := map[string]any{"count": int64(3), "findings": []any{map[string]any{"line": int64(1)}}}

	t.Run("a gate's rejection", func(t *testing.T) {
		f := loadUpdates(t, gateStep("review", "on_fail = \"fix\"\nmax_loops = 1\n"+update)+count+"\n"+shell("fix", `needs = ["review"]`))
		var asked []Question
		h := &harness{t: t, f: f, fake: newFake(), ev: &events{}, att: answering(&asked)}
		h.fake.fn["review"] = func(context.Context, *Task, int) Result {
			return Result{Err: errors.New("exit 1 is not in accept_exit"), Rejected: true, Outputs: bad}
		}
		seen := &stateSeen{}
		e := h.engine()
		e.Observer = seen
		if code := e.Run(context.Background()); code != 1 {
			t.Fatalf("exit %d", code)
		}
		var review StepState
		for _, ev := range seen.events {
			if ev.Step == "review" {
				review = StepState{Status: ev.Status, Outcome: ev.Outcome, Error: ev.Error}
			}
		}
		if review.Status != Failed || review.Outcome != "" || !strings.Contains(review.Error, "step.review.state_update.append[0].errors: state errors is an array: [0]: has no file") {
			t.Errorf("review %+v, want failed, not rejected, naming the update", review)
		}
		if h.fake.calls["fix"] != 0 || len(asked) != 1 {
			t.Errorf("fix ran %d times and a person was asked %d times; want the failure to go to failover", h.fake.calls["fix"], len(asked))
		}
		if got := seen.last(); got["passes"] != int64(0) || len(seen.changes()) != 0 {
			t.Errorf("state %v after %d changes; want none, the set before the broken append included", got, len(seen.changes()))
		}
	})

	t.Run("a passing step", func(t *testing.T) {
		f := loadUpdates(t, shell("check", update+"\n[step.check.outputs]\nfindings = "+fileList+"\n"+count)+shell("after", `needs = ["check"]`))
		fk := newFake()
		fk.fn["check"] = func(context.Context, *Task, int) Result { return Result{Outputs: bad} }
		seen := &stateSeen{}
		e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, Observer: seen, RunDir: t.TempDir()}
		if code := e.Run(context.Background()); code != 1 {
			t.Fatalf("exit %d", code)
		}
		if fk.calls["after"] != 0 || len(seen.changes()) != 0 || seen.last()["passes"] != int64(0) {
			t.Errorf("after ran %d times, state %v; want check failed and nothing changed", fk.calls["after"], seen.last())
		}
	})
}

func TestAForEachStepAppendsInItemOrder(t *testing.T) {
	f := loadUpdates(t, shell("list", "[step.list.outputs]\npackages = { description = \"The packages.\", schema = { type = \"array\", items = { type = \"object\", required = [\"path\"], properties = { path = { type = \"string\" } } } } }")+
		shell("lint", `needs = ["list"]
for_each = "{{ steps.list.outputs.packages }}"
when = "{{ each.path != 'b' }}"
state_update = { append = [{ errors = "{{ outputs.found }}" }, { errors = "{{ outputs.warned }}" }] }
[step.lint.outputs]
found = `+fileList+`
warned = `+fileList))
	fk := newFake()
	fk.fn["list"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"packages": []any{map[string]any{"path": "a"}, map[string]any{"path": "b"}, map[string]any{"path": "c"}, map[string]any{"path": "d"}}}}
	}
	lastDone := make(chan struct{})
	fk.fn["lint"] = func(ctx context.Context, tk *Task, _ int) Result {
		p := tk.Item.(map[string]any)["path"].(string)
		switch p {
		case "a":
			select {
			case <-lastDone:
			case <-ctx.Done():
			}
		case "c":
			return Result{Outputs: map[string]any{"found": files("c.go")}}
		case "d":
			defer close(lastDone)
		}
		return Result{Outputs: map[string]any{"found": files(p + ".go"), "warned": files(p + ".warn")}}
	}
	seen := &stateSeen{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: fk}, Observer: seen, RunDir: t.TempDir()}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got, want := seen.last()["errors"], files("a.go", "a.warn", "c.go", "d.go", "d.warn"); !reflect.DeepEqual(got, want) {
		t.Errorf("errors %v, want %v: by item, the skipped b and c's missing warnings left out", got, want)
	}
	var items []int
	for _, c := range seen.changes() {
		items = append(items, *c.Item)
	}
	if want := []int{0, 0, 2, 3, 3}; !slices.Equal(items, want) {
		t.Errorf("the changes came from the items %v, want %v", items, want)
	}
}

func TestARunThatStopsAppliesNoRejection(t *testing.T) {
	f := loadUpdates(t, gateStep("review", `state_update = { append = [{ errors = "{{ outputs.findings }}" }] }`))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fk := newFake()
	fk.fn["review"] = func(context.Context, *Task, int) Result {
		cancel()
		return rejected("a.go")
	}
	seen := &stateSeen{}
	e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShellGate: fk}, Observer: seen, RunDir: t.TempDir()}
	if code := e.Run(ctx); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if len(seen.changes()) != 0 {
		t.Errorf("a stopped run heard the changes %+v", seen.changes())
	}
}

// takeOver is an agent-gate runner whose failover passes with the findings
// it is given.
type takeOver struct {
	*fake
	findings []string
}

func (o takeOver) Failover(context.Context, *Task, error) Result {
	return accepted(o.findings...)
}

func TestAPersonsRetrySkipAndATakeOverApplyOncePerRun(t *testing.T) {
	gate := `max_retries = 1
state_update = { append = [{ errors = "{{ outputs.findings }}" }] }`
	for _, c := range []struct {
		name   string
		answer string
		step   func(call int) Result
		want   []any
	}{
		{"retry after a rejection", ActionRetry, func(call int) Result {
			if call == 1 {
				return rejected("a.go")
			}
			return accepted("b.go")
		}, files("a.go", "b.go")},
		{"skip after a rejection", ActionSkip, func(int) Result { return rejected("a.go") }, files("a.go")},
		{"skip after a crash", ActionSkip, func(int) Result {
			return Result{Err: errors.New("the harness exited"), Outputs: map[string]any{"findings": files("a.go")}}
		}, files()},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := loadUpdates(t, gateStep("review", gate))
			h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
			h.fake.fn["review"] = func(_ context.Context, _ *Task, call int) Result { return c.step(call) }
			var asked []Question
			h.att = answering(&asked, Answer{Action: c.answer})
			seen := &stateSeen{}
			e := h.engine()
			e.Observer = seen
			if code := e.Run(context.Background()); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if got := seen.last()["errors"]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("errors %v, want %v", got, c.want)
			}
		})
	}

	for _, c := range []struct {
		name string
		res  Result
		want []any
	}{
		{"a takeover after a rejection", rejected("a.go"), files("a.go")},
		{"a takeover after a crash", Result{Err: errors.New("the harness exited")}, files("fixed.go")},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := writeFile(filepath.Join(dir, "b.md"), "review it"); err != nil {
				t.Fatal(err)
			}
			text := "[metadata]\nspec_version = \"" + spec.Version + "\"\nname = \"t\"\n" + stateDecls + named("step") +
				"\n[[step.review]]\nkind = \"agent-gate\"\ndescription = \"Reviews.\"\nagent = { name = \"coder\" }\nbrief = \"b.md\"\naccept = \"accept\"\nfailover = \"agent\"\n" +
				"state_update = { append = [{ errors = \"{{ outputs.findings }}\" }] }\n[step.review.outputs]\nfindings = " + fileList + "\n"
			f, err := spec.Parse([]byte(text), spec.Source{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			fk := newFake()
			fk.fn["review"] = func(context.Context, *Task, int) Result { return c.res }
			seen := &stateSeen{}
			e := &Engine{File: f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindAgentGate: takeOver{fk, []string{"fixed.go"}}}, Observer: seen, RunDir: t.TempDir()}
			if code := e.Run(context.Background()); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if got := seen.last()["errors"]; !reflect.DeepEqual(got, c.want) {
				t.Errorf("errors %v, want %v", got, c.want)
			}
		})
	}
}

// The turns a person has with a failed gate's live agent hold the run's
// state as each turn starts: an ask turn reads it, and sees what another
// step wrote after the gate failed, but cannot change it; a feedback turn
// changes it as the agent step, which the retried gate sees, the log and
// the observer record as the agent step's, and a continued run keeps.
func TestTurnsAboutAFailedGateHoldTheState(t *testing.T) {
	text := stateDecls + gateAfterCoder("step", "max_retries = 1") + shell("other", "")
	p := newPoolRun(t, text)
	asked, wrote := make(chan struct{}), make(chan struct{})
	p.shell.fn["other"] = func(ctx context.Context, tk *Task, _ int) Result {
		select {
		case <-asked:
		case <-ctx.Done():
			return Result{Err: ctx.Err()}
		}
		defer close(wrote)
		return Result{Err: tk.State.Set("passes", int64(7))}
	}
	var ciSaw []any
	p.shell.fn["ci"] = func(_ context.Context, tk *Task, _ int) Result {
		v, _ := tk.State.Get("ready")
		ciSaw = append(ciSaw, v)
		return Result{Err: errors.New("not ready")}
	}
	var turns []string
	p.runner.fn["code"] = func(_ context.Context, task *Task, _ int) Result {
		s, _ := task.Session.Session(SessionSpec{Cwd: task.Cwd}).(*fakeSession)
		s.turn = func(tk *Task, _ string) {
			passes, _ := tk.State.Get("passes")
			turns = append(turns, fmt.Sprintf("passes %v, set: %v", passes, tk.State.Set("ready", true)))
		}
		return Result{}
	}
	var questions int
	p.e.Attention = answerFunc(func(ctx context.Context, q Question) (Answer, error) {
		questions++
		switch questions {
		case 1:
			close(asked)
			select {
			case <-wrote:
			case <-ctx.Done():
				return Answer{}, ctx.Err()
			}
			return Answer{Action: ActionAsk, Text: "what does passes hold?"}, nil
		case 2:
			return Answer{Action: ActionFeedback, Text: "make it ready"}, nil
		}
		return Answer{Action: ActionStop}, nil
	})
	seen, sv := &stateSeen{}, &saves{}
	p.e.Observer, p.e.Checkpoints = seen, sv
	if code := p.run(); code == 0 || questions != 3 {
		t.Fatalf("exit %d after %d questions; the person stops at the third", code, questions)
	}
	want := []string{"passes 7, set: " + ErrStateReadOnly.Error(), "passes 7, set: <nil>"}
	if !slices.Equal(turns, want) {
		t.Errorf("the turns did %q, want %q", turns, want)
	}
	if want := []any{false, false, true}; !slices.Equal(ciSaw, want) {
		t.Errorf("ci saw ready %v, want %v: the retry sees the feedback's change", ciSaw, want)
	}
	wantBy := []StateChange{{Step: "other", Loop: 1, Op: spec.StateSet, Name: "passes"}, {Step: "code", Loop: 2, Op: spec.StateSet, Name: "ready"}}
	if got := seen.changes(); !reflect.DeepEqual(got, wantBy) {
		t.Errorf("heard the changes %+v, want %+v", got, wantBy)
	}
	if got := stateRecords(t, p.e.RunDir); !slices.Contains(got, "code~2: set ready true") {
		t.Errorf("state records %q lack the feedback's, as the code step's", got)
	}
	if sv.last.State["ready"] != true {
		t.Fatalf("the checkpoint holds %v, want ready true", sv.last.State)
	}

	again := newPoolRun(t, text)
	again.e.Resume = &sv.last
	again.shell.fn["ci"] = func(_ context.Context, tk *Task, _ int) Result {
		if v, _ := tk.State.Get("ready"); v != true {
			return Result{Err: errors.New("not ready")}
		}
		return Result{}
	}
	again.e.Attention = answering(&[]Question{})
	if code := again.run(); code != 0 || again.shell.calls["ci"] != 1 {
		t.Errorf("continue: exit %d, calls %v; ci passes on the state the feedback left", code, again.shell.calls)
	}
}

func TestAFixBeforeARetryChangesTheStateAsItsAgentStep(t *testing.T) {
	text := stateDecls + strings.Replace(shellAfterAgent, "cwd = \"work\"", "cwd = \"work\"\nmax_retries = 1", 1)
	h, live, asked := liveHarness(t, text, Answer{Action: ActionRetry, Text: "make it ready"})
	var fixErr error
	live.fixed = func(tk *Task) { fixErr = tk.State.Set("ready", true) }
	var ciSaw []any
	h.fake.fn["ci"] = func(_ context.Context, tk *Task, _ int) Result {
		v, _ := tk.State.Get("ready")
		ciSaw = append(ciSaw, v)
		if v != true {
			return Result{Err: errors.New("not ready")}
		}
		return Result{}
	}
	if code := h.run(); code != 0 || len(*asked) != 1 || fixErr != nil {
		t.Fatalf("exit %d, asked %d times, the fix's state_set: %v", code, len(*asked), fixErr)
	}
	if want := []any{false, true}; !slices.Equal(ciSaw, want) {
		t.Errorf("ci saw ready %v, want %v: the retry sees the fix's change", ciSaw, want)
	}
	if got, want := stateRecords(t, h.runDir), []string{"code~1: set ready true"}; !slices.Equal(got, want) {
		t.Errorf("state records %q, want %q, the fix's as the code step's", got, want)
	}
	if len(live.summaries) != 1 || live.summaries[0].state != nil {
		t.Errorf("summaries %+v: the summary turn holds no state", live.summaries)
	}
}
