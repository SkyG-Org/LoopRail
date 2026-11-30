package std

import (
	"bytes"
	"context"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// An answer that carries an id closes its question, and the closed event
// comes before the run hears the answer.
func TestAnAnswerWithAnIDClosesTheQuestion(t *testing.T) {
	s, in, out := pipe(t)
	got := make(chan engine.Answer, 1)
	go func() {
		a, _ := s.Ask(context.Background(), failureQuestion())
		got <- a
	}()
	if ev := out.next(); ev["event"] != "question" || ev["id"] != "q1" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","action":"retry","id":"r2"}`+"\n")
	if ev := out.next(); ev["event"] != "closed" || ev["id"] != "q1" || ev["reply"] != "r2" {
		t.Errorf("event %v", ev)
	}
	if a := <-got; !reflect.DeepEqual(a, engine.Answer{Action: "retry"}) {
		t.Errorf("answer %+v", a)
	}
	io.WriteString(in, `{"answer":"q1","action":"retry","id":"r3"}`+"\n")
	if ev := out.next(); ev["event"] != "error" || ev["error"] != "not waiting" || ev["id"] != "q1" {
		t.Errorf("a second answer: %v", ev)
	}
}

// A refused answer closes nothing.
func TestARefusedAnswerLeavesTheQuestionOpen(t *testing.T) {
	s, in, out := pipe(t)
	go s.Ask(context.Background(), failureQuestion())
	out.next()
	io.WriteString(in, `{"answer":"q1","action":"nope","id":"r1"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" {
		t.Errorf("event %v", ev)
	}
	io.WriteString(in, `{"answer":"q1","action":"skip","id":"r2"}`+"\n")
	if ev := out.next(); ev["event"] != "closed" || ev["reply"] != "r2" {
		t.Errorf("event %v", ev)
	}
}

// A question the run stops waiting for is closed, with no reply.
func TestAQuestionTheRunStopsWaitingForIsClosed(t *testing.T) {
	s, in, out := pipe(t)
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() {
		_, err := s.Ask(ctx, engine.Question{Step: "approve", Ask: "?"})
		errs <- err
	}()
	if ev := out.next(); ev["id"] != "q1" {
		t.Fatalf("event %v", ev)
	}
	cancel()
	ev := out.next()
	if ev["event"] != "closed" || ev["id"] != "q1" {
		t.Errorf("event %v", ev)
	}
	if _, ok := ev["reply"]; ok {
		t.Errorf("a question nobody answered names a reply: %v", ev)
	}
	if err := <-errs; err != context.Canceled {
		t.Errorf("Ask: %v", err)
	}
	io.WriteString(in, `{"answer":"q1","text":"late","id":"r1"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["id"] != "q1" {
		t.Errorf("an answer to a closed question: %v", ev)
	}
}

// With stdin closed no answer can come, so a question is not sent as closed.
func TestStdinClosingSendsNoClosed(t *testing.T) {
	var buf bytes.Buffer
	s := New(strings.NewReader(""), &buf)
	s.Ask(context.Background(), engine.Question{Step: "approve", Ask: "?"})
	if strings.Contains(buf.String(), `"closed"`) {
		t.Errorf("got %s", buf.String())
	}
}
