package cli

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const failingLooprail = `
[metadata]
spec_version = "0.1.0"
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
	log := filepath.Join(dir, "logs", "0001", "ci~1")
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
	jsonl, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	stray := slices.DeleteFunc(jsonl, func(path string) bool {
		name := filepath.Base(path)
		return name == rundir.EventsFile || name == rundir.RepliesFile
	})
	if len(stray) > 0 {
		t.Errorf("the run wrote %v beside its state, its events and its replies", stray)
	}
	data, err := os.ReadFile(filepath.Join(dir, "logs", "0001", logs.RunProducer, "000001.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		var keys map[string]any
		if err := json.Unmarshal([]byte(line), &keys); err != nil || len(keys) != 12 {
			t.Errorf("a line of the run's log without its twelve keys: %s", line)
		}
	}
	var q logs.QuestionData
	var a logs.AnswerData
	for _, r := range runRecords(t, dir) {
		switch r.Kind {
		case logs.KindQuestion:
			if r.Step != "ci" || json.Unmarshal(r.Data, &q) != nil {
				t.Errorf("question %+v", r)
			}
		case logs.KindAnswer:
			if r.Step != "ci" || r.Source != logs.SourceHuman || json.Unmarshal(r.Data, &a) != nil {
				t.Errorf("answer %+v", r)
			}
		}
	}
	if !reflect.DeepEqual(q.Choices, []string{"retry", "skip", "stop"}) || !strings.Contains(q.Failure, "exited 1") || q.ID == "" {
		t.Errorf("question data %+v", q)
	}
	if a.ID != q.ID || a.Choice != "skip" {
		t.Errorf("answer data %+v, question %q", a, q.ID)
	}
}

func TestStdFailureAnswers(t *testing.T) {
	for _, tt := range []struct {
		answer string
		code   int
	}{
		{`{"answer":"q1","action":"stop"}`, 1},
		{`{"answer":"q1","action":"skip","text":"known flake"}`, 0},
		// A client that knows nothing of action can still stop with text.
		{`{"answer":"q1","text":"stop"}`, 1},
		{`{"answer":"ci","text":"stop"}`, 1},
	} {
		s, _, _ := failureQuestion(t)
		s.send(tt.answer)
		if code := s.exit(); code != tt.code {
			t.Errorf("%s: exit %d, want %d\nstderr: %s", tt.answer, code, tt.code, s.stderr)
		}
	}
}

func TestStdFailureRefusesATextAnswer(t *testing.T) {
	for _, answer := range []string{`{"answer":"q1","text":"continue"}`, `{"answer":"ci","text":"skip it"}`} {
		s, _, _ := failureQuestion(t)
		s.send(answer)
		s.want(s.until(), map[string]any{"event": "question", "step": "ci", "id": "q2", "choices": []any{"retry", "skip", "stop"}})
		s.send(`{"answer":"q2","action":"skip"}`)
		if code := s.exit(); code != 0 {
			t.Errorf("%s: exit %d\nstderr: %s", answer, code, s.stderr)
		}
		if !strings.Contains(s.stderr.String(), "the answer names no action") {
			t.Errorf("%s: stderr says nothing of the refusal:\n%s", answer, s.stderr)
		}
	}
}

func TestStdHumanChoices(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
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
		"Log folder: " + filepath.Join(st.Dir, "logs", "0001", "ci~1"),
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
	recs, err := logs.Tail(dir, math.MaxInt, logs.NoNested(), logs.OnlyProducer("ci~1"))
	if err != nil || countRecords(recs, logs.KindCall, "ci", -1, "") != 2 || countRecords(recs, logs.KindOutput, "ci", -1, "FAIL TestLogin\n") != 2 {
		t.Errorf("the retry's log: %v %+v", err, recs)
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
