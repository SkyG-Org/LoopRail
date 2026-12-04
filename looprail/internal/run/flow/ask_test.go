package flow

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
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

// refuses answers no question, with its error.
type refuses struct{ err error }

func (f refuses) Ask(context.Context, engine.Question) (engine.Answer, error) {
	return engine.Answer{}, f.err
}

// A question that gets no answer is closed in the run's log, with why, so
// it is no longer open, and the asker gets the error unchanged.
func TestAQuestionNobodyAnswersIsClosedInTheLog(t *testing.T) {
	for _, tc := range []struct {
		err  error
		text string
	}{
		{context.DeadlineExceeded, "timed out"},
		{context.Canceled, "cancelled"},
		{&engine.NobodyError{Step: "code", Ask: "Go on?"}, "nobody to ask"},
		{errors.New("the front end closed"), "the front end closed"},
	} {
		dir := t.TempDir()
		rec, err := rundir.Open(dir, rundir.State{Looprail: "w", Started: time.Now().UTC()}, false)
		if err != nil {
			t.Fatal(err)
		}
		r := &recorded{a: refuses{tc.err}, rec: rec, track: &tracker{}}
		if _, err := r.Ask(context.Background(), engine.Question{Step: "code", Ask: "Go on?"}); err != tc.err {
			t.Errorf("%s: error %v", tc.text, err)
		}
		act, err := rundir.ReadActivity(dir)
		if err != nil || len(act.Open) != 0 {
			t.Errorf("%s: open %+v %v", tc.text, act.Open, err)
		}
		recs, err := logs.Tail(dir, 1)
		var d logs.ClosedData
		if err != nil || len(recs) != 1 || recs[0].Kind != logs.KindClosed || recs[0].Text != tc.text || recs[0].Source != logs.SourceLooprail ||
			json.Unmarshal(recs[0].Data, &d) != nil || d.ID != "1-1" {
			t.Errorf("%s: records %+v %v", tc.text, recs, err)
		}
		rec.Finish(1, rundir.EndFailed)
	}
}
