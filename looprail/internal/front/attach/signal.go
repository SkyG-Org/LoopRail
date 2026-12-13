package attach

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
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
		a, ok := SignalAnswered(l, id)
		if ok {
			answer = a
		}
		return ok, nil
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

// SignalAnswered is what became of the signal reply id, when the event l
// answers it: the signal event of a signal the run took or kept, or the
// error event of one it refused.
func SignalAnswered(l events.Line, id string) (engine.SignalAnswer, bool) {
	switch e := l.Value.(type) {
	case *events.Signal:
		if e.Reply == id {
			return engine.SignalAnswer{Outcome: engine.SignalOutcome(e.Outcome)}, true
		}
	case *events.Error:
		if e.Reply == id {
			a := engine.RefuseSignal("%s", e.Message)
			a.Early = e.Error == events.NotWaiting
			return a, true
		}
	}
	return engine.SignalAnswer{}, false
}

// SignalAnswer is what became of a signal, for a front end, which reads
// the run through this package and not run/engine.
type SignalAnswer = engine.SignalAnswer

// Refused says the signal a answers changed nothing.
func Refused(a SignalAnswer) bool { return a.Outcome == engine.SignalRefused }

// SignalPlace names a step, or its item, as a signal names it, for a
// front end that offers to send one.
func SignalPlace(step string, item *int) string {
	return engine.SignalPlace(step, item)
}

// SignalText says what became of a signal, a release or with fail a
// failure, to place, the step it names, as the command line and the MCP
// tool both say it.
func SignalText(place string, fail bool, a engine.SignalAnswer) string {
	sort := "release"
	if fail {
		sort = "failure"
	}
	but := ""
	if a.Reason != "" {
		but = "; but " + a.Reason
	}
	switch a.Outcome {
	case engine.SignalTaken:
		return fmt.Sprintf("step %s took the %s", place, sort)
	case engine.SignalKept:
		return fmt.Sprintf("the run is stopped: step %s keeps the %s, not yet applied; it applies it when the run resumes%s", place, sort, but)
	case engine.SignalReplaced:
		return fmt.Sprintf("the run is stopped: step %s keeps the %s in place of the signal it kept before, not yet applied; it applies it when the run resumes%s", place, sort, but)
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

// SignalKeepers is ks, the steps that keep a signal sent to a stopped
// run, as the run event carries them.
func SignalKeepers(ks []rundir.SignalKeeper) []events.SignalKeeper {
	var out []events.SignalKeeper
	for _, k := range ks {
		e := events.SignalKeeper{Step: k.Step, Item: k.Item}
		if k.Kept != nil {
			e.Kept = &events.KeptSignal{Fail: k.Kept.Fail, Message: k.Kept.Message}
		}
		out = append(out, e)
	}
	return out
}
