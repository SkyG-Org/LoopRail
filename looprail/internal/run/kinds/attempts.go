package kinds

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// errTimedOut is the cause of an attempt's context once it ran past the
// step's timeout.
var errTimedOut = errors.New("timed out")

// termGrace is how long a timed-out command's process group has to exit
// after SIGTERM before it gets SIGKILL.
const termGrace = 5 * time.Second

// killWait is how long a command's output may stay open after its group
// got SIGKILL, before Wait stops waiting for it.
const killWait = 5 * time.Second

// attempt is one run of a shell, shell-gate or api step: its number from 1,
// of how many the step may make.
type attempt struct {
	n, of int
	// timeout is the step's, as written, "" for none.
	timeout string
	// stopped closes once the run's context ends. The attempt's context ends
	// with it, and also on its own when it times out.
	stopped <-chan struct{}
	// show changes what the run shows of a wait step's attempt, and shows
	// it anew; nil for an attempt of any other step.
	show func(edit func(w *engine.Wait))
}

// shows changes what the run shows of a wait step's attempt, as edit says,
// and does nothing on an attempt of any other step.
func (a attempt) shows(edit func(w *engine.Wait)) {
	if a.show != nil {
		a.show(edit)
	}
}

// logged is the attempt's number for the log: 0 on a step with no retries,
// so its records stay as they were.
func (a attempt) logged() int {
	if a.of == 1 {
		return 0
	}
	return a.n
}

// timedOut tells whether ctx ended because its attempt ran past its timeout.
func timedOut(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errTimedOut)
}

// timeLimit makes an attempt's context, which ends with errTimedOut once
// limit has passed.
type timeLimit func(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc)

func withTimeLimit(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, limit, errTimedOut)
}

// attempts runs t's step one attempt after another, each under the step's
// timeout as within makes it, until one passes, one fails in a way run says no retry mends, or
// the step's retries run out, pausing retry_delay before each retry. The
// last attempt's result is the step's.
func attempts(ctx context.Context, t *engine.Task, within timeLimit, run func(context.Context, attempt) (engine.Result, bool)) engine.Result {
	s := t.Step
	limit, pause := s.TimeLimit(), s.RetryPause()
	a := attempt{of: s.Attempts(), timeout: s.Timeout, stopped: ctx.Done()}
	for a.n = 1; ; a.n++ {
		actx, cancel := ctx, context.CancelFunc(func() {})
		if limit > 0 {
			actx, cancel = within(ctx, limit)
		}
		res, retry := run(actx, a)
		cancel()
		if res.Err == nil || !retry || a.n >= a.of || ctx.Err() != nil {
			return res
		}
		wait := ""
		if pause > 0 {
			wait = " in " + s.RetryDelay
		}
		fmt.Fprintf(t.Output, "looprail: %s attempt %d of %d failed; trying again%s\n", s.Name, a.n, a.of, wait)
		if pause > 0 {
			timer := time.NewTimer(pause)
			select {
			case <-ctx.Done():
				timer.Stop()
				return engine.Result{Err: ctx.Err()}
			case <-timer.C:
			}
		}
	}
}

// stopper ends a command's process group when the command's context ends.
// A stop of the run kills the group at once. A timeout sends it SIGTERM,
// SIGKILL when the command has not exited after the grace or the run stops
// first, and SIGKILL to what of the group is left once it has.
type stopper struct {
	group *procgroup.Group
	// grace is zero for a command with no timeout, whose group is killed at
	// once whatever ended its context.
	grace time.Duration
	// stopped closes once the run's context ends.
	stopped <-chan struct{}
	// termed is set once the group got SIGTERM.
	termed bool
	// exited is closed once the command's Run returned, and done once the
	// stopper is through with the group.
	exited, done chan struct{}
	// killed says why the stopper sent SIGKILL during the grace, set before
	// done closes.
	killed killCause
}

type killCause int

// The zero killCause is a group the stopper did not kill.
const (
	// killedAfterGrace is a group that outlived the grace.
	killedAfterGrace killCause = iota + 1
	// killedOnStop is a group the run stopped during the grace.
	killedOnStop
)

// stopGroup has cmd, which runs under ctx in group, stopped by a stopper.
// A command with a timeout gets grace between SIGTERM and SIGKILL, and one
// with none a grace of zero. Call ended once cmd's Run returned.
func stopGroup(ctx context.Context, cmd *exec.Cmd, group *procgroup.Group, grace time.Duration, stopped <-chan struct{}) *stopper {
	s := &stopper{group: group, grace: grace, stopped: stopped, exited: make(chan struct{}), done: make(chan struct{})}
	cmd.Cancel = func() error {
		if grace == 0 || !timedOut(ctx) {
			return group.Kill()
		}
		return s.term()
	}
	cmd.WaitDelay = killWait + grace
	return s
}

func (s *stopper) term() error {
	s.termed = true
	if err := s.group.Term(); err != nil {
		close(s.done)
		return err
	}
	go func() {
		defer close(s.done)
		timer := time.NewTimer(s.grace)
		defer timer.Stop()
		select {
		case <-s.exited:
		case <-timer.C:
			if s.group.Kill() == nil {
				s.killed = killedAfterGrace
			}
		case <-s.stopped:
			if s.group.Kill() == nil {
				s.killed = killedOnStop
			}
		}
	}()
	return nil
}

// ended is the stopper's part once the command's Run returned: when the
// group got SIGTERM, what of it outlived the command goes with it.
func (s *stopper) ended() {
	close(s.exited)
	if !s.termed {
		return
	}
	<-s.done
	s.group.Kill()
}
