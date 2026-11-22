package kinds

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const bgStep = `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %CODE }
brief = "brief.md"
%LIMIT

[step.code.outputs]
message = { type = "string", description = "The message." }
`

// runBackground runs bgStep with the fake given these flags, a short grace
// for a task's autonomous turn and the step's idle_limit line.
func runBackground(t *testing.T, limit string, flags ...string) agentRun {
	t.Helper()
	return runBackgroundWith(t, 50*time.Millisecond, limit, flags...)
}

// runBackgroundWith is runBackground with the grace given.
func runBackgroundWith(t *testing.T, grace time.Duration, limit string, flags ...string) agentRun {
	t.Helper()
	runners := Runners()
	runners[spec.KindAgent] = Agent{grace: grace}
	return runAgentsWith(t, runners, strings.Replace(bgStep, "%LIMIT", limit, 1), map[string][]string{"CODE": flags})
}

func readTasks(t *testing.T, r agentRun) []bgtask.Update {
	t.Helper()
	var out []bgtask.Update
	for _, rec := range stepRecords(t, r.runDir, "code", logs.KindTask) {
		var u bgtask.Update
		if err := json.Unmarshal(rec.Data, &u); err != nil || rec.Source != logs.SourceAgent || rec.Text == "" {
			t.Fatalf("task record %+v: %v", rec, err)
		}
		out = append(out, u)
	}
	if len(out) == 0 {
		t.Fatal("no task records")
	}
	return out
}

func TestAgentPassesWithTheJSONOfItsAutonomousTurn(t *testing.T) {
	r := runBackground(t, "", "-air",
		"-before", acptest.Script("spawn:b1:shell:looprail-dev test affected"),
		"-reply", "I'll wait for the background notification.",
		"-after", acptest.Script("state:b1:completed", "turn:1", "say:The tests pass.\n", `say:{"message":`, `say:"fixed it"}`, "turn-end:1"))
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "fixed it" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	reply, _ := os.ReadFile(filepath.Join(r.runDir, "steps", "code", "1", "reply.md"))
	if string(reply) != "The tests pass.\n{\"message\":\"fixed it\"}" {
		t.Errorf("reply.md %q", reply)
	}
	tasks := readTasks(t, r)
	if len(tasks) != 4 || tasks[0].Description != "looprail-dev test affected" || tasks[3].ID != "autonomous-turn-1" || tasks[3].State != "completed" {
		t.Errorf("tasks %+v", tasks)
	}
}

// The issue's order: end_turn, then the task's spawn, the autonomous turn's
// message ending in the JSON, and the task's end. The fake sends the spawn
// only once the prompt's response went out, so the grace that awaits it is
// long enough for a loaded -race run.
func TestAgentPassesWhenTheTaskIsReportedAfterEndTurn(t *testing.T) {
	r := runBackgroundWith(t, 2*time.Second, "", "-air",
		"-reply", "I'll wait for the background notification.",
		"-after", acptest.Script("spawn:b1:shell:go test -count=6", "say:All six passed.\n", `say:{"message":"fixed it"}`, "state:b1:completed"))
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "fixed it" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
}

func TestAgentFailsAfterItsIdleLimit(t *testing.T) {
	r := runBackground(t, `idle_limit = "300ms"`, "-air",
		"-before", acptest.Script("spawn:b1:shell:sleep 600", "spawn:b2:monitor:watch the CI run", "progress:b2:watch the CI run of #654"),
		"-reply", "I'll wait.")
	st := r.st.get("code")
	if r.code != 1 || st.Status != engine.Failed || !strings.HasSuffix(st.Error, ": waited 300ms with no update for 2 background tasks: sleep 600, watch the CI run of #654") {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if st.Waiting != "" {
		t.Errorf("the failed step still waits for %q", st.Waiting)
	}
	var waited []string
	for _, ev := range r.st.events {
		if ev.Step == "code" && ev.Status == engine.Running && ev.Waiting != "" {
			waited = append(waited, ev.Waiting)
		}
	}
	if len(waited) != 1 || waited[0] != "2 background tasks: sleep 600, watch the CI run of #654" {
		t.Errorf("the step's status said it waited for %q", waited)
	}
	if !strings.Contains(r.output, "looprail: waiting for 2 background tasks: sleep 600, watch the CI run of #654") {
		t.Errorf("output %s", r.output)
	}
	if tasks := readTasks(t, r); len(tasks) != 3 || tasks[2].Kind != bgtask.KindProgress {
		t.Errorf("tasks %+v", tasks)
	}
}

func TestAgentWithoutJSONAndNothingLiveFails(t *testing.T) {
	for name, tt := range map[string]struct {
		flags  []string
		suffix bool
	}{
		"background tasks": {[]string{"-air", "-reply", "I give up."}, false},
		"no capability":    {[]string{"-reply", "I'll wait for the background notification."}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := runBackground(t, "", tt.flags...)
			st := r.st.get("code")
			if r.code != 1 || st.Status != engine.Failed || !strings.Contains(st.Error, ": the agent's last message does not end with a JSON object") {
				t.Fatalf("exit %d, %+v", r.code, st)
			}
			if got := strings.Contains(st.Error, "the harness reported no background tasks"); got != tt.suffix {
				t.Errorf("error %q", st.Error)
			}
			if tasks := stepRecords(t, r.runDir, "code", logs.KindTask); len(tasks) != 0 {
				t.Errorf("task records with no task: %+v", tasks)
			}
			if _, err := os.Stat(filepath.Join(r.runDir, "steps", "code", "1", "tasks.jsonl")); !os.IsNotExist(err) {
				t.Errorf("tasks.jsonl: %v", err)
			}
		})
	}
}
