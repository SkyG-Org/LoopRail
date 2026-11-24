package spec

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const stateFile = `[metadata]
spec_version = "0.4.0"
name = "check-fix"

[state.errors]
type = "list"
description = "The check failures not yet fixed."
items = { file = { type = "string" }, message = { type = "string" } }

[state.passes]
type = "int"
description = "How many times the check has run."

[state.mode]
type = "enum"
description = "How hard to check."
values = ["fast", "full"]
default = "fast"

[state.seen]
type = "list"
description = "What was seen before the run."
items = { file = { type = "string" } }
default = [{ file = "a.go" }]

[[step.check]]
kind = "shell"
description = "Runs the checks."
run = ["P={{ state.passes }}; echo passes=$((P + 1)) >> $LOOPRAIL_STATE_UPDATES"]

[[step.fix]]
kind = "shell"
description = "Fixes each error."
needs = ["check"]
for_each = "{{ state.errors }}"
when = "{{ state.mode == 'full' }}"
run = ["echo {{ each.file }}"]

[outputs.errors]
description = "The errors still open."
from = "{{ state.errors }}"
`

func TestStateLoads(t *testing.T) {
	f, err := parse(t, stateFile)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range f.State {
		names = append(names, s.Name)
	}
	if want := []string{"errors", "passes", "mode", "seen"}; !reflect.DeepEqual(names, want) {
		t.Errorf("state = %v, want %v in file order", names, want)
	}
	want := map[string]any{"errors": []any{}, "passes": int64(0), "mode": "fast", "seen": []any{map[string]any{"file": "a.go"}}}
	if got := f.InitialState(); !reflect.DeepEqual(got, want) {
		t.Errorf("InitialState = %#v, want %#v", got, want)
	}
	if o := f.Outputs[0]; o.Decl == nil || o.Decl.Type != "list" || o.Ref.String() != "state.errors" {
		t.Errorf("outputs.errors = %+v, want the list state.errors", o)
	}
	if d := f.outputDecls()["errors"]; d.Items["file"] == nil {
		t.Errorf("the output from the state lost its items: %+v", d)
	}
}

func TestStateLoadsFromJSON(t *testing.T) {
	f, err := Parse(toJSON(t, stateFile), Source{Path: "test.json", Dir: writeDir(t, map[string]string{}), JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.InitialState()["seen"]; !reflect.DeepEqual(got, []any{map[string]any{"file": "a.go"}}) {
		t.Errorf("seen = %#v", got)
	}
}

func TestStateInitialValues(t *testing.T) {
	f, err := parse(t, `[metadata]
spec_version = "0.4.0"
name = "zero"

[state]
s = { type = "string", description = "S." }
b = { type = "bool", description = "B." }
i = { type = "int", description = "I." }
x = { type = "float", description = "X." }
l = { type = "list", description = "L." }
d = { type = "float", description = "D.", default = 2 }

[[step.a]]
kind = "shell"
description = "Runs."
run = ["true"]
`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"s": "", "b": false, "i": int64(0), "x": float64(0), "l": []any{}, "d": float64(2)}
	if got := f.InitialState(); !reflect.DeepEqual(got, want) {
		t.Errorf("InitialState = %#v, want %#v", got, want)
	}
}

func TestStateRules(t *testing.T) {
	const top = "[metadata]\nspec_version = \"0.4.0\"\nname = \"x\"\n\n[inputs.static.n]\ntype = \"int\"\ndescription = \"N.\"\n"
	const shell = "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs.\"\nrun = [\"echo {{ inputs.n }}\"]\n"
	for _, tt := range []struct {
		name, text, field, rule, msg string
	}{
		{"no description", top + "\n[state.errors]\ntype = \"list\"\n" + shell, "state.errors.description", "description-required", "is required"},
		{"bad type", top + "\n[state.errors]\ntype = \"map\"\ndescription = \"E.\"\n" + shell, "state.errors.type", "type", `"map" is not a type`},
		{"enum without default", top + "\n[state.mode]\ntype = \"enum\"\ndescription = \"M.\"\nvalues = [\"a\", \"b\"]\n" + shell, "state.mode.default", "state-enum-default", "is required"},
		{"default of the wrong type", top + "\n[state.passes]\ntype = \"int\"\ndescription = \"P.\"\ndefault = \"one\"\n" + shell, "state.passes.default", "default", `"one" is not a whole number`},
		{"default outside the values", top + "\n[state.mode]\ntype = \"enum\"\ndescription = \"M.\"\nvalues = [\"a\"]\ndefault = \"b\"\n" + shell, "state.mode.default", "default", `"b" is not one of a`},
		{"named like an input", top + "\n[state.n]\ntype = \"int\"\ndescription = \"N.\"\n" + shell, "state.n", "state-name-taken", `"n" is also the name of an input`},
		{"named like a step", top + "\n[state.a]\ntype = \"int\"\ndescription = \"A.\"\n" + shell, "state.a", "state-name-taken", `"a" is also the name of a step`},
		{"no such state", top + strings.Replace(shell, "{{ inputs.n }}", "{{ state.nope }}", 1), "step.a.run[0]", "no-such-state", `{{ state.nope }}: no state is named "nope"`},
		{"state alone", top + "\n[state.p]\ntype = \"int\"\ndescription = \"P.\"\n" + strings.Replace(shell, "{{ inputs.n }}", "{{ state }}", 1), "step.a.run[0]", "state-ref-form", "write a value of the state as state.<name>"},
		{"past the entry", top + "\n[state.p]\ntype = \"int\"\ndescription = \"P.\"\n" + strings.Replace(shell, "{{ inputs.n }}", "{{ state.p.q }}", 1), "step.a.run[0]", "state-ref-form", "write a value of the state as state.<name>"},
		{"enum compared with no value", top + "\n[state.mode]\ntype = \"enum\"\ndescription = \"M.\"\nvalues = [\"a\"]\ndefault = \"a\"\n" + shell + "when = \"{{ state.mode == 'b' }}\"\n", "step.a.when", "when-enum-value", `"b" is not one of the values of state.mode`},
		{"for_each over a scalar", top + "\n[state.p]\ntype = \"int\"\ndescription = \"P.\"\n" + shell + "for_each = \"{{ state.p }}\"\n", "step.a.for_each", "for-each-not-list", "{{ state.p }} is not a list"},
		{"output from no such state", top + shell + "\n[outputs.o]\ndescription = \"O.\"\nfrom = \"{{ state.nope }}\"\n", "outputs.o.from", "no-such-state", `no state is named "nope"`},
		{"too old a spec", strings.Replace(top, "0.4.0", "0.3.0", 1) + "\n[state.p]\ntype = \"int\"\ndescription = \"P.\"\n" + shell, "state", "spec-since", "needs spec_version 0.4.0; this file declares 0.3.0"},
		{"env sets the state file", top + shell + "\n[[step.b]]\nkind = \"agent\"\ndescription = \"Codes.\"\nagent = { command = [\"claude-agent-acp\"] }\nbrief = \"briefs/code.md\"\nenv = { LOOPRAIL_STATE = \"x\" }\n", "step.b.env.LOOPRAIL_STATE", "env-reserved", "LOOPRAIL_STATE is reserved"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(t, tt.text)
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("err = %v, want load errors", err)
			}
			for _, fe := range errs {
				if fe.Field == tt.field && fe.Rule == tt.rule && strings.Contains(fe.Msg, tt.msg) {
					return
				}
			}
			t.Errorf("errors:\n%v\nwant %s (%s): %s", err, tt.field, tt.rule, tt.msg)
		})
	}
}

func TestEachOverStateKnowsItsItems(t *testing.T) {
	_, err := parse(t, strings.Replace(stateFile, "{{ each.file }}", "{{ each.line }}", 1))
	if err == nil || !strings.Contains(err.Error(), `the items have no field "line"`) {
		t.Errorf("err = %v, want each.line refused", err)
	}
}

func TestChangeState(t *testing.T) {
	f, err := parse(t, stateFile)
	if err != nil {
		t.Fatal(err)
	}
	one := map[string]any{"file": "a.go", "message": "bad"}
	for _, tt := range []struct {
		name     string
		cur      any
		op, key  string
		value    any
		want     any
		errorHas string
	}{
		{name: "set a list", cur: []any{}, op: StateSet, key: "errors", value: []any{one}, want: []any{one}},
		{name: "set a string as a list", cur: []any{}, op: StateSet, key: "errors", value: "oops", errorHas: `state errors is a list: "oops" is not a list`},
		{name: "set an item without its field", cur: []any{}, op: StateSet, key: "errors", value: []any{map[string]any{"file": "a.go"}}, errorHas: "state errors is a list: item 0 has no message"},
		{name: "set an int", cur: int64(0), op: StateSet, key: "passes", value: float64(2), want: int64(2)},
		{name: "set an enum outside its values", cur: "fast", op: StateSet, key: "mode", value: "slow", errorHas: `state mode is an enum of fast, full: "slow" is not one of fast, full`},
		{name: "append", cur: []any{one}, op: StateAppend, key: "errors", value: []any{one}, want: []any{one, one}},
		{name: "append to an int", cur: int64(0), op: StateAppend, key: "passes", value: []any{int64(1)}, errorHas: "state passes is an int, and only a list takes append"},
		{name: "append a bad entry", cur: []any{}, op: StateAppend, key: "errors", value: []any{"x"}, errorHas: `item 0: "x" is not an object`},
		{name: "not declared", cur: nil, op: StateSet, key: "nope", value: "x", errorHas: "state nope is not declared; the looprail declares errors, passes, mode, seen"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.ChangeState(tt.cur, tt.op, tt.key, tt.value)
			if tt.errorHas != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errorHas) {
					t.Fatalf("err = %v, want %q", err, tt.errorHas)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestAppendLeavesTheListItWasGiven(t *testing.T) {
	f, err := parse(t, stateFile)
	if err != nil {
		t.Fatal(err)
	}
	cur := make([]any, 1, 4)
	cur[0] = map[string]any{"file": "a", "message": "m"}
	if _, err := f.ChangeState(cur, StateAppend, "errors", []any{map[string]any{"file": "b", "message": "m"}}); err != nil {
		t.Fatal(err)
	}
	if extra := cur[:2][1]; extra != nil {
		t.Errorf("append wrote into the list a snapshot holds: %v", extra)
	}
}

func TestStateFromAChildsOutputs(t *testing.T) {
	child := strings.Replace(stateFile, "name = \"check-fix\"", "name = \"child\"", 1)
	dir := writeFiles(t, map[string]string{"child.toml": child, "parent.toml": parent(`
[[step.use]]
kind = "shell"
description = "Uses it."
needs = ["child"]
for_each = "{{ steps.child.outputs.errors }}"
run = ["echo {{ each.message }}"]
`)})
	if _, err := loadWithRuns(t, dir, "parent.toml"); err != nil {
		t.Fatal(err)
	}
}
