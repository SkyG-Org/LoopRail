package kinds

import (
	"context"
	"errors"
	"fmt"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// signalWait is until.signal (LRP-0044): the step runs nothing and looks at
// nothing, and the first signal it takes through the run's engine.Signals
// ends the attempt: a release passes it, and a failure fails it with its
// text. While it waits, the run folder marks it, so a signal sent once the
// run stopped is kept there, and the attempt a resume carries on applies
// that signal before it waits again.
type signalWait struct {
	wait *engine.SignalWait
	// got is the signal the attempt took, or the one kept for it.
	got *engine.Signal
}

func (w *signalWait) until() string { return spec.UntilSignal }

func waitPlace(t *engine.Task) (string, *int) {
	if !t.HasItem {
		return t.Step.Name, nil
	}
	i := t.Index
	return t.Step.Name, &i
}

// begin takes, on a resume, the signal kept while the run was stopped, and
// otherwise forgets any an earlier run left, so only a signal sent while
// this attempt waits ends it.
//
// A run with no Signals, as a looprail step's run is, takes no signal, so
// the attempt waits until its timeout or a stop of the run, the only other
// ends LRP-0044 gives the wait, and the run folder marks nothing.
func (w *signalWait) begin(t *engine.Task, _, resumed bool) error {
	step, item := waitPlace(t)
	name := engine.SignalPlace(step, item)
	w.got, w.wait = nil, nil
	if t.Signals == nil {
		if !resumed {
			fmt.Fprintf(t.Output, "looprail: %s: no signal can reach this step, as it is in a looprail that a looprail step runs; it waits until its timeout or a stop of the run\n", name)
		}
		w.wait = t.Signals.Await(step, item)
		return nil
	}
	if t.RunDir != "" {
		if !resumed {
			rundir.DropSignal(t.RunDir, name)
		} else if kept, err := rundir.TakeSignal(t.RunDir, name); err != nil {
			fmt.Fprintf(t.Output, "looprail: %s: reading the signal kept while the run was stopped: %v\n", step, err)
		} else if kept != nil {
			w.got = kept
			t.Signals.Mark(step, item, engine.SignalSettled)
			return nil
		}
		if err := rundir.SignalWaiting(t.RunDir, name); err != nil {
			return fmt.Errorf("until.signal: marking the wait in the run folder: %w", err)
		}
	}
	w.wait = t.Signals.Await(step, item)
	return nil
}

func (w *signalWait) hold(ctx context.Context, t *engine.Task, _ attempt) error {
	if w.got == nil {
		select {
		case sig := <-w.wait.C:
			w.got = &sig
		case <-ctx.Done():
			// A signal taken as the attempt ended was told it was taken,
			// so it still settles the attempt.
			if w.got = w.wait.Close(); w.got == nil {
				return ctx.Err()
			}
		}
	}
	return w.result(t)
}

func (w *signalWait) result(t *engine.Task) error {
	sig := w.got
	what := "released"
	if sig.Fail {
		what = "failed"
	}
	text := ""
	if sig.Message != "" {
		text = ": " + sig.Message
	}
	fmt.Fprintf(t.Output, "looprail: %s: a signal %s the step%s\n", sig.Place(), what, text)
	switch {
	case !sig.Fail:
		return nil
	case sig.Message != "":
		return errors.New(sig.Message)
	}
	return errors.New("until.signal: a signal failed the step")
}

func (w *signalWait) passed(*engine.Task) (map[string]any, error) { return nil, nil }

func (w *signalWait) close() {}

func (w *signalWait) timedOut(timeout string) error {
	return fmt.Errorf("until.signal: no signal came; timed out after %s", timeout)
}

// settle has the run's Signals refuse a signal from now on, or keep one
// once the run stopped. A stopped attempt keeps the signal it took and did
// not apply, so the resume applies it.
func (w *signalWait) settle(t *engine.Task, state engine.SignalState) {
	step, item := waitPlace(t)
	t.Signals.Mark(step, item, state)
	if t.RunDir == "" || t.Signals == nil {
		return
	}
	name := engine.SignalPlace(step, item)
	if state != engine.SignalStopped {
		rundir.SignalDone(t.RunDir, name)
		return
	}
	if w.got == nil {
		return
	}
	// A signal its sender was told was taken must outlive the stop, or the
	// resume waits again for one that came: a signal that could not be
	// kept leaves a trace in the step's output.
	if err := rundir.SignalWaiting(t.RunDir, name); err != nil {
		fmt.Fprintf(t.Output, "looprail: %s: keeping the signal taken as the run stopped: %v; the resume waits for a new one\n", name, err)
		return
	}
	if a := rundir.KeepSignal(t.RunDir, *w.got); a.Outcome == engine.SignalRefused {
		fmt.Fprintf(t.Output, "looprail: %s: keeping the signal taken as the run stopped: %s; the resume waits for a new one\n", name, a.Reason)
	}
}

// show marks the wait as one that takes a signal, unless no signal can
// reach the step, as in a looprail that a looprail step runs, or a signal
// kept while the run was stopped already settles the attempt.
func (w *signalWait) show(t *engine.Task, wt *engine.Wait) {
	wt.Signal = t.Signals != nil && w.got == nil
}
