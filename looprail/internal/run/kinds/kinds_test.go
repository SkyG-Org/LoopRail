package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

type states struct {
	mu     sync.Mutex
	last   []engine.StepState
	events []engine.Event
}

func (s *states) Changed(ev engine.Event, st []engine.StepState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = st
	s.events = append(s.events, ev)
}

func (s *states) get(name string) engine.StepState {
	for _, st := range s.last {
		if st.Name == name {
			return st
		}
	}
	return engine.StepState{}
}

type runResult struct {
	code   int
	st     *states
	output string
	runDir string
}

func runLooprail(t *testing.T, text string, inputs map[string]any) runResult {
	t.Helper()
	return runLooprailAsking(t, text, inputs, nil)
}

// runLooprailAsking runs the looprail as runLooprail does, with att asked
// about a failed step.
func runLooprailAsking(t *testing.T, text string, inputs map[string]any, att engine.Attention) runResult {
	t.Helper()
	decls := ""
	for k := range inputs {
		decls += k + " = { type = \"string\", description = \"The " + k + ".\" }\n"
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"t\"\n[inputs.static]\n"+decls+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	st := &states{}
	var out bytes.Buffer
	runDir := t.TempDir()
	e := &engine.Engine{File: f, Inputs: inputs, Runners: Runners(), Observer: st, Attention: att, RunDir: runDir, Output: &out}
	code := e.Run(context.Background())
	return runResult{code: code, st: st, output: out.String(), runDir: runDir}
}

func TestShellRunsCommandsInOrderInCwd(t *testing.T) {
	work := t.TempDir()
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["echo one > f", "echo two >> f", "cat f", "echo to-stderr >&2"]
`, map[string]any{"work": work})
	if r.code != 0 {
		t.Fatalf("exit %d: %+v", r.code, r.st.get("a"))
	}
	data, _ := os.ReadFile(filepath.Join(work, "f"))
	if string(data) != "one\ntwo\n" {
		t.Errorf("f holds %q", data)
	}
	if r.output != "one\ntwo\nto-stderr\n" {
		t.Errorf("output %q", r.output)
	}
	log, _ := os.ReadFile(filepath.Join(r.runDir, "steps", "a", "1", "run-2.log"))
	if string(log) != "$ cat f\none\ntwo\nexit 0\n" {
		t.Errorf("log %q", log)
	}
	if f := r.st.get("a").Files; f == nil || !slices.Equal(f.Commands, []string{"echo one > f", "echo two >> f", "cat f", "echo to-stderr >&2"}) {
		t.Errorf("a's files %+v", f)
	}
}

func TestShellStopsAtFirstFailure(t *testing.T) {
	work := t.TempDir()
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["true", "exit 3", "touch ran"]
`, map[string]any{"work": work})
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	if _, err := os.Stat(filepath.Join(work, "ran")); err == nil {
		t.Error("the third command ran")
	}
	log := filepath.Join(r.runDir, "steps", "a", "1", "run-1.log")
	if got := r.st.get("a").Error; got != "run[1] (exit 3) exited 3\nlog: "+log {
		t.Errorf("error %q", got)
	}
}

func TestAFailedCommandsErrorEndsWithItsOutput(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["seq 1 200; echo boom >&2; exit 1"]
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	got := r.st.get("a").Error
	lines := strings.Split(got, "\n")
	if len(lines) != 82 || lines[0] != "run[0] (seq 1 200; echo boom >&2; exit 1) exited 1" || lines[1] != "122" || lines[80] != "boom" {
		t.Errorf("error %q", got)
	}
	if want := "log: " + filepath.Join(r.runDir, "steps", "a", "1", "run-0.log"); lines[81] != want {
		t.Errorf("last line %q, want %q", lines[81], want)
	}

	r = runLooprail(t, "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"head -c 20000 /dev/zero | tr '\\\\0' x; echo; echo end; exit 1\"]\n", nil)
	got = r.st.get("a").Error
	if len(got) > 8<<10+200 || !strings.Contains(got, "\nend\nlog: ") || strings.Contains(got, "\nxxx") {
		t.Errorf("a long line cut short at the start stays in: %d bytes, %q", len(got), got[:min(len(got), 200)])
	}
}

func TestTailDropsALineCutShortHoweverTheOutputArrives(t *testing.T) {
	long := strings.Repeat("x", 3*tailBytes)
	for _, tt := range []struct {
		name   string
		writes []string
	}{
		{"in one write", []string{long + "\nend\n"}},
		{"with the end in its own write", []string{long, "\nend\n"}},
		{"with the end after the buffer was trimmed", []string{long[:2*tailBytes+1], long[2*tailBytes+1:] + "\nend\n"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := &tail{}
			for _, s := range tt.writes {
				if _, err := w.Write([]byte(s)); err != nil {
					t.Fatal(err)
				}
			}
			if got := w.String(); got != "end" {
				t.Errorf("%d bytes, %.40q, want %q", len(got), got, "end")
			}
		})
	}
}

func TestShellGate(t *testing.T) {
	for _, tt := range []struct {
		run, accept string
		code        int
		accepted    bool
	}{
		{run: `"exit 1", "exit 0"`, accept: "[0, 1]", code: 0, accepted: true},
		{run: `"exit 0"`, accept: "[1]", code: 1},
		{run: `"exit 2"`, accept: "[0]", code: 1},
	} {
		r := runLooprail(t, "[[step.g]]\nkind = \"shell-gate\"\ndescription = \"Runs g.\"\nrun = ["+tt.run+"]\naccept_exit = "+tt.accept+"\n", nil)
		if r.code != tt.code || r.st.get("g").Accepted != tt.accepted {
			t.Errorf("%s with %s: exit %d, %+v", tt.run, tt.accept, r.code, r.st.get("g"))
		}
	}
}

func TestShellOutputs(t *testing.T) {
	tests := []struct {
		name, run, err string
		want           map[string]any
	}{
		{
			name: "key value lines",
			run:  `"echo msg=hello >> $LOOPRAIL_OUTPUTS", "echo n=3 >> $LOOPRAIL_OUTPUTS", "echo labels= >/dev/null"`,
			err:  "output labels is missing",
		},
		{
			name: "json object",
			run:  `"printf '%s' '{\"msg\":\"hi\",\"n\":3,\"labels\":[\"a\",\"b\"]}' > $LOOPRAIL_OUTPUTS"`,
			want: map[string]any{"msg": "hi", "n": int64(3), "labels": []any{"a", "b"}},
		},
		{
			name: "too long",
			run:  `"printf '%s' '{\"msg\":\"far too long\",\"n\":3,\"labels\":[]}' > $LOOPRAIL_OUTPUTS"`,
			err:  "output msg: \"far too long\" is 12 characters, above max_length 5",
		},
		{
			name: "undeclared",
			run:  `"echo other=1 > $LOOPRAIL_OUTPUTS"`,
			err:  "output other is not declared",
		},
		{
			name: "wrong type",
			run:  `"echo n=three > $LOOPRAIL_OUTPUTS"`,
			err:  `output n: "three" is not a whole number`,
		},
		{
			name: "list as a line",
			run:  `"echo labels=a > $LOOPRAIL_OUTPUTS"`,
			err:  "a list is written as JSON",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = [`+tt.run+`]

[step.a.outputs]
msg = { type = "string", description = "The msg.", max_length = 5 }
n = { type = "int", description = "The n." }
labels = { type = "list", description = "The labels." }
`, nil)
			st := r.st.get("a")
			if tt.err != "" {
				if r.code != 1 || !strings.Contains(st.Error, tt.err) {
					t.Errorf("exit %d, error %q, want %q", r.code, st.Error, tt.err)
				}
				return
			}
			if r.code != 0 {
				t.Fatalf("exit %d: %s", r.code, st.Error)
			}
			for k, v := range tt.want {
				if got := st.Outputs[k]; !equal(got, v) {
					t.Errorf("%s = %#v, want %#v", k, got, v)
				}
			}
		})
	}
}

func equal(a, b any) bool {
	la, ok := a.([]any)
	if !ok {
		return a == b
	}
	lb, _ := b.([]any)
	if len(la) != len(lb) {
		return false
	}
	for i := range la {
		if la[i] != lb[i] {
			return false
		}
	}
	return true
}

func TestShellQuotesValuesAndRepeatsListFlags(t *testing.T) {
	work := t.TempDir()
	r := runLooprail(t, `
[[step.src]]
kind = "shell"
description = "Runs src."
run = ["""printf '%s' '{"labels":["bug","it'"'"'s; rm -rf /"]}' > $LOOPRAIL_OUTPUTS"""]

[step.src.outputs]
labels = { type = "list", description = "The labels." }

[[step.use]]
kind = "shell"
description = "Runs use."
needs = ["src"]
cwd = "{{ inputs.work }}"
run = [
  "printf '%s\n' --label {{ steps.src.outputs.labels }} --title {{ inputs.title }} > args",
  "case $LOOPRAIL_CURRENT_RUN_DIR in /*) test -d $LOOPRAIL_CURRENT_RUN_DIR/steps ;; *) exit 9 ;; esac",
]
`, map[string]any{"work": work, "title": "'; touch pwned; echo '"})
	if r.code != 0 {
		t.Fatalf("exit %d: %+v %+v", r.code, r.st.get("src"), r.st.get("use"))
	}
	data, _ := os.ReadFile(filepath.Join(work, "args"))
	want := "--label\nbug\n--label\nit's; rm -rf /\n--title\n'; touch pwned; echo '\n"
	if string(data) != want {
		t.Errorf("args %q, want %q", data, want)
	}
	if _, err := os.Stat(filepath.Join(work, "pwned")); err == nil {
		t.Error("the input ran as a command")
	}
}

func TestStubs(t *testing.T) {
	r := runLooprail(t, `
[[step.d]]
kind = "decision-model"
description = "Runs d."
decision-model = { name = "triage" }
state = "s"

[step.d.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "jev"
`, nil)
	if r.code != 1 || r.st.get("d").Error != "decision model triage: provider jev is not implemented" {
		t.Errorf("exit %d, %+v", r.code, r.st.get("d"))
	}
}

// lastEvent is the last step event of a step, as --std writes it.
func (s *states) lastEvent(t *testing.T, step string) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ev := range slices.Backward(s.events) {
		if ev.Step == step && ev.Item == nil {
			b, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
	return ""
}

type answerWith engine.Answer

func (a answerWith) Ask(context.Context, engine.Question) (engine.Answer, error) {
	return engine.Answer(a), nil
}

func TestAHumanChoiceOfStopInAnyCaseStopsTheRun(t *testing.T) {
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "0.1.0"
name = "t"

[[step.approve]]
kind = "human"
description = "Asks a person to go on."
ask = "Go on?"
choices = ["Go", "Stop"]

[[step.after]]
kind = "shell"
description = "Runs after the answer."
needs = ["approve"]
run = ["true"]
`), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, answer := range []engine.Answer{{Action: "Stop"}, {Action: "STOP"}, {Text: "stop"}} {
		st := &states{}
		e := &engine.Engine{File: f, Runners: Runners(), Observer: st, Attention: answerWith(answer), RunDir: t.TempDir(), Output: &bytes.Buffer{}}
		if code := e.Run(context.Background()); code != 1 || st.get("after").Status == engine.Passed {
			t.Errorf("%+v: exit %d, after %+v", answer, code, st.get("after"))
		}
	}
}
