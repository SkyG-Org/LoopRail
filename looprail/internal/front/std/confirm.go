package std

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// confirmState is where a confirm reply goes while Confirm waits for one,
// nil otherwise.
type confirmState struct {
	mu sync.Mutex
	ch chan confirmGiven
}

// confirmGiven is the choice of a confirm reply, and the reply's id.
type confirmGiven struct {
	choice events.ConfirmChoice
	reply  string
}

// Confirm sends the confirm event ev and waits for a confirm reply: one that
// declines gives events.ErrDeclined, and one that starts the run is tried, and
// each error it has is sent as a bad input error naming the reply, until
// try finds none.
func (s *Std) Confirm(ctx context.Context, ev events.Confirm, try func(events.ConfirmChoice) []events.Error) error {
	ch := make(chan confirmGiven, 1)
	s.confirm.mu.Lock()
	s.confirm.ch = ch
	s.confirm.mu.Unlock()
	defer func() {
		s.confirm.mu.Lock()
		s.confirm.ch = nil
		s.confirm.mu.Unlock()
	}()
	s.emit(ev)
	for {
		select {
		case given := <-ch:
			if !given.choice.Start {
				return events.ErrDeclined
			}
			errs := try(given.choice)
			if len(errs) == 0 {
				return nil
			}
			for _, e := range errs {
				e.Reply = given.reply
				s.refuse(e)
			}
		case <-ctx.Done():
			return ctx.Err()
		case <-s.eof:
			return errors.New("stdin closed before the run was confirmed")
		}
	}
}

// confirmReply hands the choice of a confirm reply to Confirm.
func (s *Std) confirmReply(raw json.RawMessage, line []byte) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var choice events.ConfirmChoice
	if err := dec.Decode(&choice); err != nil {
		s.refuseReply(line, badInput("confirm", "confirm is an object with start, and optionally inputs, models, limits and kinds"))
		return
	}
	s.confirm.mu.Lock()
	ch := s.confirm.ch
	s.confirm.mu.Unlock()
	if ch == nil {
		s.refuseReply(line, notWaiting("no confirmation is open"))
		return
	}
	select {
	case ch <- confirmGiven{choice: choice, reply: replyID(line)}:
	default:
		s.refuseReply(line, notWaiting("the confirmation is already answered"))
	}
}
