package std

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// inputsState is where an inputs reply goes while Collect waits for one,
// nil otherwise.
type inputsState struct {
	mu sync.Mutex
	ch chan inputsGiven
}

// inputsGiven is the values of an inputs reply, whether it declined, and
// the reply's id.
type inputsGiven struct {
	values map[string]any
	cancel bool
	reply  string
}

// Collect sends the inputs event, reports what was wrong with the inputs
// the invocation gave, and waits until try accepts a reply. A reply that
// cancels gives events.ErrInputsDeclined, without calling try.
func (s *Std) Collect(ctx context.Context, inputs []spec.Input, _ map[string]any, initial []spec.InputError, try func(map[string]any) []spec.InputError) error {
	ch := make(chan inputsGiven, 1)
	s.inputs.mu.Lock()
	s.inputs.ch = ch
	s.inputs.mu.Unlock()
	defer func() {
		s.inputs.mu.Lock()
		s.inputs.ch = nil
		s.inputs.mu.Unlock()
	}()
	s.emit(events.Inputs{Event: "inputs", Fields: events.Fields(inputs)})
	s.inputErrors(initial, "")
	for {
		select {
		case given := <-ch:
			if given.cancel {
				return events.ErrInputsDeclined
			}
			errs := try(given.values)
			if len(errs) == 0 {
				return nil
			}
			s.inputErrors(errs, given.reply)
		case <-ctx.Done():
			return ctx.Err()
		case <-s.eof:
			return errors.New("stdin closed before the inputs arrived")
		}
	}
}

// inputErrors refuses each wrong input, naming the reply that gave it.
func (s *Std) inputErrors(errs []spec.InputError, reply string) {
	for _, e := range errs {
		bad := badInput(e.Field, e.Msg)
		bad.Reply = reply
		s.refuse(bad)
	}
}

// inputsReply hands the values of an inputs reply, or its cancel, to
// Collect. The values of a reply that cancels are ignored.
func (s *Std) inputsReply(raw json.RawMessage, line []byte) {
	var c struct {
		Cancel *bool `json:"cancel"`
	}
	if err := json.Unmarshal(line, &c); err != nil {
		s.refuseReply(line, badInput("cancel", "cancel must be true or false"))
		return
	}
	cancel := c.Cancel != nil && *c.Cancel
	var values map[string]any
	if !cancel {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&values); err != nil || values == nil {
			s.refuseReply(line, badInput("", "inputs must be a JSON object"))
			return
		}
	}
	s.inputs.mu.Lock()
	ch := s.inputs.ch
	s.inputs.mu.Unlock()
	select {
	case ch <- inputsGiven{values: values, cancel: cancel, reply: replyID(line)}:
	default:
		s.refuseReply(line, notWaiting("the inputs are already in"))
	}
}
