package spec

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

const stateFile = `[metadata]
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

[state.mode]
description = "How hard to check."
schema = { type = "string", enum = ["fast", "full"] }
default = "fast"

[state.seen]
description = "What was seen before the run."
schema = {
  type = "array",
  items = { type = "object", required = ["file"], properties = { file = { type = "string" } } }
}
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
	if o := f.Outputs[0]; o.Declaration == nil || o.Declaration.Schema.Kind() != schema.KindArray || o.Ref.String() != "state.errors" {
		t.Errorf("outputs.errors = %+v, want the list state.errors", o)
	}
	if d := f.outputDecls()["errors"]; len(d.Schema.Items().Properties()) == 0 {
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
spec_version = "1.0.0"
name = "zero"

[state]
s = { description = "S.", schema = { type = "string" } }
b = { description = "B.", schema = { type = "boolean" } }
i = { description = "I.", schema = { type = "integer" } }
x = { description = "X.", schema = { type = "number" } }
l = { description = "L.", schema = { type = "array" } }
d = { description = "D.", schema = { type = "number" }, default = 2 }

[[step.a]]
kind = "shell"
description = "Runs."
run = ["true"]
`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"s": "", "b": false, "i": int64(0), "x": float64(0), "l": []any{}, "d": int64(2)}
	if got := f.InitialState(); !reflect.DeepEqual(got, want) {
		t.Errorf("InitialState = %#v, want %#v", got, want)
	}
}

func TestStateRules(t *testing.T) {
	const top = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[inputs.static.n]\ndescription = \"N.\"\nschema = { type = \"integer\" }\n"
	const shell = "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs.\"\nrun = [\"echo {{ inputs.n }}\"]\n"
	for _, tt := range []struct {
		name, text, field, rule, msg string
	}{
		{"no description", top + "\n[state.errors]\nschema = { type = \"array\" }\n" + shell, "state.errors.description", "description-required", "is required"},
		{"bad type", top + "\n[state.errors]\ndescription = \"E.\"\nschema = { type = \"map\" }\n" + shell, "state.errors.schema.type", "schema-type", `"map" is not a JSON Schema type`},
		{"enum without default", top + "\n[state.mode]\ndescription = \"M.\"\nschema = { type = \"string\", enum = [\"a\", \"b\"] }\n" + shell, "state.mode.default", "state-default-required", "is required; this schema has no empty value for the run to start from"},
		{"a minLength of 1 without default", top + "\n[state.name]\ndescription = \"N.\"\nschema = { type = \"string\", minLength = 1 }\n" + shell, "state.name.default", "state-default-required", "is required"},
		{"several types without default", top + "\n[state.either]\ndescription = \"E.\"\nschema = { type = [\"string\", \"integer\"] }\n" + shell, "state.either.default", "state-default-required", "is required"},
		{"no schema", top + "\n[state.errors]\ndescription = \"E.\"\n" + shell, "state.errors.schema", "schema-required", "is required; declare the value as a JSON Schema"},
		{"schema not a table", top + "\n[state.errors]\ndescription = \"E.\"\nschema = \"array\"\n" + shell, "state.errors.schema", "schema-table", "must be a table holding a JSON Schema"},
		{"old type field", top + "\n[state.errors]\ntype = \"list\"\ndescription = \"E.\"\n" + shell, "state.errors.type", "decl-field-removed", "type is no longer a field; spec 1.0.0 moved it into schema (LRP-0031)"},
		{"default of the wrong type", top + "\n[state.passes]\ndescription = \"P.\"\nschema = { type = \"integer\" }\ndefault = \"one\"\n" + shell, "state.passes.default", "default", `"one" is not a whole number`},
		{"default outside the values", top + "\n[state.mode]\ndescription = \"M.\"\nschema = { type = \"string\", enum = [\"a\"] }\ndefault = \"b\"\n" + shell, "state.mode.default", "default", `"b" is not one of "a"`},
		{"named like an input", top + "\n[state.n]\ndescription = \"N.\"\nschema = { type = \"integer\" }\n" + shell, "state.n", "state-name-taken", `"n" is also the name of an input`},
		{"named like a step", top + "\n[state.a]\ndescription = \"A.\"\nschema = { type = \"integer\" }\n" + shell, "state.a", "state-name-taken", `"a" is also the name of a step`},
		{"no such state", top + strings.Replace(shell, "{{ inputs.n }}", "{{ state.nope }}", 1), "step.a.run[0]", "no-such-state", `{{ state.nope }}: no state is named "nope"`},
		{"state alone", top + "\n[state.p]\ndescription = \"P.\"\nschema = { type = \"integer\" }\n" + strings.Replace(shell, "{{ inputs.n }}", "{{ state }}", 1), "step.a.run[0]", "state-ref-form", "write a value of the state as state.<name>"},
		{"past the entry", top + "\n[state.p]\ndescription = \"P.\"\nschema = { type = \"integer\" }\n" + strings.Replace(shell, "{{ inputs.n }}", "{{ state.p.q }}", 1), "step.a.run[0]", "state-ref-form", "write a value of the state as state.<name>"},
		{"enum compared with no value", top + "\n[state.mode]\ndescription = \"M.\"\nschema = { type = \"string\", enum = [\"a\"] }\ndefault = \"a\"\n" + shell + "when = \"{{ state.mode == 'b' }}\"\n", "step.a.when", "when-enum-value", `"b" is not one of the values of state.mode`},
		{"for_each over a scalar", top + "\n[state.p]\ndescription = \"P.\"\nschema = { type = \"integer\" }\n" + shell + "for_each = \"{{ state.p }}\"\n", "step.a.for_each", "for-each-not-list", "{{ state.p }} is not an array"},
		{"output from no such state", top + shell + "\n[outputs.o]\ndescription = \"O.\"\nfrom = \"{{ state.nope }}\"\n", "outputs.o.from", "no-such-state", `no state is named "nope"`},
		{"env sets the state file", top + shell + "\n[[step.b]]\nkind = \"agent\"\ndescription = \"Codes.\"\nagent = { name = \"a\" }\nbrief = \"briefs/code.md\"\nenv = { LOOPRAIL_STATE = \"x\" }\n" + agentA, "step.b.env.LOOPRAIL_STATE", "env-reserved", "LOOPRAIL_STATE is reserved"},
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
		{name: "set a string as a list", cur: []any{}, op: StateSet, key: "errors", value: "oops", errorHas: `state errors is an array: "oops" is not an array`},
		{name: "set an item without its field", cur: []any{}, op: StateSet, key: "errors", value: []any{map[string]any{"file": "a.go"}}, errorHas: "state errors is an array: [0]: has no message"},
		{name: "set an int", cur: int64(0), op: StateSet, key: "passes", value: float64(2), want: int64(2)},
		{name: "set an enum outside its values", cur: "fast", op: StateSet, key: "mode", value: "slow", errorHas: `state mode is one of fast, full: "slow" is not one of "fast", "full"`},
		{name: "append", cur: []any{one}, op: StateAppend, key: "errors", value: []any{one}, want: []any{one, one}},
		{name: "append to an int", cur: int64(0), op: StateAppend, key: "passes", value: []any{int64(1)}, errorHas: "state passes is a whole number, and only a list takes append"},
		{name: "append a bad entry", cur: []any{}, op: StateAppend, key: "errors", value: []any{"x"}, errorHas: `state errors is an array: [0]: "x" is not an object`},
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

// updateFile has a step of each sort a state_update may sit on: a person's
// answer, a gate's findings, a for_each step that appends two outputs, and
// a step that sets a list and appends to it.
var updateFile = `[metadata]
spec_version = "` + Version + `"
name = "updates"

[state.direction]
description = "What the person asked for."
schema = { type = "string" }

[state.findings]
description = "What the last review asked to have fixed."
schema = {
  type = "array",
  items = { type = "object", required = ["title"], properties = { title = { type = "string" } } }
}

[state.problems]
description = "Every problem the linters found."
schema = {
  type = "array",
  items = {
    type = "object",
    required = ["file", "message"],
    properties = { file = { type = "string" }, message = { type = "string" } }
  }
}

[state.mode]
description = "How hard to check."
schema = { type = "string", enum = ["fast", "full", "slow"] }
default = "fast"

[[step.ask]]
kind = "human"
description = "Asks what to build."
ask = "What should this change do?"
state_update = { set = { direction = "{{ outputs.answer }}" } }

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["ask"]
agent = { name = "claude" }
brief = "briefs/docs.md"
accept = "accept"
on_fail = "ask"
max_loops = 3
state_update = { set = { findings = "{{ outputs.findings }}", mode = "{{ outputs.mode }}" } }

[step.review.outputs]
findings = {
  description = "What needs fixing.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["title", "body"],
      properties = { title = { type = "string" }, body = { type = "string" } }
    }
  }
}
mode = { description = "How hard to check next.", schema = { type = "string", enum = ["fast", "full"] } }

[[step.list]]
kind = "shell"
description = "Lists the packages."
run = ["true"]

[step.list.outputs]
packages = {
  description = "The packages.",
  schema = {
    type = "array",
    items = { type = "object", required = ["path"], properties = { path = { type = "string" } } }
  }
}

[[step.lint]]
kind = "shell"
description = "Lints one package."
needs = ["list"]
for_each = "{{ steps.list.outputs.packages }}"
run = ["./lint.sh {{ each.path }} > $LOOPRAIL_OUTPUTS"]
state_update = { append = [{ problems = "{{ outputs.errors }}" }, { problems = "{{ outputs.warnings }}", findings = "{{ outputs.summary }}" }] }

[step.lint.outputs]
errors = {
  description = "The errors.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["file", "message"],
      properties = { file = { type = "string" }, message = { type = "string" } }
    }
  }
}
warnings = {
  description = "The warnings.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["file", "message", "line"],
      properties = { file = { type = "string" }, message = { type = "string" }, line = { type = "integer" } }
    }
  }
}
summary = { description = "One line.", schema = { type = "array" } }

[[step.tally]]
kind = "shell"
description = "Starts the list afresh and adds to it."
run = ["true"]
state_update = {
  set = { problems = "{{ outputs.checks }}" },
  append = [{ problems = "  {{ outputs.tests }}  " }]
}

[step.tally.outputs]
checks = { description = "The checks that failed.", schema = { type = "array" } }
tests = { description = "The tests that failed.", schema = { type = "array" } }
note = { description = "A note.", schema = { type = "string" } }

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`

func TestStateUpdateLoads(t *testing.T) {
	f, err := parse(t, updateFile)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]StateUpdate{
		"ask": {{Op: StateSet, State: "direction", Output: "answer", Field: "step.ask.state_update.set.direction"}},
		"review": {
			{Op: StateSet, State: "findings", Output: "findings", Field: "step.review.state_update.set.findings"},
			{Op: StateSet, State: "mode", Output: "mode", Field: "step.review.state_update.set.mode"},
		},
		"list": nil,
		"lint": {
			{Op: StateAppend, State: "problems", Output: "errors", Field: "step.lint.state_update.append[0].problems"},
			{Op: StateAppend, State: "findings", Output: "summary", Field: "step.lint.state_update.append[1].findings"},
			{Op: StateAppend, State: "problems", Output: "warnings", Field: "step.lint.state_update.append[1].problems"},
		},
		"tally": {
			{Op: StateSet, State: "problems", Output: "checks", Field: "step.tally.state_update.set.problems"},
			{Op: StateAppend, State: "problems", Output: "tests", Field: "step.tally.state_update.append[0].problems"},
		},
	}
	for _, s := range f.Steps {
		if !reflect.DeepEqual(s.Updates, want[s.Name]) {
			t.Errorf("%s: updates %+v, want %+v", s.Name, s.Updates, want[s.Name])
		}
	}
	if refs := f.Step("ask").Refs(); len(refs) != 0 {
		t.Errorf("state_update shows in the step's references: %v", refs)
	}
}

func TestStateUpdateLoadsFromJSON(t *testing.T) {
	fromTOML, err := parse(t, updateFile)
	if err != nil {
		t.Fatal(err)
	}
	fromJSON, err := Parse(toJSON(t, updateFile), Source{Path: "test.json", Dir: writeDir(t, map[string]string{}), JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range fromTOML.Steps {
		if got := fromJSON.Step(s.Name).Updates; !reflect.DeepEqual(got, s.Updates) {
			t.Errorf("%s: JSON updates %+v, TOML %+v", s.Name, got, s.Updates)
		}
	}
	bad := strings.Replace(string(toJSON(t, updateFile)), `"set":{"direction"`, `"put":{"direction"`, 1)
	_, err = Parse([]byte(bad), Source{Path: "test.json", Dir: writeDir(t, map[string]string{}), JSON: true})
	var errs Errors
	if !errors.As(err, &errs) || !hasError(errs, "step.ask.state_update.put", "state-update-key") {
		t.Errorf("JSON with put: %v, want state-update-key", err)
	}
}

func TestStateUpdateRules(t *testing.T) {
	swap := func(from, to string) string {
		t.Helper()
		if !strings.Contains(updateFile, from) {
			t.Fatalf("updateFile has no %q", from)
		}
		return strings.Replace(updateFile, from, to, 1)
	}
	askSet := `state_update = { set = { direction = "{{ outputs.answer }}" } }`
	ask := func(to string) string { return swap(askSet, to) }
	for _, tt := range []struct {
		name, text, field, rule, msg string
	}{
		{"unknown key", ask(`state_update = { put = { direction = "{{ outputs.answer }}" } }`), "step.ask.state_update.put", "state-update-key", `"put" is not a state_update key; use set or append`},
		{"neither", ask(`state_update = {}`), "step.ask.state_update", "state-update-empty", "needs set, append or both"},
		{"empty set", ask(`state_update = { set = {} }`), "step.ask.state_update.set", "state-update-empty", "is empty"},
		{"empty append", ask(`state_update = { append = [] }`), "step.ask.state_update.append", "state-update-empty", "is empty; list at least one entry"},
		{"empty entry", ask(`state_update = { append = [{}] }`), "step.ask.state_update.append[0]", "state-update-empty", "is empty"},
		{"append a table", ask(`state_update = { append = { direction = "{{ outputs.answer }}" } }`), "step.ask.state_update.append", "toml-type", ""},
		{"no such state", ask(`state_update = { set = { nope = "{{ outputs.answer }}" } }`), "step.ask.state_update.set.nope", "state-update-state", `no state is named "nope"; the looprail declares direction, findings, problems, mode`},
		{"another step's output", ask(`state_update = { set = { direction = "{{ steps.list.outputs.packages }}" } }`), "step.ask.state_update.set.direction", "state-update-value", "must be one reference to an output of this step"},
		{"text around it", ask(`state_update = { set = { direction = "found: {{ outputs.answer }}" } }`), "step.ask.state_update.set.direction", "state-update-value", "must be one reference"},
		{"outputs alone", ask(`state_update = { set = { direction = "{{ outputs }}" } }`), "step.ask.state_update.set.direction", "state-update-value", "must be one reference"},
		{"past the output", ask(`state_update = { set = { direction = "{{ outputs.answer.text }}" } }`), "step.ask.state_update.set.direction", "state-update-value", "must be one reference"},
		{"no such output", ask(`state_update = { set = { direction = "{{ outputs.reply }}" } }`), "step.ask.state_update.set.direction", "no-such-output", `{{ outputs.reply }}: step "ask" has no output "reply" (it has answer)`},
		{"set with for_each", swap(`{ append = [{ problems = "{{ outputs.errors }}" },`, `{ set = { problems = "{{ outputs.errors }}" }, append = [`), "step.lint.state_update.set", "state-update-for-each", "use append"},
		{"set another type", swap(`set = { problems = "{{ outputs.checks }}" }`, `set = { problems = "{{ outputs.note }}" }`), "step.tally.state_update.set.problems", "state-update-type", "outputs.note is a string, and state problems is an array; they need the same type"},
		{"set a string into an enum", ask(`state_update = { set = { direction = "{{ outputs.answer }}", mode = "{{ outputs.answer }}" } }`), "step.ask.state_update.set.mode", "state-update-type", "outputs.answer is a string, and state mode is one of fast, full, slow"},
		{"append to a string", ask(`state_update = { append = [{ direction = "{{ outputs.answer }}" }] }`), "step.ask.state_update.append[0].direction", "state-update-append", "state direction is a string, and only a list takes append"},
		{"append a string to items", swap(`{ problems = "  {{ outputs.tests }}  " }`, `{ problems = "{{ outputs.note }}" }`), "step.tally.state_update.append[0].problems", "state-update-append-items", "outputs.note is a string, but state problems holds objects with items"},
		{"items lack a field", swap(`properties = { file = { type = "string" }, message = { type = "string" }, line`, `properties = { path = { type = "string" }, message = { type = "string" }, line`), "step.lint.state_update.append[1].problems", "state-update-item-field", `the items of outputs.warnings have no field "file", which the items of state problems have`},
		{"item field of another type", swap("properties = { file = { type = \"string\" }, message = { type = \"string\" } }\n    }\n  }\n}\nwarnings", "properties = { file = { type = \"integer\" }, message = { type = \"string\" } }\n    }\n  }\n}\nwarnings"), "step.lint.state_update.append[0].problems", "state-update-type", "the field file of the items of outputs.errors is a whole number, and the field file of the items of state problems is a string"},
		{"enum value the state lacks", swap(`enum = ["fast", "full"] } }`, `enum = ["fast", "deep"] } }`), "step.review.state_update.set.mode", "state-update-enum", `outputs.mode may be "deep", which is not one of the values of state mode (fast, full, slow)`},
		{"outputs in run", swap(`run = ["./lint.sh {{ each.path }}`, `run = ["./lint.sh {{ outputs.errors }}`), "step.lint.run[0]", "outputs-ref-place", "{{ outputs.errors }}: outputs may only be referenced in a step's state_update"},
		{"outputs in ask", swap(`ask = "What should this change do?"`, `ask = "{{ outputs.answer }}?"`), "step.ask.ask", "outputs-ref-place", "outputs may only be referenced"},
		{"outputs in when", swap(`max_loops = 3`, "max_loops = 3\nwhen = \"{{ outputs.mode == 'fast' }}\""), "step.review.when", "outputs-ref-place", "outputs may only be referenced"},
		{"outputs in for_each", swap(`for_each = "{{ steps.list.outputs.packages }}"`, `for_each = "{{ outputs.packages }}"`), "step.lint.for_each", "outputs-ref-place", "outputs may only be referenced"},
		{"outputs in cwd", swap(`description = "Lists the packages."`, "description = \"Lists the packages.\"\ncwd = \"{{ outputs.packages }}\""), "step.list.cwd", "outputs-ref-place", "outputs may only be referenced"},
		{"outputs in [outputs]", updateFile + "\n[outputs.dir]\ndescription = \"D.\"\nfrom = \"{{ outputs.answer }}\"\n", "outputs.dir.from", "outputs-ref-place", "outputs may only be referenced"},
		{"outputs in a derived input", updateFile + "\n[inputs.derived]\ntag = \"v{{ outputs.answer }}\"\n", "inputs.derived.tag", "outputs-ref-place", "outputs may only be referenced"},
		{"outputs in a request", updateFile + "\n[[step.call]]\nkind = \"api\"\ndescription = \"Calls.\"\nurl = \"https://example.com/{{ outputs.body }}\"\n", "step.call.url", "outputs-ref-place", "outputs may only be referenced"},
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

func TestStateUpdateAppendItemTypes(t *testing.T) {
	file := func(state, out string) string {
		return `[metadata]
spec_version = "1.0.0"
name = "waves"

[state.checked]
description = "What the step checked."
schema = ` + state + `

[[step.check]]
kind = "shell"
description = "Checks a wave."
run = ["./check.sh > $LOOPRAIL_OUTPUTS"]
state_update = { append = [{ checked = "{{ outputs.tickets }}" }] }

[step.check.outputs]
tickets = { description = "What it checked.", schema = ` + out + ` }
`
	}
	const (
		waves = `{ type = "array", items = { type = "array", items = { type = "integer" } } }`
		modes = `{ type = "array", items = { type = "string", enum = ["a", "b"] } }`
		whole = `{ type = "array", items = { type = "integer" } }`
	)
	for _, c := range []struct{ name, state, out, rule, want string }{
		{"integers into a list of arrays", waves, whole, "state-update-type", "each item of outputs.tickets is a whole number, and each item of state checked is an array; they need the same type"},
		{"plain strings into a list of enum strings", modes, `{ type = "array", items = { type = "string" } }`, "state-update-type", "each item of outputs.tickets is a string, and each item of state checked is one of a, b; they need the same type"},
		{"numbers into a list of whole numbers", whole, `{ type = "array", items = { type = "number" } }`, "state-update-type", "each item of outputs.tickets is a number, and each item of state checked is a whole number; they need the same type"},
		{"an enum value the state's items lack", modes, `{ type = "array", items = { type = "string", enum = ["a", "c"] } }`, "state-update-enum", `each item of outputs.tickets may be "c", which is not one of the values of each item of state checked (a, b)`},
		{"arrays of integers", waves, `{ type = "array", items = { type = "array", items = { type = "integer" } } }`, "", ""},
		{"no item type", waves, `{ type = "array" }`, "", ""},
		{"enum strings into enum strings", modes, `{ type = "array", items = { type = "string", enum = ["b"] } }`, "", ""},
		{"integers into a list of numbers", `{ type = "array", items = { type = "number" } }`, whole, "", ""},
	} {
		_, err := parse(t, file(c.state, c.out))
		if c.rule == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		var errs Errors
		if !errors.As(err, &errs) || !hasError(errs, "step.check.state_update.append[0].checked", c.rule) {
			t.Errorf("%s: %v, want %s", c.name, err, c.rule)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestStateUpdateOnALooprailStep(t *testing.T) {
	child := `[metadata]
spec_version = "1.0.0"
name = "child"

[[step.check]]
kind = "shell"
description = "Runs the checks."
run = ["true"]

[step.check.outputs]
failed = {
  description = "What failed.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["name", "report"],
      properties = { name = { type = "string" }, report = { type = "string" } }
    }
  }
}
count = { description = "How many failed.", schema = { type = "integer" } }

[outputs.failures]
description = "What failed."
from = "{{ steps.check.outputs.failed }}"

[outputs.count]
description = "How many failed."
from = "{{ steps.check.outputs.count }}"
`
	parentOf := func(update string) string {
		return `[metadata]
spec_version = "` + Version + `"
name = "parent"

[state.failures]
description = "The checks that failed."
schema = {
  type = "array",
  items = { type = "object", required = ["name"], properties = { name = { type = "string" } } }
}

[state.count]
description = "How many failed."
schema = { type = "integer" }

[[step.child]]
kind = "looprail"
description = "Runs the checks."
looprail = "child.toml"
state_update = ` + update + "\n"
	}
	for _, tt := range []struct {
		name, update, field, rule, msg string
	}{
		{name: "loads", update: `{ set = { failures = "{{ outputs.failures }}", count = "{{ outputs.count }}" }, append = [{ failures = "{{ outputs.failures }}" }] }`},
		{name: "no such output", update: `{ set = { failures = "{{ outputs.nope }}" } }`, field: "step.child.state_update.set.failures", rule: "no-such-output", msg: `step "child" has no output "nope" (it has count, failures)`},
		{name: "another type", update: `{ set = { count = "{{ outputs.failures }}" } }`, field: "step.child.state_update.set.count", rule: "state-update-type", msg: "outputs.failures is an array, and state count is a whole number"},
		{name: "a scalar to items", update: `{ append = [{ failures = "{{ outputs.count }}" }] }`, field: "step.child.state_update.append[0].failures", rule: "state-update-append-items", msg: "outputs.count is a whole number"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{"child.toml": child, "parent.toml": parentOf(tt.update)})
			f, err := loadWithRuns(t, dir, "parent.toml")
			if tt.rule == "" {
				if err != nil {
					t.Fatal(err)
				}
				want := []StateUpdate{
					{Op: StateSet, State: "count", Output: "count", Field: "step.child.state_update.set.count"},
					{Op: StateSet, State: "failures", Output: "failures", Field: "step.child.state_update.set.failures"},
					{Op: StateAppend, State: "failures", Output: "failures", Field: "step.child.state_update.append[0].failures"},
				}
				if got := f.Step("child").Updates; !reflect.DeepEqual(got, want) {
					t.Errorf("updates %+v, want %+v", got, want)
				}
				return
			}
			var errs Errors
			if !errors.As(err, &errs) || !slices.ContainsFunc(errs, func(fe FieldError) bool {
				return fe.Field == tt.field && fe.Rule == tt.rule && strings.Contains(fe.Msg, tt.msg)
			}) {
				t.Errorf("errors:\n%v\nwant %s (%s): %s", err, tt.field, tt.rule, tt.msg)
			}
		})
	}
}

func TestApplyUpdate(t *testing.T) {
	f, err := parse(t, updateFile)
	if err != nil {
		t.Fatal(err)
	}
	one := map[string]any{"file": "a.go", "message": "bad"}
	two := map[string]any{"file": "b.go", "message": "worse", "line": int64(3)}
	tally := f.Step("tally").Updates
	for _, tt := range []struct {
		name     string
		cur      any
		u        StateUpdate
		out      any
		want     any
		errorHas string
	}{
		{name: "set a list", cur: []any{two}, u: tally[0], out: []any{one}, want: []any{one}},
		{name: "append joins a list", cur: []any{one}, u: tally[1], out: []any{two, one}, want: []any{one, two, one}},
		{name: "append an empty list", cur: []any{one}, u: tally[1], out: []any{}, want: []any{one}},
		{name: "append one value", cur: []any{map[string]any{"title": "s"}}, u: StateUpdate{Op: StateAppend, State: "findings", Output: "summary", Field: "f"}, out: map[string]any{"title": "t"}, want: []any{map[string]any{"title": "s"}, map[string]any{"title": "t"}}},
		{name: "set a string", cur: "", u: f.Step("ask").Updates[0], out: "fix it", want: "fix it"},
		{name: "an item the state refuses", cur: []any{}, u: tally[1], out: []any{map[string]any{"file": "a.go"}}, errorHas: "step.tally.state_update.append[0].problems: state problems is an array: [0]: has no message"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := f.ApplyUpdate(tt.cur, tt.u, tt.out)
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
