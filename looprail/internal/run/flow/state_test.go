package flow

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// checkFix is LRP-0029's check-fix loop with shell steps in place of the
// checks and the fixer: the first check finds two errors, the fixer fixes
// one a pass, and the gate sends the run back to the check until none is
// left.
const checkFix = `[metadata]
spec_version = "1.0.0"
name = "check-fix"

[state.errors]
description = "The check failures not yet fixed."
schema = {
  type = "array",
  items = {
    type = "object",
    required = ["file", "message"],
    properties = { file = { type = "string" }, message = { type = "string" } }
  }
}

[state.passes]
description = "How many times the check has run."
schema = { type = "integer" }

[[step.check]]
kind = "shell"
description = "Runs the checks and records what failed."
run = [
  "test -f fixed-a || echo 'errors+={\"file\": \"a.go\", \"message\": \"bad\"}' >> $LOOPRAIL_STATE_UPDATES",
  "test -f fixed-b || echo 'errors+={\"file\": \"b.go\", \"message\": \"bad\"}' >> $LOOPRAIL_STATE_UPDATES",
  "P={{ state.passes }}; echo passes=$((P + 1)) >> $LOOPRAIL_STATE_UPDATES",
]

[[step.fix]]
kind = "shell"
description = "Fixes the first open error, and clears every error."
needs = ["check"]
run = ["if grep -q a.go $LOOPRAIL_STATE; then touch fixed-a; else touch fixed-b; fi; echo 'errors=[]' >> $LOOPRAIL_STATE_UPDATES"]

[[step.clean]]
kind = "shell-gate"
description = "Passes once no error is left open."
needs = ["fix"]
run = ["test -f fixed-a && test -f fixed-b"]
accept_exit = [0]
on_fail = "check"
max_loops = 5

[outputs.errors]
description = "The errors still open when the run ended."
from = "{{ state.errors }}"

[outputs.passes]
description = "How many times the check ran."
from = "{{ state.passes }}"
`

func writeLooprails(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func loadIn(t *testing.T, dir, name string) *spec.File {
	t.Helper()
	f, err := spec.Load(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	return f
}

// inDir runs the test's commands in dir, as a run in that folder does.
func inDir(t *testing.T, dir string) {
	t.Helper()
	t.Chdir(dir)
}

func TestTheCheckFixLoopRunsUntilNoErrorIsLeft(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"check-fix.toml": checkFix})
	inDir(t, dir)
	f := loadIn(t, dir, "check-fix.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	if want := map[string]any{"errors": []any{}, "passes": int64(2)}; !reflect.DeepEqual(report.State, want) {
		t.Errorf("state %v, want %v: two checks, one fix each", report.State, want)
	}
	st, err := rundir.Read(filepath.Join(dir, "run"))
	if err != nil {
		t.Fatal(err)
	}
	if st.State["passes"] != float64(2) {
		t.Errorf("state.json holds the state %v, want passes 2", st.State)
	}
}

func TestAParentReadsItsChildsState(t *testing.T) {
	child := strings.Replace(checkFix, `run = ["test -f fixed-a && test -f fixed-b"]`, `run = ["true"]`, 1)
	dir := writeLooprails(t, map[string]string{"check-fix.toml": child, "release.toml": `[metadata]
spec_version = "1.0.0"
name = "release"

[state.open_errors]
description = "The errors the check-fix run left open."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.child]]
kind = "looprail"
description = "Checks and fixes the tree."
looprail = "check-fix.toml"

[[step.tally]]
kind = "shell"
description = "Records each error the child left open."
needs = ["child"]
for_each = "{{ steps.child.outputs.errors }}"
run = ["F={{ each.file }}; printf 'open_errors+={\"file\": \"%s\"}\\n' \"$F\" >> $LOOPRAIL_STATE_UPDATES"]

[[step.passes]]
kind = "shell"
description = "Reads how many checks the child ran."
needs = ["child"]
run = ["N={{ steps.child.outputs.passes }}; test \"$N\" = 1"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "release.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	// The child's fixer clears the list, so it hands back no open error,
	// and the parent's own state stays as it started.
	if want := map[string]any{"open_errors": []any{}}; !reflect.DeepEqual(report.State, want) {
		t.Errorf("parent state %v, want %v: the child's state is its own", report.State, want)
	}
}

func TestAChildHandsBackTheStateItEndedWith(t *testing.T) {
	child := `[metadata]
spec_version = "1.0.0"
name = "child"

[state.errors]
description = "The open errors."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.check]]
kind = "shell"
description = "Finds two errors."
run = ["echo 'errors=[{\"file\": \"a.go\"}, {\"file\": \"b.go\"}]' >> $LOOPRAIL_STATE_UPDATES"]

[outputs.errors]
description = "The open errors."
from = "{{ state.errors }}"
`
	dir := writeLooprails(t, map[string]string{"child.toml": child, "parent.toml": `[metadata]
spec_version = "1.0.0"
name = "parent"

[state.open_errors]
description = "The errors the child left open."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"

[[step.tally]]
kind = "shell"
description = "Records each error the child left open."
needs = ["child"]
for_each = "{{ steps.child.outputs.errors }}"
run = ["F={{ each.file }}; printf 'open_errors+={\"file\": \"%s\"}\\n' \"$F\" >> $LOOPRAIL_STATE_UPDATES"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "parent.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	got, _ := report.State["open_errors"].([]any)
	files := map[any]bool{}
	for _, e := range got {
		files[e.(map[string]any)["file"]] = true
	}
	if len(got) != 2 || !files["a.go"] || !files["b.go"] {
		t.Errorf("parent state %v, want both errors the child left, from items appending at once", report.State)
	}
}

func TestContinueKeepsTheStateAndFreshStartsOver(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"count.toml": `[metadata]
spec_version = "1.0.0"
name = "count"

[state.passes]
description = "How many times a ran."
schema = { type = "integer" }

[[step.a]]
kind = "shell"
description = "Counts."
run = ["P={{ state.passes }}; echo passes=$((P + 1)) >> $LOOPRAIL_STATE_UPDATES"]

[[step.b]]
kind = "shell"
description = "Fails until it may pass, and records what it saw."
needs = ["a"]
run = ["cp $LOOPRAIL_STATE seen.json", "test -f may-pass"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "count.toml")
	run := func(mode Mode, redo ...string) (int, map[string]any) {
		t.Helper()
		var report Report
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: mode, Redo: redo, Front: stopFront{}, Output: io.Discard, Report: &report})
		if err != nil {
			t.Fatal(err)
		}
		return code, report.State
	}
	seen := func() string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "seen.json"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	if code, st := run(Fresh); code == 0 || st["passes"] != int64(1) {
		t.Fatalf("first run: exit %d, state %v; want b to fail after a counted 1", code, st)
	}
	if code, st := run(Continue); code == 0 || st["passes"] != int64(1) || seen() != `{"passes":1}` {
		t.Fatalf("continue: exit %d, state %v, b saw %s; want a kept and passes still 1", code, st, seen())
	}
	if code, st := run(Continue, "a"); code == 0 || st["passes"] != int64(2) || seen() != `{"passes":2}` {
		t.Fatalf("continue --redo a: exit %d, state %v, b saw %s; want a to count on from the kept 1", code, st, seen())
	}
	if code, st := run(Fresh); code == 0 || st["passes"] != int64(1) {
		t.Fatalf("fresh: exit %d, state %v; want passes counted from the default again", code, st)
	}
	if err := os.WriteFile(filepath.Join(dir, "may-pass"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, st := run(Continue); code != 0 || st["passes"] != int64(1) {
		t.Fatalf("last continue: exit %d, state %v", code, st)
	}
}

var _ StateObserver = (*stateFront)(nil)

// stateFront is a childFront that hears each run's state.
type stateFront struct {
	childFront
	states []runStateCall
}

type runStateCall struct {
	prefix, loopPath string
	state            map[string]any
	by               *engine.StateChange
}

func (f *stateFront) RunState(prefix, loopPath string, state map[string]any, by *engine.StateChange) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states = append(f.states, runStateCall{prefix: prefix, loopPath: loopPath, state: state, by: by})
}

// of are the states heard for the run at loopPath, in order.
func (f *stateFront) of(loopPath string) []runStateCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []runStateCall
	for _, c := range f.states {
		if c.loopPath == loopPath {
			out = append(out, c)
		}
	}
	return out
}

func newStateFront() *stateFront {
	return &stateFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}
}

func TestAFrontHearsEachRunsState(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"inner.toml": `[metadata]
spec_version = "1.0.0"
name = "inner"

[state.count]
description = "How many times bump ran."
schema = { type = "integer" }

[[step.bump]]
kind = "shell"
description = "Counts."
run = ["echo count=1 >> $LOOPRAIL_STATE_UPDATES"]
`, "mid.toml": `[metadata]
spec_version = "1.0.0"
name = "mid"

[state.tries]
description = "Never changed."
schema = { type = "integer" }

[[step.checks]]
kind = "looprail"
description = "Runs the checks."
looprail = "inner.toml"

[[step.again]]
kind = "shell-gate"
description = "Sends the run back to the checks once."
needs = ["checks"]
run = ["test -f sent-back || { touch sent-back; exit 1; }"]
accept_exit = [0]
on_fail = "checks"
max_loops = 3
`, "top.toml": `[metadata]
spec_version = "1.0.0"
name = "top"

[state.rounds]
description = "How many rounds ran."
schema = { type = "integer" }

[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["echo rounds=1 >> $LOOPRAIL_STATE_UPDATES; printf '{\"items\":[{\"n\":7}]}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
items = {
  description = "The tickets.",
  schema = {
    type = "array",
    items = { type = "object", required = ["n"], properties = { n = { type = "integer" } } }
  }
}

[[step.ticket]]
kind = "looprail"
description = "Runs mid on each ticket."
looprail = "mid.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`})
	inDir(t, dir)
	f := loadIn(t, dir, "top.toml")
	front := newStateFront()
	runDir := filepath.Join(dir, "run")
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: runDir, Mode: Fresh, Front: front, Output: io.Discard})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}

	check := func(loopPath, prefix string, want []map[string]any, by *engine.StateChange) {
		t.Helper()
		got := front.of(loopPath)
		if len(got) != len(want) {
			t.Fatalf("run %q: heard %d states %+v, want %d", loopPath, len(got), got, len(want))
		}
		for i, c := range got {
			if c.prefix != prefix || !reflect.DeepEqual(c.state, want[i]) {
				t.Errorf("run %q state %d: prefix %q, %v; want %q, %v", loopPath, i, c.prefix, c.state, prefix, want[i])
			}
		}
		if got[0].by != nil {
			t.Errorf("run %q: its first state came with %+v, want nil", loopPath, got[0].by)
		}
		if by == nil {
			return
		}
		last := got[len(got)-1].by
		if last == nil {
			t.Fatalf("run %q: its change came with none", loopPath)
		}
		c := *last
		if c.At.IsZero() {
			t.Errorf("run %q: the change has no time", loopPath)
		}
		c.At = time.Time{}
		if !reflect.DeepEqual(c, *by) {
			t.Errorf("run %q: changed by %+v, want %+v", loopPath, c, *by)
		}
	}
	check("", "", []map[string]any{{"rounds": int64(0)}, {"rounds": int64(1)}},
		&engine.StateChange{Step: "list", Loop: 1, Op: spec.StateSet, Name: "rounds"})
	check("ticket@1[0]/", "ticket[0]/", []map[string]any{{"tries": int64(0)}}, nil)
	for _, loop := range []string{"1", "2"} {
		check("ticket@1[0]/checks@"+loop+"/", "ticket[0]/checks/", []map[string]any{{"count": int64(0)}, {"count": int64(1)}},
			&engine.StateChange{Step: "ticket[0]/checks/bump", Loop: 1, Op: spec.StateSet, Name: "count"})
	}

	// A child's step names its start state relative to the parent's run
	// folder.
	named := map[string]bool{}
	front.mu.Lock()
	for _, ev := range front.events {
		if ev.Step == "ticket[0]/checks/bump" && ev.StartState != "" {
			named[ev.StartState] = true
		}
	}
	front.mu.Unlock()
	for _, loop := range []string{"1", "2"} {
		rel := "steps/ticket/1/items/0/run/steps/checks/" + loop + "/run/steps/bump/1/" + engine.StartStateFile
		if !named[rel] {
			t.Errorf("no event of ticket[0]/checks/bump names %s; they name %v", rel, named)
		}
		if b, err := os.ReadFile(filepath.Join(runDir, filepath.FromSlash(rel))); err != nil || strings.TrimSpace(string(b)) != `{"count":0}` {
			t.Errorf("%s holds %s, %v; want the start state", rel, b, err)
		}
	}
}

func TestAContinuedRunsFirstStateIsTheKeptOne(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"count.toml": `[metadata]
spec_version = "1.0.0"
name = "count"

[state.passes]
description = "How many times a ran."
schema = { type = "integer" }

[[step.a]]
kind = "shell"
description = "Counts."
run = ["echo passes=1 >> $LOOPRAIL_STATE_UPDATES"]

[[step.b]]
kind = "shell"
description = "Fails until it may pass."
needs = ["a"]
run = ["test -f may-pass"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "count.toml")
	run := func(mode Mode) (int, *stateFront) {
		t.Helper()
		front := newStateFront()
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: mode, Front: front, Output: io.Discard})
		if err != nil {
			t.Fatal(err)
		}
		return code, front
	}
	if code, _ := run(Fresh); code == 0 {
		t.Fatal("the first run passed; b fails")
	}
	if err := os.WriteFile(filepath.Join(dir, "may-pass"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, front := run(Continue)
	if code != 0 {
		t.Fatalf("continue: exit %d", code)
	}
	got := front.of("")
	if len(got) != 1 || got[0].by != nil || !reflect.DeepEqual(got[0].state, map[string]any{"passes": int64(1)}) {
		t.Errorf("the continued run heard %+v, want only the kept passes 1", got)
	}
}

// finder is a looprail that finds the error {{ inputs.name }}.go, keeps it
// in its state and hands its state back. It fails after, for the name bad.
var finder = `[metadata]
spec_version = "` + spec.Version + `"
name = "finder"

[inputs.static.name]
description = "What to check."
schema = { type = "string" }

[state.errors]
description = "The errors found."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.check]]
kind = "shell"
description = "Finds one error, and fails on bad."
run = [
  "N={{ inputs.name }}; printf 'errors+={\"file\": \"%s.go\"}\\n' \"$N\" >> $LOOPRAIL_STATE_UPDATES",
  "test {{ inputs.name }} != bad",
]

[outputs.errors]
description = "The errors found."
from = "{{ state.errors }}"
`

func TestALooprailStepPutsItsLooprailsOutputsInTheState(t *testing.T) {
	// mid runs finder twice, each in its own run with its own state, and
	// keeps what each found in its own state, which it hands back to top.
	dir := writeLooprails(t, map[string]string{"finder.toml": finder, "mid.toml": `[metadata]
spec_version = "` + spec.Version + `"
name = "mid"

[inputs.static.name]
description = "What to check."
schema = { type = "string" }

[state.found]
description = "What the finders found."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.first]]
kind = "looprail"
description = "Finds the first error."
looprail = "finder.toml"
state_update = { append = [{ found = "{{ outputs.errors }}" }] }

[[step.second]]
kind = "looprail"
description = "Finds it again."
needs = ["first"]
looprail = "finder.toml"
state_update = { append = [{ found = "{{ outputs.errors }}" }] }

[outputs.found]
description = "What the finders found."
from = "{{ state.found }}"
`, "top.toml": `[metadata]
spec_version = "` + spec.Version + `"
name = "top"

[state.all]
description = "Every error found."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.list]]
kind = "shell"
description = "Lists the names."
run = ["echo '{\"names\": [{\"name\": \"a\"}, {\"name\": \"b\"}, {\"name\": \"c\"}]}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
names = {
  description = "The names.",
  schema = {
    type = "array",
    items = { type = "object", required = ["name"], properties = { name = { type = "string" } } }
  }
}

[[step.each]]
kind = "looprail"
description = "Runs mid on each name."
needs = ["list"]
for_each = "{{ steps.list.outputs.names }}"
looprail = "mid.toml"
state_update = { append = [{ all = "{{ outputs.found }}" }] }
`})
	inDir(t, dir)
	f := loadIn(t, dir, "top.toml")
	front := newStateFront()
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: front, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	var want []any
	for _, n := range []string{"a", "a", "b", "b", "c", "c"} {
		want = append(want, map[string]any{"file": n + ".go"})
	}
	if !reflect.DeepEqual(report.State["all"], want) {
		t.Errorf("top's state %v, want %v: each mid's two finds, by item", report.State, want)
	}
	mid := front.of("each@1[1]/")
	if len(mid) != 3 || !reflect.DeepEqual(mid[2].state["found"], want[2:4]) {
		t.Fatalf("mid of item 1 heard %+v, want its own state grow twice to %v", mid, want[2:4])
	}
	if by := mid[2].by; by == nil || by.Step != "each[1]/second" || by.Op != spec.StateAppend || by.Name != "found" {
		t.Errorf("mid's last change %+v, want second's append to found", by)
	}
	top := front.of("")
	if by := top[len(top)-1].by; by == nil || by.Step != "each" || by.Item == nil || *by.Item != 2 {
		t.Errorf("top's last change %+v, want item 2 of each", by)
	}
}

func TestAFailedLooprailStepStillPutsItsOutputsInTheState(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"finder.toml": finder, "parent.toml": `[metadata]
spec_version = "` + spec.Version + `"
name = "parent"

[inputs.static.name]
description = "What to check."
schema = { type = "string" }

[state.found]
description = "What the finder found."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}

[[step.find]]
kind = "looprail"
description = "Finds an error, and fails."
looprail = "finder.toml"
state_update = { set = { found = "{{ outputs.errors }}" } }
`})
	inDir(t, dir)
	f := loadIn(t, dir, "parent.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{"name": "bad"}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code == 0 {
		t.Fatalf("exit %d, %v; want find to fail", code, err)
	}
	if want := []any{map[string]any{"file": "bad.go"}}; !reflect.DeepEqual(report.State["found"], want) {
		t.Errorf("state %v, want the failed child's %v", report.State, want)
	}
}
