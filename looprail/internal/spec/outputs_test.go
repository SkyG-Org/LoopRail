package spec

import (
	"slices"
	"strings"
	"testing"
)

const childWithOutputs = `[metadata]
spec_version = "1.0.0"
name = "child"

[[step.build]]
kind = "shell"
description = "Builds."
run = ["echo path=out >> $LOOPRAIL_OUTPUTS"]

[step.build.outputs]
path = { description = "The built file.", schema = { type = "string" } }
mode = { description = "The mode.", schema = { type = "string", enum = ["fast", "full"] } }
files = {
  description = "The files.",
  schema = {
    type = "array",
    items = { type = "object", required = ["name"], properties = { name = { type = "string" } } }
  }
}

[outputs.built]
description = "What was built."
from = "{{ steps.build.outputs.path }}"

[outputs.mode]
description = "The mode it built in."
from = "{{ steps.build.outputs.mode }}"

[outputs.files]
description = "The files it built."
from = "{{ steps.build.outputs.files }}"
`

func parent(steps string) string {
	return `[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
` + steps
}

func TestLooprailOutputsLoad(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"child.toml": childWithOutputs,
		"parent.toml": parent(`
[[step.use]]
kind = "shell"
description = "Uses it."
needs = ["child"]
when = "{{ steps.child.outputs.mode == 'full' }}"
run = ["cat {{ steps.child.outputs.built }}"]

[[step.each]]
kind = "shell"
description = "Goes over the files."
needs = ["child"]
for_each = "{{ steps.child.outputs.files }}"
run = ["echo {{ each.name }}"]
`),
	})
	f, err := loadWithRuns(t, dir, "parent.toml")
	if err != nil {
		t.Fatal(err)
	}
	child := f.Step("child").Child
	if got := len(child.Outputs); got != 3 || child.Outputs[0].Name != "built" || child.Outputs[2].Name != "files" {
		t.Fatalf("outputs %+v, want built, mode and files in file order", child.Outputs)
	}
	out := f.Step("child").Out
	if d := out["built"]; d == nil || !slices.Equal(d.Schema.Types(), []string{"string"}) || d.Description != "What was built." {
		t.Errorf("built %+v, want a string with the output's description", d)
	}
	if d := out["files"]; d == nil || d.Schema.Items().Properties()[0].Name != "name" {
		t.Errorf("files %+v, want the source's items", d)
	}
}

func TestLooprailOutputsFailToLoad(t *testing.T) {
	for _, c := range []struct {
		name, child, parent, want string
	}{
		{
			name:  "missing step output",
			child: strings.Replace(childWithOutputs, "outputs.path }}", "outputs.nope }}", 1),
			want:  `outputs.built.from: {{ steps.build.outputs.nope }}: step "build" has no output "nope" (it has files, mode, path)`,
		},
		{
			name:  "no such step",
			child: strings.Replace(childWithOutputs, "steps.build.outputs.path", "steps.gone.outputs.path", 1),
			want:  `outputs.built.from: {{ steps.gone.outputs.path }}: no step is named "gone"`,
		},
		{
			name:  "not a step output",
			child: strings.Replace(childWithOutputs, "{{ steps.build.outputs.path }}", "{{ steps.build.status }}", 1),
			want:  "outputs.built.from: must be one reference to a step's outputs",
		},
		{
			name:  "text around it",
			child: strings.Replace(childWithOutputs, "{{ steps.build.outputs.path }}", "at {{ steps.build.outputs.path }}", 1),
			want:  "outputs.built.from: must be one reference to a step's outputs",
		},
		{
			name:  "no description",
			child: strings.Replace(childWithOutputs, `description = "What was built."`, "", 1),
			want:  "outputs.built.description: is required",
		},
		{
			name:   "parent names an output the child lacks",
			child:  childWithOutputs,
			parent: parent("\n[[step.use]]\nkind = \"shell\"\ndescription = \"Uses it.\"\nneeds = [\"child\"]\nrun = [\"cat {{ steps.child.outputs.nope }}\"]\n"),
			want:   `step.use.run[0]: {{ steps.child.outputs.nope }}: step "child" has no output "nope" (it has built, files, mode)`,
		},
		{
			name:   "parent compares an enum output with another value",
			child:  childWithOutputs,
			parent: parent("\n[[step.use]]\nkind = \"shell\"\ndescription = \"Uses it.\"\nneeds = [\"child\"]\nwhen = \"{{ steps.child.outputs.mode == 'slow' }}\"\nrun = [\"true\"]\n"),
			want:   `step.use.when: "slow" is not one of the values of steps.child.outputs.mode (fast, full)`,
		},
		{
			name:   "parent goes over a field the items lack",
			child:  childWithOutputs,
			parent: parent("\n[[step.use]]\nkind = \"shell\"\ndescription = \"Uses it.\"\nneeds = [\"child\"]\nfor_each = \"{{ steps.child.outputs.files }}\"\nrun = [\"echo {{ each.size }}\"]\n"),
			want:   `step.use.run[0]: {{ each.size }}: the items have no field "size" (they have name)`,
		},
		{
			name:   "parent goes over an output that is not a list",
			child:  childWithOutputs,
			parent: parent("\n[[step.use]]\nkind = \"shell\"\ndescription = \"Uses it.\"\nneeds = [\"child\"]\nfor_each = \"{{ steps.child.outputs.built }}\"\nrun = [\"true\"]\n"),
			want:   `step.use.for_each: {{ steps.child.outputs.built }} is not an array`,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := c.parent
			if p == "" {
				p = parent("")
			}
			dir := writeFiles(t, map[string]string{"child.toml": c.child, "parent.toml": p})
			f, err := Load(dir + "/parent.toml")
			if err != nil {
				t.Fatal(err)
			}
			err = f.LoadRuns(dir)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestLooprailOutputsThroughTwoLevels(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"leaf.toml": childWithOutputs,
		"child.toml": `[metadata]
spec_version = "1.0.0"
name = "middle"

[[step.leaf]]
kind = "looprail"
description = "Runs the leaf."
looprail = "leaf.toml"

[outputs.built]
description = "What the leaf built."
from = "{{ steps.leaf.outputs.built }}"

[outputs.missing]
description = "What the leaf never sets."
from = "{{ steps.leaf.outputs.missing }}"
`,
		"parent.toml": parent(""),
	})
	f, err := Load(dir + "/parent.toml")
	if err != nil {
		t.Fatal(err)
	}
	err = f.LoadRuns(dir)
	want := `outputs.missing.from: {{ steps.leaf.outputs.missing }}: step "leaf" has no output "missing"`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestLooprailOutputsBeforeTheChildLoads(t *testing.T) {
	f, err := Parse([]byte(parent("\n[[step.use]]\nkind = \"shell\"\ndescription = \"Uses it.\"\nneeds = [\"child\"]\nrun = [\"cat {{ steps.child.outputs.anything }}\"]\n")), Source{Path: "parent.toml"})
	if err != nil {
		t.Fatalf("a reference to a looprail step's output loads before the looprail does: %v", err)
	}
	if len(f.Step("use").Refs()) != 1 {
		t.Errorf("refs %v, want the one reference", f.Step("use").Refs())
	}
}

func TestLooprailOutputsKeepJSONOrder(t *testing.T) {
	f, err := Parse([]byte(`{"metadata": {"spec_version": "1.0.0", "name": "j"},
"step": {"a": {"kind": "shell", "description": "Runs a.", "run": ["true"], "outputs": {"x": {"description": "X.", "schema": {"type": "string"}}}}},
"outputs": {"zed": {"description": "Z.", "from": "{{ steps.a.outputs.x }}"}, "alpha": {"description": "A.", "from": "{{ steps.a.outputs.x }}"}}}`), Source{Path: "j.json", JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Outputs) != 2 || f.Outputs[0].Name != "zed" || f.Outputs[1].Name != "alpha" {
		t.Errorf("outputs %+v, want zed then alpha", f.Outputs)
	}
}

func TestLooprailOutputsNeedTheirSpec(t *testing.T) {
	laterSpec(t, "outputs")
	_, err := Parse([]byte(childWithOutputs), Source{Path: "child.toml"})
	got := sinceErrors(err)
	want := "needs spec_version 1.0.1; this file declares 1.0.0"
	if len(got) == 0 || got[0].Field != "outputs" || got[0].Msg != want {
		t.Errorf("a 1.0.0 file with [outputs]: got %v, want outputs: %s", got, want)
	}
	newer := strings.Replace(childWithOutputs, `spec_version = "1.0.0"`, `spec_version = "1.0.1"`, 1)
	if _, err := Parse([]byte(newer), Source{Path: "child.toml"}); err != nil {
		t.Errorf("a 1.0.1 file with [outputs]: %v", err)
	}
}
