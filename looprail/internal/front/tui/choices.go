package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// choice is one answer of a choice list. A text choice opens a line to
// type on first, which Enter sends with it; prompt says what the line is
// for. star marks the operator's recommendation. A secret choice's line
// shows stars for what is typed, and is cleared once it is sent.
type choice struct {
	label  string
	text   bool
	secret bool
	prompt string
	star   bool
	// fill is the text a text choice's line starts with.
	fill string
}

// choiceList is the one widget of every answer that is not a form: a
// vertical list of choices, moved with Up and Down, confirmed with Enter,
// or picked with its number.
type choiceList struct {
	choices []choice
	at      int
	typing  bool
	input   textinput.Model
	// said is why Enter on an empty line sent nothing, and moved that the
	// person moved the cursor.
	said  string
	moved bool
}

func newChoiceList(choices []choice) *choiceList {
	in := textinput.New()
	in.Prompt = "> "
	in.Cursor.SetMode(cursor.CursorStatic)
	return &choiceList{choices: choices, input: in}
}

// revise takes the choices of a revised request. A person who moved keeps
// the cursor on the choice of the same label, and the line typed for it,
// so a choice that comes first, as the operator's recommendation does,
// never moves what Enter sends; one who did not move is on the new first.
func (l *choiceList) revise(choices []choice) {
	if l.sameChoices(choices) {
		l.choices = choices
		return
	}
	was := l.choices[l.at]
	l.choices = choices
	if !l.moved && !l.typing {
		l.at = 0
		return
	}
	for i, c := range choices {
		if c.label == was.label && c.text == was.text {
			l.at = i
			return
		}
	}
	l.at, l.moved, l.typing, l.said = 0, false, false, ""
	if was.secret {
		l.input.Reset()
	}
	l.input.Blur()
}

// sameChoices says the list offers choices.
func (l *choiceList) sameChoices(choices []choice) bool {
	if len(l.choices) != len(choices) {
		return false
	}
	for i, c := range choices {
		if l.choices[i].label != c.label || l.choices[i].text != c.text {
			return false
		}
	}
	return true
}

// listMove is what a key did to a choice list: picked the choice pick, with
// the text typed for a text choice, or asked to leave it. pick is -1 when
// nothing was picked.
type listMove struct {
	pick int
	text string
	back bool
}

var nothing = listMove{pick: -1}

// key takes k: while a line is typed, Enter sends it and Esc goes back to
// the choices; otherwise the arrows, j and k move, Enter confirms, a
// number picks and Esc leaves the list.
func (l *choiceList) key(k tea.KeyMsg) (listMove, tea.Cmd) {
	if l.typing {
		switch k.Type {
		case tea.KeyEsc:
			l.typing, l.said = false, ""
			if l.choices[l.at].secret {
				l.input.Reset()
			}
			l.input.Blur()
			return nothing, nil
		case tea.KeyEnter:
			text := strings.TrimSpace(l.input.Value())
			if text == "" {
				l.said = "Type something first, or Esc to go back to the choices."
				return nothing, nil
			}
			if l.choices[l.at].secret {
				text = l.input.Value()
				l.input.Reset()
			}
			l.typing, l.said = false, ""
			l.input.Blur()
			return listMove{pick: l.at, text: text}, nil
		}
		var cmd tea.Cmd
		l.input, cmd = l.input.Update(k)
		return nothing, cmd
	}
	switch s := k.String(); s {
	case "esc":
		return listMove{pick: -1, back: true}, nil
	case "up", "k", "shift+tab":
		l.at, l.moved = max(l.at-1, 0), true
	case "down", "j", "tab":
		l.at, l.moved = min(l.at+1, len(l.choices)-1), true
	case "enter":
		return l.confirm()
	default:
		if n, err := strconv.Atoi(s); err == nil && n >= 1 && n <= min(len(l.choices), 9) {
			l.at = n - 1
			return l.confirm()
		}
	}
	return nothing, nil
}

func (l *choiceList) confirm() (listMove, tea.Cmd) {
	if l.at < 0 || l.at >= len(l.choices) {
		return nothing, nil
	}
	if l.choices[l.at].text {
		l.typing, l.said = true, ""
		l.input.Reset()
		l.input.EchoMode = textinput.EchoNormal
		if l.choices[l.at].secret {
			l.input.EchoMode = textinput.EchoPassword
		}
		l.input.SetValue(l.choices[l.at].fill)
		return nothing, l.input.Focus()
	}
	return listMove{pick: l.at}, nil
}

var (
	choiceOn   = lipgloss.NewStyle().Reverse(true).Bold(true)
	choiceMark = lipgloss.NewStyle().Foreground(commandColor).Bold(true)
)

// view draws the list in width, the selected choice marked while focused
// says the list has the keys, and the line being typed under its choice.
func (l *choiceList) view(width int, focused bool) []string {
	var out []string
	for i, c := range l.choices {
		label := c.label
		if c.star {
			label = starStyle.Render("★") + " " + label
		}
		n := "   "
		if i < 9 {
			n = strconv.Itoa(i+1) + "  "
		}
		row := "  " + n + label
		if i == l.at && focused {
			row = choiceMark.Render("▸") + " " + choiceOn.Render(n+label)
		}
		out = append(out, lipgloss.NewStyle().MaxWidth(width).Render(row))
		if i != l.at || !l.typing {
			continue
		}
		if c.prompt != "" {
			out = append(out, strings.Split(wrap(faint.Render(c.prompt), max(width-5, 10)), "\n")...)
		}
		in := l.input
		in.Width = max(width-8, 10)
		out = append(out, "     "+in.View())
	}
	if l.said != "" {
		out = append(out, errStyle.Render(l.said))
	}
	return out
}

// dialog is a question of the screen itself, as the kill confirm: the
// same list, drawn in the box the run's requests are drawn in. Esc picks
// the first choice, which is the one that changes nothing.
type dialog struct {
	title, body string
	list        *choiceList
	pick        func(a *app, i int, text string) tea.Cmd
}

func killDialog() *dialog {
	return &dialog{
		title: "Kill the run?",
		body:  "Its running steps end at once, with no grace. The run keeps its checkpoint, so you can continue it later.",
		list:  newChoiceList([]choice{{label: "Cancel"}, {label: "Kill the run now"}}),
		pick: func(a *app, i int, _ string) tea.Cmd {
			if c := a.controls(); i == 1 && c != nil {
				c.send(&a.st, controlKill)
			}
			return nil
		},
	}
}

func leaveDialog() *dialog {
	return &dialog{
		title: "Leave this screen?",
		body:  "The run is still going.",
		list: newChoiceList([]choice{
			{label: "Stay here"},
			{label: "Leave; the run keeps going in the background"},
			{label: "Leave and kill the run, keeping its checkpoint"},
		}),
		pick: func(a *app, i int, _ string) tea.Cmd {
			if i == 0 {
				return nil
			}
			a.left, a.keep = true, i == 1
			return tea.Quit
		},
	}
}

// signalDialog confirms a release of the step, or item, w waits on, or
// with fail a failure, sent with a line typed or with none.
func signalDialog(w *runmodel.Wait, fail bool) *dialog {
	place := attach.SignalPlace(w.Step, w.Item)
	d := &dialog{
		title: "Release step " + place + "?",
		body:  "It passes, as if what it waits for had come: " + w.Description,
		list:  newChoiceList([]choice{{label: "Cancel"}, {label: "Release it now"}}),
	}
	if fail {
		d.title, d.body = "Fail step "+place+"?", "It fails, with your message as its reason."
		d.list = newChoiceList([]choice{{label: "Cancel"}, {label: "Fail it with no message"},
			{label: "Fail it with a message", text: true, prompt: "One line: why the step fails."}})
	}
	d.pick = func(a *app, i int, text string) tea.Cmd {
		p := paneOf[*detailPane](a, "detail")
		if i == 0 || p == nil || a.st.Reader == nil {
			return nil
		}
		return p.signal(&a.st, w, fail, text)
	}
	return d
}

func (d *dialog) view(width int) []string {
	lines := []string{askStyle.Render(d.title)}
	if d.body != "" {
		lines = append(lines, strings.Split(wrap(d.body, width), "\n")...)
	}
	return append(append(lines, ""), d.list.view(width, true)...)
}

// countWord is n of what waits, as the header badge says it.
func countWord(n int) string {
	if n == 1 {
		return "● 1 needs you"
	}
	return fmt.Sprintf("● %d need you", n)
}
