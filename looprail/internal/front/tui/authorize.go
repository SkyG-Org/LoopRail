package tui

import (
	"fmt"
	"os/exec"
	"slices"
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
//
// A form of agent harnesses is drawn the same way, a harness at a time:
// the methods to pick from, the link and the last lines of a terminal
// sign-in, with the choices events.HarnessActions allows: a method, a
// paste, a line typed into the sign-in in a field that shows stars and is
// cleared once sent, skip, and a choice that hands the whole terminal to
// the harness's login command, then answers retry once it returns.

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
	authMethod
	authInput
	authFull
	authSkip
)

// authorizeAct is what a choice of a form does, with the id of the method
// a method choice picks.
type authorizeAct struct {
	do     authorizeAction
	method string
}

// acts are the acts that do each of dos.
func acts(dos ...authorizeAction) []authorizeAct {
	out := make([]authorizeAct, len(dos))
	for i, d := range dos {
		out[i] = authorizeAct{do: d}
	}
	return out
}

// authorizeChoices are the choices of the form, by the state of the
// server or harness it acts on, with what each does.
func (p *requestsPane) authorizeChoices(r *runmodel.Request) ([]choice, []authorizeAct) {
	cancel := "Cancel the run"
	switch {
	case p.cancel != "":
		cancel = p.cancel
	case r.Authorize.Step != "":
		cancel = "Cancel: step " + r.Authorize.Step + " fails"
	}
	if harnessForm(r.Authorize) {
		return harnessChoices(r.Authorize, cancel)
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
		}, acts(authOpen, authCopy, authPaste, authCancel)
	case events.AuthorizeFailed:
		return []choice{{label: "Try again, with a new link"}, {label: cancel}}, acts(authRetry, authCancel)
	}
	return []choice{{label: cancel}}, acts(authCancel)
}

// harnessForm says a is a form of agent harnesses, not of MCP servers.
func harnessForm(a *events.Authorize) bool { return len(a.Harnesses) > 0 }

// harnessChoices are the choices of a form of harnesses, as
// events.HarnessActions allows them for the harness acted on: a method to
// sign in with, opening or copying the link, a paste, a line typed into a
// terminal sign-in, the whole terminal handed to the harness's login,
// skipping it, signing in again, or cancel.
func harnessChoices(a *events.Authorize, cancel string) ([]choice, []authorizeAct) {
	h, _ := a.ActingHarness()
	offered := events.HarnessActions(h)
	var choices []choice
	var out []authorizeAct
	add := func(c choice, act authorizeAct) {
		choices, out = append(choices, c), append(out, act)
	}
	if slices.Contains(offered, events.AuthorizeMethodPick) {
		for _, m := range h.Methods {
			add(choice{label: "Sign in with " + m.Name}, authorizeAct{do: authMethod, method: m.ID})
		}
	}
	if h.State == events.AuthorizeOpen && h.Link != "" {
		add(choice{label: "Open the link in this machine's browser"}, authorizeAct{do: authOpen})
		add(choice{label: "Copy the link"}, authorizeAct{do: authCopy})
	}
	if slices.Contains(offered, events.AuthorizePaste) {
		prompt := "Paste the whole address the browser ended on, then Enter hands it to the harness.\nIt starts with " + h.Redirect
		add(choice{label: "Paste the address the browser ended on…", text: true, prompt: prompt}, authorizeAct{do: authPaste})
	}
	if slices.Contains(offered, events.AuthorizeInput) {
		add(choice{label: "Type into the sign-in…", text: true, secret: true,
			prompt: "Type what the sign-in asks for, then Enter types it there. It shows as stars."}, authorizeAct{do: authInput})
	}
	if fullScreenArgv(h) != nil {
		add(choice{label: "Sign in full screen in this terminal"}, authorizeAct{do: authFull})
	}
	if slices.Contains(offered, events.AuthorizeSkip) {
		add(choice{label: "Skip " + h.Name + ": its agents run on another llm row"}, authorizeAct{do: authSkip})
	}
	retry := "Start the sign-in again"
	if h.State == events.AuthorizeFailed {
		retry = "Try again"
	}
	add(choice{label: retry}, authorizeAct{do: authRetry})
	add(choice{label: cancel}, authorizeAct{do: authCancel})
	return choices, out
}

// fullScreenArgv is what the full-screen sign-in of h runs: the first word
// of its command, then the arguments of the terminal method it signs in
// with, while that sign-in runs or failed; nil when it has none.
func fullScreenArgv(h events.AuthorizeHarness) []string {
	if len(h.Command) == 0 || h.State != events.AuthorizeOpen && h.State != events.AuthorizeFailed {
		return nil
	}
	for _, m := range h.Methods {
		if m.ID == h.Method && m.Type == events.MethodTerminal {
			return append([]string{h.Command[0]}, m.Args...)
		}
	}
	return nil
}

// fullScreen suspends the screen while c runs in the whole terminal, and
// hands what done makes of how it ended to the program once it returns.
var fullScreen = tea.ExecProcess

// authorizeReturned is the full-screen sign-in of the form req ended:
// then answers the form with retry, so the run checks the harness took it.
type authorizeReturned struct {
	req  string
	err  error
	then func() tea.Cmd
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
	link := ""
	if harnessForm(r.Authorize) {
		h, _ := r.Authorize.ActingHarness()
		link = h.Link
	} else {
		s, _ := r.Authorize.Acting()
		link = s.Link
	}
	id := r.ID
	reply := func(c events.AuthorizeChoice) tea.Cmd {
		c.Form = id
		return answer(c)
	}
	act := actions[move.pick]
	switch act.do {
	case authOpen:
		return func() tea.Msg {
			return authorizeOpened{req: id, note: "The link is open in this machine's browser: sign in there.", err: browser.Start(link)}
		}, false
	case authCopy:
		termenv.Copy(link)
		return func() tea.Msg {
			return authorizeOpened{req: id, note: "The link is copied: open it in a browser and sign in."}
		}, false
	case authPaste:
		return reply(events.AuthorizeChoice{Action: events.AuthorizePaste, URL: move.text}), false
	case authInput:
		return reply(events.AuthorizeChoice{Action: events.AuthorizeInput, Text: move.text}), false
	case authMethod:
		return reply(events.AuthorizeChoice{Action: events.AuthorizeMethodPick, Method: act.method}), false
	case authSkip:
		return reply(events.AuthorizeChoice{Action: events.AuthorizeSkip}), false
	case authFull:
		h, _ := r.Authorize.ActingHarness()
		argv := fullScreenArgv(h)
		if argv == nil {
			return nil, false
		}
		then := func() tea.Cmd { return reply(events.AuthorizeChoice{Action: events.AuthorizeRetry}) }
		return fullScreen(exec.Command(argv[0], argv[1:]...), func(err error) tea.Msg {
			return authorizeReturned{req: id, err: err, then: then}
		}), false
	case authRetry:
		return reply(events.AuthorizeChoice{Action: events.AuthorizeRetry}), false
	}
	return reply(events.AuthorizeChoice{Action: events.AuthorizeCancel}), false
}

// returned notes how the full-screen sign-in of a form ended, and answers
// the form with retry, so the run checks the harness took it.
func (p *requestsPane) returned(m authorizeReturned) tea.Cmd {
	p.noted[m.req] = "Back from the full-screen sign-in: looprail checks the harness took it."
	if m.err != nil {
		p.noted[m.req] = "The full-screen sign-in ended: " + m.err.Error() + ". Looprail checks the harness took it."
	}
	return m.then()
}

// authorizeTitle names the form.
func authorizeTitle(r *runmodel.Request) string {
	title := "Sign in to the MCP servers"
	if harnessForm(r.Authorize) {
		title = "Sign in to the agent harnesses"
	}
	if r.Authorize.File != "" {
		title += " of " + r.Authorize.File
	}
	if r.Authorize.Step != "" {
		title += " · step " + r.Authorize.Step
	}
	return title + formDone(r.Authorize)
}

// formDone says how many servers of a form are signed in, or how many
// harnesses are signed in or skipped.
func formDone(a *events.Authorize) string {
	done, of := 0, len(a.Servers)
	for _, s := range a.Servers {
		if s.State == events.AuthorizeSignedIn {
			done++
		}
	}
	if harnessForm(a) {
		done, of = 0, len(a.Harnesses)
		for _, h := range a.Harnesses {
			if h.State == events.AuthorizeSignedIn || h.State == events.AuthorizeSkipped {
				done++
			}
		}
	}
	return fmt.Sprintf(" · %d of %d done", done, of)
}

// serverMarks are how the list of servers, or harnesses, marks each state.
var serverMarks = map[string]string{
	events.AuthorizePending:  "·",
	events.AuthorizeWaiting:  "○",
	events.AuthorizeOpen:     "●",
	events.AuthorizeChoose:   "●",
	events.AuthorizeFailed:   "✗",
	events.AuthorizeSignedIn: "✓",
	events.AuthorizeSkipped:  "–",
}

// serverWords say where each server, or harness, stands, in the list.
var serverWords = map[string]string{
	events.AuthorizePending:  "next",
	events.AuthorizeWaiting:  "waiting",
	events.AuthorizeOpen:     "signing in",
	events.AuthorizeChoose:   "choose a method",
	events.AuthorizeFailed:   "failed",
	events.AuthorizeSignedIn: "signed in",
	events.AuthorizeSkipped:  "skipped",
}

// listed is one row pair of the list on the left of a form: a server's or
// a harness's name and where it stands.
func listed(name, state string, width int) []string {
	mark, style := serverMarks[state], faint
	switch state {
	case events.AuthorizeSignedIn:
		style = lipgloss.NewStyle().Foreground(goodColor)
	case events.AuthorizeFailed:
		style = errStyle
	case events.AuthorizeOpen, events.AuthorizeChoose:
		style = askStyle
	}
	return []string{style.Render(mark) + " " + labelStyle.Render(lipgloss.NewStyle().MaxWidth(width-2).Render(name)), "  " + style.Render(serverWords[state])}
}

// authorizeBody draws the form in width: the servers or harnesses on the
// left, and the one acted on on the right.
func (p *requestsPane) authorizeBody(r *runmodel.Request, width int, focused bool) []string {
	a := r.Authorize
	left := min(max(width/3, 18), 36)
	right := max(width-left-3, 20)
	var names, detail []string
	if harnessForm(a) {
		for _, h := range a.Harnesses {
			names = append(names, listed(h.Name, h.State, left)...)
		}
		detail = harnessDetail(a, right)
	} else {
		for _, s := range a.Servers {
			names = append(names, listed(s.Name, s.State, left)...)
		}
		detail = serverDetail(a, right)
	}
	detail = append(detail, p.authList(r).view(right, focused)...)
	if note := p.noted[r.ID]; note != "" {
		detail = append(detail, "", faint.Render(wrap(note, right)))
	}
	cols := lipgloss.JoinHorizontal(lipgloss.Top,
		lipgloss.NewStyle().Width(left).Render(strings.Join(names, "\n")),
		faint.Render(strings.Repeat("│\n", max(len(names), len(detail)))),
		lipgloss.NewStyle().Width(right).PaddingLeft(1).Render(strings.Join(detail, "\n")))
	return strings.Split(cols, "\n")
}

// serverDetail draws the server of a form a person acts on, in width.
func serverDetail(a *events.Authorize, right int) []string {
	s, i := a.Acting()
	if i < 0 {
		return nil
	}
	detail := []string{labelStyle.Render(s.Name) + "  " + faint.Render(s.URL)}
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
		detail = append(detail, linkSteps(s.Link, "When the browser is on this machine, looprail takes the sign-in by itself. Elsewhere, paste the address the browser ended on.", right)...)
	case events.AuthorizeFailed:
		detail = append(detail, errStyle.Render(wrap("The sign-in failed: "+s.Error, right)))
	case events.AuthorizeWaiting:
		detail = append(detail, faint.Render(wrap(s.Error, right)))
	default:
		detail = append(detail, faint.Render("Looprail is finding where to sign in."))
	}
	return append(detail, "")
}

// linkSteps are the two numbered steps of a link to sign in at, then
// back, with how the sign-in comes back.
func linkSteps(link, back string, right int) []string {
	out := numbered(1, "Open this link in a browser and sign in", right)
	out = append(out, chunks(link, "   ", right)...)
	out = append(out, "")
	out = append(out, numbered(2, "Come back here", right)...)
	for _, l := range wrapIndented(back, "   ", right) {
		out = append(out, faint.Render(l))
	}
	return out
}

// harnessDetail draws the harness of a form a person acts on, in width:
// its command and agents, the method it signs in with, the methods to
// pick from, the link and the last lines of its terminal sign-in, and how
// to sign in outside looprail.
func harnessDetail(a *events.Authorize, right int) []string {
	h, i := a.ActingHarness()
	if i < 0 {
		return nil
	}
	detail := []string{labelStyle.Render(h.Name) + "  " + faint.Render(lipgloss.NewStyle().MaxWidth(max(right-len(h.Name)-2, 10)).Render(strings.Join(h.Command, " ")))}
	if len(h.Agents) > 0 {
		detail = append(detail, faint.Render(wrap("Agents: "+strings.Join(h.Agents, ", "), right)))
	}
	for _, m := range h.Methods {
		if m.ID == h.Method && h.State != events.AuthorizeChoose {
			detail = append(detail, faint.Render("Method: "+m.Name))
		}
	}
	detail = append(detail, "")
	switch h.State {
	case events.AuthorizeChoose:
		detail = append(detail, labelStyle.Render("Pick how to sign in:"))
		for _, m := range h.Methods {
			line := "· " + m.Name
			if m.Description != "" {
				line += ": " + m.Description
			}
			for _, l := range wrapIndented(line, "  ", right) {
				detail = append(detail, faint.Render(l))
			}
		}
	case events.AuthorizeOpen:
		if h.Link != "" {
			back := "The harness takes the sign-in by itself once you signed in."
			if h.Redirect != "" {
				back = "When the browser is on this machine, the harness takes the sign-in by itself. Elsewhere, paste the address the browser ended on."
			}
			detail = append(detail, linkSteps(h.Link, back, right)...)
		}
		if len(h.Terminal) > 0 {
			if h.Link != "" {
				detail = append(detail, "")
			}
			detail = append(detail, faint.Render("The sign-in's terminal:"))
			for _, l := range h.Terminal {
				detail = append(detail, faint.Render("│ "+lipgloss.NewStyle().MaxWidth(max(right-3, 10)).Render(l)))
			}
		}
		if h.Link == "" && len(h.Terminal) == 0 {
			detail = append(detail, faint.Render("The harness is starting its sign-in."))
		}
	case events.AuthorizeFailed:
		detail = append(detail, errStyle.Render(wrap("The sign-in failed: "+h.Error, right)))
	case events.AuthorizeWaiting:
		detail = append(detail, faint.Render(wrap(h.Error, right)))
	default:
		detail = append(detail, faint.Render("Looprail is asking the harness how it signs in."))
	}
	if h.Hint != "" {
		detail = append(detail, "", faint.Render(wrap("Outside looprail: "+h.Hint, right)))
	}
	return append(detail, "")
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
