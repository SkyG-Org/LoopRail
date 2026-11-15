package flow

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

type childFront struct {
	mu      sync.Mutex
	outputs map[string]map[string]any
	inputs  map[string]map[string]any
}

func (f *childFront) Ask(context.Context, engine.Question) (engine.Answer, error) {
	return engine.Answer{}, nil
}
func (f *childFront) Resume(context.Context, CheckpointInfo) (bool, error) { return false, nil }
func (f *childFront) Changed(ev engine.Event, steps []engine.StepState) {
	for i := range steps {
		if steps[i].Name == ev.Step {
			f.ChildChanged(ev, &steps[i])
		}
	}
}

func (f *childFront) ChildChanged(ev engine.Event, st *engine.StepState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if st != nil && st.Outputs != nil {
		f.outputs[ev.Step] = st.Outputs
	}
}

func (f *childFront) RunInputs(prefix string, inputs map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs[prefix] = inputs
}

func TestChildRunsShowTheirOutputsAndInputs(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("child.toml", `name = "child"
[inputs.static]
ticket = { type = "int", description = "The ticket." }
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["printf '{\"verdict\":\"fine %s\"}' {{ inputs.ticket }} > \"$NBOT_LR_OUTPUTS\""]
[step.probe.outputs]
verdict = { type = "string", description = "What it found." }
`)
	parent := write("parent.toml", `name = "parent"
[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["printf '{\"items\":[{\"ticket\":7},{\"ticket\":8}]}' > \"$NBOT_LR_OUTPUTS\""]
[step.list.outputs]
items = { type = "list", description = "The tickets.", items = { ticket = { type = "int" } } }
[[step.w]]
kind = "looprail"
description = "Runs the child on each ticket."
looprail = "child.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`)
	f, err := looprail.Load(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	front := &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: front, Output: io.Discard})
	if err != nil || code != 0 {
		t.Fatalf("run: exit %d, %v", code, err)
	}
	for name, want := range map[string]string{"w[0]/probe": "fine 7", "w[1]/probe": "fine 8"} {
		if got := front.outputs[name]["verdict"]; got != want {
			t.Errorf("%s outputs %v, want verdict %q", name, front.outputs[name], want)
		}
	}
	if fmt.Sprint(front.inputs["w[0]/"]["ticket"]) != "7" || fmt.Sprint(front.inputs["w[1]/"]["ticket"]) != "8" {
		t.Errorf("inputs of w[0]: %v", front.inputs)
	}
}
