package std

import (
	"context"
	"io"
	"strings"
	"testing"
)

func TestProceedWaitsForContinue(t *testing.T) {
	// A reply that names no question, as older producers send, answers the
	// proceed event as one that names it does.
	for _, reply := range []string{
		`{"continue":true,"question":"proceed"}`,
		`{"continue":false,"question":"proceed"}`,
		`{"continue":true}`,
		`{"continue":false}`,
	} {
		cont := strings.Contains(reply, "true")
		s, in, out := pipe(t)
		got := make(chan bool, 1)
		go func() {
			yes, _ := s.Proceed(context.Background(), "/r", "the looprail file changed since the checkpoint")
			got <- yes
		}()
		if ev := out.next(); ev["event"] != "proceed" || ev["dir"] != "/r" || ev["why"] != "the looprail file changed since the checkpoint" {
			t.Fatalf("event %v", ev)
		}
		io.WriteString(in, reply+"\n")
		if yes := <-got; yes != cont {
			t.Errorf("%s: Proceed said %v", reply, yes)
		}
		io.WriteString(in, `{"continue":true,"question":"proceed"}`+"\n")
		if ev := out.next(); ev["error"] != "not waiting" {
			t.Errorf("%s: a continue once Proceed was answered: %v", reply, ev)
		}
	}
}

func TestProceedEndsWithStdinOrTheRun(t *testing.T) {
	closed := New(strings.NewReader(""), io.Discard)
	if _, err := closed.Proceed(context.Background(), "/r", "why"); err != errClosed {
		t.Errorf("after stdin closed: %v", err)
	}
	s, _, out := pipe(t)
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() {
		_, err := s.Proceed(ctx, "/r", "why")
		errs <- err
	}()
	out.next()
	cancel()
	if err := <-errs; err != context.Canceled {
		t.Errorf("after the run stopped: %v", err)
	}
}
