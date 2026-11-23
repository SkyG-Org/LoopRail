package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// fakeHandle answers every question with answer, and reflects with
// reflection once hold, when set, is closed.
type fakeHandle struct {
	asked      chan string
	hold       chan struct{}
	reflection string
}

func (h *fakeHandle) Ask(_ context.Context, q string) (string, string, error) {
	if h.asked != nil {
		h.asked <- q
	}
	return "it waits on review", "/run/operator/answers/1.md", nil
}

func (h *fakeHandle) Reflect(ctx context.Context) (string, string, error) {
	if h.hold != nil {
		select {
		case <-h.hold:
		case <-ctx.Done():
			return "", "", ctx.Err()
		}
	}
	return h.reflection, "/run/operator/reflection.md", nil
}

// postTo is the answer to POST sub, under token, on w, with body and the
// headers the page's own fetch sends, changed by edit.
func postTo(w *Web, token, sub, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/"+token+"/"+sub, strings.NewReader(body))
	req.Host = "127.0.0.1:1"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://127.0.0.1:1")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if edit != nil {
		edit(req)
	}
	w.Handler().ServeHTTP(rec, req)
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) operatorReply {
	t.Helper()
	var r operatorReply
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("%s: %v", rec.Body, err)
	}
	return r
}

type sent struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Note    string   `json:"note"`
	Run     *runView `json:"run"`
	Request *request `json:"request"`
}

func next(t *testing.T, page *client) sent {
	t.Helper()
	select {
	case b := <-page.ch:
		var m sent
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	default:
		t.Fatal("the page got no event")
	}
	return sent{}
}

func TestANoteReachesAConnectedPageAndOneThatConnectsLater(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	w.ChildChanged(engine.Event{Step: "code", Status: engine.Passed}, nil)
	page := &client{ch: make(chan []byte, 10)}
	w.clients[page] = true
	long := strings.Repeat("é", 400)
	w.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "code", Text: long})
	m := next(t, page)
	if m.Type != "note" || m.Name != "code" || len([]rune(m.Note)) != noteLimit || !strings.HasSuffix(m.Note, "…") {
		t.Fatalf("the page heard %s %s, a note of %d characters", m.Type, m.Name, len([]rune(m.Note)))
	}
	snap := w.snapshot()
	if len(snap.Steps) != 1 || snap.Steps[0].Note != m.Note {
		t.Errorf("a page that connects later gets the note %q", snap.Steps[0].Note)
	}
	if rec := get(w, "note?step=code", "127.0.0.1:1"); rec.Code != http.StatusOK || decode(t, rec).Note != long {
		t.Errorf("the whole note: %d %.80s", rec.Code, rec.Body)
	}
	if rec := get(w, "note?step=lint", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("a step with no note: %d %s", rec.Code, rec.Body)
	}
	w.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Text: "The run started."})
	w.Operator(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: "the harness quit"})
	if op := w.view().Operator; op == nil || op.Note != "The run started." || op.State != "failed" || op.Error != "the harness quit" {
		t.Errorf("the run's operator is %+v", op)
	}
}

func TestTheRunsTitleReachesThePage(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	page := &client{ch: make(chan []byte, 10)}
	w.clients[page] = true
	if b, _ := json.Marshal(w.view()); strings.Contains(string(b), `"title"`) {
		t.Errorf("a run with no title sends one: %s", b)
	}
	w.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky V2 trail test"})
	if m := next(t, page); m.Type != "run" || m.Run == nil || m.Run.Title != "Fix flaky V2 trail test" {
		t.Fatalf("the page heard %+v", m)
	}
	if got := w.snapshot().Run.Title; got != "Fix flaky V2 trail test" {
		t.Errorf("a page that connects later gets the title %q", got)
	}
	w.SetOperatorState(&rundir.OperatorState{State: rundir.OperatorRunning, Title: "Issue #123: named agents"})
	if m := next(t, page); m.Run == nil || m.Run.Title != "Issue #123: named agents" {
		t.Errorf("the record's title reached the page as %+v", m)
	}
	w.SetOperatorState(&rundir.OperatorState{State: rundir.OperatorRunning})
	if got := w.view().Title; got != "Issue #123: named agents" {
		t.Errorf("a record with no title dropped it: %q", got)
	}
}

func TestTheWholeNoteIsReadFromTheRunFolder(t *testing.T) {
	dir := t.TempDir()
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []operator.Note{{Step: "code", Text: "first"}, {Step: "code", Text: "code passed", Issues: []string{"a flaky test"}}} {
		if err := f.AppendNote(n); err != nil {
			t.Fatal(err)
		}
	}
	w := New("127.0.0.1:1", "test", nil)
	w.Located(dir)
	w.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "code", Text: "code passed"})
	rec := get(w, "note?step=code", "127.0.0.1:1")
	if got := decode(t, rec); rec.Code != http.StatusOK || got.Note != "code passed" || strings.Join(got.Issues, ",") != "a flaky test" {
		t.Errorf("the whole note: %d %s", rec.Code, rec.Body)
	}
}

func TestARevisedQuestionKeepsItsID(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	page := &client{ch: make(chan []byte, 10)}
	w.clients[page] = true
	q := engine.Question{Step: "review", Ask: "Step review failed.", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}}
	got := make(chan engine.Answer, 1)
	go func() {
		a, _ := w.Ask(context.Background(), q)
		got <- a
	}()
	waitfor.WaitFor(t, "the question", func() bool { r, _ := w.peek("r1"); return r != nil })
	first := next(t, page)
	revised := q
	revised.Choices = append(append([]string{}, engine.FailureChoices...), engine.ActionFix)
	revised.Failure = &engine.Failure{Error: "exit 1", Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "a fixture is missing",
		Fix: &engine.FixProposal{Number: 1, Kind: "shell", Commands: []string{"cp a b"}}}}
	w.Revise(engine.Question{Step: "lint", Choices: []string{"other"}})
	w.Revise(revised)
	again := next(t, page)
	if first.Request == nil || again.Type != "request" || again.Request.ID != first.Request.ID || again.Request.Failure.Operator == nil {
		t.Fatalf("the revision came as %+v after %+v", again, first)
	}
	if len(page.ch) != 0 {
		t.Errorf("a revision of a step with no open question reached the page")
	}
	if rec := postTo(w, "test", "answer", `{"id":"r1","action":"fix","text":"cp a c"}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("answering fix: %d %s", rec.Code, rec.Body)
	}
	if a := <-got; a.Action != engine.ActionFix || a.Text != "cp a c" {
		t.Errorf("the answer is %+v", a)
	}
}

func TestAskReturnsTheOperatorsAnswerAndIsRefusedFromElsewhere(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	if rec := postTo(w, "test", "ask", `{"question":"why?"}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("with no operator: %d %s", rec.Code, rec.Body)
	}
	h := &fakeHandle{asked: make(chan string, 10)}
	w.SetOperator(h)
	if op := w.view().Operator; op == nil || !op.Ask {
		t.Errorf("the run view offers no ask: %+v", op)
	}
	rec := postTo(w, "test", "ask", `{"question":"why is it slow?"}`, nil)
	if got := decode(t, rec); rec.Code != http.StatusOK || got.Answer != "it waits on review" || got.Path == "" {
		t.Errorf("ask: %d %s", rec.Code, rec.Body)
	}
	if q := <-h.asked; q != "why is it slow?" {
		t.Errorf("the operator was asked %q", q)
	}
	for _, tt := range []struct {
		name  string
		token string
		body  string
		edit  func(*http.Request)
		want  int
	}{
		{"no token", "0123456789abcdef", `{"question":"why?"}`, nil, http.StatusNotFound},
		{"another origin", "test", `{"question":"why?"}`, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{"another site", "test", `{"question":"why?"}`, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"a form", "test", `{"question":"why?"}`, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusForbidden},
		{"a GET", "test", "", func(r *http.Request) { r.Method = http.MethodGet }, http.StatusMethodNotAllowed},
		{"no question", "test", `{"question":"  "}`, nil, http.StatusBadRequest},
	} {
		if rec := postTo(w, tt.token, "ask", tt.body, tt.edit); rec.Code != tt.want {
			t.Errorf("%s: %d, want %d: %s", tt.name, rec.Code, tt.want, rec.Body)
		}
	}
	if len(h.asked) != 0 {
		t.Errorf("a refused ask reached the operator")
	}
}

func TestReflectIsAConflictWhileTheRunGoes(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	w.flushWait = 0
	w.SetOperator(&fakeHandle{reflection: "# Reflection"})
	if rec := postTo(w, "test", "reflect", `{}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("while the run goes: %d %s", rec.Code, rec.Body)
	}
	if rec := postTo(w, "test", "reflect", `{}`, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); rec.Code != http.StatusForbidden {
		t.Errorf("from another origin: %d %s", rec.Code, rec.Body)
	}
	w.Done(1)
	rec := postTo(w, "test", "reflect", `{}`, nil)
	if got := decode(t, rec); rec.Code != http.StatusOK || got.Reflection != "# Reflection" || got.Path == "" {
		t.Errorf("once the run ended: %d %s", rec.Code, rec.Body)
	}
}

func TestLingerServesWhileAReflectionRuns(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	w.flushWait, w.reflectWait = 0, time.Hour
	h := &fakeHandle{hold: make(chan struct{}), reflection: "done"}
	w.SetOperator(h)
	w.mu.Lock()
	w.watching = 1
	w.mu.Unlock()
	w.Done(1)
	if !w.Offers() {
		t.Fatal("a page heard the run end, and the page offers no Self-reflect")
	}
	reflected := make(chan int, 1)
	go func() { reflected <- postTo(w, "test", "reflect", `{}`, nil).Code }()
	waitfor.WaitFor(t, "the reflection to run", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.run.Operator.Reflecting
	})
	if rec := postTo(w, "test", "reflect", `{}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("a second reflection: %d %s", rec.Code, rec.Body)
	}
	lingered := make(chan struct{})
	go func() {
		w.Linger(context.Background())
		close(lingered)
	}()
	waitfor.WaitFor(t, "Linger to wait for the reflection", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.lingered
	})
	select {
	case <-lingered:
		t.Fatal("Linger returned while the reflection runs")
	default:
	}
	close(h.hold)
	if code := <-reflected; code != http.StatusOK {
		t.Errorf("the reflection: %d", code)
	}
	<-lingered
	if rec := postTo(w, "test", "reflect", `{}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("a reflection after Linger returned: %d %s", rec.Code, rec.Body)
	}
}

func TestLingerEndsAtOnceWithNoPageOrNoOperator(t *testing.T) {
	for name, set := range map[string]func(*Web){
		"no operator": func(w *Web) { w.watching = 1 },
		"no page":     func(w *Web) { w.handle = &fakeHandle{} },
	} {
		w := New("127.0.0.1:1", "test", nil)
		w.flushWait, w.reflectWait = 0, time.Hour
		w.mu.Lock()
		set(w)
		w.mu.Unlock()
		w.Done(0)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		w.Linger(ctx)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Errorf("%s: Linger waited", name)
		}
		cancel()
	}
}
