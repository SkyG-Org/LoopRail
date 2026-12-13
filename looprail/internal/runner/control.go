package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// Controllable is a front end that offers a person the run's controls:
// SetControl gives it the function that does an action, or nil once the
// run no longer takes one.
type Controllable interface {
	SetControl(do func(action string) error)
}

// control is what a person may do to the run runFile runs: pause it,
// resume it, or kill it, through its front end, which takes the control
// reply of another process too.
type control struct {
	gate   *engine.Gate
	kill   context.CancelCauseFunc
	killed atomic.Bool
}

func (c *control) do(action string) error {
	switch action {
	case events.ControlPause:
		if !c.gate.Pause() {
			return errors.New("the run is already paused")
		}
	case events.ControlResume:
		if !c.gate.Resume() {
			return errors.New("the run is not paused")
		}
	case events.ControlKill:
		c.killed.Store(true)
		c.kill(engine.ErrKilled)
	default:
		return fmt.Errorf("%q is not an action: use pause, resume or kill", action)
	}
	return nil
}

// ignoreOldSignal makes the process ignore SIGUSR1. An older
// looprail sent it, after writing its control file, to the process running
// a run, and a runner that took the signal as Go does by default would die
// of it. Nothing reads that file any more: a process asks a run for
// anything with a line in its replies. Keep the signal ignored for one
// release, then remove this.
func ignoreOldSignal() {
	// Notify, not signal.Ignore: a caught signal is reset for the processes
	// the run starts, an ignored one is inherited by them.
	ignoringUSR1.Do(func() { signal.Notify(make(chan os.Signal, 1), syscall.SIGUSR1) })
}

var ignoringUSR1 sync.Once

// Signallable is a front end that takes signals to the run's wait steps on
// until.signal (LRP-0044): SetSignals gives it the function that sends one,
// the run's engine.Signals' Send, which answers what became of it.
type Signallable interface {
	SetSignals(send func(target string, fail bool, message string) engine.SignalAnswer)
}
