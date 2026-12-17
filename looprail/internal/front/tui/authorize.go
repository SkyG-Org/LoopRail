package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/SkyG-Org/Looprail/looprail/internal/browser"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The sign-in form (LRP-0046) takes the whole screen, as the offer to
// update the files does: the servers on the left, each with where it
// stands, and on the right the one being signed in to, as two numbered
// steps, "Open this link in a browser and sign in" and "Come back here",
// over a numbered list of choices: open the link in this machine's
// browser, copy it, paste the address the browser ended on, or cancel. A
// failed sign-in says why in the server's place, and offers to try again,
// which makes a new link.

// authorizeOpened says how opening or copying the link of a form went.
type authorizeOpened struct {
	req, note string
	err       error
}

// authorizeAction is what each choice of a form does.
type authorizeAction int

const (
	authOpen authorizeAction = iota
	authCopy
	authPaste
	authRetry
	authCancel
)

// authorizeChoices are the choices of the form, by the state of the
// server it acts on, with what each does.
func (p *requestsPane) authorizeChoices(r *runmodel.Request) ([]choice, []authorizeAction) {
	cancel := "Cancel the run"
	switch {
	case p.cancel != "":
		cancel = p.cancel
	case r.Authorize.Step != "":
		cancel = "Cancel: step " + r.Authorize.Step + " fails"
	}
	s, _ := r.Authorize.Acting()
	switch s.State {
	case events.AuthorizeOpen:
		prompt := "Paste the whole address the browser ended on, then Enter hands it to looprail."
		if r.Authorize.Redirect != "" {
			prompt += "\nIt starts with " + r.Authorize.Redirect
		}
		return []choice{
			{label: "Open the link in this machine's browser"},
			{label: "Copy the link"},
			{label: "Paste the address the browser ended on…", text: true, prompt: prompt},
			{label: cancel},
		}, []authorizeAction{authOpen, authCopy, authPaste, authCancel}
	case events.AuthorizeFailed:
		return []choice{{label: "Try again, with a new link"}, {label: cancel}}, []authorizeAction{authRetry, authCancel}
	}
	return []choice{{label: cancel}}, []authorizeAction{authCancel}
}

func (p *requestsPane) authList(r *runmodel.Request) *choiceList {
	choices, _ := p.authorizeChoices(r)
	l := p.lists[r.ID]
	if l == nil {
		l = newChoiceList(choices)
		p.lists[r.ID] = l
	}
	l.revise(choices)
	return l
}

// authorizeKey takes a key of the form, and hands a choice to answer. back
// says Esc left it.
func (p *requestsPane) authorizeKey(k tea.KeyMsg, r *runmodel.Request, answer func(events.AuthorizeChoice) tea.Cmd) (tea.Cmd, bool) {
	move, cmd := p.authList(r).key(k)
	switch {
	case move.back:
		return nil, true
	case move.pick < 0:
		return cmd, false
	}
	_, actions := p.authorizeChoices(r)
	s, _ := r.Authorize.Acting()
	id := r.ID
	reply := func(action, url string) tea.Cmd {
		return answer(events.AuthorizeChoice{Form: id, Action: action, URL: url})
	}
	switch actions[move.pick] {
	case authOpen:
		link := s.Link
		return func() tea.Msg {
			return authorizeOpened{req: id, note: "The link is open in this machine's browser: sign in there.", err: browser.Start(link)}
		}, false
	case authCopy:
		termenv.Copy(s.Link)
		return func() tea.Msg {
			return authorizeOpened{req: id, note: "The link is copied: open it in a browser and sign in."}
		}, false
	case authPaste:
		return reply(events.AuthorizePaste, move.text), false
	case authRetry:
		return reply(events.AuthorizeRetry, ""), false
	}
	return reply(events.AuthorizeCancel, ""), false
}

// authorizeTitle names the form.
func authorizeTitle(r *runmodel.Request) string {
	title := "Sign in to the MCP servers"
	if r.Authorize.File != "" {
		title += " of " + r.Authorize.File
	}
	if r.Authorize.Step != "" {
		title += " · step " + r.Authorize.Step
	}
	return title + serversDone(r.Authorize)
}

// serversDone says how many servers of a form are signed in.
func serversDone(a *events.Authorize) string {
	done := 0
	for _, s := range a.Servers {
		if s.State == events.AuthorizeSignedIn {
			done++
		}
	}
	return fmt.Sprintf(" · %d of %d done", done, len(a.Servers))
}

// serverMarks are how the list of servers marks each state.
var serverMarks = map[string]string{
	events.AuthorizePending:  "·",
	events.AuthorizeWaiting:  "○",
	events.AuthorizeOpen:     "●",
	events.AuthorizeFailed:   "✗",
	events.AuthorizeSignedIn: "✓",
}

// serverWords say where each server stands, in the list of servers.
var serverWords = map[string]string{
	events.AuthorizePending:  "next",
	events.AuthorizeWaiting:  "waiting",
	events.AuthorizeOpen:     "signing in",
	events.AuthorizeFailed:   "failed",
	events.AuthorizeSignedIn: "signed in",
}

// authorizeBody draws the form in width: the servers on the left, and the
// one acted on on the right.
func (p *requestsPane) authorizeBody(r *runmodel.Request, width int, focused bool) []string {
	a := r.Authorize
	left := min(max(width/3, 18), 36)
	right := max(width-left-3, 20)
	var servers []string
	for _, s := range a.Servers {
		mark, style := serverMarks[s.State], faint
		switch s.State {
		case events.AuthorizeSignedIn:
			style = lipgloss.NewStyle().Foreground(goodColor)
		case events.AuthorizeFailed:
			style = errStyle
		case events.AuthorizeOpen:
			style = askStyle
		}
		servers = append(servers, style.Render(mark)+" "+labelStyle.Render(lipgloss.NewStyle().MaxWidth(left-2).Render(s.Name)), "  "+style.Render(serverWords[s.State]))
	}
	s, i := a.Acting()
	var detail []string
	if i >= 0 {
		detail = append(detail, labelStyle.Render(s.Name)+"  "+faint.Render(s.URL))
		if s.Issuer != "" {
			detail = append(detail, faint.Render("Authorization server: "+s.Issuer))
		}
		scopes := "those the server asks for"
		if len(s.Scopes) > 0 {
			scopes = strings.Join(s.Scopes, " ")
		}
		detail = append(detail, faint.Render("Scopes: "+scopes), "")
		switch s.State {
		case events.AuthorizeOpen:
			detail = append(detail, numbered(1, "Open this link in a browser and sign in", right)...)
			detail = append(detail, chunks(s.Link, "   ", right)...)
			detail = append(detail, "")
			detail = append(detail, numbered(2, "Come back here", right)...)
			for _, l := range wrapIndented("When the browser is on this machine, looprail takes the sign-in by itself. Elsewhere, paste the address the browser ended on.", "   ", right) {
				detail = append(detail, faint.Render(l))
			}
		case events.AuthorizeFailed:
			detail = append(detail, errStyle.Render(wrap("The sign-in failed: "+s.Error, right)))
		case events.AuthorizeWaiting:
			detail = append(detail, faint.Render(wrap(s.Error, right)))
		default:
			detail = append(detail, faint.Render("Looprail is finding where to sign in."))
		}
		detail = append(detail, "")
	}
	detail = append(detail, p.authList(r).view(right, focused)...)
	if note := p.noted[r.ID]; note != "" {
		detail = append(detail, "", faint.Render(wrap(note, right)))
	}
	cols := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(left).Render(strings.Join(servers, "\n")),
		faint.Render(strings.Repeat("│\n", max(len(servers), len(detail)))),
		lipgloss.NewStyle().Width(right).PaddingLeft(1).Render(strings.Join(detail, "\n")))
	return strings.Split(cols, "\n")
}

// numbered is a step of the form: its number and its words.
func numbered(n int, text string, width int) []string {
	return []string{askStyle.Render(strconv.Itoa(n)) + "  " + labelStyle.Render(lipgloss.NewStyle().MaxWidth(width-3).Render(text))}
}

// chunks breaks text, as a link with no spaces, into lines of width,
// each behind indent, so none of it is cut.
func chunks(text, indent string, width int) []string {
	n := max(width-len(indent)-1, 10)
	var out []string
	for len(text) > n {
		out = append(out, indent+text[:n])
		text = text[n:]
	}
	return append(out, indent+text)
}

// opened notes what came of opening or copying the link of a form.
func (p *requestsPane) opened(m authorizeOpened) {
	p.noted[m.req] = m.note
	if m.err != nil {
		p.noted[m.req] = "The link did not open: " + m.err.Error() + ". Copy it instead."
	}
}
