package attach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// Signal sends a signal (LRP-0044) to the run in dir, naming mode: to
// target, a step's name or <step>[<index>], a release or, with fail, a
// failure, with message, one line or none. A live run takes it as the
// signal reply, and Signal waits for the event that answers it. A run no
// process runs keeps it in its folder for a step that was waiting when the
// run stopped. The answer says what became of it; the error is only for a
// run Signal could not reach, or that did not answer before ctx ended.
func Signal(ctx context.Context, dir, mode, target string, fail bool, message string) (engine.SignalAnswer, error) {
	if _, err := engine.ParseSignal(target, fail, message); err != nil {
		return engine.RefuseSignal("%s", err), nil
	}
	if !rundir.Running(dir) {
		return rundir.SignalStoppedRun(dir, target, fail, message), nil
	}
	if !rundir.RunnerRuns(dir) {
		return engine.SignalAnswer{}, rundir.StartedHere(dir, "signalled")
	}
	id := NewID()
	line, err := json.Marshal(events.SignalReply{ReplyMeta: events.ReplyMeta{ID: id}, Signal: target, Fail: fail, Message: message})
	if err != nil {
		return engine.SignalAnswer{}, err
	}
	var answer engine.SignalAnswer
	err = Await(ctx, dir, mode, line, func(l events.Line) (bool, error) {
		switch e := l.Value.(type) {
		case *events.Signal:
			if e.Reply != id {
				return false, nil
			}
			answer = engine.SignalAnswer{Outcome: engine.SignalOutcome(e.Outcome)}
			return true, nil
		case *events.Error:
			if e.Reply != id {
				return false, nil
			}
			answer = engine.RefuseSignal("%s", e.Message)
			answer.Early = e.Error == events.NotWaiting
			return true, nil
		}
		return false, nil
	})
	switch {
	case errors.Is(err, ErrGone) && !rundir.Running(dir):
		// The process ended before it read the signal: the run, now
		// stopped or ended, answers from its folder.
		return rundir.SignalStoppedRun(dir, target, fail, message), nil
	case errors.Is(err, ErrGone):
		return engine.SignalAnswer{}, fmt.Errorf("the run in %s did not answer the signal", dir)
	case errors.Is(err, context.DeadlineExceeded):
		return engine.SignalAnswer{}, fmt.Errorf("the run in %s has not answered the signal; it may still take it", dir)
	case err != nil:
		return engine.SignalAnswer{}, err
	}
	return answer, nil
}

// SignalText says what became of a signal, a release or with fail a
// failure, to place, the step it names, as the command line and the MCP
// tool both say it.
func SignalText(place string, fail bool, a engine.SignalAnswer) string {
	sort := "release"
	if fail {
		sort = "failure"
	}
	switch a.Outcome {
	case engine.SignalTaken:
		return fmt.Sprintf("step %s took the %s", place, sort)
	case engine.SignalKept:
		return fmt.Sprintf("the run is stopped: step %s keeps the %s, not yet applied; it applies it when the run resumes", place, sort)
	case engine.SignalReplaced:
		return fmt.Sprintf("the run is stopped: step %s keeps the %s in place of the signal it kept before, not yet applied; it applies it when the run resumes", place, sort)
	case engine.SignalRefused:
		if a.Early {
			return fmt.Sprintf("the run refused the %s to step %s, which does not wait for it yet: %s", sort, place, a.Reason)
		}
		return fmt.Sprintf("the run refused the %s to step %s: %s", sort, place, a.Reason)
	}
	return fmt.Sprintf("the run answered the %s to step %s with %q", sort, place, a.Outcome)
}

// SignalName is the step target names, as a signal names it, or target as
// it came when it names none.
func SignalName(target string) string {
	if sig, err := engine.ParseSignal(target, false, ""); err == nil {
		return sig.Place()
	}
	return strings.TrimSpace(target)
}
