package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/modelcontextprotocol/go-sdk/mcp"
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
	return runLooprailWith(t, text, inputs, att, Runners())
}

// runLooprailWith runs the looprail as runLooprailAsking does, with runners.
func runLooprailWith(t *testing.T, text string, inputs map[string]any, att engine.Attention, runners map[string]engine.Runner) runResult {
	t.Helper()
	decls := ""
	for k := range inputs {
		decls += k + " = { description = \"The " + k + ".\", schema = { type = \"string\" } }\n"
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n[inputs.static]\n"+decls+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	st := &states{}
	var out bytes.Buffer
	runDir := t.TempDir()
	e := &engine.Engine{File: f, Inputs: inputs, Runners: runners, Observer: st, Attention: att, RunDir: runDir, Output: &out}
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
	var got []string
	var block string
	for _, rec := range shellRecords(t, r.runDir, "a~1") {
		got = append(got, rec.Kind+" "+rec.Text+" "+string(rec.Data))
		if rec.Kind == logs.KindCall {
			block = rec.Block
			if block != strconv.FormatUint(rec.Seq, 10) {
				t.Errorf("call %+v, want its seq as its block", rec)
			}
		} else if rec.Block != block {
			t.Errorf("result %+v, want the block %q of its call", rec, block)
		}
	}
	want := []string{
		`call echo one > f {"index":0}`, `result exit 0 {"index":0,"exit":0}`,
		`call echo two >> f {"index":1}`, `result exit 0 {"index":1,"exit":0}`,
		`call cat f {"index":2}`, `result exit 0 {"index":2,"exit":0}`,
		`call echo to-stderr >&2 {"index":3}`, `result exit 0 {"index":3,"exit":0}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("records %q", got)
	}
	noShellFiles(t, r.runDir)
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
	if got := r.st.get("a").Error; got != "run[1] (exit 3) exited 3" {
		t.Errorf("error %q", got)
	}
	noShellFiles(t, r.runDir)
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
	if len(lines) != 81 || lines[0] != "run[0] (seq 1 200; echo boom >&2; exit 1) exited 1" || lines[1] != "122" || lines[80] != "boom" {
		t.Errorf("error %q", got)
	}
	if strings.Contains(got, r.runDir) {
		t.Errorf("the error names the log folder: %q", got)
	}

	r = runLooprail(t, "[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"head -c 20000 /dev/zero | tr '\\\\0' x; echo; echo end; exit 1\"]\n", nil)
	got = r.st.get("a").Error
	if len(got) > 8<<10+200 || !strings.HasSuffix(got, "\nend") || strings.Contains(got, "\nxxx") {
		t.Errorf("a long line cut short at the start stays in: %d bytes, %q", len(got), got[:min(len(got), 200)])
	}
}

// shellRecords is the records of the producer folder producer, as a~1,
// in the run folder dir.
func shellRecords(t *testing.T, dir, producer string) []logs.Record {
	t.Helper()
	recs, err := logs.Tail(dir, math.MaxInt, logs.NoNested(), logs.OnlyProducer(producer))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// countKind counts the records of kind in recs.
func countKind(recs []logs.Record, kind string) int {
	n := 0
	for _, r := range recs {
		if r.Kind == kind {
			n++
		}
	}
	return n
}

// noShellFiles fails when a run-*.log or a command's output file is left
// anywhere in the run folder dir.
func noShellFiles(t *testing.T, dir string) {
	t.Helper()
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (strings.HasPrefix(d.Name(), "run-") && strings.HasSuffix(d.Name(), ".log") || strings.HasPrefix(d.Name(), "output-")) {
			t.Errorf("%s is left", path)
		}
		return nil
	})
}

func TestShellKeepsTheWholeOutputOfAFailedCommand(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo fine", "seq 1 5000; exit 2"]
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	recs := shellRecords(t, r.runDir, "a~1")
	var kinds []string
	var text strings.Builder
	block := ""
	for _, rec := range recs {
		if rec.Source != logs.SourceShell {
			t.Errorf("record %+v is not from the shell", rec)
		}
		if len(kinds) == 0 || kinds[len(kinds)-1] != rec.Kind {
			kinds = append(kinds, rec.Kind)
		}
		if rec.Kind != logs.KindOutput {
			continue
		}
		if block == "" {
			block = rec.Block
		}
		if rec.Block != block || string(rec.Data) != `{"index":1}` {
			t.Errorf("output record %+v", rec)
		}
		text.WriteString(rec.Text)
	}
	if !slices.Equal(kinds, []string{"call", "result", "call", "result", "output"}) {
		t.Errorf("kinds %q", kinds)
	}
	var want strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&want, "%d\n", i)
	}
	if want.Len() <= tailBytes || text.String() != want.String() {
		t.Errorf("the output records hold %d bytes, want %d", text.Len(), want.Len())
	}
	if res := recs[3]; res.Text != "exit 2" || string(res.Data) != `{"index":1,"exit":2}` {
		t.Errorf("result %+v", res)
	}
	if got := r.st.get("a").Error; !strings.HasSuffix(got, "\n5000") {
		t.Errorf("error %q", got[max(0, len(got)-200):])
	}
	noShellFiles(t, r.runDir)
}

func TestShellKeepsTheOutputOfAKilledCommand(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo dying; kill -9 $$"]
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	var got []string
	for _, rec := range shellRecords(t, r.runDir, "a~1") {
		got = append(got, rec.Kind+" "+rec.Text+" "+string(rec.Data))
	}
	want := []string{`call echo dying; kill -9 $$ {"index":0}`, `result killed: signal: killed {"index":0,"exit":-1}`, `output dying` + "\n" + ` {"index":0}`}
	if !slices.Equal(got, want) {
		t.Errorf("records %q", got)
	}
	noShellFiles(t, r.runDir)
}

func TestShellGateKeepsTheOutputOfARejectedCommandOnly(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell-gate"
description = "Checks a."
accept_exit = [0, 1]
run = ["echo accepted; exit 1", "echo rejected; exit 3"]
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	var out []string
	for _, rec := range shellRecords(t, r.runDir, "a~1") {
		if rec.Kind == logs.KindOutput {
			out = append(out, rec.Text)
		}
	}
	if !slices.Equal(out, []string{"rejected\n"}) {
		t.Errorf("output records %q", out)
	}
}

func TestShellLogOfAFailedForEachItemIsTheItemsFolder(t *testing.T) {
	att := &asked{}
	r := runLooprailAsking(t, `
[[step.list]]
kind = "shell"
description = "Lists."
run = ["echo '{\"items\": [{\"name\": \"a\"}, {\"name\": \"b\"}]}' > \"$LOOPRAIL_OUTPUTS\""]

[step.list.outputs]
items = {
  description = "The items.",
  schema = {
    type = "array",
    items = { type = "object", required = ["name"], properties = { name = { type = "string" } } }
  }
}

[[step.each]]
kind = "shell"
description = "Runs each."
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
run = ["echo item {{ each.name }}; test {{ each.name }} = a"]
`, nil, att)
	if r.code != 1 {
		t.Fatalf("exit %d: %+v", r.code, r.st.get("each"))
	}
	dir := filepath.Join(r.runDir, "logs", "0001", "each~1~1")
	if len(att.qs) != 1 || att.qs[0].Failure == nil || att.qs[0].Failure.Log != dir {
		t.Errorf("questions %+v, want the log %s", att.qs, dir)
	}
	if got := r.st.get("each").Error; strings.Contains(got, dir) {
		t.Errorf("the error names the log folder: %q", got)
	}
	var out []string
	for _, rec := range shellRecords(t, r.runDir, "each~1~1") {
		if rec.Kind == logs.KindOutput {
			out = append(out, rec.Text)
		}
	}
	if !slices.Equal(out, []string{"item b\n"}) {
		t.Errorf("output records %q", out)
	}
	noShellFiles(t, r.runDir)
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
			err:  "output msg: \"far too long\" is 12 characters, above maxLength 5",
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
			err:  `output labels: "a" is not an array`,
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
msg = { description = "The msg.", schema = { type = "string", maxLength = 5 } }
n = { description = "The n.", schema = { type = "integer" } }
labels = { description = "The labels.", schema = { type = "array" } }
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
labels = { description = "The labels.", schema = { type = "array" } }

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
spec_version = "1.0.0"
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

	st := &states{}
	e := &engine.Engine{File: f, Runners: Runners(), Observer: st, Attention: nobodyToAsk{}, RunDir: t.TempDir(), Output: &bytes.Buffer{}}
	want := "step approve asks a person, and nobody can be asked: Go on?"
	if code := e.Run(context.Background()); code != 1 || st.get("approve").Error != want || st.get("after").Status == engine.Passed {
		t.Errorf("nobody to ask: exit %d, approve %+v, after %+v", code, st.get("approve"), st.get("after"))
	}
}

// nobodyToAsk is the Attention of a run nobody watches.
type nobodyToAsk struct{}

func (nobodyToAsk) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	return engine.Answer{}, &engine.NobodyError{Step: q.Step, Item: q.Item, Ask: q.Ask}
}

// outputLog reads the output.log of the one run of step in the run folder
// dir.
func outputLog(t *testing.T, dir, step string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "steps", step, "*", OutputLog))
	if err != nil || len(files) != 1 {
		t.Fatalf("output.log of %s: %q, %v", step, files, err)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestShellKeepsTheOutputOfEveryCommandInOutputLog(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo one; echo err-one >&2", "echo two"]
`, nil)
	if r.code != 0 {
		t.Fatalf("exit %d: %+v", r.code, r.st.get("a"))
	}
	want := "$ echo one; echo err-one >&2\none\nerr-one\n$ echo two\ntwo\n"
	if got := outputLog(t, r.runDir, "a"); got != want {
		t.Errorf("output.log holds %q, want %q", got, want)
	}
}

func TestShellOutputLogHoldsTheWholeOutputOfAFailedCommandAndEveryRetry(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
retries = 1
run = ["echo fine", "seq 1 5000; exit 2"]
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	var seq strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&seq, "%d\n", i)
	}
	want := "looprail: attempt 1 of 2\n$ echo fine\nfine\n$ seq 1 5000; exit 2\n" + seq.String() +
		"looprail: attempt 2 of 2\n$ echo fine\nfine\n$ seq 1 5000; exit 2\n" + seq.String()
	if got := outputLog(t, r.runDir, "a"); got != want {
		t.Errorf("output.log holds %d bytes, want %d", len(got), len(want))
	}
	var out strings.Builder
	for _, rec := range shellRecords(t, r.runDir, "a~1") {
		if rec.Kind == logs.KindOutput {
			out.WriteString(rec.Text)
		}
	}
	if out.String() != seq.String()+seq.String() {
		t.Errorf("the output records hold %d bytes, want %d", out.Len(), 2*seq.Len())
	}
	if got := r.st.get("a").Error; !strings.HasSuffix(got, "\n5000") {
		t.Errorf("error %q", got[max(0, len(got)-200):])
	}
}

func TestShellOutputLogGrowsWhileACommandRuns(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n[inputs.static]\n"+`
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo first; while [ ! -f `+gate+` ]; do sleep 0.02; done; echo last"]
`), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	runDir := t.TempDir()
	var out bytes.Buffer
	e := &engine.Engine{File: f, Runners: Runners(), Observer: &states{}, RunDir: runDir, Output: &out}
	done := make(chan int)
	go func() { done <- e.Run(context.Background()) }()
	var seen string
	for range 500 {
		files, _ := filepath.Glob(filepath.Join(runDir, "steps", "a", "*", OutputLog))
		if len(files) == 1 {
			b, _ := os.ReadFile(files[0])
			if seen = string(b); strings.Contains(seen, "first\n") {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := os.WriteFile(gate, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if want := "first\n"; !strings.HasSuffix(seen, want) {
		t.Errorf("before the command ended, output.log held %q", seen)
	}
	if got := outputLog(t, runDir, "a"); !strings.HasSuffix(got, "first\nlast\n") {
		t.Errorf("output.log holds %q", got)
	}
}

func TestShellOutputLogHidesSecrets(t *testing.T) {
	const secret = "s3cr3t-token-value"
	t.Setenv("LOOPRAIL_TEST_TOKEN", secret)
	t.Setenv(MCPServersEnv, `[{"name":"srv","command":"srv-mcp","env":["LOOPRAIL_TEST_TOKEN"]}]`)
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["printf 'token %s, ' \"$LOOPRAIL_TEST_TOKEN\"; sleep 0.1; echo \"again $LOOPRAIL_TEST_TOKEN\"; exit 3"]
`, nil)
	got := outputLog(t, r.runDir, "a")
	if strings.Contains(got, secret) || !strings.Contains(got, "token [env.LOOPRAIL_TEST_TOKEN], again [env.LOOPRAIL_TEST_TOKEN]\n") {
		t.Errorf("output.log holds %q", got)
	}
	for _, rec := range shellRecords(t, r.runDir, "a~1") {
		if strings.Contains(rec.Text, secret) || strings.Contains(string(rec.Data), secret) {
			t.Errorf("record %+v holds the secret", rec)
		}
	}
}

// Every event of a shell step that ran, and of each of its for_each items,
// names the folder of its log records and its output.log, relative to the
// run folder, and they hold what the step and each item did.
func TestAStepEventNamesTheLogAndTheOutputLogOfItsRun(t *testing.T) {
	r := runLooprail(t, `
[[step.list]]
kind = "shell"
description = "Lists."
run = ["echo listing; echo '{\"items\": [{\"name\": \"a\"}, {\"name\": \"b\"}]}' > \"$LOOPRAIL_OUTPUTS\""]

[step.list.outputs]
items = {
  description = "The items.",
  schema = {
    type = "array",
    items = { type = "object", required = ["name"], properties = { name = { type = "string" } } }
  }
}

[[step.each]]
kind = "shell"
description = "Runs each."
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
run = ["echo item {{ each.name }}"]
`, nil)
	if r.code != 0 {
		t.Fatalf("exit %d: %+v", r.code, r.st.get("each"))
	}
	r.st.mu.Lock()
	evs := slices.Clone(r.st.events)
	r.st.mu.Unlock()
	want := map[string]string{"list": "listing\n", "each[0]": "item a\n", "each[1]": "item b\n"}
	seen := map[string]bool{}
	for _, ev := range evs {
		key := ev.Step
		if ev.Item != nil {
			key = fmt.Sprintf("%s[%d]", ev.Step, *ev.Item)
		}
		if ev.Step == "each" && ev.Item == nil {
			if ev.Log != "" || ev.OutputLog != "" {
				t.Errorf("the for_each step's own event names %q and %q", ev.Log, ev.OutputLog)
			}
			continue
		}
		if ev.Status == engine.Pending {
			continue
		}
		seen[key] = true
		if ev.Log == "" || filepath.IsAbs(ev.Log) || ev.OutputLog == "" || filepath.IsAbs(ev.OutputLog) {
			t.Fatalf("%s %s: log %q, output_log %q", key, ev.Status, ev.Log, ev.OutputLog)
		}
		recs, err := filepath.Glob(filepath.Join(r.runDir, ev.Log, "*.jsonl"))
		if err != nil || len(recs) == 0 {
			t.Errorf("%s: %s holds no records: %v", key, ev.Log, err)
		}
		b, err := os.ReadFile(filepath.Join(r.runDir, ev.OutputLog))
		if err != nil || !strings.HasSuffix(string(b), want[key]) {
			t.Errorf("%s: %s holds %q, %v", key, ev.OutputLog, b, err)
		}
	}
	for key := range want {
		if !seen[key] {
			t.Errorf("no event of %s that ran", key)
		}
	}
}

func TestShellTextOutputsAreReadBySchema(t *testing.T) {
	for _, tt := range []struct {
		line string
		err  string
		want any
	}{
		{line: "ok=true", want: true},
		{line: "ok=false", want: false},
		{line: "ok=1", err: `output ok: 1 is not true or false`},
		{line: "ok=TRUE", err: `output ok: "TRUE" is not true or false`},
		{line: "n=2.0", want: int64(2)},
		{line: "n=0", err: "output n: 0 is below minimum 1"},
	} {
		name, _, _ := strings.Cut(tt.line, "=")
		r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo `+tt.line+` > $LOOPRAIL_OUTPUTS"]

[step.a.outputs]
`+name+` = { description = "The value.", schema = { type = "`+map[string]string{"ok": "boolean", "n": "integer"}[name]+`"`+map[string]string{"n": ", minimum = 1"}[name]+` } }
`, nil)
		st := r.st.get("a")
		if tt.err != "" {
			if r.code != 1 || !strings.Contains(st.Error, tt.err) {
				t.Errorf("%s: exit %d, error %q, want %q", tt.line, r.code, st.Error, tt.err)
			}
			continue
		}
		if r.code != 0 || st.Outputs[name] != tt.want {
			t.Errorf("%s: exit %d, %s = %#v, want %#v (%s)", tt.line, r.code, name, st.Outputs[name], tt.want, st.Error)
		}
	}
}

// replyConv is a session that keeps its first prompt and replies with
// reply.
type replyConv struct {
	reply  string
	mu     sync.Mutex
	prompt string
}

func (c *replyConv) Prompt(_ context.Context, text string) (harness.Turn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.prompt == "" {
		c.prompt = text
	}
	return harness.Turn{Text: c.reply}, nil
}

func (c *replyConv) BackgroundTasks() bool      { return false }
func (c *replyConv) SetIdleLimit(time.Duration) {}
func (c *replyConv) Exited() bool               { return false }
func (c *replyConv) Close() error               { return nil }

// An agent cannot tell a run nobody watches from one a person does: its
// prompt.md, its MCP servers and the ask_human tool they serve, with its
// description and schemas, are byte for byte the same.
func TestAnAgentSeesTheSameAskToolWithNobodyToAsk(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+strings.ReplaceAll(codeStep, "%CODE", `["fake-acp"]`)), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	seen := func(att engine.Attention) (prompt, servers, tools string) {
		t.Helper()
		conv := &replyConv{reply: `{"message":"fixed it"}`}
		var specs []harness.MCPServer
		agent := Agent{self: []string{"/bin/looprail"}, spawn: func(_ context.Context, sp harness.Spec) (conversation, error) {
			specs = sp.MCPServers
			return conv, nil
		}}
		runners := Runners()
		runners[spec.KindAgent] = agent
		runDir := t.TempDir()
		e := &engine.Engine{File: f, Inputs: map[string]any{"issue": int64(1)}, Runners: runners, Attention: att, Observer: &states{}, RunDir: runDir, Output: &bytes.Buffer{}}
		if code := e.Run(context.Background()); code != 0 {
			t.Fatalf("exit %d", code)
		}
		b, err := os.ReadFile(filepath.Join(runDir, "steps", "code", "1", "prompt.md"))
		if err != nil || string(b) != conv.prompt {
			t.Fatalf("prompt.md %q, %v, the session got %q", b, err, conv.prompt)
		}
		var socket string
		for i, m := range specs {
			if m.Name == AskToolsServerName {
				socket = m.Args[len(m.Args)-1]
				specs[i].Args = append(slices.Clone(m.Args[:len(m.Args)-1]), "SOCKET")
			}
		}
		if socket == "" {
			t.Fatalf("the session got no %s: %+v", AskToolsServerName, specs)
		}
		server := mcp.NewServer(&mcp.Implementation{Name: AskToolsServerName, Version: "test"}, nil)
		(&AskTools{socket: socket}).Register(server)
		st, ct := mcp.NewInMemoryTransports()
		ss, err := server.Connect(context.Background(), st, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ss.Close()
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		list, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := json.Marshal(specs)
		l, _ := json.Marshal(list.Tools)
		return strings.ReplaceAll(string(b), runDir, "RUN"), string(s), string(l)
	}
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) { return engine.Answer{Text: "blue"}, nil }}
	prompt, servers, tools := seen(p)
	nPrompt, nServers, nTools := seen(nobodyToAsk{})
	if !strings.Contains(prompt, AskHumanTool) || !strings.Contains(tools, askDescription) {
		t.Fatalf("an attended agent is not offered %s: %s\n%s", AskHumanTool, prompt, tools)
	}
	if nPrompt != prompt || nServers != servers || nTools != tools {
		t.Errorf("with nobody to ask the agent sees\n%s\n%s\n%s\nnot\n%s\n%s\n%s", nPrompt, nServers, nTools, prompt, servers, tools)
	}
}
