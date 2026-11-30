package flow

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stopFront answers every question with stop.
type stopFront struct{}

func (stopFront) Ask(context.Context, engine.Question) (engine.Answer, error) {
	return engine.Answer{Action: engine.ActionStop}, nil
}
func (stopFront) Resume(context.Context, CheckpointInfo) (bool, error) { return false, nil }
func (stopFront) Changed(engine.Event, []engine.StepState)             {}

func runOutputs(t *testing.T, child, parent string) (int, map[string]engine.StepState) {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"child.toml": child, "parent.toml": parent} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := spec.Load(filepath.Join(dir, "parent.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil {
		t.Fatal(err)
	}
	steps := map[string]engine.StepState{}
	for _, st := range report.Steps {
		steps[st.Name] = st
	}
	return code, steps
}

const outputsChild = `[metadata]
spec_version = "1.0.0"
name = "child"
[[step.build]]
kind = "shell"
description = "Builds."
run = ["echo path=out.bin >> $LOOPRAIL_OUTPUTS"]
[step.build.outputs]
path = { description = "The built file.", schema = { type = "string" } }
[[step.never]]
kind = "shell"
description = "Is skipped."
when = "{{ steps.build.outputs.path == 'other' }}"
needs = ["build"]
run = ["echo note=hi >> $LOOPRAIL_OUTPUTS"]
[step.never.outputs]
note = { description = "A note.", schema = { type = "string" } }
[outputs.built]
description = "What was built."
from = "{{ steps.build.outputs.path }}"
[outputs.note]
description = "A note no run sets."
from = "{{ steps.never.outputs.note }}"
`

func TestALooprailStepHandsBackItsOutputs(t *testing.T) {
	code, steps := runOutputs(t, outputsChild, `[metadata]
spec_version = "1.0.0"
name = "parent"
[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
[[step.use]]
kind = "shell"
description = "Reads what the child built."
needs = ["child"]
run = ["echo got={{ steps.child.outputs.built }} >> $LOOPRAIL_OUTPUTS"]
[step.use.outputs]
got = { description = "What it read.", schema = { type = "string" } }
`)
	if code != 0 {
		t.Fatalf("exit %d, steps %+v", code, steps)
	}
	if got := steps["child"].Outputs; got["built"] != "out.bin" || len(got) != 1 {
		t.Errorf("child outputs %v, want built alone: the skipped step's note is left out", got)
	}
	if got := steps["use"].Outputs["got"]; got != "out.bin" {
		t.Errorf("use read %v, want out.bin", got)
	}
}

func TestAFailedLooprailStepKeepsTheOutputsThatResolved(t *testing.T) {
	child := outputsChild + `[[step.fail]]
kind = "shell"
description = "Fails."
needs = ["build"]
run = ["exit 1"]
`
	code, steps := runOutputs(t, child, `[metadata]
spec_version = "1.0.0"
name = "parent"
[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
`)
	if code == 0 {
		t.Fatal("the run passed, want it to fail with its child")
	}
	st := steps["child"]
	if st.Status != engine.Failed || st.Outputs["built"] != "out.bin" {
		t.Errorf("child %s with outputs %v, want failed with built", st.Status, st.Outputs)
	}
}

func TestALooprailStepWithForEachHandsBackOutputsPerItem(t *testing.T) {
	child := `[metadata]
spec_version = "1.0.0"
name = "child"
[inputs.static]
n = { description = "The number.", schema = { type = "integer" } }
[[step.double]]
kind = "shell"
description = "Doubles n."
run = ["N={{ inputs.n }}; echo twice=$((N * 2)) >> $LOOPRAIL_OUTPUTS"]
[step.double.outputs]
twice = { description = "Twice n.", schema = { type = "integer" } }
[outputs.twice]
description = "Twice n."
from = "{{ steps.double.outputs.twice }}"
`
	code, steps := runOutputs(t, child, `[metadata]
spec_version = "1.0.0"
name = "parent"
[[step.list]]
kind = "shell"
description = "Lists the numbers."
run = ["printf '{\"items\":[{\"n\":1},{\"n\":4}]}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
items = {
  description = "The numbers.",
  schema = {
    type = "array",
    items = { type = "object", required = ["n"], properties = { n = { type = "integer" } } }
  }
}
[[step.each]]
kind = "looprail"
description = "Runs the child on each number."
looprail = "child.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
[[step.sum]]
kind = "shell"
description = "Reads each result."
needs = ["each"]
for_each = "{{ steps.each.outputs }}"
run = ["T={{ each.twice }}; N={{ each.n }}; test \"$T\" -eq $((N * 2))"]
`)
	if code != 0 {
		t.Fatalf("exit %d, steps %+v", code, steps)
	}
	entries := steps["each"].Entries
	if len(entries) != 2 {
		t.Fatalf("entries %v, want 2", entries)
	}
	for i, want := range []int64{2, 8} {
		if got := entries[i].(map[string]any)["twice"]; got != want {
			t.Errorf("entry %d twice %v (%T), want %d", i, got, got, want)
		}
	}
}
