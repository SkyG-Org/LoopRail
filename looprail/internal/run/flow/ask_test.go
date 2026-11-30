package flow

import (
	"context"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// answers answers every question with its answer, and keeps the last
// question it was asked.
type answers struct {
	a    engine.Answer
	last engine.Question
}

func (f *answers) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	f.last = q
	return f.a, nil
}

// The text stop marks the run stopped when it answers a human step or a
// failure, and not when it answers an agent's question. The question
// reaches the front end with its hooks.
func TestStopAnsweringAnAgentsQuestionDoesNotStopTheRun(t *testing.T) {
	for _, tc := range []struct {
		source  string
		stopped bool
	}{{"", true}, {engine.SourceAgent, false}} {
		rec, err := rundir.Open(t.TempDir(), rundir.State{Looprail: "w", Started: time.Now().UTC()}, false)
		if err != nil {
			t.Fatal(err)
		}
		front := &answers{a: engine.Answer{Text: "stop"}}
		r := &recorded{a: front, rec: rec, track: &tracker{}}
		sent := false
		if _, err := r.Ask(context.Background(), engine.Question{Step: "code", Ask: "Go on?", Source: tc.source, Sent: func(string) { sent = true }}); err != nil {
			t.Fatal(err)
		}
		if got := r.track.stopped.Load(); got != tc.stopped {
			t.Errorf("source %q: stopped %v, want %v", tc.source, got, tc.stopped)
		}
		if front.last.Sent == nil {
			t.Errorf("source %q: the front end got no Sent hook", tc.source)
		}
		front.last.Sent("q1")
		if !sent {
			t.Errorf("source %q: the hook is not the asker's", tc.source)
		}
		rec.Finish(0, rundir.EndPassed)
	}
}
