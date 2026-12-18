package std

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// authorizeState is where an authorize reply goes while Authorize waits
// for one, by the form's id.
type authorizeState struct {
	mu      sync.Mutex
	waiting map[string]openForm
}

// openForm is a form Authorize waits on: where its answer goes, and the
// redirect address its sign-in waits at, the only one a paste goes to; or,
// on a form of harnesses, the intake its pastes and inputs go to.
type openForm struct {
	answers  chan events.AuthorizeChoice
	redirect string
	intake   string
}

// Authorize sends the authorize event, and waits for the retry or cancel
// that answers it, or for ctx to end. It makes Std an mcpauth.Asker.
func (s *Std) Authorize(ctx context.Context, form events.Authorize) (events.AuthorizeChoice, error) {
	ch := make(chan events.AuthorizeChoice, 1)
	s.authorize.mu.Lock()
	if s.authorize.waiting == nil {
		s.authorize.waiting = map[string]openForm{}
	}
	s.authorize.waiting[form.ID] = openForm{answers: ch, redirect: form.Redirect, intake: form.Intake}
	form.Event = "authorize"
	s.emit(form)
	s.authorize.mu.Unlock()
	defer func() {
		s.authorize.mu.Lock()
		if s.authorize.waiting[form.ID].answers == ch {
			delete(s.authorize.waiting, form.ID)
		}
		s.authorize.mu.Unlock()
	}()
	select {
	case c := <-ch:
		return c, nil
	case <-ctx.Done():
		return events.AuthorizeChoice{}, ctx.Err()
	case <-s.eof:
		return events.AuthorizeChoice{}, errClosed
	}
}

// Authorized sends the closed event that ends the form id.
func (s *Std) Authorized(id string) {
	s.emit(events.Closed{Event: "closed", ID: id})
}

var _ mcpauth.Asker = (*Std)(nil)

// harnessOnly are the actions only a form of harnesses takes.
var harnessOnly = []string{events.AuthorizeMethodPick, events.AuthorizeInput, events.AuthorizeSkip}

// authorizeReply hands an authorize reply to the Authorize that waits on
// its form. A paste that still carries its address, as a line written to
// the runner's stdin does, goes to the redirect address here, or on a form
// of harnesses to its intake, as an input does.
func (s *Std) authorizeReply(raw json.RawMessage, line []byte) {
	var c events.AuthorizeChoice
	if err := json.Unmarshal(raw, &c); err != nil {
		s.refuseReply(line, badInput("authorize", "authorize is an object with form, action and, with paste, url"))
		return
	}
	if r := c.Check(); r != nil {
		s.refuseReply(line, badInput(r.Field, r.Reason))
		return
	}
	s.authorize.mu.Lock()
	form, ok := s.authorize.waiting[c.Form]
	harnesses := form.intake != ""
	refuse := ok && !harnesses && slices.Contains(harnessOnly, c.Action)
	if ok && !c.Secret() && !refuse {
		delete(s.authorize.waiting, c.Form)
	}
	s.authorize.mu.Unlock()
	field := "authorize.url"
	if c.Action == events.AuthorizeInput {
		field = "authorize.text"
	}
	switch {
	case !ok:
		s.refuseReply(line, notWaiting("no authorize form "+c.Form+" is open"))
	case refuse:
		s.refuseReply(line, badInput("authorize.action", c.Action+" answers a form of harnesses only"))
	case !c.Secret():
		form.answers <- c
	case harnesses:
		go func() {
			if err := harnessauth.Deliver(s.ctx, form.intake, c); err != nil {
				s.refuseReply(line, badInput(field, err.Error()))
			}
		}()
	default:
		go func() {
			if err := mcpauth.Deliver(s.ctx, form.redirect, c.URL); err != nil {
				s.refuseReply(line, badInput("authorize.url", err.Error()))
			}
		}()
	}
}
