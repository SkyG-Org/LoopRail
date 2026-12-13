package attach

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// ErrGone is what Await gives when the runner is gone before any event was
// the outcome of the reply.
var ErrGone = errors.New("the runner is gone")

// NewID is a fresh id for a reply: no reply of another process, or of an
// earlier one, carries it, so an event that names it is this reply's.
func NewID() string {
	return "r-" + rand.Text()
}

// Await appends reply, which carries an id, to the replies of the run a
// runner runs in dir, naming mode, and hands outcome each event of the run,
// from the first, until outcome says one is the reply's outcome. Await then
// gives what outcome gave, and ErrGone when the runner went first.
func Await(ctx context.Context, dir, mode string, reply []byte, outcome func(events.Line) (bool, error)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a := &awaiter{mode: mode, reply: reply, outcome: outcome, cancel: cancel}
	err := Attach(ctx, dir, a)
	switch {
	case a.sendErr != nil:
		return a.sendErr
	case a.done:
		return a.result
	case err != nil:
		return err
	}
	return ErrGone
}

// awaiter is the front end of Await. Attach calls it from one goroutine.
type awaiter struct {
	mode    string
	reply   []byte
	outcome func(events.Line) (bool, error)
	cancel  context.CancelFunc
	sendErr error
	done    bool
	result  error
}

func (a *awaiter) Mode() string { return a.mode }

func (a *awaiter) Attached(reply func([]byte) error, _ *content.Reader) {
	if a.sendErr = reply(a.reply); a.sendErr != nil {
		a.cancel()
	}
}

func (a *awaiter) Event(_ []byte, line events.Line, err error) {
	if a.done || a.sendErr != nil || err != nil {
		return
	}
	if a.done, a.result = a.outcome(line); a.done {
		a.cancel()
	}
}

// Waiting are the questions of the runner's latest session of the run in
// dir that still wait, in the order their events last came, as the events
// written so far show them. A session that died may leave a question of
// its own behind, which a later session's ids, counted again from q1, may
// repeat: the later question comes after it. A wait step waiting on its
// condition takes no answer, so it is none of them.
func Waiting(ctx context.Context, dir string) ([]events.Question, error) {
	var waiting []events.Question
	state := ""
	err := each(ctx, dir, false, func(_ []byte, line events.Line, err error) {
		if err != nil {
			return
		}
		switch v := line.Value.(type) {
		case *events.Run:
			// A session starts at starting, and may say so more than once
			// before it runs.
			if v.State == events.RunStarting && state != events.RunStarting {
				waiting = nil
			}
			state = v.State
		case *events.Done:
			waiting = nil
		case *events.Question:
			if v.WaitingOn == events.WaitingOnWait {
				return
			}
			waiting = slices.DeleteFunc(waiting, func(q events.Question) bool { return q.ID == v.ID })
			waiting = append(waiting, *v)
		case *events.Closed:
			waiting = slices.DeleteFunc(waiting, func(q events.Question) bool { return q.ID == v.ID })
		}
	}, nil, nil)
	return waiting, err
}
