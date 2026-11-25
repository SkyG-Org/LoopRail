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
