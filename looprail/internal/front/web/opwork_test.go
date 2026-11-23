package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// stopHandle is a fakeHandle that can stop a turn, and keeps the ids it
// was asked to stop.
type stopHandle struct {
	fakeHandle
	stopped []string
}

func (h *stopHandle) Stop(id string) error {
	if id != "t1" {
		return operator.ErrNoSuchTurn
	}
	h.stopped = append(h.stopped, id)
	return nil
}

// heard is the next event a page got, as the operator's messages carry it.
func heard(t *testing.T, page *client) message {
	t.Helper()
	select {
	case b := <-page.ch:
		var m message
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	default:
		t.Fatal("the page got no event")
	}
	return message{}
}

func TestTheOperatorsTurnReachesAPageLiveAndOneThatConnectsMidTurn(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	page := &client{ch: make(chan []byte, 20)}
	w.clients[page] = true
	now := time.Now().UTC()
	turn := operator.TurnRecord{ID: "t1", N: 3, Kind: operator.TurnInvestigation, Step: "build", Queued: now, Started: &now}
	w.OperatorWork(operator.Work{Current: &turn, Queue: []operator.TurnRecord{{ID: "t2", Kind: operator.TurnNote, Step: "test", Queued: now}}})
	if m := heard(t, page); m.Type != "op_work" || m.Work == nil || m.Work.Current == nil || m.Work.Current.ID != "t1" || len(m.Work.Queue) != 1 || m.Work.Queue[0].ID != "t2" {
		t.Fatalf("the page heard %+v", m)
	}
	w.OperatorLine("t1", 0, "thought", "Reading")
	w.OperatorLine("t1", 0, "thought", "Reading the log.")
	w.OperatorLine("t1", 1, "tool", "call: log_read")
	w.OperatorLine("t9", 0, "thought", "a turn that is not current")
	for _, want := range []opLine{{0, "thought", "Reading"}, {0, "thought", "Reading the log."}, {1, "tool", "call: log_read"}} {
		if m := heard(t, page); m.Type != "op_line" || m.ID != "t1" || m.OpLine == nil || *m.OpLine != want {
			t.Errorf("the page heard %+v, want the line %+v", m, want)
		}
	}
	if len(page.ch) != 0 {
		t.Errorf("the page heard a line of a turn that is not current")
	}

	snap := w.snapshot()
	if snap.Work == nil || snap.Work.Current == nil || len(snap.Work.Current.Lines) != 2 || snap.Work.Current.Lines[0].Text != "Reading the log." || snap.Run.Operator == nil {
		t.Fatalf("a page that connects mid-turn gets %+v", snap.Work)
	}

	w.OperatorWork(operator.Work{Current: &turn})
	if m := heard(t, page); m.Work.Current == nil || len(m.Work.Current.Lines) != 0 {
		t.Errorf("a change of the queue sent the lines again: %+v", m.Work)
	}
	if got := w.snapshot().Work.Current; got == nil || len(got.Lines) != 2 {
		t.Errorf("a change of the queue lost the turn's lines: %+v", got)
	}

	ended := turn
	end := now.Add(time.Minute)
	ended.ID, ended.Ended, ended.Outcome, ended.Verdict, ended.Result = "", &end, operator.OutcomeDone, "answer", "The build ran out of memory."
	w.OperatorTurn(ended)
	w.OperatorWork(operator.Work{})
	if m := heard(t, page); m.Type != "op_turn" || m.Turn == nil || m.Turn.N != 3 || m.Turn.Result != ended.Result {
		t.Errorf("the page heard %+v", m)
	}
	if m := heard(t, page); m.Type != "op_work" || m.Work.Current != nil {
		t.Errorf("the page heard %+v", m)
	}
	snap = w.snapshot()
	if snap.Work.Current != nil || len(snap.Turns) != 1 || snap.Turns[0].Outcome != operator.OutcomeDone {
		t.Errorf("a page that connects after the turn gets %+v and %+v", snap.Work, snap.Turns)
	}
	w.OperatorTurn(ended)
	if got := w.snapshot().Turns; len(got) != 1 {
		t.Errorf("a turn heard twice is kept twice: %+v", got)
	}
}

func TestARunWithNoOperatorSendsNoWork(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	if snap := w.snapshot(); snap.Work != nil || snap.Turns != nil || snap.Run.Operator != nil {
		t.Errorf("the snapshot holds %+v, %+v, %+v", snap.Work, snap.Turns, snap.Run.Operator)
	}
}

func TestStopStopsATurnOnlyFromThePage(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	if rec := postTo(w, "test", "stop", `{"id":"t1"}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("with no operator: %d %s", rec.Code, rec.Body)
	}
	w.SetOperator(&fakeHandle{})
	if op := w.view().Operator; op.Stop {
		t.Errorf("a handle that cannot stop offers Stop")
	}
	if rec := postTo(w, "test", "stop", `{"id":"t1"}`, nil); rec.Code != http.StatusConflict {
		t.Errorf("with a handle that cannot stop: %d %s", rec.Code, rec.Body)
	}
	h := &stopHandle{}
	w.SetOperator(h)
	if op := w.view().Operator; !op.Stop {
		t.Errorf("the run view offers no Stop: %+v", op)
	}
	if rec := postTo(w, "test", "stop", `{"id":"t1"}`, nil); rec.Code != http.StatusOK {
		t.Errorf("stop: %d %s", rec.Code, rec.Body)
	}
	for _, tt := range []struct {
		name string
		body string
		edit func(*http.Request)
		want int
	}{
		{"no such turn", `{"id":"t7"}`, nil, http.StatusConflict},
		{"no id", `{}`, nil, http.StatusBadRequest},
		{"another origin", `{"id":"t1"}`, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{"a GET", "", func(r *http.Request) { r.Method = http.MethodGet }, http.StatusMethodNotAllowed},
	} {
		if rec := postTo(w, "test", "stop", tt.body, tt.edit); rec.Code != tt.want {
			t.Errorf("%s: %d, want %d: %s", tt.name, rec.Code, tt.want, rec.Body)
		}
	}
	if strings.Join(h.stopped, ",") != "t1" {
		t.Errorf("stopped %v", h.stopped)
	}
}

func TestATurnsTranscriptIsReadFromTheRunFolder(t *testing.T) {
	dir := t.TempDir()
	turn := filepath.Join(dir, operator.Dir, "turns", "2")
	if err := os.MkdirAll(turn, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(turn, "transcript.md"), []byte("### thought\n\nlooking\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := New("127.0.0.1:1", "test", nil)
	if rec := get(w, "turn?n=2", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("with no run folder: %d %s", rec.Code, rec.Body)
	}
	w.Located(dir)
	if rec := get(w, "turn?n=2", "127.0.0.1:1"); rec.Code != http.StatusOK || decode(t, rec).Transcript != "### thought\n\nlooking\n" {
		t.Errorf("turn 2: %d %s", rec.Code, rec.Body)
	}
	if rec := get(w, "turn?n=3", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Errorf("a turn with no transcript: %d %s", rec.Code, rec.Body)
	}
	if rec := get(w, "turn?n=../1", "127.0.0.1:1"); rec.Code != http.StatusBadRequest {
		t.Errorf("a turn that is no number: %d %s", rec.Code, rec.Body)
	}
}

// turnHandle answers as the operator does: it tells the page of the turn
// that answered before it returns.
type turnHandle struct{ w *Web }

func (h turnHandle) Ask(_ context.Context, q string) (string, string, error) {
	now := time.Now().UTC()
	h.w.OperatorTurn(operator.TurnRecord{N: 4, Kind: operator.TurnAnswer, Ask: q, Queued: now, Started: &now, Ended: &now, Outcome: operator.OutcomeDone, Result: "it waits"})
	return "it waits", "/run/operator/answers/1.md", nil
}

func (h turnHandle) Reflect(context.Context) (string, string, error) {
	now := time.Now().UTC()
	h.w.OperatorTurn(operator.TurnRecord{N: 5, Kind: operator.TurnReflection, Queued: now, Started: &now, Ended: &now, Outcome: operator.OutcomeDone, Result: "# Reflection"})
	return "# Reflection", "/run/operator/reflection.md", nil
}

// TestAskAndReflectAnswerWithTheirTurn: the page's events end with the run,
// so ask and reflect name the turn that answered, never an older one of
// the same question.
func TestAskAndReflectAnswerWithTheirTurn(t *testing.T) {
	w := New("127.0.0.1:1", "test", nil)
	w.flushWait = 0
	old := time.Now().UTC().Add(-time.Hour)
	w.OperatorTurn(operator.TurnRecord{N: 1, Kind: operator.TurnAnswer, Ask: "why?", Queued: old, Ended: &old, Outcome: operator.OutcomeDone, Result: "an old answer"})
	w.SetOperator(turnHandle{w: w})
	w.Done(1)
	got := decode(t, postTo(w, "test", "ask", `{"question":"why?"}`, nil))
	if got.Turn == nil || got.Turn.N != 4 || got.Turn.Result != "it waits" {
		t.Errorf("ask answered with the turn %+v", got.Turn)
	}
	got = decode(t, postTo(w, "test", "reflect", `{}`, nil))
	if got.Turn == nil || got.Turn.N != 5 || got.Turn.Kind != operator.TurnReflection {
		t.Errorf("reflect answered with the turn %+v", got.Turn)
	}
}
