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
agent = { name = "code" }
brief = "brief.md"
%LIMIT

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }
` + codeAgent

// runBackground runs bgStep with the fake given these flags, a short grace
// for a task's autonomous turn and the step's idle_limit line.
func runBackground(t *testing.T, limit string, flags ...string) agentRun {
	t.Helper()
	runners := Runners()
	runners[spec.KindAgent] = Agent{grace: 50 * time.Millisecond}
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

// TestAgentPassesWithTheJSONOfItsAutonomousTurn adds to the harness's
// TestTheTurnWaitsForABackgroundTaskAndItsAutonomousTurn: the step passes
// with the outputs of the autonomous turn's JSON, reply.md holds that turn's
// message, and the run folder holds the task records.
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

// TestAgentFailsAfterItsIdleLimit adds to the harness's
// TestATaskThatNeverEndsFailsAfterTheIdleLimit: the step's idle_limit
// reaches the harness, the step's error and its Waiting status name the
// tasks, and the run folder holds the task records.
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

// TestAnAnsweredStepAbandonsItsTasks adds to the harness's
// TestAnAnsweredTurnAbandonsItsTasksAfterTheIdleLimit: an agent step and an
// agent-gate step whose last message holds their JSON pass once their
// idle_limit runs out with tasks still live, and their log names each task
// they abandoned. The harness starts a turn for each stop that never ends,
// and says something in it: the step neither waits for that turn nor takes
// its message for the answer.
func TestAnAnsweredStepAbandonsItsTasks(t *testing.T) {
	gate := strings.Replace(reviewStep, `accept = "no blockers"`, "accept = \"no blockers\"\nidle_limit = \"300ms\"", 1)
	for _, tt := range []struct {
		name, step, id, agent, reply string
	}{
		{"agent", strings.Replace(bgStep, "%LIMIT", `idle_limit = "300ms"`, 1), "code", "CODE", `Done. {"message":"fixed it"}`},
		{"agent-gate", gate, "review", "REVIEW", `{"verdict":"no blockers","findings":[]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runners := Runners()
			runners[spec.KindAgent] = Agent{grace: 50 * time.Millisecond}
			runners[spec.KindAgentGate] = Agent{grace: 50 * time.Millisecond}
			r := runAgentsWith(t, runners, tt.step, map[string][]string{tt.agent: {"-air", "-stop-turn",
				"-before", acptest.Script("spawn:b1:shell:sleep 600", "spawn:b2:monitor:watch the CI run"), "-reply", tt.reply}})
			st := r.st.get(tt.id)
			if r.code != 0 || st.Status != engine.Passed {
				t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
			}
			for _, task := range []string{"sleep 600", "watch the CI run"} {
				if line := `looprail: abandoned background task "` + task + `": stopped`; !strings.Contains(r.output, line) {
					t.Errorf("output has no %q: %s", line, r.output)
				}
			}
		})
	}
}

// TestAgentWithoutJSONAndNothingLiveFails adds to the harness's
// TestNoJSONAndNothingLiveEndsTheTurn: the step fails with the error that
// says whether the harness reported background tasks, and the run folder
// holds no task records.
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
