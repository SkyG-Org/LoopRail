package harnessauth

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/procpty"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// liveForm is the form a sign-in shows, which changes as it goes: each
// change shows it anew, under its id.
type liveForm struct {
	started time.Time
	p       *presenter

	mu   sync.Mutex
	form events.Authorize
	pty  *procpty.Proc
}

func (f *liveForm) snapshot() events.Authorize {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.form
	c.Harnesses = slices.Clone(c.Harnesses)
	for i := range c.Harnesses {
		c.Harnesses[i].Terminal = slices.Clone(c.Harnesses[i].Terminal)
	}
	return c
}

func (f *liveForm) show() {
	if f.p != nil {
		f.p.update(f.snapshot())
	}
}

func (f *liveForm) change(i int, do func(h *events.AuthorizeHarness)) {
	f.mu.Lock()
	h := f.form.Harnesses[i]
	do(&f.form.Harnesses[i])
	same := equal(h, f.form.Harnesses[i])
	f.mu.Unlock()
	if !same {
		f.show()
	}
}

func equal(a, b events.AuthorizeHarness) bool {
	return a.State == b.State && a.Error == b.Error && a.Method == b.Method && a.Link == b.Link && a.Redirect == b.Redirect &&
		slices.Equal(a.Terminal, b.Terminal) && len(a.Methods) == len(b.Methods)
}

// settle sets harness i's state, and drops what its sign-in showed, but
// for the terminal's last lines of a failure, which may say why.
func (f *liveForm) settle(i int, state, msg string) {
	f.change(i, func(h *events.AuthorizeHarness) {
		h.State, h.Error = state, msg
		h.Link, h.Redirect = "", ""
		if state != events.AuthorizeFailed {
			h.Terminal = nil
		}
	})
}

func (f *liveForm) methods(i int, ms []harness.AuthMethod) {
	f.change(i, func(h *events.AuthorizeHarness) {
		h.Methods = nil
		for _, m := range ms {
			typ := events.MethodAgent
			if m.Type == harness.AuthTerminal {
				typ = events.MethodTerminal
			}
			h.Methods = append(h.Methods, events.AuthorizeMethod{ID: m.ID, Name: m.Name, Description: m.Description, Type: typ, Args: m.Args})
		}
	})
}

// open shows harness i signing in with the method id.
func (f *liveForm) open(i int, id string) {
	f.change(i, func(h *events.AuthorizeHarness) {
		h.State, h.Method, h.Error = events.AuthorizeOpen, id, ""
		h.Link, h.Redirect, h.Terminal = "", "", nil
	})
}

// link shows the link of harness i's sign-in, and its terminal's last
// lines when it has one.
func (f *liveForm) link(i int, link string, lines []string) {
	f.change(i, func(h *events.AuthorizeHarness) {
		if link != "" {
			h.Link, h.Redirect = link, loopbackRedirect(link)
		}
		if lines != nil {
			h.Terminal = lines
		}
	})
}

func (f *liveForm) setPTY(p *procpty.Proc) {
	f.mu.Lock()
	f.pty = p
	f.mu.Unlock()
}

// take is the intake's: it hands a paste to the redirect of the harness
// whose sign-in runs, and types an input into its terminal.
func (f *liveForm) take(ctx context.Context, c events.AuthorizeChoice) error {
	if r := c.Check(); r != nil {
		return r
	}
	f.mu.Lock()
	id, pty := f.form.ID, f.pty
	h, i := f.form.ActingHarness()
	f.mu.Unlock()
	switch {
	case c.Form != id:
		return errors.New("no authorize form " + c.Form + " is open")
	case i < 0 || h.State != events.AuthorizeOpen:
		return errors.New("no harness's sign-in runs")
	case c.Action == events.AuthorizePaste && h.Redirect == "":
		return errors.New("this sign-in takes no address: follow the link, and its page signs the harness in")
	case c.Action == events.AuthorizePaste:
		return toRedirect(ctx, h.Redirect, c.URL)
	case c.Action == events.AuthorizeInput && pty == nil:
		return errors.New("this sign-in reads no input: follow the link instead")
	case c.Action == events.AuthorizeInput:
		return pty.WriteLine(c.Text)
	}
	return errors.New("only a paste or an input goes to the intake")
}

// answered is what the person's answer c does to e's sign-in: nil when it
// goes on.
func (f *liveForm) answered(ctx context.Context, e *entry, c events.AuthorizeChoice) error {
	switch c.Action {
	case events.AuthorizeCancel:
		return ErrDeclined
	case events.AuthorizeRetry:
		return errRetry
	case events.AuthorizeSkip:
		if e.h.Skippable {
			return errSkip
		}
	case events.AuthorizeMethodPick:
		if slices.ContainsFunc(e.methods, func(m harness.AuthMethod) bool { return m.ID == c.Method }) {
			e.method = c.Method
			return errPicked
		}
	case events.AuthorizePaste, events.AuthorizeInput:
		f.take(ctx, c)
	}
	return nil
}

// presenter shows a form through an Asker, anew each time it changes,
// and hands on the person's answers.
type presenter struct {
	mu      sync.Mutex
	updates chan events.Authorize
	answers chan events.AuthorizeChoice
	cannot  chan error
	cancel  context.CancelFunc
	done    chan struct{}
}

func present(ctx context.Context, ask Asker, first events.Authorize) *presenter {
	ctx, cancel := context.WithCancel(ctx)
	p := &presenter{updates: make(chan events.Authorize, 1), answers: make(chan events.AuthorizeChoice, 8), cannot: make(chan error, 1), cancel: cancel, done: make(chan struct{})}
	go p.loop(ctx, ask, first)
	return p
}

func (p *presenter) update(f events.Authorize) {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.updates:
	default:
	}
	p.updates <- f
}

type reply struct {
	c   events.AuthorizeChoice
	err error
}

func (p *presenter) loop(ctx context.Context, ask Asker, cur events.Authorize) {
	defer close(p.done)
	for {
		actx, acancel := context.WithCancel(ctx)
		got := make(chan reply, 1)
		go func(f events.Authorize) {
			c, err := ask.Authorize(actx, f)
			got <- reply{c, err}
		}(cur)
		select {
		case <-ctx.Done():
			acancel()
			<-got
			return
		case f := <-p.updates:
			acancel()
			if r := <-got; r.err == nil {
				p.send(ctx, r.c)
			}
			cur = f
		case r := <-got:
			acancel()
			if r.err != nil {
				if ctx.Err() == nil {
					p.cannot <- &askError{Err: r.err}
				}
				return
			}
			p.send(ctx, r.c)
		}
	}
}

func (p *presenter) send(ctx context.Context, c events.AuthorizeChoice) {
	select {
	case p.answers <- c:
	case <-ctx.Done():
	}
}

func (p *presenter) stop() {
	p.cancel()
	<-p.done
}
