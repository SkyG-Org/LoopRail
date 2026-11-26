package cli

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

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// talkReply is what the fake coder says once its two turns of work are
// done: the summary of the gate's failure, to an ask and to feedback alike.
const talkReply = "The flag is wrong."

// talkSaid is talkReply as the fake says it, after the "Done." it opens
// every message with.
const talkSaid = "Done.\n" + talkReply

// talkLooprail is a coder whose session lives through the run, and a gate
// ci after it that fails until a person's feedback reached the coder. Flags
// go to the fake coder. It returns the looprail's text and the file the fake
// records its prompts in.
func talkLooprail(t *testing.T, flags ...string) (string, string) {
	t.Helper()
	return talkFile(t, true, flags...)
}

// talkFile is talkLooprail, with an inline coder that keeps no session
// unless named.
func talkFile(t *testing.T, named bool, flags ...string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	prompts := filepath.Join(dir, "prompts")
	replies := strings.Join([]string{"Done. {}", "Done again. {}", talkReply}, acptest.ReplySeparator)
	vector := agentVector(t, append([]string{"-replies", replies, "-calls", filepath.Join(dir, "calls"), "-prompts", prompts}, flags...)...)
	agent := "{ command = " + vector + " }"
	if named {
		agent = `{ name = "coder" }`
		agent += "\n\n[agents.coder]\nlifetime = \"run\"\n\n[[agents.coder.llm]]\ncommand = " + vector
	}
	return fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "talks"

[[step.code]]
kind = "agent"
description = "Runs code."
brief = "brief.md"
agent = %s

[[step.ci]]
kind = "shell-gate"
description = "Passes once a person's feedback reached the coder."
needs = ["code"]
on_fail = "code"
max_loops = 1
max_retries = 1
accept_exit = [0]
run = ["grep -q 'A person reviewed the failure' %s || { echo FAIL TestLogin; exit 1; }"]

[[step.after]]
kind = "shell"
description = "Runs after."
needs = ["ci"]
run = ["true"]
`, agent, prompts), prompts
}

// writeTalk writes talkLooprail and its brief into dir.
func writeTalk(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{path: text, filepath.Join(filepath.Dir(path), "brief.md"): "Change it.\n"} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func heardPrompts(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), acptest.PromptSeparator), acptest.PromptSeparator)
}

func heardOne(t *testing.T, path, want string) {
	t.Helper()
	for _, p := range heardPrompts(t, path) {
		if strings.Contains(p, want) {
			return
		}
	}
	t.Errorf("no prompt says %q:\n%s", want, strings.Join(heardPrompts(t, path), "\n---\n"))
}

var talkChoices = []any{"retry", "skip", "stop", "feedback", "ask"}

func TestStdAskAndFeedbackTalkToTheAgent(t *testing.T) {
	text, prompts := talkLooprail(t)
	wf := filepath.Join(t.TempDir(), "wf.toml")
	writeTalk(t, wf, text)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	q := s.until()
	s.want(q, map[string]any{"event": "question", "step": "ci", "id": "q1", "choices": talkChoices})
	if f, _ := q["failure"].(map[string]any); f["summary"] != talkSaid {
		t.Errorf("failure %v, want the coder's summary", f)
	}
	s.send(`{"answer":"q1","action":"ask","text":"why?"}`)
	q = s.until()
	s.want(q, map[string]any{"event": "question", "id": "q2", "choices": talkChoices})
	if f, _ := q["failure"].(map[string]any); f["reply"] != talkSaid {
		t.Errorf("failure %v, want the coder's reply", f)
	}
	heardOne(t, prompts, "A person deciding what happens next asks: why?")
	s.send(`{"answer":"q2","action":"feedback"}`)
	s.want(s.until(), map[string]any{"event": "question", "id": "q3", "choices": talkChoices})
	s.send(`{"answer":"q3","action":"feedback","text":"fix it"}`)
	var retried map[string]any
	for ev := s.next(); ev["event"] != "done"; ev = s.next() {
		if ev["event"] == "step" && ev["step"] == "ci" && ev["retry"] == 1.0 {
			retried = ev
		}
		if ev["event"] == "question" {
			t.Fatalf("asked again after the feedback: %v\nstderr: %s", ev, s.stderr)
		}
		if ev["event"] == "step" && ev["step"] == "after" && ev["status"] == "passed" {
			break
		}
	}
	if retried == nil || retried["feedback"] != "fix it" {
		t.Errorf("the retry's step event: %v", retried)
	}
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if !strings.Contains(s.stderr.String(), emptyFeedbackRefused) {
		t.Errorf("stderr says nothing of the empty feedback:\n%s", s.stderr)
	}
	heardOne(t, prompts, "A person reviewed the failure and says: fix it")
	heardNoEmptyFeedback(t, prompts)
}

// emptyFeedbackRefused is what the run writes when a person sends feedback
// with no text.
const emptyFeedbackRefused = "feedback needs text for the agent; asking again"

// heardNoEmptyFeedback fails the test when the coder heard feedback with
// no text.
func heardNoEmptyFeedback(t *testing.T, path string) {
	t.Helper()
	for _, p := range heardPrompts(t, path) {
		if strings.Contains(p, "A person reviewed the failure and says: \n") {
			t.Errorf("the empty feedback reached the coder: %q", p)
		}
	}
}

// Once the gate spent its retries on feedback that did not fix it, a
// failure offers neither retry nor feedback, but the live session still
// takes an ask.
func TestStdAFailureAfterTheRetriesOffersOnlyAnAsk(t *testing.T) {
	text, prompts := talkLooprail(t)
	// The pattern matches no prompt, the failure the feedback quotes included.
	text = strings.Replace(text, "grep -q 'A person reviewed the failure'", "grep -q 'no[t]hing says this'", 1)
	wf := filepath.Join(t.TempDir(), "wf.toml")
	writeTalk(t, wf, text)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	s.want(s.until(), map[string]any{"event": "question", "step": "ci", "id": "q1", "choices": talkChoices})
	s.send(`{"answer":"q1","action":"feedback","text":"fix it"}`)
	s.want(s.until(), map[string]any{"event": "question", "step": "ci", "id": "q2", "choices": []any{"skip", "stop", "ask"}})
	s.send(`{"answer":"q2","action":"stop"}`)
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	heardOne(t, prompts, "A person reviewed the failure and says: fix it")
}

func TestStdAnAskTheSessionDoesNotAnswer(t *testing.T) {
	text, _ := talkLooprail(t, "-error", "boom", "-error-on", "asks: why?")
	wf := filepath.Join(t.TempDir(), "wf.toml")
	writeTalk(t, wf, text)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	s.want(s.until(), map[string]any{"event": "question", "id": "q1", "choices": talkChoices})
	s.send(`{"answer":"q1","action":"ask","text":"why?"}`)
	q := s.until()
	s.want(q, map[string]any{"event": "question", "id": "q2"})
	f, _ := q["failure"].(map[string]any)
	if msg, _ := f["session_error"].(string); !strings.Contains(msg, "the agent's session did not answer") || !strings.Contains(msg, "boom") || f["reply"] != nil {
		t.Errorf("failure %v, want the session's error and no reply", f)
	}
	s.send(`{"answer":"q2","action":"stop"}`)
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
}

func TestStdOffersNoAskWithoutALiveSession(t *testing.T) {
	text, prompts := talkFile(t, false)
	wf := filepath.Join(t.TempDir(), "wf.toml")
	writeTalk(t, wf, text)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf)
	q := s.until()
	s.want(q, map[string]any{"event": "question", "step": "ci", "id": "q1", "choices": []any{"retry", "skip", "stop"}})
	if f, _ := q["failure"].(map[string]any); f["summary"] != nil {
		t.Errorf("failure %v, want no summary with no session to give it", f)
	}
	s.send(`{"answer":"q1","action":"ask","text":"why?"}`)
	s.want(s.until(), map[string]any{"event": "error", "error": "bad input", "field": "action"})
	s.send(`{"answer":"q1","action":"skip"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	for _, p := range heardPrompts(t, prompts) {
		if strings.Contains(p, "asks: why?") {
			t.Errorf("the ask reached the agent: %q", p)
		}
	}
}

func TestMCPAskAndFeedback(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	text, prompts := talkLooprail(t)
	writeTalk(t, filepath.Join(project, ".agents", "looprails", "talks.toml"), text)
	h := startMCP(t, project)
	st := h.start(map[string]any{"file": ".agents/looprails/talks.toml"})
	st = h.waitState(st.ID, supervisor.NeedsInput)
	if len(st.Pending) != 1 || !reflect.DeepEqual(st.Pending[0].Choices, []string{"retry", "skip", "stop", "feedback", "ask"}) {
		t.Fatalf("pending %+v", st.Pending)
	}
	h.provide(map[string]any{"run_id": st.ID, "action": "ask", "text": "why?"})
	status := h.waitQuestion(st.ID, "q2")
	if !strings.Contains(status, "The agent replied") || !strings.Contains(status, talkReply) {
		t.Errorf("status shows no reply:\n%s", status)
	}
	heardOne(t, prompts, "asks: why?")
	h.provide(map[string]any{"run_id": st.ID, "action": "feedback"})
	h.waitQuestion(st.ID, "q3")
	// The run writes the refusal to its output, which the supervisor reads
	// apart from the question's event, so it can land after q3 is pending.
	var out []string
	if !waitfor.Until(func() bool {
		out = h.status(st.ID).Output
		return slices.ContainsFunc(out, func(l string) bool { return strings.Contains(l, emptyFeedbackRefused) })
	}) {
		t.Errorf("the run's output says nothing of the empty feedback:\n%s", strings.Join(out, "\n"))
	}
	h.provide(map[string]any{"run_id": st.ID, "action": "feedback", "text": "fix it"})
	h.waitState(st.ID, supervisor.Passed)
	heardOne(t, prompts, "A person reviewed the failure and says: fix it")
	heardNoEmptyFeedback(t, prompts)
}

// waitQuestion long-polls the run until question id is pending, and returns
// the status text.
func (h *mcpHarness) waitQuestion(runID, id string) string {
	h.t.Helper()
	var st supervisor.Status
	var text string
	waitfor.WaitFor(h.t, "question "+id, func() bool {
		text = h.ok("get_looprail_status", map[string]any{"run_id": runID, "wait_seconds": 1}, &st)
		return len(st.Pending) == 1 && st.Pending[0].ID == id
	})
	return text
}

// nextQuestion finds a question the web page asks that is none of asked,
// and that ok accepts.
func (p *pageEvents) nextQuestion(t *testing.T, what string, asked []any, ok func(q map[string]any) bool) map[string]any {
	t.Helper()
	m := p.find(t, what, func(m map[string]any) bool {
		q := requestOf(m, "question")
		return q != nil && !slices.Contains(asked, q["id"]) && ok(q)
	})
	return requestOf(m, "question")
}

func TestWebAskAndFeedback(t *testing.T) {
	text, prompts := talkLooprail(t)
	wf := filepath.Join(t.TempDir(), "wf.toml")
	writeTalk(t, wf, text)
	r := startWeb(t, context.Background(), "--dir", filepath.Join(t.TempDir(), "run"), wf)
	page := follow(t, r.url)
	q := page.findRequest(t, "question")
	if !reflect.DeepEqual(q["choices"], talkChoices) {
		t.Fatalf("request %v", q)
	}
	if code, body := r.post(map[string]any{"id": q["id"], "action": "ask", "text": "why?"}); code != http.StatusOK {
		t.Fatalf("ask: %d %v", code, body)
	}
	next := page.nextQuestion(t, "the question with the coder's reply", []any{q["id"]}, func(q map[string]any) bool {
		f, _ := q["failure"].(map[string]any)
		return f["reply"] == talkSaid
	})
	if code, body := r.post(map[string]any{"id": next["id"], "action": "feedback"}); code != http.StatusOK {
		t.Fatalf("empty feedback: %d %v", code, body)
	}
	next = page.nextQuestion(t, "the question after the empty feedback", []any{q["id"], next["id"]}, func(map[string]any) bool { return true })
	if code, body := r.post(map[string]any{"id": next["id"], "action": "feedback", "text": "fix it"}); code != http.StatusOK {
		t.Fatalf("feedback: %d %v", code, body)
	}
	page.find(t, "the step's retry with its feedback", func(m map[string]any) bool {
		s, _ := m["step"].(map[string]any)
		return s != nil && s["name"] == "ci" && s["retry"] == 1.0 && s["feedback"] == "fix it"
	})
	res := r.exit()
	if res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	if !strings.Contains(res.stderr, emptyFeedbackRefused) {
		t.Errorf("stderr says nothing of the empty feedback:\n%s", res.stderr)
	}
	heardOne(t, prompts, "A person reviewed the failure and says: fix it")
	heardNoEmptyFeedback(t, prompts)
}
