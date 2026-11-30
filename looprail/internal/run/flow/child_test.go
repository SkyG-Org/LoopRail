package flow

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

type childFront struct {
	mu      sync.Mutex
	outputs map[string]map[string]any
	inputs  map[string]map[string]any
	events  []engine.Event
	asked   []engine.Question
	// answer answers each question; with none, every answer is stop.
	answer func(engine.Question) engine.Answer
}

func (f *childFront) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, q)
	if f.answer == nil {
		return engine.Answer{Action: engine.ActionStop}, nil
	}
	return f.answer(q), nil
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
	f.events = append(f.events, ev)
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
	write("child.toml", `[metadata]
spec_version = "1.0.0"
name = "child"
[inputs.static]
ticket = { description = "The ticket.", schema = { type = "integer" } }
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["printf '{\"verdict\":\"fine %s\"}' {{ inputs.ticket }} > \"$LOOPRAIL_OUTPUTS\""]
[step.probe.outputs]
verdict = { description = "What it found.", schema = { type = "string" } }
`)
	parent := write("parent.toml", `[metadata]
spec_version = "1.0.0"
name = "parent"
[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["printf '{\"items\":[{\"ticket\":7},{\"ticket\":8}]}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
items = {
  description = "The tickets.",
  schema = {
    type = "array",
    items = { type = "object", required = ["ticket"], properties = { ticket = { type = "integer" } } }
  }
}
[[step.w]]
kind = "looprail"
description = "Runs the child on each ticket."
looprail = "child.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`)
	f, err := spec.Load(parent)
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
	// A child's step names its log and its output.log relative to the
	// parent's run folder.
	runDir, ran := filepath.Join(dir, "run"), 0
	for _, ev := range front.events {
		if ev.Step != "w[1]/probe" || ev.Status != engine.Passed {
			continue
		}
		ran++
		if recs, _ := filepath.Glob(filepath.Join(runDir, ev.Log, "*.jsonl")); len(recs) == 0 {
			t.Errorf("log %q holds no records", ev.Log)
		}
		if b, err := os.ReadFile(filepath.Join(runDir, ev.OutputLog)); err != nil || !strings.HasPrefix(string(b), "$ printf") {
			t.Errorf("output_log %q holds %q, %v", ev.OutputLog, b, err)
		}
	}
	if ran == 0 {
		t.Error("no event of w[1]/probe passed")
	}
}

type fakeSession struct {
	id     int
	closed *atomic.Int32
}

func (s *fakeSession) Close() error {
	s.closed.Add(1)
	return nil
}

func (s *fakeSession) Exited() bool { return false }

// poolAgent stands in for the agent kind: it takes its named agent's session
// from the pool and notes which one each unit used.
type poolAgent struct {
	mu      sync.Mutex
	started int
	closed  atomic.Int32
	used    map[string]int
}

func (a *poolAgent) Run(ctx context.Context, t *engine.Task) engine.Result {
	if t.Session == nil {
		return engine.Result{Err: fmt.Errorf("agent %s is not pooled", t.Step.Agent.Name)}
	}
	var sessSpec engine.SessionSpec
	a.mu.Lock()
	defer a.mu.Unlock()
	s, _ := t.Session.Session(sessSpec).(*fakeSession)
	if s == nil {
		a.started++
		s = &fakeSession{id: a.started, closed: &a.closed}
		t.Session.Keep(sessSpec, s)
	}
	a.used[engine.ItemPath(t.Within, "", nil)+"/"+t.Step.Name] = s.id
	return engine.Result{}
}

func TestNestedLooprailsShareTheItemsSessions(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("brief.md", "Do it.\n")
	write("code-loop.toml", `[metadata]
spec_version = "1.0.0"
name = "code-loop"
[agents.helper]
lifetime = "item"
[[agents.helper.llm]]
provider = "claude"
[[step.code]]
kind = "agent"
description = "Codes."
agent = { name = "coder" }
brief = "brief.md"
[[step.help]]
kind = "agent"
description = "Helps."
needs = ["code"]
agent = { name = "helper" }
brief = "brief.md"
`)
	write("ticket.toml", `[metadata]
spec_version = "1.0.0"
name = "ticket"
[inputs.static]
ticket = { description = "The ticket.", schema = { type = "integer" } }
[[step.plan]]
kind = "agent"
description = "Plans."
agent = { name = "coder" }
brief = "brief.md"
[[step.loop]]
kind = "looprail"
description = "Runs the code loop."
needs = ["plan"]
looprail = "code-loop.toml"
`)
	parent := write("parent.toml", `[metadata]
spec_version = "1.0.0"
name = "parent"
[agents.coder]
lifetime = "item"
[[agents.coder.llm]]
provider = "claude"
[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["printf '{\"items\":[{\"ticket\":7},{\"ticket\":8}]}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
items = {
  description = "The tickets.",
  schema = {
    type = "array",
    items = { type = "object", required = ["ticket"], properties = { ticket = { type = "integer" } } }
  }
}
[[step.w]]
kind = "looprail"
description = "Runs each ticket."
looprail = "ticket.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`)
	f, err := spec.Load(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	agent := &poolAgent{used: map[string]int{}}
	front := &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}
	code, err := Run(context.Background(), Config{
		File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: front, Output: io.Discard,
		runners: map[string]engine.Runner{spec.KindAgent: agent},
	})
	if err != nil || code != 0 {
		t.Fatalf("run: exit %d, %v", code, err)
	}
	u := agent.used
	for _, item := range []string{"w[0]", "w[1]"} {
		if u[item+"/plan"] == 0 || u[item+"/plan"] != u[item+"/code"] {
			t.Errorf("%s: plan and the nested code used sessions %d and %d, want the same one: %v", item, u[item+"/plan"], u[item+"/code"], u)
		}
		if u[item+"/help"] == 0 || u[item+"/help"] == u[item+"/code"] {
			t.Errorf("%s: the child-only helper used session %d, want one of its own: %v", item, u[item+"/help"], u)
		}
	}
	if u["w[0]/code"] == u["w[1]/code"] || u["w[0]/help"] == u["w[1]/help"] {
		t.Errorf("sibling items share a session: %v", u)
	}
	if agent.started != 4 || agent.closed.Load() != 4 {
		t.Errorf("started %d sessions and closed %d, want 4 and 4", agent.started, agent.closed.Load())
	}
}

// recordFront is a childFront that also hears every record.
type recordFront struct {
	childFront
	recs []logs.Record
}

func (f *recordFront) Record(r logs.Record) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recs = append(f.recs, r)
}

func TestARecordObserverHearsTheChildRunsWithTheirPrefix(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("child.toml", `[metadata]
spec_version = "1.0.0"
name = "child"
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["true"]
`)
	parent := write("parent.toml", `[metadata]
spec_version = "1.0.0"
name = "parent"
[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["printf '{\"items\":[1,2]}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
items = { description = "The tickets.", schema = { type = "array" } }
[[step.w]]
kind = "looprail"
description = "Runs the child on each ticket."
looprail = "child.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`)
	f, err := spec.Load(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	front := &recordFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}
	run := filepath.Join(dir, "run")
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: run, Mode: Fresh, Front: front, Output: io.Discard})
	if err != nil || code != 0 {
		t.Fatalf("run: exit %d, %v", code, err)
	}
	for _, item := range []string{"0", "1"} {
		child := filepath.Join(run, "steps", "w", "1", "items", item, "run", "logs", "0001", logs.RunProducer, "000001.jsonl")
		if _, err := os.Stat(child); err != nil {
			t.Errorf("the looprail step's run has no log of its own: %v", err)
		}
	}
	written, err := logs.Tail(run, math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}
	key := func(r logs.Record) string { return fmt.Sprintf("%s %s %d %s", r.Step, r.Kind, r.Seq, r.Text) }
	var heard, want []string
	for _, r := range front.recs {
		heard = append(heard, key(r))
	}
	for _, r := range written {
		want = append(want, key(r))
	}
	slices.Sort(heard)
	slices.Sort(want)
	if !slices.Equal(heard, want) {
		t.Errorf("heard\n%v\nwant\n%v", heard, want)
	}
	if !slices.ContainsFunc(heard, func(k string) bool {
		return strings.HasPrefix(k, "w[1]/probe step ") && strings.HasSuffix(k, " passed")
	}) {
		t.Errorf("no prefixed record of w[1]/probe passing in %v", heard)
	}
}

// A gate that sends the run back over a looprail step runs its looprail
// again, and the steps of each loop's run carry that loop in their loop
// path, so a front end keeps the loops apart.
func TestEachLoopOfALooprailStepCarriesItsLoop(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("child.toml", `[metadata]
spec_version = "1.0.0"
name = "child"
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["true"]
`)
	parent := write("parent.toml", `[metadata]
spec_version = "1.0.0"
name = "parent"
[[step.w]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
[[step.again]]
kind = "shell-gate"
description = "Sends the run back to w once."
needs = ["w"]
run = ["test -f `+filepath.Join(dir, "marker")+` || { touch `+filepath.Join(dir, "marker")+`; exit 1; }"]
accept_exit = [0]
on_fail = "w"
max_loops = 2
`)
	f, err := spec.Load(parent)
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
	var got []string
	for _, ev := range front.events {
		if ev.Step == "w/probe" && ev.Status == engine.Passed {
			got = append(got, ev.LoopPath)
		}
		if ev.Step == "again" && ev.LoopPath != "" {
			t.Errorf("a step of the run itself has the loop path %q", ev.LoopPath)
		}
	}
	if !slices.Equal(got, []string{"w@1/probe", "w@2/probe"}) {
		t.Errorf("w/probe passed with the loop paths %v", got)
	}
}
