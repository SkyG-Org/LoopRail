package spec

import (
	"encoding/json"
	"strings"
	"testing"
)

const humanTop = "[metadata]\nspec_version = \"" + Version + "\"\nname = \"x\"\n"

func stepByName(f *File, name string) *Step {
	for _, s := range f.Steps {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// answer's schema follows the input: a string with none, a boolean for a
// confirm, an enum of written strings, an object for written objects, the
// items of a referenced list, the list of those for a multi_choice, and a
// form's schema with one output per field.
func TestAHumanStepsOutputsFollowItsInput(t *testing.T) {
	f, err := parse(t, humanTop+`
[state.tickets]
description = "The tickets."
default = []
schema = { type = "array", items = { type = "object", required = ["id"], properties = { id = { type = "string" }, number = { type = "integer" } } } }

[[step.plain]]
kind = "human"
description = "Asks."
ask = "Why?"

[[step.ok]]
kind = "human"
description = "Confirms."
ask = "Ship?"
input = { kind = "confirm" }

[[step.channel]]
kind = "human"
description = "Picks a channel."
ask = "Which?"
input = { kind = "choice", options = ["stable", "beta"] }

[[step.object]]
kind = "human"
description = "Picks an object."
ask = "Which?"
input = { kind = "choice", options = [{ id = "a" }] }

[[step.pick]]
kind = "human"
description = "Picks tickets from the state."
ask = "Which?"
input = { kind = "multi_choice", options = "{{ state.tickets }}" }

[[step.again]]
kind = "human"
description = "Picks from the picks."
needs = ["pick"]
ask = "Which of those?"
input = { kind = "choice", options = "{{ steps.pick.outputs.answer }}" }

[[step.work]]
kind = "shell"
description = "Works on one."
needs = ["again", "pick"]
for_each = "{{ steps.pick.outputs.answer }}"
run = ["echo {{ each.number }}"]

[[step.plan]]
kind = "human"
description = "Fills a form."
ask = "How?"
input = { kind = "form", schema = { type = "object", properties = { version = { type = "string", title = "Version", default = "1.0.0" }, notify = { type = "boolean" } } } }
`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ step, output, want string }{
		{"plain", "answer", `{"type":"string"}`},
		{"ok", "answer", `{"type":"boolean"}`},
		{"channel", "answer", `{"enum":["stable","beta"],"type":"string"}`},
		{"object", "answer", `{"type":"object"}`},
		{"pick", "answer", `{"items":{"properties":{"id":{"type":"string"},"number":{"type":"integer"}},"required":["id"],"type":"object"},"type":"array"}`},
		{"again", "answer", `{"properties":{"id":{"type":"string"},"number":{"type":"integer"}},"required":["id"],"type":"object"}`},
		{"plan", "version", `{"type":"string"}`},
		{"plan", "notify", `{"type":"boolean"}`},
		{"plan", "answer", `{"properties":{"notify":{"type":"boolean"},"version":{"type":"string"}},"type":"object"}`},
	} {
		d := stepByName(f, tt.step).Out[tt.output]
		if d == nil {
			t.Errorf("%s has no output %s", tt.step, tt.output)
			continue
		}
		if got, _ := json.Marshal(d.Schema.Table()); string(got) != tt.want {
			t.Errorf("%s.%s is %q, want %q", tt.step, tt.output, got, tt.want)
		}
	}
	if order := string(stepByName(f, "plan").Input.SchemaJSON); strings.Index(order, `"version"`) > strings.Index(order, `"notify"`) {
		t.Errorf("the form's fields are not in the file's order: %s", order)
	}
}

// options that reference no list, or a list whose items cannot be options,
// fail at load; options from a looprail step are checked once its looprail
// loads, and give answer their items.
func TestAHumanStepsOptionsReferenceAList(t *testing.T) {
	const list = "\n[[step.list]]\nkind = \"shell\"\ndescription = \"Lists.\"\nrun = [\"true\"]\n\n[step.list.outputs]\nname = { description = \"A name.\", schema = { type = \"string\" } }\nnames = { description = \"The names.\", schema = { type = \"array\", items = { type = \"object\", properties = { label = { type = \"string\" } } } } }\n"
	const pick = "\n[[step.pick]]\nkind = \"human\"\ndescription = \"Picks.\"\nneeds = [\"list\"]\nask = \"Which?\"\n"
	for _, tt := range []struct{ options, err string }{
		{"{{ steps.list.outputs.name }}", "{{ steps.list.outputs.name }} is not an array"},
		{"{{ steps.list.outputs.names }}", "holds objects with no id property"},
		{"{{ steps.list.outputs.nope }}", `step "list" has no output "nope"`},
		{"pick {{ steps.list.outputs.names }}", "must be a list, or one reference to a list"},
	} {
		_, err := parse(t, humanTop+list+pick+"input = { kind = \"multi_choice\", options = \""+tt.options+"\" }\n")
		if err == nil || !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: %v, want %q", tt.options, err, tt.err)
		}
	}

	const parent = humanTop + `
[[step.child]]
kind = "looprail"
description = "Lists in a child."
looprail = "child.toml"

[[step.pick]]
kind = "human"
description = "Picks."
needs = ["child"]
ask = "Which?"
input = { kind = "multi_choice", options = "{{ steps.child.outputs.items }}" }

[[step.use]]
kind = "shell"
description = "Uses one."
needs = ["pick"]
for_each = "{{ steps.pick.outputs.answer }}"
run = ["echo {{ each.size }}"]
`
	const child = humanTop + `
[[step.list]]
kind = "shell"
description = "Lists."
run = ["true"]

[step.list.outputs]
items = { description = "The items.", schema = { type = "array", items = { type = "object", required = ["id"], properties = { id = { type = "string" }, size = { type = "integer" } } } } }

[outputs.items]
description = "The items."
from = "{{ steps.list.outputs.items }}"
`
	dir := writeFiles(t, map[string]string{"parent.toml": parent, "child.toml": child})
	f, err := loadWithRuns(t, dir, "parent.toml")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(stepByName(f, "pick").Out["answer"].Schema.Table()); !strings.Contains(string(got), `"size":{"type":"integer"}`) {
		t.Errorf("pick's answer is %s once the child loaded", got)
	}

	// a step that uses pick's answer is checked again against the items
	// the child gives it.
	typo := strings.Replace(parent, "each.size", "each.sizee", 1)
	dir = writeFiles(t, map[string]string{"parent.toml": typo, "child.toml": child})
	if _, err := loadWithRuns(t, dir, "parent.toml"); err == nil || !strings.Contains(err.Error(), "sizee") {
		t.Errorf("a typo in each over pick's answer: %v, want an error naming sizee", err)
	}
}
