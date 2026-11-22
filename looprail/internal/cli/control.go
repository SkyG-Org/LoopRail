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
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/flow"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/operator"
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

	mu sync.Mutex
	op operator.Handle
}

// holdOperator keeps the run's operator, to which a question another
// process asks goes.
func (c *runControl) holdOperator(h operator.Handle) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.op = h
}

func (c *runControl) heldOperator() operator.Handle {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.op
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
// run in dir and does it, until the function it returns is called: an
// action through do, an answer into answers, and a question to the run's
// operator, each answer or question's outcome written to the request's
// reply file. It listens before the run takes its folder, so a request
// never finds a process that would die of the signal. Once it is stopped,
// a question the operator has not answered is told the run ended.
func (c *runControl) listen(dir string, answers *flow.Answers, stderr io.Writer) func() {
	keepControlSignal.Do(func() { signal.Notify(make(chan os.Signal, 1), rundir.ControlSignal) })
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, rundir.ControlSignal)
	done, stopped := make(chan struct{}), make(chan struct{})
	asks, endAsks := context.WithCancel(context.Background())
	var asking sync.WaitGroup
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			case <-signals:
			}
			reqs, err := rundir.TakeControl(dir)
			if err != nil {
				fmt.Fprintf(stderr, "looprail: %v\n", err)
			}
			for _, r := range reqs {
				if r.Action == rundir.ActionAsk {
					asking.Add(1)
					go func() {
						defer asking.Done()
						c.ask(asks, dir, *r.Ask, stderr)
					}()
					continue
				}
				c.take(dir, r, answers, stderr)
			}
		}
	}()
	return func() {
		signal.Stop(signals)
		close(done)
		<-stopped
		endAsks()
		asking.Wait()
	}
}

// ask puts the question another process sent to the run's operator, in its
// live session, and writes the answer's file, or why there is none, to the
// request's reply file.
func (c *runControl) ask(ctx context.Context, dir string, a rundir.AskRequest, stderr io.Writer) {
	var out rundir.AskOutcome
	if h := c.heldOperator(); h == nil {
		out.Error = "the run's operator is not running"
	} else if _, path, err := h.Ask(ctx, a.Question); err != nil && ctx.Err() != nil {
		out.Ended = true
	} else if err != nil {
		out.Error = err.Error()
	} else {
		out.Path = path
		fmt.Fprintf(stderr, "looprail: another process asked the operator a question; the answer is in %s\n", path)
	}
	if err := rundir.ReplyAsk(dir, a, out); err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
	}
}

// take does one control request another process sent.
func (c *runControl) take(dir string, r rundir.Request, answers *flow.Answers, stderr io.Writer) {
	if r.Action != rundir.ActionAnswer {
		if err := c.do(r.Action); err != nil {
			fmt.Fprintf(stderr, "looprail: %v\n", err)
		} else {
			fmt.Fprintf(stderr, "looprail: another process asked the run to %s\n", r.Action)
		}
		return
	}
	a := *r.Answer
	err := answers.Put(a.ID, engine.Answer{Action: a.Action, Text: a.Text})
	if err == nil {
		fmt.Fprintf(stderr, "looprail: another process answered question %s\n", a.ID)
	}
	if rerr := rundir.ReplyAnswer(dir, a, err); rerr != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", rerr)
	}
}
