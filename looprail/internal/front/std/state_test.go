package std

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stateParent counts its rounds and sets its mode in one shell step of
// several commands, then runs stateChild on each part, and its gate sends
// the run back to the child once.
const stateParent = `[metadata]
spec_version = "0.5.0"
name = "parent"

[state.round]
type = "int"
description = "How many rounds ran."

[state.mode]
type = "enum"
description = "How hard to check."
values = ["quick", "full"]
default = "quick"

[[step.seed]]
kind = "shell"
description = "Counts the round, reads the state, and sets the mode."
run = [
  "R={{ state.round }}; echo round=$((R + 1)) >> $LOOPRAIL_STATE_UPDATES",
  "grep -q '\"round\":1' $LOOPRAIL_STATE",
  "echo mode=full >> $LOOPRAIL_STATE_UPDATES",
  "printf '{\"parts\":[{\"part\":\"a\"},{\"part\":\"b\"}]}' > \"$LOOPRAIL_OUTPUTS\"",
]
[step.seed.outputs]
parts = { type = "list", description = "The parts.", items = { part = { type = "string" } } }

[[step.checks]]
kind = "looprail"
description = "Checks each part."
looprail = "child.toml"
needs = ["seed"]
for_each = "{{ steps.seed.outputs.parts }}"

[[step.gate]]
kind = "shell-gate"
description = "Sends the checks back once."
needs = ["checks"]
run = ["test -f again || { touch again; false; }"]
accept_exit = [0]
on_fail = "checks"
max_loops = 3
`

const stateChild = `[metadata]
spec_version = "0.5.0"
name = "child"

[inputs.static]
part = { type = "string", description = "The part." }

[state.errors]
type = "list"
description = "The open errors."
items = { file = { type = "string" } }

[[step.check]]
kind = "shell"
description = "Finds an error."
run = ["P={{ inputs.part }}; printf 'errors+={\"file\": \"%s.go\"}\\n' \"$P\" >> $LOOPRAIL_STATE_UPDATES"]

[[step.fix]]
kind = "shell"
description = "Reads the errors and clears them."
needs = ["check"]
run = ["grep -q errors $LOOPRAIL_STATE", "echo 'errors=[]' >> $LOOPRAIL_STATE_UPDATES"]

[outputs.left]
description = "The errors left."
from = "{{ state.errors }}"
`

// decoded are the lines, each as events.Decode gives it.
func decoded(t *testing.T, w *lineLog) []events.Line {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []events.Line
	for _, raw := range w.lines {
		line, err := events.Decode([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		out = append(out, line)
	}
	return out
}

// stopper answers each question a Std writes with stop, on its replies.
type stopper struct {
	*lineLog
	replies io.Writer
}

func (w stopper) Write(p []byte) (int, error) {
	var q struct {
		Event string `json:"event"`
		ID    string `json:"id"`
	}
	if json.Unmarshal(p, &q) == nil && q.Event == "question" {
		go io.WriteString(w.replies, `{"answer":"`+q.ID+`","action":"stop"}`+"\n")
	}
	return w.lineLog.Write(p)
}

// runSession runs f in dir under a new Std that sends the run events, as
// one session of a run, and returns its lines. A question is answered
// with stop.
func runSession(t *testing.T, f *spec.File, dir string, mode flow.Mode) ([]events.Line, int) {
	t.Helper()
	out := &lineLog{}
	inR, inW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	s := New(inR, stopper{lineLog: out, replies: inW}, WithRunEvents())
	s.Begin(f, ".")
	code, err := flow.Run(context.Background(), flow.Config{File: f, Static: map[string]any{}, Dir: dir, Mode: mode, Front: s, Output: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	return decoded(t, out), code
}

func loadStateFiles(t *testing.T, files map[string]string, main string) (*spec.File, string) {
	t.Helper()
	work := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(work, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(work)
	f, err := spec.Load(filepath.Join(work, main))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(work); err != nil {
		t.Fatal(err)
	}
	return f, work
}

func stateEvents(lines []events.Line) []*events.State {
	var out []*events.State
	for _, l := range lines {
		if st, ok := l.Value.(*events.State); ok {
			out = append(out, st)
		}
	}
	return out
}

// plain is v through JSON, as a reader of the line sees it.
func plain(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheDesignNamesTheStateAndWhatEachStepReads(t *testing.T) {
	f, _ := loadStateFiles(t, map[string]string{"parent.toml": stateParent, "child.toml": stateChild}, "parent.toml")
	d := Design(f, ".")
	if got := plain(t, d.State); !reflect.DeepEqual(got, plain(t, []events.DesignState{
		{Name: "round", Type: "int", Description: "How many rounds ran.", Default: 0},
		{Name: "mode", Type: "enum", Description: "How hard to check.", Default: "quick", Values: []string{"quick", "full"}},
	})) {
		t.Errorf("state %v", got)
	}
	steps := map[string]events.DesignStep{}
	for _, s := range d.Steps {
		steps[s.Step] = s
	}
	if s := steps["seed"]; !reflect.DeepEqual(s.State, []string{"round"}) || !s.StateFile || s.Takes != nil {
		t.Errorf("seed %+v: it references state.round and reads $LOOPRAIL_STATE", s)
	}
	checks := steps["checks"]
	if !reflect.DeepEqual(checks.Takes, []events.DesignTake{{Step: "seed", Output: "parts"}}) || checks.State != nil || checks.StateFile {
		t.Errorf("checks %+v: it takes seed's parts", checks)
	}
	if got := plain(t, checks.Runs.State); !reflect.DeepEqual(got, plain(t, []events.DesignState{
		{Name: "errors", Type: "list", Description: "The open errors.", Default: []any{}, Items: []events.DesignStateItem{{Name: "file", Type: "string"}}},
	})) {
		t.Errorf("the child's state %v", got)
	}
	if !reflect.DeepEqual(checks.Runs.StateOutputs, map[string]string{"left": "errors"}) {
		t.Errorf("state_outputs %v", checks.Runs.StateOutputs)
	}
	if s := steps["checks/check"]; s.StateFile || s.State != nil {
		t.Errorf("checks/check %+v: it only writes the updates file", s)
	}
	if !steps["checks/fix"].StateFile {
		t.Errorf("checks/fix %+v: it reads $LOOPRAIL_STATE", steps["checks/fix"])
	}
	if steps["gate"].StateFile {
		t.Errorf("gate %+v reads no state", steps["gate"])
	}
}

func TestAFileWithNoStateSendsNoStateEvent(t *testing.T) {
	noState := `[metadata]
spec_version = "0.5.0"
name = "plain"

[[step.list]]
kind = "shell"
description = "Lists."
run = ["printf '{\"n\":1}' > \"$LOOPRAIL_OUTPUTS\"", "echo $LOOPRAIL_STATE"]
[step.list.outputs]
n = { type = "int", description = "A number." }

[[step.use]]
kind = "shell"
description = "Uses it."
needs = ["list"]
run = ["test {{ steps.list.outputs.n }} = 1"]
`
	f, work := loadStateFiles(t, map[string]string{"plain.toml": noState}, "plain.toml")
	lines, code := runSession(t, f, filepath.Join(work, "run"), flow.Fresh)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, l := range lines {
		switch v := l.Value.(type) {
		case *events.State:
			t.Errorf("a state event came: %+v", v)
		case *events.Step:
			if v.StartState != "" {
				t.Errorf("step %s names a start state %q", v.Step, v.StartState)
			}
		case *events.Design:
			b, _ := json.Marshal(v)
			for _, key := range []string{`"state"`, `"state_file"`, `"takes"`, `"state_outputs"`} {
				if bytes.Contains(b, []byte(key)) {
					t.Errorf("the design holds %s: %s", key, b)
				}
			}
		}
	}
}

func TestEachRunSendsItsStateAndEachStepRunItsStart(t *testing.T) {
	f, work := loadStateFiles(t, map[string]string{"parent.toml": stateParent, "child.toml": stateChild}, "parent.toml")
	runDir := filepath.Join(work, "run")
	lines, code := runSession(t, f, runDir, flow.Fresh)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	states := stateEvents(lines)

	// Each run starts with its defaults, and a child run that starts again
	// has a loop path of its own.
	starts := map[string]any{}
	for _, st := range states {
		if st.Change == nil {
			if _, ok := starts[st.LoopPath]; ok {
				t.Errorf("%q started twice", st.LoopPath)
			}
			starts[st.LoopPath] = plain(t, st.Values)
		}
	}
	defaults := map[string]any{"errors": []any{}}
	want := map[string]any{"": map[string]any{"round": float64(0), "mode": "quick"},
		"checks@1[0]/": defaults, "checks@1[1]/": defaults, "checks@2[0]/": defaults, "checks@2[1]/": defaults}
	if !reflect.DeepEqual(starts, want) {
		t.Errorf("the runs started from %v, want %v", starts, want)
	}
	for _, st := range states {
		if wantRun := strings.NewReplacer("@1", "", "@2", "").Replace(st.LoopPath); st.Run != wantRun {
			t.Errorf("the state of %q names run %q, want %q", st.LoopPath, st.Run, wantRun)
		}
	}

	// Every state record of the logs has its event, in its run's order,
	// and the event holds the change.
	recs, err := logs.Tail(runDir, 10000)
	if err != nil {
		t.Fatal(err)
	}
	type change struct{ step, op, name string }
	fromLogs, fromEvents := map[string][]change{}, map[string][]change{}
	for _, r := range recs {
		if r.Kind != logs.KindState {
			continue
		}
		var d logs.StateData
		if err := json.Unmarshal(r.Data, &d); err != nil {
			t.Fatal(err)
		}
		run := ""
		if i := strings.LastIndex(r.LoopPath, "/"); i >= 0 {
			run = r.LoopPath[:i+1]
		}
		fromLogs[run] = append(fromLogs[run], change{r.Step, d.Op, d.Name})
	}
	for _, st := range states {
		if c := st.Change; c != nil {
			fromEvents[st.LoopPath] = append(fromEvents[st.LoopPath], change{c.Step, c.Op, c.Name})
			if _, ok := st.Values[c.Name]; !ok {
				t.Errorf("the event of %+v holds no %s: %v", c, c.Name, st.Values)
			}
		}
	}
	if len(fromLogs) == 0 || !reflect.DeepEqual(fromLogs, fromEvents) {
		t.Errorf("the logs' changes %v, the events' %v", fromLogs, fromEvents)
	}
	if got := fromEvents["checks@2[1]/"]; !reflect.DeepEqual(got, []change{{"checks[1]/check", "append", "errors"}, {"checks[1]/fix", "set", "errors"}}) {
		t.Errorf("the second loop of checks[1] changed %v", got)
	}
	for _, st := range states {
		if c := st.Change; c != nil && c.Step == "seed" && c.Name == "mode" && st.Values["mode"] != "full" {
			t.Errorf("after seed set the mode the state is %v", st.Values)
		}
	}

	// Each step run, and each item, names the state it started with, which
	// is that of the last state event of its run before it.
	last := map[string]any{}
	named := map[string]bool{}
	for _, l := range lines {
		switch v := l.Value.(type) {
		case *events.State:
			last[v.LoopPath] = plain(t, v.Values)
		case *events.Step:
			if v.Log == "" || v.Item == nil && v.Status != "running" {
				continue
			}
			key := v.Step
			if v.Item != nil {
				key += "[item]"
			}
			if v.StartState == "" {
				t.Errorf("%s (item %v) names no start state", v.Step, v.Item)
				continue
			}
			b, err := os.ReadFile(filepath.Join(runDir, filepath.FromSlash(v.StartState)))
			if err != nil {
				t.Errorf("%s: %v", v.Step, err)
				continue
			}
			var snap any
			if err := json.Unmarshal(b, &snap); err != nil {
				t.Fatal(err)
			}
			run := v.LoopPath[:strings.LastIndex(v.LoopPath, "/")+1]
			if v.Item == nil && !named[v.StartState] && !reflect.DeepEqual(snap, last[run]) {
				t.Errorf("%s started with %v, but the last state of %q before it was %v", v.Step, snap, run, last[run])
			}
			named[key], named[v.StartState] = true, true
		}
	}
	for _, step := range []string{"seed", "checks[item]", "gate", "checks[0]/check", "checks[1]/fix"} {
		if !named[step] {
			t.Errorf("%s named no start state: %v", step, named)
		}
	}

	// The shell step of several commands keeps the state it started with,
	// though its commands changed it between them.
	b, err := os.ReadFile(filepath.Join(runDir, "steps", "seed", "1", "start-state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != `{"mode":"quick","round":0}` {
		t.Errorf("seed's start state %s, want the defaults", got)
	}

	m := model.New()
	for _, l := range lines {
		m.Apply(l)
	}
	if rs := m.StateOf(""); rs == nil || rs.Changes != 2 || !reflect.DeepEqual(rs.Entries["mode"].Writers, []string{"seed"}) {
		t.Errorf("the model's state of the run: %+v", rs)
	}
	if rs := m.StateOf("checks@2[0]/"); rs == nil || rs.Run != "checks[0]/" || len(rs.Units) != 2 {
		t.Errorf("the model's state of checks@2[0]/: %+v", rs)
	}
	if s := m.Step("seed"); s == nil || s.StartState != "steps/seed/1/start-state.json" {
		t.Errorf("the model's seed: %+v", s)
	}
}

func TestAContinuedRunSendsTheStateItKept(t *testing.T) {
	text := `[metadata]
spec_version = "0.5.0"
name = "kept"

[state.count]
type = "int"
description = "A count."

[[step.a]]
kind = "shell"
description = "Counts."
run = ["echo count=5 >> $LOOPRAIL_STATE_UPDATES"]

[[step.b]]
kind = "shell"
description = "Fails until ok exists."
needs = ["a"]
run = ["test -f ok"]
`
	f, work := loadStateFiles(t, map[string]string{"kept.toml": text}, "kept.toml")
	runDir := filepath.Join(work, "run")
	first, code := runSession(t, f, runDir, flow.Fresh)
	if code == 0 {
		t.Fatal("the first session passed; b should fail")
	}
	m := model.New()
	for _, l := range first {
		m.Apply(l)
	}
	before := m.StateOf("").Values
	if fmtJSON(t, before) != `{"count":5}` {
		t.Fatalf("the first session ended with %v", before)
	}
	if err := os.WriteFile(filepath.Join(work, "ok"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	second, code := runSession(t, f, runDir, flow.Continue)
	if code != 0 {
		t.Fatalf("the continued session exited %d", code)
	}
	states := stateEvents(second)
	if len(states) != 1 || states[0].Change != nil || fmtJSON(t, states[0].Values) != `{"count":5}` {
		t.Errorf("the continued session sent %+v, want its kept count", states)
	}
	for _, l := range second {
		m.Apply(l)
	}
	if rs := m.StateOf(""); fmtJSON(t, rs.Values) != fmtJSON(t, before) || rs.Changes != 1 {
		t.Errorf("the model holds %+v after the continue, want %v and the one change", rs, before)
	}
}

func fmtJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
