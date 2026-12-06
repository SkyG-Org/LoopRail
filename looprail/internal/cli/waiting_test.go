package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// liveRun is a run folder this process holds, as a runner would, with its
// record open and an events file, so it takes answers.
func liveRun(t *testing.T) (string, *rundir.Record) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	rec, err := rundir.Open(dir, rundir.State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, rec
}

var (
	stepQuestion     = engine.Question{Step: "approve", Ask: "Ship it?", Choices: []string{"yes", "no"}}
	operatorQuestion = engine.Question{Ask: "Finish the queued turns?", Choices: []string{"finish", "close"}}
)

// A live run waits on its step's question and its operator's. Once its
// exit is recorded it waits only on the operator's, about no step.
func TestWaitingOnDropsStepQuestionsOnceTheRunExited(t *testing.T) {
	dir, rec := liveRun(t)
	step, op := rec.Question(stepQuestion), rec.Question(operatorQuestion)
	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err := waitingOn(dir, st)
	if err != nil || len(got) != 2 || got[0].ID != step || got[1].ID != op {
		t.Errorf("a live run waits on %+v %v", got, err)
	}
	exit := 1
	st.Exit = &exit
	got, err = waitingOn(dir, st)
	if err != nil || len(got) != 1 || got[0].ID != op {
		t.Errorf("an exited run waits on %+v %v", got, err)
	}
	rec.Finish(1, rundir.EndFailed)
}

// pickQuestion refuses an answer the run cannot take, and says why.
func TestPickQuestionRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		// setup asks in the run and returns the answer to pick for.
		setup func(*rundir.Record) answerRequest
		want  string
	}{
		{"a step question once the run ended", func(rec *rundir.Record) answerRequest {
			id := rec.Question(stepQuestion)
			rec.Finish(1, rundir.EndFailed)
			return answerRequest{ID: id, Action: "yes"}
		}, "is not running"},
		{"an id that is not open", func(rec *rundir.Record) answerRequest {
			rec.Question(stepQuestion)
			return answerRequest{ID: "9-9", Action: "yes"}
		}, "question 9-9 is not open"},
		{"a choice not offered", func(rec *rundir.Record) answerRequest {
			return answerRequest{ID: rec.Question(stepQuestion), Action: "maybe"}
		}, `does not offer "maybe"`},
		{"a value of null", func(rec *rundir.Record) answerRequest {
			return answerRequest{ID: rec.Question(stepQuestion), HasValue: true}
		}, "--value null gives no answer"},
		{"a closed question", func(rec *rundir.Record) answerRequest {
			rec.Question(operatorQuestion)
			id := rec.Question(stepQuestion)
			rec.Closed(id, stepQuestion, context.DeadlineExceeded)
			return answerRequest{ID: id, Action: "yes"}
		}, "is not open"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, rec := liveRun(t)
			a := tc.setup(rec)
			var stderr strings.Builder
			_, err := pickQuestion(dir, &a, &stderr)
			if !errors.Is(err, errNotAnswered) || !strings.Contains(stderr.String(), tc.want) {
				t.Errorf("error %v, said %q, want %q", err, stderr.String(), tc.want)
			}
			rec.Finish(1, rundir.EndFailed)
		})
	}
	dir, rec := liveRun(t)
	a := answerRequest{ID: rec.Question(stepQuestion), Action: "yes"}
	if q, err := pickQuestion(dir, &a, io.Discard); err != nil || q.ID != a.ID {
		t.Errorf("an open question with a choice it offers: %+v %v", q, err)
	}
	rec.Finish(0, rundir.EndPassed)
}
