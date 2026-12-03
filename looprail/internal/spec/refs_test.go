package spec

import (
	"reflect"
	"slices"
	"testing"
)

const refsLooprail = `[metadata]
spec_version = "1.0.0"
name = "refs"
[inputs.static]
tag = { description = "The tag.", schema = { type = "string" } }
deep = { description = "Whether to go deep.", schema = { type = "boolean" }, default = false }
dir = { description = "Where to work.", schema = { type = "string" }, default = "." }

[[step.list]]
kind = "shell"
description = "Lists."
cwd = "{{ inputs.dir }}/src"
run = ["echo {{ inputs.tag }}"]
[step.list.outputs]
items = { description = "The items.", schema = { type = "array" } }
token = { description = "A token.", schema = { type = "string" } }

[[step.call]]
kind = "api"
description = "Calls."
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
when = "{{ inputs.deep && steps.list.status == 'passed' }}"
method = "POST"
url = "https://example.com/{{ inputs.tag }}"
headers = { Authorization = "Bearer {{ env.API_TOKEN }}" }
body = { token = "{{ steps.list.outputs.token }}", n = ["{{ each.name }}"] }

[[step.tool]]
kind = "mcp"
description = "Calls a tool."
needs = ["list"]
command = ["server", "--tag={{ inputs.tag }}", "{{ env.SERVER_KEY }}"]
tool = "look"
arguments = { what = "{{ steps.list.outputs.token }}", deep = { on = "{{ inputs.deep }}" } }

[[step.gate]]
kind = "shell-gate"
description = "Gates."
needs = ["list"]
run = ["test {{ steps.list.outputs.token }}"]
accept_exit = [0]

[[step.review]]
kind = "agent-gate"
description = "Reviews."
needs = ["gate"]
agent = { name = "claude" }
brief = "review.md"
accept = "pass"

[[step.judge]]
kind = "decision-model"
description = "Judges."
needs = ["review"]
decision-model = { name = "triage" }
state = "{{ steps.review.outputs.verdict }} for {{ inputs.tag }}"
[step.judge.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"

[[step.ask]]
kind = "human"
description = "Asks."
needs = ["judge"]
ask = "Ship {{ inputs.tag }}? {{ steps.judge.outputs.ok }}"

[[step.each]]
kind = "looprail"
description = "Runs each."
looprail = "child.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
[[step.each.override]]
match = { name = "x" }
agent = { name = "other" }

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"

[agents.other]
lifetime = "step"

[[agents.other.llm]]
command = ["other-acp"]
`

const refsChild = `[metadata]
spec_version = "1.0.0"
name = "child"
[inputs.static]
name = { description = "The name.", schema = { type = "string" } }
[[step.a]]
kind = "agent"
description = "Works."
agent = { name = "claude" }
brief = "child.md"

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`

func TestStepRefs(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"refs.toml":  refsLooprail,
		"child.toml": refsChild,
		"review.md":  "Review {{ steps.gate.accepted }} at {{ inputs.dir }}.\n",
		"child.md":   "Work on {{ inputs.name }}.\n",
	})
	f, err := loadWithRuns(t, dir, "refs.toml")
	if err != nil {
		t.Fatal(err)
	}
	for step, want := range map[string][]string{
		"list":   {"inputs.dir", "inputs.tag"},
		"call":   {"each.name", "env.API_TOKEN", "inputs.deep", "inputs.tag", "steps.list.outputs.items", "steps.list.outputs.token", "steps.list.status"},
		"tool":   {"env.SERVER_KEY", "inputs.deep", "inputs.tag", "steps.list.outputs.token"},
		"gate":   {"steps.list.outputs.token"},
		"review": {"inputs.dir", "steps.gate.accepted"},
		"judge":  {"inputs.tag", "steps.review.outputs.verdict"},
		"ask":    {"inputs.tag", "steps.judge.outputs.ok"},
		"each":   {"steps.list.outputs.items"},
	} {
		if got := refStrings(f.Step(step)); !slices.Equal(got, want) {
			t.Errorf("%s refs %v, want %v", step, got, want)
		}
	}
	if got := refStrings(f.Step("each").Child.Step("a")); !reflect.DeepEqual(got, []string{"inputs.name"}) {
		t.Errorf("the child's step refs %v, want [inputs.name]", got)
	}
}

func refStrings(s *Step) []string {
	var out []string
	for _, r := range s.Refs() {
		out = append(out, r.String())
	}
	slices.Sort(out)
	return slices.Compact(out)
}
