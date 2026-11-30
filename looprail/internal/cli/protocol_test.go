package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

func TestStdForEachQuestionsAnsweredByID(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "1.0.0"
name = "ids"

[[step.list]]
kind = "shell"
description = "Runs list."
run = ["""echo '{"names":["a","b"]}' > $LOOPRAIL_OUTPUTS"""]

[step.list.outputs]
names = { description = "The names.", schema = { type = "array" } }

[[step.review]]
kind = "human"
description = "Runs review."
needs = ["list"]
for_each = "{{ steps.list.outputs.names }}"
ask = "Review {{ each }}?"
`)
	dir := filepath.Join(t.TempDir(), "run")
	s := start(t, nil, "run", "--std", "--dir", dir, wf)
	ids := map[float64]string{}
	for range 2 {
		ev := s.until()
		s.want(ev, map[string]any{"event": "question", "step": "review"})
		ids[ev["item"].(float64)] = ev["id"].(string)
	}
	if !reflect.DeepEqual(ids, map[float64]string{0: "q1", 1: "q2"}) && !reflect.DeepEqual(ids, map[float64]string{0: "q2", 1: "q1"}) {
		t.Fatalf("question ids %v", ids)
	}
	s.send(fmt.Sprintf(`{"answer":%q,"text":"second"}`, ids[1]))
	s.send(fmt.Sprintf(`{"answer":%q,"text":"first"}`, ids[0]))
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	recs := runRecords(t, dir)
	if countRecords(recs, logs.KindAnswer, "review", 0, "first") != 1 || countRecords(recs, logs.KindAnswer, "review", 1, "second") != 1 {
		t.Errorf("the run's log has not both answers:\n%+v", recs)
	}
}

// limitsLooprail runs two shell steps that wait for a file go in the work
// folder, one at a time; with an agent, an agent step beside them.
func limitsLooprail(t *testing.T, agent bool) string {
	if !agent {
		return writeLooprail(t, limitsText)
	}
	wf := writeLooprail(t, limitsText+limitsAgentText+namedAgent("coder", agentVector(t, "-models", "m1", "-reply", `{"message":"done"}`), "m1"))
	writeBrief(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Say done.\n")
	return wf
}

const limitsText = `
[metadata]
spec_version = "1.0.0"
name = "limits"

[inputs.static]
work = { description = "The work.", schema = { type = "string" } }

[limits.shell]
max_parallel = 1

[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["while [ ! -f go ]; do sleep 0.05; done"]

[[step.b]]
kind = "shell"
description = "Runs b."
cwd = "{{ inputs.work }}"
run = ["while [ ! -f go ]; do sleep 0.05; done"]
`

const limitsAgentText = `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }
`

// untilLimits reads events until a limits event for which ok holds.
func (s *session) untilLimits(ok func(map[string]any) bool) map[string]any {
	s.t.Helper()
	for {
		if ev := s.raw(); ev["event"] == "limits" {
			s.limits = append(s.limits, ev)
			if ok(ev["limits"].(map[string]any)) {
				return ev
			}
		}
	}
}

func agentKey(limits map[string]any) string {
	for key := range limits {
		if strings.HasPrefix(key, "agent.") {
			return key
		}
	}
	return ""
}

func TestStdLimitsEvent(t *testing.T) {
	work := t.TempDir()
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), limitsLooprail(t, true), fmt.Sprintf(`{"work":%q}`, work))
	s.untilLimits(func(l map[string]any) bool {
		return reflect.DeepEqual(l["shell"], map[string]any{"max": 1.0, "in_use": 1.0, "waiting": 1.0})
	})
	if err := os.WriteFile(filepath.Join(work, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	last := s.limits[len(s.limits)-1]["limits"].(map[string]any)
	key := agentKey(last)
	want := map[string]any{
		"shell": map[string]any{"max": 1.0, "in_use": 0.0, "waiting": 0.0},
		key:     map[string]any{"in_use": 0.0},
	}
	if key == "" || !reflect.DeepEqual(last, want) {
		t.Errorf("the last limits event holds %v, want %v", last, want)
	}
}

func TestStdLimitsAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), limitsLooprail(t, false), fmt.Sprintf(`{"work":%q}`, t.TempDir()))
	s.untilLimits(func(l map[string]any) bool {
		return reflect.DeepEqual(l["shell"], map[string]any{"max": 1.0, "in_use": 1.0, "waiting": 1.0})
	})
	cancel()
	s.exit()
	last := s.limits[len(s.limits)-1]["limits"].(map[string]any)
	if !reflect.DeepEqual(last["shell"], map[string]any{"max": 1.0, "in_use": 0.0, "waiting": 0.0}) {
		t.Errorf("after the cancel the last limits event holds %v", last)
	}
}

func TestStdChanges(t *testing.T) {
	edit := `raw:{"sessionUpdate":"tool_call","toolCallId":"e1","title":"Edit f.go","kind":"edit","status":"pending","content":[{"type":"diff","path":"/w/f.go","oldText":"x\ny\nv\n","newText":"x\nz\nw\nv\n"}]}`
	editDone := `raw:{"sessionUpdate":"tool_call_update","toolCallId":"e1","status":"completed"}`
	readF := `raw:{"sessionUpdate":"tool_call","toolCallId":"r1","title":"Read f.go","kind":"read","status":"completed","locations":[{"path":"/w/f.go"}]}`
	readG := `raw:{"sessionUpdate":"tool_call","toolCallId":"r2","title":"Read g.go","kind":"read","status":"pending","locations":[{"path":"/w/g.go"}]}`
	readGDone := `raw:{"sessionUpdate":"tool_call_update","toolCallId":"r2","status":"completed"}`
	create := `raw:{"sessionUpdate":"tool_call","toolCallId":"c1","title":"Write h.go","kind":"edit","content":[{"type":"diff","path":"/w/h.go","newText":"a\nb\n"}]}`
	createDone := `raw:{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed"}`
	failed := `raw:{"sessionUpdate":"tool_call","toolCallId":"f1","title":"Edit k.go","kind":"edit","content":[{"type":"diff","path":"/w/k.go","oldText":"a\n","newText":"b\n"}]}`
	failedDone := `raw:{"sessionUpdate":"tool_call_update","toolCallId":"f1","status":"failed"}`
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "changes"

[[step.a]]
kind = "agent"
description = "Edits and reads."
agent = { name = "coder" }
brief = "brief.md"

[step.a.outputs]
message = { description = "The message.", schema = { type = "string" } }
%s`, namedAgent("coder", agentVector(t, "-reply", `{"message":"done"}`, "-before", acptest.Script(edit, editDone, readF, readG, readGDone, create, createDone, failed, failedDone)), "")))
	writeBrief(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Say done.\n")
	dir := filepath.Join(t.TempDir(), "run")
	s := start(t, nil, "run", "--std", "--dir", dir, wf)
	var done map[string]any
	for {
		ev := s.next()
		if ev["event"] == "done" {
			done = ev
			break
		}
	}
	if done["exit"] != 0.0 {
		t.Fatalf("exit %v\nstderr: %s", done["exit"], s.stderr)
	}
	changes := func(added, removed, edited, read float64) map[string]any {
		return map[string]any{"added": added, "removed": removed, "files_edited": edited, "files_read": read}
	}
	last := map[string]any{}
	var runs []any
	for _, ev := range s.seen {
		if ev["event"] == "step" && ev["changes"] != nil {
			last[ev["step"].(string)] = ev["changes"]
		}
		if ev["run_changes"] != nil {
			runs = append(runs, ev["run_changes"])
		}
	}
	want := map[string]any{"a": changes(4, 1, 2, 2)}
	if !reflect.DeepEqual(last, want) {
		t.Errorf("the steps' last changes are %v, want %v", last, want)
	}
	if len(runs) == 0 || !reflect.DeepEqual(runs[len(runs)-1], changes(4, 1, 2, 2)) {
		t.Errorf("run_changes went %v, want them to end at +4 -1, 2 files edited and 2 files read", runs)
	}
	if !reflect.DeepEqual(done["changes"], changes(4, 1, 2, 2)) {
		t.Errorf("done carries changes %v, want +4 -1, 2 files edited and 2 files read", done["changes"])
	}
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || !strings.Contains(string(b), `"files_read": 2`) {
		t.Errorf("state.json holds no run total of 2 files read: %v\n%s", err, b)
	}
}
