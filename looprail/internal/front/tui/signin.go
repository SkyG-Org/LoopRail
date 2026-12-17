package tui

import (
	"context"
	"errors"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// SignIn shows a sign-in that no run holds, as looprail list starts one
// (LRP-0046), on a screen of its own read from in and drawn to out, under
// title. Each authorize form is drawn as a run's screen draws it, with the
// same choices, and the choice that cancels says Cancel. open makes the
// sign-in with the Asker that shows its forms; the screen ends once open
// returns, with what it returned.
func SignIn(title string, in io.Reader, out io.Writer, open func(mcpauth.Asker) error) error {
	m := &signIn{title: title, pane: newRequestsPane()}
	m.pane.cancel = "Cancel"
	p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen())
	ask := &signInAsker{p: p, gone: make(chan struct{})}
	ended := make(chan error, 1)
	go func() {
		err := open(ask)
		ended <- err
		p.Send(signInEnded{})
	}()
	_, err := p.Run()
	close(ask.gone)
	if opened := <-ended; err == nil {
		err = opened
	}
	return err
}

// signInAsker shows each authorize form on the sign-in screen, and waits
// for the choice made there.
type signInAsker struct {
	p *tea.Program
	// gone is closed once the screen is.
	gone chan struct{}
}

// errScreenGone is a form asked after the screen closed.
var errScreenGone = errors.New("the sign-in screen closed")

func (a *signInAsker) Authorize(ctx context.Context, form events.Authorize) (events.AuthorizeChoice, error) {
	answers := make(chan events.AuthorizeChoice, 1)
	select {
	case <-a.gone:
		return events.AuthorizeChoice{}, errScreenGone
	default:
	}
	a.p.Send(signInForm{form: form, answers: answers})
	select {
	case c := <-answers:
		return c, nil
	case <-a.gone:
		return events.AuthorizeChoice{}, errScreenGone
	case <-ctx.Done():
		return events.AuthorizeChoice{}, ctx.Err()
	}
}

func (a *signInAsker) Authorized(string) {}

// signIn is the sign-in screen: the form that waits, drawn by a requests
// pane of its own.
type signIn struct {
	title   string
	pane    *requestsPane
	req     *runmodel.Request
	answers chan events.AuthorizeChoice
	width   int
	height  int
}

// signInForm is a form to show, and where its choice goes.
type signInForm struct {
	form    events.Authorize
	answers chan events.AuthorizeChoice
}

// signInEnded is the sign-in ended.
type signInEnded struct{}

// signInPasted is what came of handing a pasted address to the redirect
// address of the form req.
type signInPasted struct {
	req string
	err error
}

func (m *signIn) Init() tea.Cmd { return nil }

func (m *signIn) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case signInForm:
		form := msg.form
		m.req = &runmodel.Request{ID: form.ID, Kind: runmodel.KindAuthorize, Step: form.Step, Authorize: &form}
		m.answers = msg.answers
	case signInEnded:
		return m, tea.Quit
	case authorizeOpened:
		m.pane.opened(msg)
	case signInPasted:
		if msg.err != nil {
			delete(m.pane.noted, msg.req)
			m.pane.said[msg.req] = "The address was not taken: " + msg.err.Error()
			break
		}
		delete(m.pane.said, msg.req)
		m.pane.noted[msg.req] = "Looprail has the address."
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.choose(events.AuthorizeChoice{Action: events.AuthorizeCancel})
			return m, nil
		}
		if m.req == nil {
			return m, nil
		}
		cmd, back := m.pane.authorizeKey(msg, m.req, m.choose)
		if back {
			m.choose(events.AuthorizeChoice{Action: events.AuthorizeCancel})
		}
		return m, cmd
	}
	return m, nil
}

// choose hands c to the form that waits, and a pasted address to the
// form's redirect address, as the browser would have.
func (m *signIn) choose(c events.AuthorizeChoice) tea.Cmd {
	if m.req == nil {
		return nil
	}
	if c.Action == events.AuthorizePaste {
		id, redirect, pasted := m.req.ID, m.req.Authorize.Redirect, c.URL
		return func() tea.Msg {
			return signInPasted{req: id, err: mcpauth.Deliver(context.Background(), redirect, pasted)}
		}
	}
	c.Form = m.req.ID
	select {
	case m.answers <- c:
	default:
	}
	return nil
}

func (m *signIn) View() string {
	width := max(m.width, 60)
	lines := []string{askStyle.Render(m.title) + faint.Render(" · no step runs"), ""}
	if m.req == nil {
		lines = append(lines, faint.Render("Looking for the servers that need a sign-in…"))
		return strings.Join(lines, "\n")
	}
	body := m.pane.body(&State{Focus: "requests"}, m.req, width, max(m.height-4, 10))
	lines = append(append(lines, body...), "", faint.Render("↑/↓ choose · enter confirms · esc cancels"))
	return strings.Join(lines, "\n")
}
