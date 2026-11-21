package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/web"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

// controllable is a front end that offers a person the run's controls:
// SetControl gives it the function that does an action, or nil once the
// run no longer takes one.
type controllable interface {
	SetControl(do func(action string) error)
}

// runControl is what a person may do to the run runFile runs: pause it,
// resume it, or kill it, from its own front end or, through
// rundir.Control, from another process.
type runControl struct {
	gate   *engine.Gate
	kill   context.CancelCauseFunc
	killed atomic.Bool
}

func (c *runControl) do(action string) error {
	switch action {
	case rundir.ActionPause:
		if !c.gate.Pause() {
			return errors.New("the run is already paused")
		}
	case rundir.ActionResume:
		if !c.gate.Resume() {
			return errors.New("the run is not paused")
		}
	case rundir.ActionKill:
		c.killed.Store(true)
		c.kill(engine.ErrKilled)
	default:
		return fmt.Errorf("%q is not an action: use pause, resume or kill", action)
	}
	return nil
}

// ownerKillAfter is how long the process running a run has to end it after
// a kill from another process, before that process is killed itself, as the
// supervisor gives a child after SIGINT.
const ownerKillAfter = 10 * time.Second

// ownerNote is what status --web2 says beside the controls of a run another
// process runs.
const ownerNote = "Kill asks the process running the run to end it at once. " +
	"One that has not ended 10 s later is killed itself, and its step processes may then outlive it."

// offerControl gives the page of status --web2 the pause state of the run in
// dir, and its controls while a looprail process holds the run's folder.
func offerControl(w *web.Web, dir string, st rundir.State) {
	w.Paused(st.Pause)
	if _, err := rundir.Owner(dir); err != nil || st.Exit != nil {
		w.SetControl(nil)
		return
	}
	w.SetControlNote(func(action string) error { return controlOwner(dir, action) }, ownerNote)
}

// controlOwner asks the process running the run in dir to take action. A
// kill it does not take in ownerKillAfter kills that process.
func controlOwner(dir, action string) error {
	st, err := rundir.Read(dir)
	if err != nil {
		return err
	}
	switch {
	case action == rundir.ActionPause && st.Pause != "":
		return errors.New("the run is already paused")
	case action == rundir.ActionResume && st.Pause == "":
		return errors.New("the run is not paused")
	}
	pid, err := rundir.Owner(dir)
	if err != nil {
		return err
	}
	if err := rundir.Control(dir, action); err != nil {
		return err
	}
	if action == rundir.ActionKill {
		time.AfterFunc(ownerKillAfter, func() {
			if now, err := rundir.Owner(dir); err == nil && now == pid {
				rundir.KillOwner(dir)
			}
		})
	}
	return nil
}

// keepControlSignal makes the process ignore a rundir.ControlSignal no run
// listens for, which would otherwise end it: one that came just as its run
// gave its folder back.
var keepControlSignal sync.Once

// listen takes each control request rundir.ControlSignal brings for the
// run in dir and does it, until the function it returns is called. It
// listens before the run takes its folder, so a request never finds a
// process that would die of the signal.
func (c *runControl) listen(dir string, stderr io.Writer) func() {
	keepControlSignal.Do(func() { signal.Notify(make(chan os.Signal, 1), rundir.ControlSignal) })
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, rundir.ControlSignal)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			case <-signals:
			}
			action, err := rundir.TakeControl(dir)
			if err == nil && action != "" {
				err = c.do(action)
			}
			if err != nil {
				fmt.Fprintf(stderr, "looprail: %v\n", err)
			} else if action != "" {
				fmt.Fprintf(stderr, "looprail: another process asked the run to %s\n", action)
			}
		}
	}()
	return func() {
		signal.Stop(signals)
		close(done)
		<-stopped
	}
}
