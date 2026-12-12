package std

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
)

func TestResumeWaitsForContinue(t *testing.T) {
	s, in, out := pipe(t)
	io.WriteString(in, `{"continue":true}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["message"] != "no checkpoint question is open" {
		t.Errorf("continue with no checkpoint: %v", ev)
	}
	got := make(chan bool, 1)
	go func() {
		cont, _ := s.Resume(context.Background(), flow.CheckpointInfo{Dir: "/r", Saved: time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)})
		got <- cont
	}()
	ev := out.next()
	if ev["event"] != "checkpoint" || ev["dir"] != "/r" || ev["saved"] != "2026-11-09T10:00:00Z" || len(ev["finished"].([]any)) != 0 {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"continue":"yes"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "continue" {
		t.Errorf("a continue that is no boolean: %v", ev)
	}
	io.WriteString(in, `{"continue":true}`+"\n")
	if !<-got {
		t.Error("continue true did not continue")
	}
	closed := New(strings.NewReader(""), io.Discard)
	if _, err := closed.Resume(context.Background(), flow.CheckpointInfo{}); err != errClosed {
		t.Errorf("after stdin closed: %v", err)
	}
}

// A continue reply answers the question it names, once: a repeated or late
// reply that names the checkpoint event never answers the proceed event
// after it. A reply that names no question answers the one that is open.
func TestAContinueReplyAnswersOnlyItsQuestion(t *testing.T) {
	s, in, out := pipe(t)
	got := make(chan bool, 1)
	go func() {
		cont, _ := s.Resume(context.Background(), flow.CheckpointInfo{Dir: "/r"})
		got <- cont
	}()
	if ev := out.next(); ev["event"] != "checkpoint" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"continue":true,"question":"later"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "question" {
		t.Errorf("a question that is neither: %v", ev)
	}
	io.WriteString(in, `{"id":"r1","continue":true,"question":"proceed"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["reply"] != "r1" {
		t.Errorf("a reply to the proceed question at the checkpoint question: %v", ev)
	}
	io.WriteString(in, `{"continue":true,"question":"checkpoint"}`+"\n"+`{"id":"r2","continue":true,"question":"checkpoint"}`+"\n")
	if !<-got {
		t.Error("continue true did not continue")
	}
	if ev := out.next(); ev["error"] != "not waiting" || ev["reply"] != "r2" {
		t.Errorf("a repeated reply: %v", ev)
	}
	go func() {
		yes, _ := s.Proceed(context.Background(), "/r", "the looprail file changed")
		got <- yes
	}()
	if ev := out.next(); ev["event"] != "proceed" {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"id":"r3","continue":true,"question":"checkpoint"}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["reply"] != "r3" {
		t.Errorf("a late reply to the checkpoint question at the proceed question: %v", ev)
	}
	io.WriteString(in, `{"id":"r4","continue":false}`+"\n")
	if <-got {
		t.Error("a reply naming no question did not answer the proceed question")
	}
	io.WriteString(in, `{"id":"r5","continue":true}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["reply"] != "r5" {
		t.Errorf("a reply naming no question once the proceed question was answered: %v", ev)
	}
}
