package tui

import (
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

var (
	_ flow.OperatorObserver = (*TUI)(nil)
	_ engine.Reviser        = (*TUI)(nil)
)

const (
	// operatorKey asks the operator a question: the key on a terminal, and
	// the start of a line otherwise.
	operatorKey = "?"
	// operatorPrompt labels the line that holds a question to the operator.
	operatorPrompt = "Ask the operator: "
	// reflectKey has the operator reflect once the run ended.
	reflectKey = "r"
	// operatorMark marks text the operator wrote.
	operatorMark = "operator: "
)

// opView is what the screen shows of the run's operator: the run's title
// it set, its latest note on each step and on the run, why it failed, the
// latest question a person put to it with its answer, and how to ask it
// one.
type opView struct {
	title    string
	notes    map[string]string
	note     string
	failed   string
	exchange []string
	hint     string
}

func (v opView) clone() opView {
	v.notes = maps.Clone(v.notes)
	v.exchange = slices.Clone(v.exchange)
	return v
}

// render is the operator's lines under the step list: the question asked of
// it and its answer, and the hint.
func (v opView) render(width int, paint func(code, s string) string) []string {
	var out []string
	if len(v.exchange) > 0 {
		out = append(out, "")
		for _, l := range v.exchange {
			for _, w := range wrap(l, width) {
				out = append(out, paint(cyan, w))
			}
		}
	}
	if v.hint != "" {
		out = append(out, "", paint(dim, v.hint))
	}
	return out
}

// asking is a question Ask holds open: the question as it stands, and where
// Revise says it changed.
type asking struct {
	q       engine.Question
	changed chan struct{}
}

// Operator shows what the run's operator did: the run's title in the
// title line, a note under its step, or a line saying it failed. It makes
// the TUI a flow.OperatorObserver.
func (t *TUI) Operator(ev engine.OperatorEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch ev.Kind {
	case engine.OperatorTitle:
		t.op.title = ev.Text
	case engine.OperatorNote:
		if ev.Step == "" {
			t.op.note = ev.Text
			break
		}
		if t.op.notes == nil {
			t.op.notes = map[string]string{}
		}
		t.op.notes[ev.Step] = ev.Text
	case engine.OperatorFailed:
		t.op.failed = ev.Text
		if t.op.failed == "" {
			t.op.failed = "no reason given"
		}
	case engine.OperatorStarted:
		t.op.failed = ""
	default:
		return
	}
	if t.drawn {
		t.redraw()
	}
}

// Revise shows q in place of the open question of its step and item, as
// the operator's response revised it, keeping what is being typed. It
// makes the TUI an engine.Reviser.
func (t *TUI) Revise(q engine.Question) {
	name := q.Step
	if q.Item != nil {
		name = fmt.Sprintf("%s[%d]", q.Step, *q.Item)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	a := t.asks[name]
	if a == nil {
		return
	}
	a.q = q
	select {
	case a.changed <- struct{}{}:
	default:
	}
}

// SetOperator gives the screen the run's operator, so a person can ask it
// questions while the run goes and have it reflect once the run ended.
func (t *TUI) SetOperator(h operator.Handle) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.handle = h
	t.opCtx, t.opCancel = context.WithCancel(context.Background())
	t.op.hint = "Type " + operatorKey + " and your question to ask the operator."
	if t.prog != nil {
		t.op.hint = "Press " + operatorKey + " to ask the operator."
		t.prog.Send(operatorMsg{ask: func(question string) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.askOperator(question)
		}})
	}
	if t.drawn {
		t.redraw()
	}
}

// askOperator puts question to the operator and shows its answer when it
// comes. The run never waits for it. It is called with t.mu held.
func (t *TUI) askOperator(question string) {
	if question == "" {
		t.opShow(nil)
		return
	}
	h, ctx := t.handle, t.opCtx
	asked := "You asked the operator: " + question
	t.op.exchange = []string{asked, operatorMark + "thinking…"}
	t.opShow(t.op.exchange)
	go func() {
		answer, path, err := h.Ask(ctx, question)
		if ctx.Err() != nil {
			return
		}
		lines := []string{asked}
		if err != nil {
			lines = append(lines, operatorMark+"could not answer: "+err.Error())
		} else {
			lines = append(lines, operatorLines(answer)...)
			if path != "" {
				lines = append(lines, "  (in "+path+")")
			}
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		t.op.exchange = lines
		t.opShow(lines[1:])
	}()
}

// operatorLines is text the operator wrote, its first line marked as the
// operator's and the rest under it.
func operatorLines(text string) []string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, l := range lines {
		if i == 0 {
			lines[i] = operatorMark + l
		} else {
			lines[i] = "  " + l
		}
	}
	return lines
}

// opShow shows what changed of the operator: the screen is drawn again, or,
// when there is none, lines are printed with the prompt open under them. It
// is called with t.mu held.
func (t *TUI) opShow(lines []string) {
	switch {
	case t.prog != nil:
		t.refresh()
	case t.drawn:
		t.redraw()
	default:
		text := ""
		if len(lines) > 0 {
			text = "\n" + strings.Join(lines, "\n") + "\n"
		}
		if t.questioning {
			text += operatorPrompt
		} else {
			text += t.prompt
		}
		io.WriteString(t.out, text)
	}
}

// offerReflect offers, once the run ended, to have the operator reflect on
// it, when there is an operator and stdin is a terminal. Any key but
// reflectKey ends as before.
func (t *TUI) offerReflect() {
	t.mu.Lock()
	h, read := t.handle, t.readKey
	t.mu.Unlock()
	if h == nil || read == nil {
		return
	}
	t.say(fmt.Sprintf("\nPress %s to have the operator reflect on the run (Self-reflect), or any other key to end.\n", reflectKey))
	if key, err := read(); err != nil || key != reflectKey {
		return
	}
	t.say("The operator is reflecting on the run…\n")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	text, path, err := h.Reflect(ctx)
	if err != nil {
		t.say(fmt.Sprintf("looprail: the operator could not reflect: %v\n", err))
		return
	}
	t.say("\n" + strings.TrimRight(text, "\n") + "\n\nThe reflection is in " + path + "\n")
}

func (t *TUI) say(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	io.WriteString(t.out, text)
}

// keyModel reads one key and ends.
type keyModel struct{ key string }

func (k keyModel) Init() tea.Cmd { return nil }

func (k keyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		k.key = key.String()
		return k, tea.Quit
	}
	return k, nil
}

func (k keyModel) View() string { return "" }

// readKey reads one key from the terminal in, which it holds in raw mode
// meanwhile.
func readKey(in, out *os.File) (string, error) {
	m, err := tea.NewProgram(keyModel{}, tea.WithInput(in), tea.WithOutput(out), tea.WithoutSignalHandler()).Run()
	if err != nil {
		return "", err
	}
	return m.(keyModel).key, nil
}

// OperatorLines are the operator's response to a failure question, in its
// sections and marked as the operator's: what happened, the likely cause
// and how sure it is, the recommended answer with its text, the fix step
// with its full command or brief, the access it did not have and what would
// help. A response that found no answer says what it looked at and ruled
// out instead, and an investigation a person stopped says only that. A nil
// response has no lines.
func OperatorLines(r *engine.OperatorResponse) []string {
	if r == nil {
		return nil
	}
	var out []string
	add := func(label, text string) {
		if text = strings.TrimSpace(text); text != "" {
			out = append(out, "  "+label+": "+strings.Join(strings.Fields(clean(text)), " "))
		}
	}
	if r.Verdict == engine.VerdictStopped {
		return []string{"The operator was stopped before it answered."}
	}
	if r.Verdict == engine.VerdictGiveUp {
		out = append(out, "The operator found no answer.")
		add("What happened", r.WhatHappened)
		add("What it looked at", strings.Join(r.LookedAt, "; "))
		add("What it ruled out", strings.Join(r.RuledOut, "; "))
		add("What would help", strings.Join(r.WouldHelp, "; "))
		return out
	}
	out = append(out, "The operator's response:")
	add("What happened", r.WhatHappened)
	cause := "Likely cause"
	if r.Confidence != "" {
		cause += " (" + r.Confidence + " confidence)"
	}
	add(cause, r.LikelyCause)
	if rec := r.Recommended; rec != nil && rec.Choice != "" {
		answer := rec.Choice
		if rec.Text != "" {
			answer += ", with: " + rec.Text
		}
		add("Recommended answer", answer)
		add("Evidence", rec.Evidence)
	}
	if f := r.Fix; f != nil {
		add(fmt.Sprintf("Fix step fix-%d (%s)", f.Number, f.Kind), f.Description)
		for _, c := range f.Commands {
			out = append(out, "    $ "+c)
		}
		if brief := strings.TrimRight(f.Brief, "\n"); brief != "" {
			for _, l := range strings.Split(brief, "\n") {
				out = append(out, "    "+l)
			}
		}
	}
	add("Access it did not have", strings.Join(r.MissingAccess(), "; "))
	add("What would help", strings.Join(r.WouldHelp, "; "))
	return out
}

// markRecommended is the choices with the one the operator recommends
// marked.
func markRecommended(choices []string, r *engine.OperatorResponse) []string {
	if r == nil || r.Recommended == nil {
		return choices
	}
	out := slices.Clone(choices)
	for i, c := range out {
		if c == r.Recommended.Choice {
			out[i] = c + " (recommended)"
		}
	}
	return out
}

// fixOf is the fix step the operator proposed, nil for none.
func fixOf(r *engine.OperatorResponse) *engine.FixProposal {
	if r == nil {
		return nil
	}
	return r.Fix
}

// fixHint says how to run the fix step, or an edit of it.
func fixHint(f *engine.FixProposal, onTerminal bool) string {
	what := "a command"
	if f.Brief != "" {
		what = "a brief"
	}
	hint := "Type fix to run the operator's fix step, or fix: and " + what + " to run in its place.\n"
	if onTerminal {
		hint += "Press Ctrl+E to edit the fix step's " + strings.TrimPrefix(what, "a ") + " in the input.\n"
	}
	return hint
}

// fixText is the fix step's command or brief on one line, as the input
// holds it to be edited: its commands joined by &&.
func fixText(f *engine.FixProposal) string {
	if len(f.Commands) > 0 {
		return strings.Join(f.Commands, " && ")
	}
	return strings.Join(strings.Fields(f.Brief), " ")
}
