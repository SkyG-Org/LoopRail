package flow

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
	"github.com/SkyG-Org/LoopRail/looprail/internal/tmpl"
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

func TestImplementChecksRepairRouting(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	for _, succeeds := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(succeeds), func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			work := filepath.Join(dir, "work tree")
			for _, path := range []string{bin, work} {
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			for name, body := range map[string]string{
				"nix":          "#!/bin/sh\nshift 3\nexec python3 \"$@\"\n",
				"looprail-dev": fmt.Sprintf("#!/bin/sh\necho diagnostic: \"$*\"\n[ \"$*\" != 'check vet' ] || [ \"$(cat stage)\" -ge %d ]\n", succeeds),
			} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			f, err := looprail.Load(filepath.Join(root, ".agents/looprails/implement.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if err := f.LoadRuns(root); err != nil {
				t.Fatal(err)
			}
			f.Step("init").Run = []string{"true"}
			for _, name := range []string{"code", "code-again"} {
				step := f.Step(name)
				step.Kind = looprail.KindShell
				step.Agent = nil
				step.Run = []string{`n=0; if [ -f stage ]; then n=$(cat stage); test -s gates.log || exit 1; fi; n=$((n+1)); echo "$n" > stage; printf '{"summary":"` + name + ` %s"}' "$n" > "$NBOT_LR_OUTPUTS"`}
			}
			for _, name := range []string{"init", "code", "code-again"} {
				step := f.Step(name)
				command, err := tmpl.Parse(step.Run[0])
				if err != nil {
					t.Fatal(err)
				}
				step.Commands = []tmpl.Template{command}
			}
			front := &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			var output bytes.Buffer
			code, err := Run(ctx, Config{File: f, Static: map[string]any{"task": "test", "branch": "test", "worktree": work}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: front, Output: &output})
			if err != nil || code != 0 {
				t.Fatalf("run: exit %d, %v", code, err)
			}
			coder := "code"
			if succeeds == 2 {
				coder = "code-again"
			}
			summary, err := os.ReadFile(filepath.Join(work, "summary.txt"))
			if err != nil || string(summary) != fmt.Sprintf("%s %d\n", coder, succeeds) {
				t.Fatalf("summary %q, %v\n%s", summary, err, output.String())
			}
			if _, err := os.Stat(filepath.Join(work, "gates.log")); !os.IsNotExist(err) {
				t.Fatalf("green pass left gates.log: %v", err)
			}
			if got := front.inputs["check[2]/"]["name"]; got != "vet" {
				t.Fatalf("named child inputs: %v", front.inputs)
			}
			if succeeds > 1 && front.inputs["check-again[2]/"]["name"] != "vet" {
				t.Fatal("repair did not rerun the same named child")
			}
		})
	}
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
