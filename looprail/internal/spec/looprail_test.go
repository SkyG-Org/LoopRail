package spec

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

const changeTOML = `
[metadata]
spec_version = "1.0.0"
name = "demo-change"
description = "One change, from issue to merge."

[inputs.static]
issue = { description = "The issue.", schema = { type = "integer", minimum = 1 } }
label = {
  description = "The label.",
  schema = { type = "string", enum = ["bug", "chore", "enhancement", "new-feature", "other"] }
}
slug = { description = "The slug.", schema = { type = "string", minLength = 1, maxLength = 40 } }

[inputs.derived]
branch = "{{ inputs.label }}/{{ inputs.issue }}/{{ inputs.slug }}"
worktree = "../demo-{{ inputs.issue }}"
dir = ".looprail/{{ inputs.issue }}"

[limits.agent.claude-agent-acp]
max_parallel = 1

[limits.shell]
max_parallel = 2

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"

[limits.decision-model.typesafe]
max_parallel = 4

[[step.ticket]]
kind = "shell"
description = "Runs ticket."
run = [
  "mkdir -p {{ inputs.dir }}",
  "gh issue view {{ inputs.issue }} --comments --json number,title,body,comments > {{ inputs.dir }}/ticket.json",
]

[[step.worktree]]
kind = "shell"
description = "Runs worktree."
needs = ["ticket"]
run = [
  "git fetch origin",
  "git worktree add --no-track -b {{ inputs.branch }} {{ inputs.worktree }} origin/main",
]

[[step.code]]
kind = "agent"
description = "Runs code."
needs = ["worktree"]
cwd = "{{ inputs.worktree }}"
agent = { name = "opus" }
brief = "briefs/code.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string", minLength = 1, maxLength = 72 } }

[[step.commit]]
kind = "shell"
description = "Runs commit."
needs = ["code"]
cwd = "{{ inputs.worktree }}"
run = [
  "git add -A",
  "git commit -m {{ steps.code.outputs.message }} -m 'Co-Authored-By: looprail'",
]

[[step.checks]]
kind = "shell-gate"
description = "Runs checks."
needs = ["commit"]
cwd = "{{ inputs.worktree }}"
run = ["nix develop -c pre-commit run --hook-stage manual --from-ref origin/main --to-ref HEAD"]
accept_exit = [0]
on_fail = "code"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
needs = ["checks"]
cwd = "{{ inputs.worktree }}"
agent = { name = "sonnet" }
brief = "briefs/review.md"
accept = "no blockers"

[step.review.outputs]
findings = { description = "The findings.", schema = { type = "array" } }

[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
needs = ["review"]
for_each = "{{ steps.review.outputs.findings }}"
state = "{{ each.body }}"

[step.file.questions.disposition]
type = "choice"
instructions = "What happens to this finding?"

[step.file.questions.disposition.criteria]
fix_now = "Wrong behaviour. Fix it in this change."
backlog = "Real, but it can wait. File a GitHub issue."
dismiss = "Not a problem, or already covered."

[[step.backlog]]
kind = "shell"
description = "Runs backlog."
needs = ["file"]
for_each = "{{ steps.file.outputs }}"
when = "{{ each.disposition == 'backlog' }}"
run = ["gh issue create --title {{ each.title }} --body {{ each.body }} --label {{ each.labels }}"]

[[step.fix]]
kind = "agent"
description = "Runs fix."
needs = ["file"]
for_each = "{{ steps.file.outputs }}"
cwd = "{{ inputs.worktree }}"
agent = { name = "opus" }
brief = "briefs/fix.md"
when = "{{ each.disposition == 'fix_now' }}"
on_fail = "review"
max_loops = 3

[[step.unresolved]]
kind = "human"
description = "Runs unresolved."
needs = ["fix"]
when = "{{ steps.fix.loops == 3 && steps.review.accepted == false }}"
ask = "Review still has blockers after three rounds. Continue, or stop?"

[[step.pr]]
kind = "shell"
description = "Runs pr."
needs = ["review"]
run = [
  "git -C {{ inputs.worktree }} push -u origin {{ inputs.branch }}:refs/heads/{{ inputs.branch }}",
  "gh pr create --draft --base main --head {{ inputs.branch }} --title {{ steps.code.outputs.message }} --body-file pr.md",
]

[step.pr.outputs]
url = { description = "The url.", schema = { type = "string" } }

[[step.ci]]
kind = "shell-gate"
description = "Runs ci."
needs = ["pr"]
run = ["gh pr checks {{ steps.pr.outputs.url }} --watch"]
accept_exit = [0]
on_fail = "code"

[[step.merge-approval]]
kind = "human"
description = "Runs merge approval."
needs = ["ci"]
ask = "CI is green and the review found no blockers. Merge {{ steps.pr.outputs.url }}?"

[[step.merge]]
kind = "shell"
description = "Runs merge."
needs = ["merge-approval"]
run = ["gh pr merge {{ steps.pr.outputs.url }} --merge"]

[[step.cleanup]]
kind = "shell"
description = "Runs cleanup."
needs = ["merge"]
run = [
  "git worktree remove {{ inputs.worktree }}",
  "git branch -d {{ inputs.branch }}",
]

[agents.opus]
lifetime = "step"

[[agents.opus.llm]]
provider = "claude"
model = "claude-opus-5-5"

[agents.sonnet]
lifetime = "step"

[[agents.sonnet.llm]]
provider = "claude"
model = "claude-sonnet-5-5"
`

const batchTOML = `
[metadata]
spec_version = "1.0.0"
name = "demo-batch"

[limits.agent.claude-agent-acp]
max_parallel = 3

[limits.agent.codex-acp]
max_parallel = 1

[[step.intake]]
kind = "agent"
description = "Runs intake."
agent = { name = "opus" }
brief = "briefs/intake.md"
failover = "human"

[step.intake.outputs]
groups = { description = "The groups.", schema = { type = "array" } }

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = "looprails/demo-change.toml"
for_each = "{{ steps.intake.outputs.groups }}"
needs = ["intake"]

[[step.run.override]]
match = { label = "needs-evidence" }
agent = { name = "fast" }

[[step.docs]]
kind = "agent"
description = "Runs docs."
needs = ["run"]
agent = { name = "sonnet" }
brief = "briefs/docs.md"

[agents.opus]
lifetime = "step"

[[agents.opus.llm]]
provider = "claude"
model = "claude-opus-5-5"

[agents.sonnet]
lifetime = "step"

[[agents.sonnet.llm]]
provider = "claude"
model = "claude-sonnet-5-5"

[agents.fast]
lifetime = "step"

[[agents.fast.llm]]
provider = "codex"
model = "gpt-5.5"
`

func writeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for _, b := range []string{"code", "review", "fix", "intake", "docs"} {
		files["briefs/"+b+".md"] = "Work on issue {{ inputs.issue }}."
	}
	files["briefs/intake.md"] = "Group the issues."
	files["briefs/docs.md"] = "Update the docs."
	files["briefs/fix.md"] = "Fix {{ each.title }} ({{ each.disposition }}) in {{ inputs.worktree }}."
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func parse(t *testing.T, text string) (*File, error) {
	t.Helper()
	dir := writeDir(t, map[string]string{})
	return Parse([]byte(text), Source{Path: "test.toml", Dir: dir})
}

func names(f *File) []string {
	var out []string
	for _, s := range f.Steps {
		out = append(out, s.Name)
	}
	return out
}

func TestExamplesLoad(t *testing.T) {
	f, err := parse(t, changeTOML)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ticket", "worktree", "code", "commit", "checks", "review", "file", "backlog", "fix", "unresolved", "pr", "ci", "merge-approval", "merge", "cleanup"}
	if got := names(f); !reflect.DeepEqual(got, want) {
		t.Errorf("steps %v, want %v", got, want)
	}
	if got := []string{f.Static[0].Name, f.Static[1].Name, f.Static[2].Name}; !reflect.DeepEqual(got, []string{"issue", "label", "slug"}) {
		t.Errorf("static order %v", got)
	}
	wantLimits := map[string]int{"agent.claude-agent-acp": 1, "shell": 2, "decision-model.typesafe": 4}
	if !reflect.DeepEqual(f.Limits, wantLimits) {
		t.Errorf("limits %v", f.Limits)
	}
	if d := f.Step("file").Out["disposition"]; !reflect.DeepEqual(d.Schema.Table(), map[string]any{"type": "string", "enum": []any{"backlog", "dismiss", "fix_now"}}) {
		t.Errorf("disposition decl %+v", d)
	}
	if got := f.Step("code").Outputs["message"]; got.Schema.Table()["maxLength"] != int64(72) {
		t.Errorf("code outputs %+v", got)
	}

	b, err := parse(t, batchTOML)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(b); !reflect.DeepEqual(got, []string{"intake", "run", "docs"}) {
		t.Errorf("batch nodes %v", got)
	}
	if r := b.Step("run"); r.Kind != KindLooprail || r.Looprail != "looprails/demo-change.toml" || r.Override[0].Agent.Name != "fast" {
		t.Errorf("looprail step %+v", r)
	}
}

// toJSON turns TOML into the JSON form, where step is an object of name to
// step.
func toJSON(t *testing.T, text string) []byte {
	t.Helper()
	var m map[string]any
	if _, err := toml.Decode(text, &m); err != nil {
		t.Fatal(err)
	}
	if steps, ok := m["step"].(map[string]any); ok {
		for k, v := range steps {
			steps[k] = v.([]map[string]any)[0]
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestJSONMatchesTOML(t *testing.T) {
	dir := writeDir(t, map[string]string{})
	fromTOML, err := Parse([]byte(changeTOML), Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	data := toJSON(t, changeTOML)
	fromJSON, err := Parse(data, Source{Dir: dir, JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	if !LooksLikeJSON(data) || LooksLikeJSON([]byte(changeTOML)) {
		t.Error("LooksLikeJSON is wrong")
	}
	for _, s := range fromTOML.Steps {
		j := fromJSON.Step(s.Name)
		if j == nil {
			t.Fatalf("JSON has no step %s", s.Name)
		}
		if !reflect.DeepEqual(s.Run, j.Run) || !reflect.DeepEqual(s.Needs, j.Needs) || !reflect.DeepEqual(s.Out, j.Out) || s.Kind != j.Kind {
			t.Errorf("step %s differs:\n%+v\n%+v", s.Name, s, j)
		}
	}
	if !reflect.DeepEqual(fromTOML.Limits, fromJSON.Limits) || !reflect.DeepEqual(fromTOML.Static, fromJSON.Static) {
		t.Errorf("limits or inputs differ")
	}

	bad := strings.Replace(string(data), `"max_loops":3`, `"max_loops":"3"`, 1)
	_, err = Parse([]byte(bad), Source{Dir: dir, JSON: true})
	if err == nil || !strings.Contains(err.Error(), "step.fix.max_loops") {
		t.Errorf("JSON type error %v", err)
	}
	_, err = Parse([]byte(`{"metadata":{"spec_version":"1.0.0","name":"x"},"step":{"a":{"kind":"shell","description":"Runs a.","run":["true"],"bogus":1}}}`), Source{JSON: true})
	if err == nil || !strings.Contains(err.Error(), "step.a.bogus: unknown field") {
		t.Errorf("JSON unknown field %v", err)
	}
	_, err = Parse([]byte(`{"metadata":{"spec_version":"1.0.0","name":null}}`), Source{JSON: true})
	if err == nil || !strings.Contains(err.Error(), "metadata.name: null") {
		t.Errorf("JSON null %v", err)
	}
}

func TestJSONStepAsTOMLDecodesIt(t *testing.T) {
	var m map[string]any
	if _, err := toml.Decode(changeTOML, &m); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data, Source{Dir: writeDir(t, map[string]string{}), JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	if f.Step("code") == nil {
		t.Error("the step code is missing")
	}
	for _, step := range []string{`[]`, `[{"kind":"shell","description":"Runs a.","run":["true"]},{"kind":"shell","description":"Runs a.","run":["true"]}]`, `"shell"`} {
		_, err := Parse([]byte(`{"metadata":{"spec_version":"1.0.0","name":"x"},"step":{"a":`+step+`}}`), Source{JSON: true})
		if err == nil || !strings.Contains(err.Error(), "step.a: must be an object, or a list holding one object") {
			t.Errorf("%s: %v", step, err)
		}
	}
}

func TestEmptyListsJSON(t *testing.T) {
	tests := []struct{ name, step, want string }{
		{"shell with empty run", `{"kind":"shell","description":"Runs a.","run":[]}`, "step.a.run: is empty"},
		{"gate with empty run", `{"kind":"shell-gate","description":"Runs a.","run":[],"accept_exit":[0]}`, "step.a.run: is empty"},
		{"gate with empty accept_exit", `{"kind":"shell-gate","description":"Runs a.","run":["true"],"accept_exit":[]}`, "step.a.accept_exit: is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(`{"metadata":{"spec_version":"1.0.0","name":"x"},"step":{"a":`+tt.step+`}}`), Source{JSON: true})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want %q, got %v", tt.want, err)
			}
		})
	}
}

func TestWholeFloats(t *testing.T) {
	const shell = `"kind":"shell","description":"Runs a.","run":["true"]`
	doc := func(step, extra string) []byte {
		return []byte(`{"metadata":{"spec_version":"1.0.0","name":"x"},"inputs":{"static":{"s":{"description":"A string.","schema":{"type":"string","minLength":1.0,"maxLength":3.0}}}},"step":{"a":{` + step + `}}` + extra + `}`)
	}
	f, err := Parse(doc(shell+`,"on_fail":"a","max_loops":2.0`, `,"limits":{"shell":{"max_parallel":4.0}}`), Source{JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	s := f.Static[0]
	_, short := s.Schema.Check("")
	_, long := s.Schema.Check("abcd")
	_, fits := s.Schema.Check("abc")
	if *f.Step("a").MaxLoops != 2 || f.Limits["shell"] != 4 || short == nil || long == nil || fits != nil {
		t.Errorf("max_loops %d, limits %v, minLength 1 and maxLength 3 check %v, %v, %v", *f.Step("a").MaxLoops, f.Limits, short, long, fits)
	}
	g, err := Parse(doc(`"kind":"shell-gate","description":"Runs a.","run":["true"],"accept_exit":[0,1.0]`, ""), Source{JSON: true})
	if err != nil || !slices.Equal(g.Step("a").AcceptExit, []Int{0, 1}) {
		t.Errorf("accept_exit: %v %v", g, err)
	}
	for _, tt := range []struct{ name, step, extra, want string }{
		{"max_loops", shell + `,"on_fail":"a","max_loops":2.5`, "", "step.a.max_loops: 2.5 is not a whole number"},
		{"max_loops string", shell + `,"on_fail":"a","max_loops":"2"`, "", `step.a.max_loops: "2" is not a whole number`},
		{"accept_exit", `"kind":"shell-gate","description":"Runs a.","run":["true"],"accept_exit":[0,1.5]`, "", "step.a.accept_exit: 1.5 is not a whole number"},
		{"max_parallel", shell, `,"limits":{"shell":{"max_parallel":2.5}}`, "limits.shell.max_parallel: 2.5 is not a whole number"},
		{"output maxLength", shell + `,"outputs":{"o":{"description":"O.","schema":{"type":"string","maxLength":2.5}}}`, "", "step.a.outputs.o.schema.maxLength: maxLength must be a whole number of 0 or more"},
		{"huge", shell + `,"on_fail":"a","max_loops":1e300`, "", "step.a.max_loops: 1e+300 is not a whole number"},
	} {
		_, err := Parse(doc(tt.step, tt.extra), Source{JSON: true})
		if err == nil || err.Error() != tt.want {
			t.Errorf("%s: want %q, got %v", tt.name, tt.want, err)
		}
	}
	for _, v := range []string{"nan", "inf", "-inf"} {
		_, err := Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\non_fail = \"a\"\nmax_loops = "+v+"\n"), Source{})
		if err == nil || !strings.Contains(err.Error(), "step.a.max_loops: ") || !strings.Contains(err.Error(), "is not a whole number") {
			t.Errorf("max_loops = %s: got %v", v, err)
		}
		var errs Errors
		if errors.As(err, &errs) && (len(errs) != 1 || errs[0].Rule != "whole-number") {
			t.Errorf("max_loops = %s: rules %v, want whole-number", v, errs)
		}
	}
	z, err := Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n[[step.a]]\nkind = \"shell-gate\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\naccept_exit = [-0.0]\n"), Source{})
	if err != nil || !slices.Equal(z.Step("a").AcceptExit, []Int{0}) {
		t.Errorf("accept_exit = [-0.0]: %v %v", z, err)
	}
}

const base = `
[metadata]
spec_version = "1.0.0"
name = "t"

[inputs.static]
n = { description = "The n.", schema = { type = "integer", minimum = 1, maximum = 9 } }
mode = { description = "The mode.", schema = { type = "string", enum = ["a", "b"] }, default = "a" }

[inputs.derived]
dir = "d-{{ inputs.n }}"

[[step.one]]
kind = "shell"
description = "Runs one."
run = ["true"]

[step.one.outputs]
list = { description = "The list.", schema = { type = "array" } }
word = { description = "The word.", schema = { type = "string" } }

[[step.pick]]
kind = "decision-model"
description = "Runs pick."
decision-model = { name = "triage" }
needs = ["one"]
state = "s"

[step.pick.questions.q]
type = "choice"

[step.pick.questions.q.criteria]
yes = "y"
no = "n"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"
`

func TestValidation(t *testing.T) {
	tests := []struct {
		name, extra, field, msg string
		replace                 [2]string
	}{
		{name: "step without description", replace: [2]string{`description = "Runs one."`, ""}, field: "step.one.description", msg: "is required"},
		{name: "blank step description", replace: [2]string{`description = "Runs one."`, `description = " "`}, field: "step.one.description", msg: "is required"},
		{name: "input without description", replace: [2]string{`description = "The n.", `, ""}, field: "inputs.static.n.description", msg: "is required"},
		{name: "output without description", replace: [2]string{`word = { description = "The word.", `, `word = { `}, field: "step.one.outputs.word.description", msg: "is required"},
		{name: "missing name", replace: [2]string{`name = "t"`, ""}, field: "metadata.name", msg: "is required"},
		{name: "field of another kind", extra: "\n[step.one.agent]\ncommand=[\"x\"]\n", field: "step.one.agent", msg: "a shell step has no agent"},
		{name: "unknown field", replace: [2]string{`kind = "shell"`, "kind = \"shell\"\nbogus = 1"}, field: "step.one.bogus", msg: "unknown field"},
		{name: "bad kind", replace: [2]string{`kind = "shell"`, `kind = "shel"`}, field: "step.one.kind", msg: `"shel" is not a kind`},
		{name: "two steps share a name", extra: "[[step.one]]\nkind = \"shell\"\ndescription = \"Runs one.\"\nrun = [\"true\"]\n", field: "step.one", msg: "two steps share the name"},
		{name: "static and derived share a name", replace: [2]string{`dir = "d-`, `n = "d-`}, field: "inputs.derived.n", msg: "share the name"},
		{name: "derived references derived", extra: "", replace: [2]string{`dir = "d-{{ inputs.n }}"`, "dir = \"x\"\ndir2 = \"{{ inputs.dir }}\""}, field: "inputs.derived.dir2", msg: "may only reference a static input"},
		{name: "derived references step", replace: [2]string{`dir = "d-{{ inputs.n }}"`, `dir = "{{ steps.one.status }}"`}, field: "inputs.derived.dir", msg: "may only reference a static input"},
		{name: "enum without values", replace: [2]string{`enum = ["a", "b"] }, default = "a"`, `enum = [] }`}, field: "inputs.static.mode.schema.enum", msg: "an enum needs at least one value"},
		{name: "values removed", replace: [2]string{`maximum = 9 } }`, `maximum = 9 }, values = ["1"] }`}, field: "inputs.static.n.values", msg: "values is no longer a field; spec 1.0.0 moved it into schema (LRP-0031), as the migration guide to 1.0.0 says"},
		{name: "maxLength on integer", replace: [2]string{`minimum = 1, maximum = 9`, `maxLength = 3`}, field: "inputs.static.n.schema.maxLength", msg: "maxLength applies to a string, and this schema's type is integer"},
		{name: "minimum on string", replace: [2]string{`word = { description = "The word.", schema = { type = "string"`, `word = { description = "The word.", schema = { type = "string", minimum = 1`}, field: "step.one.outputs.word.schema.minimum", msg: "minimum applies to a number, and this schema's type is string"},
		{name: "minimum exceeds maximum", replace: [2]string{`minimum = 1, maximum = 9`, `minimum = 10, maximum = 9`}, field: "inputs.static.n.schema.minimum", msg: "minimum 10 exceeds maximum 9"},
		{name: "minLength exceeds maxLength", replace: [2]string{`word = { description = "The word.", schema = { type = "string"`, `word = { description = "The word.", schema = { type = "string", minLength = 5, maxLength = 2`}, field: "step.one.outputs.word.schema.minLength", msg: "minLength 5 exceeds maxLength 2"},
		{name: "bad default", replace: [2]string{`default = "a"`, `default = "c"`}, field: "inputs.static.mode.default", msg: `"c" is not one of "a", "b"`},
		{name: "default out of bounds", replace: [2]string{`maximum = 9 } }`, `maximum = 9 }, default = 10 }`}, field: "inputs.static.n.default", msg: "10 is above maximum 9"},
		{name: "an old type name", replace: [2]string{`type = "integer", minimum`, `type = "int", minimum`}, field: "inputs.static.n.schema.type", msg: `"int" is not a JSON Schema type; use integer`},
		{name: "schema required", replace: [2]string{`schema = { type = "integer", minimum = 1, maximum = 9 }`, ``}, field: "inputs.static.n.schema", msg: `is required; declare the value as a JSON Schema, such as schema = { type = "string" }`},
		{name: "schema not a table", replace: [2]string{`schema = { type = "integer", minimum = 1, maximum = 9 }`, `schema = "integer"`}, field: "inputs.static.n.schema", msg: "must be a table holding a JSON Schema"},
		{name: "output schema required", replace: [2]string{`word = { description = "The word.", schema = { type = "string" } }`, `word = { description = "The word." }`}, field: "step.one.outputs.word.schema", msg: "is required; declare the value as a JSON Schema"},
		{name: "a schema keyword with a bad value", replace: [2]string{`minimum = 1, maximum = 9`, `minLength = -1`}, field: "inputs.static.n.schema.minLength", msg: "minLength must be a whole number of 0 or more"},
		{name: "a misspelt keyword", replace: [2]string{`minimum = 1, maximum = 9`, `minmum = 1`}, field: "inputs.static.n.schema.minmum", msg: `"minmum" is not a JSON Schema keyword`},
		{name: "a banned keyword", replace: [2]string{`minimum = 1, maximum = 9`, `"$ref" = "#/x"`}, field: "inputs.static.n.schema.$ref", msg: `"$ref" is not allowed in a looprail schema`},
		{name: "a bad pattern", replace: [2]string{`word = { description = "The word.", schema = { type = "string"`, `word = { description = "The word.", schema = { type = "string", pattern = "("`}, field: "step.one.outputs.word.schema.pattern", msg: `"(" is not a regular expression looprail reads`},
		{name: "the old key type", replace: [2]string{`n = { description = "The n.", `, `n = { type = "int", description = "The n.", `}, field: "inputs.static.n.type", msg: "type is no longer a field; spec 1.0.0 moved it into schema (LRP-0031), as the migration guide to 1.0.0 says"},
		{name: "the old key min", replace: [2]string{`n = { description = "The n.", `, `n = { min = 1, description = "The n.", `}, field: "inputs.static.n.min", msg: "min is no longer a field"},
		{name: "the old key max", replace: [2]string{`n = { description = "The n.", `, `n = { max = 1, description = "The n.", `}, field: "inputs.static.n.max", msg: "max is no longer a field"},
		{name: "the old key min_length", replace: [2]string{`n = { description = "The n.", `, `n = { min_length = 1, description = "The n.", `}, field: "inputs.static.n.min_length", msg: "min_length is no longer a field"},
		{name: "the old key max_length", replace: [2]string{`n = { description = "The n.", `, `n = { max_length = 1, description = "The n.", `}, field: "inputs.static.n.max_length", msg: "max_length is no longer a field"},
		{name: "the old key items", replace: [2]string{`n = { description = "The n.", `, `n = { items = { x = { type = "string" } }, description = "The n.", `}, field: "inputs.static.n.items", msg: "items is no longer a field"},
		{name: "output default", replace: [2]string{`word = { description = "The word.", schema = { type = "string" } }`, `word = { description = "The word.", schema = { type = "string" }, default = "x" }`}, field: "step.one.outputs.word.default", msg: "an output has no default"},
		{name: "unresolved input", extra: step("two", `run = ["echo {{ inputs.nope }}"]`), field: "step.two.run[0]", msg: `no input is named "nope"`},
		{name: "unknown namespace", extra: step("two", `run = ["echo {{ nope.x }}"]`), field: "step.two.run[0]", msg: "not a namespace"},
		{name: "unknown step", extra: step("two", `run = ["echo {{ steps.nope.status }}"]`), field: "step.two.run[0]", msg: `no step is named "nope"`},
		{name: "unreachable step", extra: step("two", `run = ["echo {{ steps.one.outputs.word }}"]`), field: "step.two.run[0]", msg: "not reachable through needs"},
		{name: "unknown output", extra: step("two", "needs = [\"one\"]\nrun = [\"echo {{ steps.one.outputs.nope }}\"]"), field: "step.two.run[0]", msg: `has no output "nope"`},
		{name: "bad step field", extra: step("two", "needs = [\"one\"]\nrun = [\"echo {{ steps.one.nope }}\"]"), field: "step.two.run[0]", msg: "not a step field"},
		{name: "reference in single quotes", extra: step("two", "run = [\"true\", \"echo '{{ inputs.n }}'\"]"), field: "step.two.run[1]", msg: "inside quotes"},
		{name: "reference in double quotes", extra: step("two", `run = ["echo \"n={{ inputs.n }}\""]`), field: "step.two.run[0]", msg: "inside quotes"},
		{name: "reference after a dollar", extra: step("two", `run = ["echo ${{ inputs.n }}"]`), field: "step.two.run[0]", msg: "follows a $"},
		{name: "each without for_each", extra: step("two", `run = ["echo {{ each.x }}"]`), field: "step.two.run[0]", msg: "each is only valid in a step with for_each"},
		{name: "for_each not a list", extra: step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.word }}\"\nrun = [\"true\"]"), field: "step.two.for_each", msg: "is not an array"},
		{name: "for_each not a reference", extra: step("two", "for_each = \"x {{ inputs.n }}\"\nrun = [\"true\"]"), field: "step.two.for_each", msg: "must be one reference"},
		{name: "for_each output path", extra: step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nrun = [\"true\"]") + step("three", "needs = [\"two\"]\nrun = [\"echo {{ steps.two.outputs.x }}\"]"), field: "step.three.run[0]", msg: "its outputs are a list of entries"},
		{name: "choice compared with unknown value", extra: step("two", "needs = [\"pick\"]\nwhen = \"{{ steps.pick.outputs.q == 'maybe' }}\"\nrun = [\"true\"]"), field: "step.two.when", msg: `"maybe" is not one of the values of steps.pick.outputs.q (no, yes)`},
		{name: "enum input compared with unknown value", extra: step("two", "when = \"{{ inputs.mode != 'c' }}\"\nrun = [\"true\"]"), field: "step.two.when", msg: `"c" is not one of the values of inputs.mode`},
		{name: "status compared with unknown value", extra: step("two", "needs = [\"one\"]\nwhen = \"{{ steps.one.status == 'done' }}\"\nrun = [\"true\"]"), field: "step.two.when", msg: `"done" is not one of the values`},
		{name: "when compares types", extra: step("two", "when = \"{{ inputs.n == 'x' }}\"\nrun = [\"true\"]"), field: "step.two.when", msg: "compares a number with a string"},
		{name: "when not bool", extra: step("two", "when = \"{{ inputs.mode }}\"\nrun = [\"true\"]"), field: "step.two.when", msg: "is not a true or false expression"},
		{name: "when operand not bool", extra: step("two", "when = \"{{ inputs.n && true }}\"\nrun = [\"true\"]"), field: "step.two.when", msg: "&& needs true or false, not a number"},
		{name: "when without braces", extra: step("two", "when = \"true\"\nrun = [\"true\"]"), field: "step.two.when", msg: "must be one {{ }}"},
		{name: "on_fail unknown", extra: step("two", "needs = [\"one\"]\non_fail = \"nope\"\nrun = [\"true\"]"), field: "step.two.on_fail", msg: `no step is named "nope"`},
		{name: "on_fail not upstream", extra: step("two", "on_fail = \"one\"\nrun = [\"true\"]"), field: "step.two.on_fail", msg: "neither upstream nor downstream"},
		{name: "on_fail ahead from a shell step", extra: step("two", "needs = [\"one\"]\nrun = [\"true\"]") + step("three", "needs = [\"two\"]\nrun = [\"true\"]"), replace: [2]string{"run = [\"true\"]\n\n[step.one.outputs]", "run = [\"true\"]\non_fail = \"three\"\n\n[step.one.outputs]"}, field: "step.one.on_fail", msg: "only a gate without for_each"},
		{name: "max_loops without on_fail", extra: step("two", "max_loops = 2\nrun = [\"true\"]"), field: "step.two.max_loops", msg: "has no on_fail"},
		{name: "max_loops below 1", extra: step("two", "needs = [\"one\"]\non_fail = \"one\"\nmax_loops = 0\nrun = [\"true\"]"), field: "step.two.max_loops", msg: "0 is below 1"},
		{name: "needs unknown", extra: step("two", "needs = [\"nope\"]\nrun = [\"true\"]"), field: "step.two.needs[0]", msg: `no step is named "nope"`},
		{name: "needs itself", extra: step("two", "needs = [\"two\"]\nrun = [\"true\"]"), field: "step.two.needs[0]", msg: "cannot need itself"},
		{name: "needs cycle", extra: step("two", "needs = [\"three\"]\nrun = [\"true\"]") + step("three", "needs = [\"two\"]\nrun = [\"true\"]"), field: "step.two.needs", msg: "cycle"},
		{name: "shell without run", replace: [2]string{"run = [\"true\"]\n\n[step.one.outputs]", "\n[step.one.outputs]"}, field: "step.one.run", msg: "a shell step needs run"},
		{name: "gate without accept_exit", extra: step("two", "kind = \"shell-gate\"\nrun = [\"true\"]", true), field: "step.two.accept_exit", msg: "needs accept_exit"},
		{name: "shell with empty run", extra: step("two", "run = []"), field: "step.two.run", msg: "is empty"},
		{name: "gate with empty run", extra: step("two", "kind = \"shell-gate\"\nrun = []\naccept_exit = [0]", true), field: "step.two.run", msg: "is empty"},
		{name: "gate with empty accept_exit", extra: step("two", "kind = \"shell-gate\"\nrun = [\"true\"]\naccept_exit = []", true), field: "step.two.accept_exit", msg: "is empty"},
		{name: "accept_exit on shell", extra: step("two", "accept_exit = [0]\nrun = [\"true\"]"), field: "step.two.accept_exit", msg: "a shell step has no accept_exit"},
		{name: "human without ask", extra: step("two", "kind = \"human\"", true), field: "step.two.ask", msg: "a human step needs ask"},
		{name: "human with outputs", extra: step("two", "kind = \"human\"\nask = \"?\"\noutputs = { x = { description = \"The x.\", schema = { type = \"string\" } } }", true), field: "step.two.outputs", msg: "a human step has no outputs"},
		{name: "agent without a name", extra: step("two", "kind = \"agent\"\nbrief = \"briefs/code.md\"\nagent = {}", true), field: "step.two.agent.name", msg: "is required; an agent is { name = \"<agent>\" }"},
		{name: "agent with a model and no name", extra: step("two", "kind = \"agent\"\nbrief = \"briefs/code.md\"\nagent = { model = \"o3\" }", true), field: "step.two.agent.model", msg: "model is no longer a field; spec 1.0.0 removed inline agents (LRP-0031); name a named agent, as the migration guide to 1.0.0 says"},
		{name: "agent without brief", extra: step("two", "kind = \"agent\"\nagent = { name = \"a\" }", true) + agentA, field: "step.two.brief", msg: "needs brief"},
		{name: "brief missing", extra: step("two", "kind = \"agent\"\nbrief = \"briefs/nope.md\"\nagent = { name = \"a\" }", true) + agentA, field: "step.two.brief", msg: "no such file"},
		{name: "brief with bad reference", extra: step("two", "kind = \"agent\"\nbrief = \"briefs/fix.md\"\nagent = { name = \"a\" }", true) + agentA, field: "step.two.brief", msg: "each is only valid"},
		{name: "gate without accept", extra: step("two", "kind = \"agent-gate\"\nbrief = \"briefs/code.md\"\nagent = { name = \"a\" }", true) + agentA, field: "step.two.accept", msg: "needs accept"},
		{name: "gate declares verdict", extra: step("two", "kind = \"agent-gate\"\naccept = \"ok\"\nbrief = \"briefs/code.md\"\nagent = { name = \"a\" }\noutputs = { verdict = { description = \"The verdict.\", schema = { type = \"string\" } } }", true) + agentA, field: "step.two.outputs.verdict", msg: "the gate's own output"},
		{name: "accept on agent", extra: step("two", "kind = \"agent\"\naccept = \"ok\"\nbrief = \"briefs/code.md\"\nagent = { name = \"a\" }", true) + agentA, field: "step.two.accept", msg: "an agent step has no accept"},
		{name: "failover unknown", extra: step("two", "failover = \"nobody\"\nrun = [\"true\"]"), field: "step.two.failover", msg: "not a failover"},
		{name: "failover agent on shell", extra: step("two", "failover = \"agent\"\nrun = [\"true\"]"), field: "step.two.failover", msg: "only an agent or agent-gate step"},
		{name: "bad provider", replace: [2]string{`provider = "typesafe"`, `provider = "nope"`}, field: "decision-models.triage.llm[0].provider", msg: `"nope" is not a provider`},
		{name: "bad question type", replace: [2]string{`type = "choice"`, `type = "maybe"`}, field: "step.pick.questions.q.type", msg: "not a question type"},
		{name: "choice without criteria", replace: [2]string{"[step.pick.questions.q.criteria]\nyes = \"y\"\nno = \"n\"", ""}, field: "step.pick.questions.q.criteria", msg: "a choice needs criteria"},
		{name: "criteria on score", replace: [2]string{`type = "choice"`, `type = "score"`}, field: "step.pick.questions.q.criteria", msg: "only a choice has criteria"},
		{name: "decision-model with outputs", replace: [2]string{`state = "s"`, "state = \"s\"\noutputs = { x = { description = \"The x.\", schema = { type = \"string\" } } }"}, field: "step.pick.outputs", msg: "has no outputs"},
		{name: "human describes answer", extra: step("two", "kind = \"human\"\nask = \"?\"\noutputs = { answer = { description = \"The answer.\", schema = { type = \"string\" } } }", true), field: "step.two.outputs", msg: "a human step has no outputs"},
		{name: "gate describes verdict", extra: step("two", "kind = \"agent-gate\"\naccept = \"ok\"\nbrief = \"briefs/code.md\"\nagent = { name = \"a\" }\noutputs = { verdict = { description = \"The verdict.\", schema = { type = \"boolean\" } } }", true) + agentA, field: "step.two.outputs.verdict", msg: "the gate's own output"},
		{name: "question with description", replace: [2]string{`type = "choice"`, "type = \"choice\"\ndescription = \"The question.\""}, field: "step.pick.questions.q.description", msg: "unknown field"},
		{name: "limit without max_parallel", extra: "[limits.shell]\n", field: "limits.shell.max_parallel", msg: "is required"},
		{name: "limit below 1", extra: "[limits.agent.x]\nmax_parallel = 0\n", field: "limits.agent.x.max_parallel", msg: "0 is below 1"},
		{name: "limit bad provider", extra: "[limits.decision-model.nope]\nmax_parallel = 1\n", field: "limits.decision-model.nope", msg: "not a provider"},
		{name: "run without looprail", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nneeds = [\"one\"]\n", field: "step.run.looprail", msg: "a looprail step needs looprail"},
		{name: "run needs unknown", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\nneeds = [\"nope\"]\n", field: "step.run.needs[0]", msg: `no step is named "nope"`},
		{name: "run for_each not a list", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\nneeds = [\"one\"]\nfor_each = \"{{ steps.one.outputs.word }}\"\n", field: "step.run.for_each", msg: "is not an array"},
		{name: "override adds a step", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\n[[step.run.override]]\nmatch = { a = \"b\" }\nagent = { name = \"a\" }\n[step.run.override.step.extra]\nkind = \"shell\"\n" + agentA, field: "step.run.override.step", msg: "cannot add, remove or reorder a step"},
		{name: "override reorders", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\n[[step.run.override]]\nmatch = { a = \"b\" }\nneeds = [\"x\"]\n", field: "step.run.override.needs", msg: "cannot add, remove or reorder a step"},
		{name: "override without agent", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\n[[step.run.override]]\nmatch = { a = \"b\" }\n", field: "step.run.override[0].agent", msg: "is required"},
		{name: "override without match", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\n[[step.run.override]]\nagent = { name = \"a\" }\n" + agentA, field: "step.run.override[0].match", msg: "is required"},
		{name: "a top-level run", replace: [2]string{"[metadata]", "run = \"w.toml\"\n\n[metadata]"}, field: "run", msg: "unknown field"},
		{name: "looprail step with when", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\nwhen = \"{{ inputs.n == 1 }}\"\n", field: "step.run.when", msg: "a looprail step has no when"},
		{name: "looprail step with outputs", extra: "[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = \"w.toml\"\n[step.run.outputs]\nx = { description = \"The x.\", schema = { type = \"string\" } }\n", field: "step.run.outputs", msg: "a looprail step has no outputs"},
		{name: "step name with brace", extra: step(`"a{b"`, `run = ["true"]`), field: `step."a{b"`, msg: "must not be empty"},
		{name: "max_loops not whole", extra: step("two", "needs = [\"one\"]\non_fail = \"one\"\nmax_loops = 2.5\nrun = [\"true\"]"), field: "step.two.max_loops", msg: "line 46: 2.5 is not a whole number"},
		{name: "accept_exit not whole", extra: step("two", "kind = \"shell-gate\"\nrun = [\"true\"]\naccept_exit = [0, 1.5]", true), field: "step.two.accept_exit", msg: "1.5 is not a whole number"},
		{name: "max_parallel not whole", extra: "[limits.shell]\nmax_parallel = 2.5\n", field: "limits.shell.max_parallel", msg: "2.5 is not a whole number"},
		{name: "minLength not whole", extra: step("two", "run = [\"true\"]\noutputs = { x = { description = \"The x.\", schema = { type = \"string\", minLength = 0.5 } } }"), field: "step.two.outputs.x.schema.minLength", msg: "minLength must be a whole number of 0 or more"},
		{name: "toml type error", replace: [2]string{`run = ["true"]`, `run = "true"`}, field: "step.one.run", msg: "is a string, but must be a list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := base
			if tt.replace[0] != "" {
				if !strings.Contains(text, tt.replace[0]) {
					t.Fatalf("base has no %q", tt.replace[0])
				}
				text = strings.Replace(text, tt.replace[0], tt.replace[1], 1)
			}
			_, err := parse(t, text+"\n"+tt.extra)
			if err == nil {
				t.Fatal("the file loaded")
			}
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("the error is not a list of field errors: %v", err)
			}
			for _, fe := range errs {
				if fe.Field == tt.field && strings.Contains(fe.Msg, tt.msg) {
					if fe.Rule == "" {
						t.Errorf("%v names no rule", fe)
					}
					return
				}
			}
			t.Errorf("error does not name %s with %q:\n%v", tt.field, tt.msg, err)
		})
	}
}

// step writes a step table. With own set the body carries its own kind.
// agentA is the named agent the steps of the cases above use.
const agentA = "\n[agents.a]\nlifetime = \"step\"\n\n[[agents.a.llm]]\nprovider = \"claude\"\n"

func step(name, body string, own ...bool) string {
	kind := "kind = \"shell\"\n"
	if len(own) > 0 {
		kind = ""
	}
	return "\n[[step." + name + "]]\n" + kind + "description = \"Runs it.\"\n" + body + "\n"
}

func TestBaseLoads(t *testing.T) {
	if _, err := parse(t, base); err != nil {
		t.Fatal(err)
	}
	extra := step("loop", "needs = [\"pick\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nrun = [\"true\"]") +
		step("after", "needs = [\"loop\"]\nfor_each = \"{{ steps.loop.outputs }}\"\nwhen = \"{{ each.x == 1 && !(steps.pick.outputs.q == 'yes') }}\"\nrun = [\"echo {{ each.x }} {{ steps.one.outputs.word }}\"]") +
		step(`"needs work"`, "needs = [\"after\"]\nrun = [\"echo {{ steps.after.loops }}\"]\non_fail = \"one\"") +
		step("last", "needs = [\"needs work\"]\nkind = \"human\"\nask = \"{{ steps.\\\"needs work\\\".status }}\"", true)
	f, err := parse(t, base+extra)
	if err != nil {
		t.Fatal(err)
	}
	if f.Step("after").ForEachRef == nil || f.Step("after").WhenExpr == nil {
		t.Error("for_each or when not parsed")
	}
}

func TestAheadGateNeedsMaxLoops(t *testing.T) {
	gate := func(loops string) string {
		return base + step("gate", "kind = \"shell-gate\"\nneeds = [\"one\"]\nrun = [\"true\"]\naccept_exit = [0]\non_fail = \"fix\""+loops, true) +
			step("fix", "needs = [\"gate\"]\nrun = [\"true\"]")
	}
	want := "step.gate.max_loops: must be set"
	_, err := parse(t, gate(""))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("TOML: %v", err)
	}
	_, err = Parse(toJSON(t, gate("")), Source{Dir: writeDir(t, map[string]string{}), JSON: true})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("JSON: %v", err)
	}
	f, err := parse(t, gate("\nmax_loops = 2"))
	if err != nil {
		t.Fatal(err)
	}
	if g := f.Step("gate"); !g.Ahead || *g.MaxLoops != 2 {
		t.Errorf("gate %+v", g)
	}

	f, err = parse(t, base+step("check", "needs = [\"one\"]\nrun = [\"true\"]\non_fail = \"one\""))
	if err != nil {
		t.Fatal(err)
	}
	if c := f.Step("check"); c.Ahead || c.MaxLoops != nil {
		t.Errorf("upstream on_fail %+v", c)
	}
}

func TestChoiceThroughEach(t *testing.T) {
	_, err := parse(t, strings.Replace(changeTOML, "each.disposition == 'backlog'", "each.disposition == 'later'", 1))
	if err == nil || !strings.Contains(err.Error(), `step.backlog.when: "later" is not one of the values of each.disposition`) {
		t.Errorf("got %v", err)
	}
}

func TestCheckInputs(t *testing.T) {
	f, err := parse(t, changeTOML)
	if err != nil {
		t.Fatal(err)
	}
	vals, errs := f.CheckInputs(map[string]any{"issue": json.Number("1234"), "label": "bug", "slug": "canvas"})
	if len(errs) != 0 || vals["issue"] != int64(1234) {
		t.Fatalf("%v %v", vals, errs)
	}
	_, errs = f.CheckInputs(map[string]any{"issue": json.Number("0"), "label": "nope", "slug": strings.Repeat("x", 41), "extra": 1})
	want := []string{
		"issue: 0 is below minimum 1",
		"label: \"nope\" is not one of \"bug\", \"chore\", \"enhancement\", \"new-feature\", \"other\"",
		"slug: \"" + strings.Repeat("x", 41) + "\" is 41 characters, above maxLength 40",
		"extra: is not an input of this looprail",
	}
	var got []string
	for _, e := range errs {
		got = append(got, e.Error())
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	_, errs = f.CheckInputs(map[string]any{"issue": 1.5, "label": "bug"})
	if len(errs) != 2 || errs[0].Field != "issue" || !errs[1].Missing || errs[1].Field != "slug" {
		t.Errorf("got %v", errs)
	}
	all, err := f.Derive(map[string]any{"issue": int64(7), "label": "bug", "slug": "s"})
	if err != nil || all["branch"] != "bug/7/s" || all["worktree"] != "../demo-7" {
		t.Errorf("derive %v %v", all, err)
	}
}

func TestCheckOutputs(t *testing.T) {
	decls := map[string]*Declaration{
		"m":     schemaDecl(map[string]any{"type": "string", "maxLength": int64(3)}),
		"n":     typeDecl("integer"),
		"count": schemaDecl(map[string]any{"type": "integer", "minimum": int64(1)}),
	}
	if out, err := CheckOutputs(decls, map[string]any{"m": "abc", "n": 2.0, "count": 1}); err != nil || out["n"] != int64(2) {
		t.Errorf("%v %v", out, err)
	}
	for _, tt := range []struct {
		values map[string]any
		err    string
	}{
		{map[string]any{"m": "a", "n": 1, "count": 0}, "output count: 0 is below minimum 1"},
		{map[string]any{"m": "abcd", "n": 1, "count": 1}, "output m: \"abcd\" is 4 characters, above maxLength 3"},
		{map[string]any{"m": "a", "count": 1}, "output n is missing"},
		{map[string]any{"m": "a", "n": 1, "count": 1, "x": 1}, "output x is not declared"},
		{map[string]any{"m": "a", "n": "1", "count": 1}, "output n: \"1\" is not a whole number"},
	} {
		if _, err := CheckOutputs(decls, tt.values); err == nil || err.Error() != tt.err {
			t.Errorf("%v: got %v, want %s", tt.values, err, tt.err)
		}
	}
}

func TestLimits(t *testing.T) {
	for _, tt := range []struct {
		arg, key string
		n        int
		err      string
	}{
		{arg: "shell=4", key: "shell", n: 4},
		{arg: "agent.claude-agent-acp=3", key: "agent.claude-agent-acp", n: 3},
		{arg: "agent.grok=2", key: "agent.grok", n: 2},
		{arg: "agent.pi-acp=1", key: "agent.pi-acp", n: 1},
		{arg: "decision-model.typesafe=2", key: "decision-model.typesafe", n: 2},
		{arg: "shell", err: "key=N"},
		{arg: "shell=0", err: "at least 1"},
		{arg: "shell=x", err: "at least 1"},
		{arg: "agent=1", err: "not a limit key"},
		{arg: "decision-model.=1", err: "is required"},
		{arg: "gpu=1", err: "not a limit key"},
	} {
		key, n, err := ParseLimit(tt.arg)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%s: %v", tt.arg, err)
			}
			continue
		}
		if err != nil || key != tt.key || n != tt.n {
			t.Errorf("%s = %s %d %v", tt.arg, key, n, err)
		}
	}

	got := ResolveLimits(
		map[string]int{"agent.claude-agent-acp": 2},
		[]map[string]int{{"shell": 2, "agent.claude-agent-acp": 5}, {"shell": 4}, {}},
		map[string]int{"decision-model.typesafe": 1},
	)
	want := map[string]int{"agent.claude-agent-acp": 2, "shell": 4, "decision-model.typesafe": 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("resolved %v", got)
	}
	if got := ResolveLimits(map[string]int{"shell": 2}, nil, map[string]int{"shell": 6}); got["shell"] != 6 {
		t.Errorf("override lost: %v", got)
	}

	f, err := parse(t, changeTOML)
	if err != nil {
		t.Fatal(err)
	}
	for step, key := range map[string]string{"ticket": "shell", "checks": "shell", "code": "", "file": "", "unresolved": ""} {
		if got := f.Step(step).LimitKey(); got != key {
			t.Errorf("%s limit key %q, want %q", step, got, key)
		}
	}
	if got := f.AgentLimitKey(f.NamedAgent("opus")); got != "agent.claude-agent-acp" {
		t.Errorf("the opus agent's limit key %q", got)
	}
}

func TestConfig(t *testing.T) {
	file := func(extra string) string {
		return extra + "\n[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
	}
	for _, tt := range []struct {
		name, extra string
		want        bool
	}{
		{name: "no table"},
		{name: "empty table", extra: "[config]\n"},
		{name: "off", extra: "[config]\nenable_nix = false\n"},
		{name: "on", extra: "[config]\nenable_nix = true\n", want: true},
	} {
		f, err := parse(t, file(tt.extra))
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		if f.Config.EnableNix != tt.want {
			t.Errorf("%s: EnableNix = %v", tt.name, f.Config.EnableNix)
		}
	}

	f, err := Parse([]byte(`{"metadata":{"spec_version":"1.0.0","name":"x"},"config":{"enable_nix":true},"step":{"a":{"kind":"shell","description":"Runs a.","run":["true"]}}}`), Source{JSON: true})
	if err != nil || !f.Config.EnableNix {
		t.Errorf("JSON config: %+v, %v", f, err)
	}

	for _, tt := range []struct {
		name, extra, field, rule, msg string
	}{
		{"wrong type", "[config]\nenable_nix = \"yes\"\n", "config.enable_nix", "toml-type", "is a string, but must be true or false"},
		{"not a table", "config = true\n", "config", "toml-type", "expected table but found bool"},
		{"unknown key", "[config]\nnix = true\n", "config.nix", "config-unknown-key", `"nix" is not a config key; use enable_nix`},
		{"unknown table", "[config.nix]\nenable = true\n", "config.nix", "config-unknown-key", `"nix" is not a config key; use enable_nix`},
	} {
		_, err := parse(t, file(tt.extra))
		var errs Errors
		if !errors.As(err, &errs) || len(errs) != 1 {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		e := errs[0]
		if e.Field != tt.field || e.Rule != tt.rule || !strings.Contains(e.Msg, tt.msg) {
			t.Errorf("%s: %+v", tt.name, e)
		}
	}
}

func TestAnLLMRowResolvesItsHarnessAndLimitKey(t *testing.T) {
	file := func(row, extra string) string {
		return "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n" + extra + `
[limits.agent.grok]
max_parallel = 3

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
` + row + `

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "briefs/docs.md"
`
	}
	mine := "\n[harnesses.mine]\ncommand = [\"my-acp\", \"--stdio\"]\n"
	for _, tt := range []struct {
		row, extra string
		key        string
	}{
		{row: `provider = "grok"`, key: "agent.grok"},
		{row: "provider = \"codex\"\nmodel = \"o3\"", key: "agent.codex-acp"},
		{row: `provider = "mine"`, extra: mine, key: "agent.my-acp"},
		{row: "provider = \"grok\"\ncommand = [\"other-acp\"]", key: "agent.other-acp"},
		{row: `command = ["claude-agent-acp"]`, key: "agent.claude-agent-acp"},
		{row: `provider = "ollama"`, extra: "\n[harnesses.ollama]\ncommand = [\"ollama-acp\"]\n", key: "agent.ollama-acp"},
		{row: "provider = \"ollama\"\ncommand = [\"my-acp\"]", key: "agent.my-acp"},
	} {
		f, err := parse(t, file(tt.row, tt.extra))
		if err != nil {
			t.Errorf("%s: %v", tt.row, err)
			continue
		}
		if got := f.AgentLimitKey(f.NamedAgent("coder")); got != tt.key || f.Limits["agent.grok"] != 3 {
			t.Errorf("%s: limit key %q, limits %v, want %q", tt.row, got, f.Limits, tt.key)
		}
		if key := f.Step("code").LimitKey(); key != "" {
			t.Errorf("%s: the step takes the limit %q itself, but a named agent's harness counts", tt.row, key)
		}
	}
	if _, err := parse(t, file(`provider = "mine"`, "\n[harnesses.mine]\ncommand = []\n")); err == nil || !strings.Contains(err.Error(), "harnesses.mine.command: is required") {
		t.Errorf("empty harness: %v", err)
	}
}

func TestListItems(t *testing.T) {
	d := schemaDecl(map[string]any{"type": "array", "items": map[string]any{
		"type": "object", "required": []any{"title", "n"},
		"properties": map[string]any{"title": map[string]any{"type": "string"}, "n": map[string]any{"type": "integer"}},
	}})
	got, err := d.Schema.Check([]any{map[string]any{"title": "a", "n": 1.0, "extra": true}})
	if err != nil || got.([]any)[0].(map[string]any)["n"] != int64(1) {
		t.Errorf("%v %v", got, err)
	}
	for _, tt := range []struct {
		v   []any
		err string
	}{
		{[]any{"a"}, `[0]: "a" is not an object`},
		{[]any{map[string]any{"title": "a"}}, "[0]: has no n"},
		{[]any{map[string]any{"title": 1, "n": 1}}, "[0].title: 1 is not a string"},
	} {
		if _, err := d.Schema.Check(tt.v); err == nil || err.Error() != tt.err {
			t.Errorf("%v: got %v, want %s", tt.v, err, tt.err)
		}
	}
}

func TestEachFields(t *testing.T) {
	items := strings.Replace(base, `schema = { type = "array" } }
word`, `schema = { type = "array", items = { type = "object", required = ["x", "tag"], properties = { x = { type = "integer" }, tag = { type = "string", enum = ["a", "b"] } } } } }
word`, 1)
	loop := step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nrun = [\"echo {{ each.x }} {{ each.tag }}\"]\n[step.two.outputs]\ndone = { description = \"The done.\", schema = { type = \"boolean\" } }")
	tests := []struct {
		name, file, err string
	}{
		{name: "declared fields", file: items + loop},
		{name: "undeclared field", file: items + step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nrun = [\"echo {{ each.y }}\"]"),
			err: `step.two.run[0]: {{ each.y }}: the items have no field "y" (they have tag, x)`},
		{name: "a field has no fields", file: items + step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nrun = [\"echo {{ each.x.y }}\"]"),
			err: "each.x is a number, which has no fields"},
		{name: "a field's values", file: items + step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nwhen = \"{{ each.tag == 'c' }}\"\nrun = [\"true\"]"),
			err: `"c" is not one of the values of each.tag`},
		{name: "through a for_each step", file: items + loop + step("three", "needs = [\"two\"]\nfor_each = \"{{ steps.two.outputs }}\"\nwhen = \"{{ each.done && each.x == 1 }}\"\nrun = [\"echo {{ each.tag }}\"]")},
		{name: "undeclared through a for_each step", file: items + loop + step("three", "needs = [\"two\"]\nfor_each = \"{{ steps.two.outputs }}\"\nrun = [\"echo {{ each.dnoe }}\"]"),
			err: `the items have no field "dnoe" (they have done, tag, x)`},
		{name: "open without items", file: base + step("two", "needs = [\"one\"]\nfor_each = \"{{ steps.one.outputs.list }}\"\nrun = [\"echo {{ each.anything }}\"]")},
		{name: "items on a string", file: strings.Replace(base, `schema = { type = "string" } }`, `schema = { type = "string", items = { type = "integer" } } }`, 1),
			err: "step.one.outputs.word.schema.items: items applies to an array, and this schema's type is string"},
		{name: "bad item type", file: strings.Replace(base, `schema = { type = "array" } }`, `schema = { type = "array", items = { type = "object", properties = { x = { type = "map" } } } } }`, 1),
			err: `step.one.outputs.list.schema.items.properties.x.type: "map" is not a JSON Schema type`},
	}
	for _, tt := range tests {
		_, err := parse(t, tt.file)
		switch {
		case tt.err == "" && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)):
			t.Errorf("%s: got %v, want %s", tt.name, err, tt.err)
		}
	}
}

// TestAppendChecksTheListItLeaves checks that append passes the whole schema of
// the entry, maxItems among it, and that only an array takes append.
func TestAppendChecksTheListItLeaves(t *testing.T) {
	arr, problems := schema.Parse(map[string]any{"type": "array", "maxItems": int64(2), "items": map[string]any{"type": "string"}})
	str, problems2 := schema.Parse(map[string]any{"type": "string"})
	if len(problems)+len(problems2) > 0 {
		t.Fatal(problems, problems2)
	}
	f := &File{State: []StateValue{{Name: "labels", Declaration: Declaration{Schema: arr}}, {Name: "note", Declaration: Declaration{Schema: str}}}}
	got, err := f.ChangeState([]any{"a"}, StateAppend, "labels", []any{"b"})
	if err != nil || !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Fatalf("append within maxItems: %v, %v", got, err)
	}
	if _, err := f.ChangeState([]any{"a", "b"}, StateAppend, "labels", []any{"c"}); err == nil || err.Error() != "state labels is an array: has 3 items, above maxItems 2" {
		t.Errorf("append past maxItems: %v", err)
	}
	if _, err := f.ChangeState("", StateAppend, "note", []any{"c"}); err == nil || err.Error() != "state note is a string, and only a list takes append" {
		t.Errorf("append to a string: %v", err)
	}
}
