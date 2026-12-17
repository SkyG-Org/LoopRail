package std

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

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
// redirect address its sign-in waits at, the only one a paste goes to.
type openForm struct {
	answers  chan events.AuthorizeChoice
	redirect string
}

// Authorize sends the authorize event, and waits for the retry or cancel
// that answers it, or for ctx to end. It makes Std an mcpauth.Asker.
func (s *Std) Authorize(ctx context.Context, form events.Authorize) (events.AuthorizeChoice, error) {
	ch := make(chan events.AuthorizeChoice, 1)
	s.authorize.mu.Lock()
	if s.authorize.waiting == nil {
		s.authorize.waiting = map[string]openForm{}
	}
	s.authorize.waiting[form.ID] = openForm{answers: ch, redirect: form.Redirect}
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

// authorizeReply hands an authorize reply to the Authorize that waits on
// its form. A paste that still carries its address, as a line written to
// the runner's stdin does, goes to the redirect address here.
func (s *Std) authorizeReply(raw json.RawMessage, line []byte) {
	var c events.AuthorizeChoice
	if err := json.Unmarshal(raw, &c); err != nil {
		s.refuseReply(line, badInput("authorize", "authorize is an object with form, action and, with paste, url"))
		return
	}
	if !slices.Contains(events.AuthorizeActions, c.Action) {
		s.refuseReply(line, badInput("authorize.action", "action is "+strings.Join(events.AuthorizeActions, ", ")))
		return
	}
	s.authorize.mu.Lock()
	form, ok := s.authorize.waiting[c.Form]
	if ok && c.Action != events.AuthorizePaste {
		delete(s.authorize.waiting, c.Form)
	}
	s.authorize.mu.Unlock()
	switch {
	case !ok:
		s.refuseReply(line, notWaiting("no authorize form "+c.Form+" is open"))
	case c.Action != events.AuthorizePaste:
		form.answers <- c
	case c.URL != "":
		go func() {
			if err := mcpauth.Deliver(s.ctx, form.redirect, c.URL); err != nil {
				s.refuseReply(line, badInput("authorize.url", err.Error()))
			}
		}()
	}
}
