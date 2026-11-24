package kinds

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// errTimedOut is the cause of an attempt's context once it ran past the
// step's timeout.
var errTimedOut = errors.New("timed out")

// termGrace is how long a timed-out command's process group has to exit
// after SIGTERM before it gets SIGKILL.
const termGrace = 5 * time.Second

// groupPoll is how often a stopper looks whether the group has exited.
const groupPoll = 20 * time.Millisecond

// attempt is one run of a shell, shell-gate or api step: its number from 1,
// of how many the step may make.
type attempt struct {
	n, of int
	// timeout is the step's, as written, "" for none.
	timeout string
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

// attempts runs t's step one attempt after another, each under the step's
// timeout, until one passes, one fails in a way run says no retry mends, or
// the step's retries run out, pausing retry_delay before each retry. The
// last attempt's result is the step's.
func attempts(ctx context.Context, t *engine.Task, run func(context.Context, attempt) (engine.Result, bool)) engine.Result {
	s := t.Step
	limit, pause := s.TimeLimit(), s.RetryPause()
	a := attempt{of: s.Attempts(), timeout: s.Timeout}
	for a.n = 1; ; a.n++ {
		actx, cancel := ctx, context.CancelFunc(func() {})
		if limit > 0 {
			actx, cancel = context.WithTimeoutCause(ctx, limit, errTimedOut)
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

// stopper ends a timed-out command's process group: SIGTERM, then SIGKILL
// to whatever of the group outlives the grace period.
type stopper struct {
	grace time.Duration
	done  chan struct{}
	// killed is set before done closes when SIGKILL was needed.
	killed bool
}

func newStopper(grace time.Duration) *stopper {
	return &stopper{grace: grace, done: make(chan struct{})}
}

func (s *stopper) term(pgid int) error {
	if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil {
		close(s.done)
		return err
	}
	go func() {
		defer close(s.done)
		deadline := time.NewTimer(s.grace)
		defer deadline.Stop()
		tick := time.NewTicker(groupPoll)
		defer tick.Stop()
		for {
			select {
			case <-deadline.C:
				s.killed = syscall.Kill(-pgid, syscall.SIGKILL) == nil
				return
			case <-tick.C:
				// Signal 0 fails once no process of the group is left.
				if syscall.Kill(-pgid, 0) != nil {
					return
				}
			}
		}
	}()
	return nil
}
