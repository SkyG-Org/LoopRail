package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/acptest"
	"github.com/SkyG-Org/LoopRail/looprail/internal/supervisor"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

const failingLooprail = `
name = "fails"

[[step.ci]]
kind = "shell"
description = "Runs ci."
run = ["echo FAIL TestLogin; exit 1"]

[[step.after]]
kind = "shell"
description = "Runs after."
needs = ["ci"]
run = ["true"]
`

// failureQuestion starts a run whose step ci fails, and returns its
// question event.
func failureQuestion(t *testing.T) (*session, map[string]any, string) {
	dir := filepath.Join(t.TempDir(), "run")
	s := start(t, nil, "run", "--std", "--dir", dir, writeLooprail(t, failingLooprail))
	ev := s.until()
	s.want(ev, map[string]any{"event": "question", "step": "ci", "id": "q1", "choices": []any{"retry", "skip", "stop"}})
	return s, ev, dir
}

func TestStdFailureQuestionCarriesTheFailure(t *testing.T) {
	s, ev, dir := failureQuestion(t)
	f, _ := ev["failure"].(map[string]any)
	log := filepath.Join(dir, "steps", "ci", "1", "run-0.log")
	if f["error"] != "run[0] (echo FAIL TestLogin; exit 1) exited 1" || f["output"] != "FAIL TestLogin" || f["log"] != log {
		t.Errorf("failure %v", f)
	}
	if ask := ev["ask"].(string); !strings.HasSuffix(ask, "Continue, or stop?") || !strings.Contains(ask, "FAIL TestLogin") {
		t.Errorf("ask %q", ask)
	}
	s.send(`{"answer":"q1","action":"investigate"}`)
	s.want(s.until(), map[string]any{"event": "error", "error": "bad input", "field": "action"})
	s.send(`{"answer":"q1","action":"skip"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	events, _ := os.ReadFile(filepath.Join(dir, "events.jsonl"))
	for _, want := range []string{`"choices":["retry","skip","stop"]`, `"failure":{"error":`, `"event":"answer","step":"ci","action":"skip"`} {
		if !strings.Contains(string(events), want) {
			t.Errorf("events.jsonl has no %s:\n%s", want, events)
		}
	}
}

func TestStdFailureAnswers(t *testing.T) {
	for _, tt := range []struct {
		answer string
		code   int
	}{
		{`{"answer":"q1","action":"stop"}`, 1},
		{`{"answer":"q1","action":"skip","text":"known flake"}`, 0},
		// A client that knows nothing of action answers with text, as before.
		{`{"answer":"q1","text":"stop"}`, 1},
		{`{"answer":"q1","text":"continue"}`, 0},
		{`{"answer":"ci","text":"continue"}`, 0},
	} {
		s, _, _ := failureQuestion(t)
		s.send(tt.answer)
		if code := s.exit(); code != tt.code {
			t.Errorf("%s: exit %d, want %d\nstderr: %s", tt.answer, code, tt.code, s.stderr)
		}
	}
}

func TestStdHumanChoices(t *testing.T) {
	wf := writeLooprail(t, `
name = "choices"

[[step.ship]]
kind = "human"
description = "Asks whether to ship."
ask = "Ship it?"
choices = ["ship", "hold"]

[[step.after]]
kind = "shell"
description = "Writes the answer."
needs = ["ship"]
run = ["test {{ steps.ship.outputs.answer }} = hold"]
`)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	s.want(s.until(), map[string]any{"event": "question", "step": "ship", "choices": []any{"ship", "hold"}})
	s.send(`{"answer":"q1","action":"hold"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
}

func TestMCPAnswersAFailureByAction(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "fails.toml", failingLooprail)
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/fails.toml"})
	st = h.waitState(st.ID, supervisor.NeedsInput)
	if len(st.Pending) != 1 || st.Pending[0].Failure == nil || !reflect.DeepEqual(st.Pending[0].Choices, []string{"retry", "skip", "stop"}) {
		t.Fatalf("pending %+v", st.Pending)
	}
	text := h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 0}, nil)
	for _, want := range []string{
		"step ci failed.",
		"Error: run[0] (echo FAIL TestLogin; exit 1) exited 1",
		"    FAIL TestLogin",
		"Full log: " + filepath.Join(st.Dir, "steps", "ci", "1", "run-0.log"),
		"Choices: retry, skip, stop",
		`"action":"<retry|skip|stop>"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("status has no %q:\n%s", want, text)
		}
	}
	if msg := h.fails("provide_looprail_input", map[string]any{"run_id": st.ID, "action": "investigate"}); !strings.Contains(msg, "choose retry, skip, stop") {
		t.Errorf("an action not offered: %s", msg)
	}
	h.provide(map[string]any{"run_id": st.ID, "action": "stop"})
	h.waitState(st.ID, supervisor.Failed)
}

func TestWebFailureRequestTakesAnAction(t *testing.T) {
	r := startWeb(t, context.Background(), "--dir", filepath.Join(t.TempDir(), "run"), writeLooprail(t, failingLooprail))
	q := follow(t, r.url).findRequest(t, "question")
	f, _ := q["failure"].(map[string]any)
	if f["output"] != "FAIL TestLogin" || !reflect.DeepEqual(q["choices"], []any{"retry", "skip", "stop"}) {
		t.Fatalf("request %v", q)
	}
	if code, body := r.post(map[string]any{"id": q["id"], "action": "investigate"}); code != http.StatusBadRequest {
		t.Errorf("an action not offered: %d %v", code, body)
	}
	if code, body := r.post(map[string]any{"id": q["id"], "action": "stop"}); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, body)
	}
	if res := r.exit(); res.code != 1 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}

// retryOnce is failingLooprail with one retry allowed on ci.
var retryOnce = strings.Replace(failingLooprail, "exit 1\"]\n", "exit 1\"]\nmax_retries = 1\n", 1)

func TestStdFailureRetry(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	s := start(t, nil, "run", "--std", "--dir", dir, writeLooprail(t, retryOnce))
	s.want(s.until(), map[string]any{"event": "question", "id": "q1", "choices": []any{"retry", "skip", "stop"}})
	s.send(`{"answer":"q1","action":"retry","text":"try it again"}`)
	var retried map[string]any
	for ev := s.next(); ev["event"] == "step"; ev = s.next() {
		if ev["step"] == "ci" && ev["retry"] != nil {
			retried = ev
		}
		if ev["status"] == "failed" && ev["step"] == "ci" && retried != nil {
			break
		}
	}
	if retried == nil || retried["retry"] != 1.0 || retried["feedback"] != "try it again" || retried["loops"] != 1.0 {
		t.Fatalf("the retry's step event: %v", retried)
	}
	s.want(s.until(), map[string]any{"event": "question", "id": "q2", "choices": []any{"skip", "stop"}})
	s.send(`{"answer":"q2","action":"retry"}`)
	s.want(s.until(), map[string]any{"event": "error", "error": "bad input", "field": "action"})
	s.send(`{"answer":"q2","action":"stop"}`)
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "steps", "ci", "1", "retry-1", "run-0.log")); err != nil {
		t.Errorf("the retry's log: %v", err)
	}
}

func TestMCPRetriesAFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "fails.toml", retryOnce)
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/fails.toml"})
	st = h.waitState(st.ID, supervisor.NeedsInput)
	h.provide(map[string]any{"run_id": st.ID, "action": "retry", "text": "try it again"})
	var text string
	waitfor.WaitFor(t, "the retry's question", func() bool {
		text = h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 1}, &st)
		return len(st.Pending) == 1 && st.Pending[0].ID == "q2"
	})
	if !reflect.DeepEqual(st.Pending[0].Choices, []string{"skip", "stop"}) {
		t.Errorf("pending %+v", st.Pending)
	}
	if !strings.Contains(text, `retry 1: "try it again"`) {
		t.Errorf("status has no retry:\n%s", text)
	}
	h.provide(map[string]any{"run_id": st.ID, "action": "stop"})
	h.waitState(st.ID, supervisor.Failed)
}

func TestWebFailureRetry(t *testing.T) {
	r := startWeb(t, context.Background(), "--dir", filepath.Join(t.TempDir(), "run"), writeLooprail(t, retryOnce))
	page := follow(t, r.url)
	q := page.findRequest(t, "question")
	if code, body := r.post(map[string]any{"id": q["id"], "action": "retry", "text": "try it again"}); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, body)
	}
	second := page.find(t, "the retry's question", func(m map[string]any) bool {
		next := requestOf(m, "question")
		return next != nil && next["id"] != q["id"]
	})
	next := requestOf(second, "question")
	if !reflect.DeepEqual(next["choices"], []any{"skip", "stop"}) {
		t.Fatalf("request %v", next)
	}
	page.find(t, "the step's retry with its feedback", func(m map[string]any) bool {
		s, _ := m["step"].(map[string]any)
		return s != nil && s["name"] == "ci" && s["retry"] == 1.0 && s["feedback"] == "try it again"
	})
	if code, body := r.post(map[string]any{"id": next["id"], "action": "stop"}); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, body)
	}
	if res := r.exit(); res.code != 1 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}

// investigatedLooprail is a looprail in dir whose agent step code passes
// and whose shell step ci, which needs it, fails. The agent's session, kept
// for the run, then writes the summary of the failure and an
// investigation's report.
func investigatedLooprail(t *testing.T, dir string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Fix the login.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	replies := strings.Join([]string{`{}`, "TestLogin fails.", "The report: the login handler lost its nil check."}, acptest.ReplySeparator)
	agent := agentVector(t, "-models", "big", "-calls", filepath.Join(t.TempDir(), "calls"), "-replies", replies)
	return `
name = "investigated"

[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
command = ` + agent + `
model = "big"

[[step.code]]
kind = "agent"
description = "Changes the code."
agent = { name = "coder" }
brief = "brief.md"

[[step.ci]]
kind = "shell"
description = "Runs ci."
needs = ["code"]
run = ["echo FAIL TestLogin; exit 1"]
`
}

const investigationReport = "The report: the login handler lost its nil check."

func TestStdFailureInvestigate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	wfDir := t.TempDir()
	wf := filepath.Join(wfDir, "wf.toml")
	if err := os.WriteFile(wf, []byte(investigatedLooprail(t, wfDir)), 0o644); err != nil {
		t.Fatal(err)
	}
	s := start(t, nil, "run", "--std", "--dir", dir, wf)
	s.want(s.until(), map[string]any{"event": "question", "step": "ci", "id": "q1", "choices": []any{"retry", "skip", "stop", "investigate"}})
	s.send(`{"answer":"q1","action":"investigate","text":"look at the handler"}`)
	ev := s.until()
	s.want(ev, map[string]any{"event": "question", "step": "ci", "id": "q2"})
	if f, _ := ev["failure"].(map[string]any); !strings.Contains(fmt.Sprint(f["investigation"]), investigationReport) {
		t.Errorf("failure %v", f)
	}
	b, err := os.ReadFile(filepath.Join(dir, "steps", "ci", "1", "investigation.md"))
	if err != nil || !strings.Contains(string(b), investigationReport) {
		t.Errorf("investigation.md: %v %q", err, b)
	}
	prompt, _ := os.ReadFile(filepath.Join(dir, "steps", "ci", "1", "investigate-1", "prompt.md"))
	if !strings.Contains(string(prompt), "look at the handler") {
		t.Errorf("the investigation's prompt:\n%s", prompt)
	}
	s.send(`{"answer":"q2","action":"stop"}`)
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
}

func TestMCPInvestigatesAFailure(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	looprails := filepath.Join(project, ".agents", "looprails")
	if err := os.MkdirAll(looprails, 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectLooprail(t, project, "investigated.toml", investigatedLooprail(t, looprails))
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/investigated.toml"})
	st = h.waitState(st.ID, supervisor.NeedsInput)
	if len(st.Pending) != 1 || !slices.Contains(st.Pending[0].Choices, "investigate") {
		t.Fatalf("pending %+v", st.Pending)
	}
	h.provide(map[string]any{"run_id": st.ID, "action": "investigate"})
	var text string
	waitfor.WaitFor(t, "the question asked again with the report", func() bool {
		text = h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 1}, &st)
		return len(st.Pending) == 1 && st.Pending[0].ID == "q2"
	})
	if !strings.Contains(text, "  Investigation:\n") || !strings.Contains(text, "    "+investigationReport) {
		t.Errorf("status has no investigation:\n%s", text)
	}
	h.provide(map[string]any{"run_id": st.ID, "action": "stop"})
	h.waitState(st.ID, supervisor.Failed)
}

func TestWebFailureInvestigate(t *testing.T) {
	wfDir := t.TempDir()
	wf := filepath.Join(wfDir, "wf.toml")
	if err := os.WriteFile(wf, []byte(investigatedLooprail(t, wfDir)), 0o644); err != nil {
		t.Fatal(err)
	}
	r := startWeb(t, context.Background(), "--dir", filepath.Join(t.TempDir(), "run"), wf)
	page := follow(t, r.url)
	q := page.findRequest(t, "question")
	if code, body := r.post(map[string]any{"id": q["id"], "action": "investigate", "text": "look at the handler"}); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, body)
	}
	second := page.find(t, "the question asked again with the report", func(m map[string]any) bool {
		next := requestOf(m, "question")
		return next != nil && next["id"] != q["id"]
	})
	next := requestOf(second, "question")
	if f, _ := next["failure"].(map[string]any); !strings.Contains(fmt.Sprint(f["investigation"]), investigationReport) {
		t.Fatalf("request %v", next)
	}
	if code, body := r.post(map[string]any{"id": next["id"], "action": "stop"}); code != http.StatusOK {
		t.Fatalf("answer: %d %v", code, body)
	}
	if res := r.exit(); res.code != 1 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
}
