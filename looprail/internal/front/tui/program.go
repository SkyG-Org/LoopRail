package tui

import (
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

type (
	stateMsg snapshot
	tickMsg  time.Time
	// promptMsg opens the prompt text, whose line typed goes to reply. A
	// promptMsg with the reply already open revises its text and keeps what
	// is being typed. edit is the fix step's command or brief to edit, when
	// the prompt offers one.
	promptMsg struct {
		text  string
		edit  string
		reply chan<- string
	}
	// operatorMsg gives the screen the run's operator: ask puts a question
	// to it.
	operatorMsg struct{ ask func(string) }
)

// model is the screen on a terminal: the step list, what goes under it, and
// the prompt with the line being typed, which a repaint keeps.
type model struct {
	s             snapshot
	color         bool
	width, height int
	prompt        string
	edit          string
	reply         chan<- string
	input         textinput.Model
	// askOperator puts a question to the operator, nil with none.
	// questioning is set while the input holds such a question.
	askOperator func(string)
	questioning bool
}

func newModel(color bool) model {
	in := textinput.New()
	in.Prompt = "> "
	in.Focus()
	return model{color: color, input: in}
}

func (m model) Init() tea.Cmd { return tea.Batch(textinput.Blink, tick()) }

// tick repaints once a second, so a running step's elapsed time moves.
func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case stateMsg:
		m.s = snapshot(msg)
		return m, nil
	case tickMsg:
		return m, tick()
	case promptMsg:
		revised := msg.reply != nil && msg.reply == m.reply
		m.prompt, m.edit, m.reply = msg.text, msg.edit, msg.reply
		if !revised && !m.questioning {
			m.input.Reset()
		}
		return m, nil
	case operatorMsg:
		m.askOperator = msg.ask
		return m, nil
	case tea.KeyMsg:
		if m.questioning {
			return m.question(msg)
		}
		switch {
		case m.askOperator != nil && msg.String() == operatorKey && m.input.Value() == "":
			m.questioning = true
			return m, nil
		case msg.Type == tea.KeyCtrlE && m.reply != nil && m.edit != "":
			m.input.SetValue(engine.ActionFix + ": " + m.edit)
			m.input.CursorEnd()
			return m, nil
		}
		switch msg.Type {
		case tea.KeyCtrlC:
			// The run's context ends on SIGINT, as it does without the screen.
			syscall.Kill(syscall.Getpid(), syscall.SIGINT)
			return m, nil
		case tea.KeyEnter:
			// A line typed while no prompt is open is dropped, so a stray
			// Enter never answers a later question.
			if m.reply != nil {
				m.reply <- strings.TrimSpace(m.input.Value())
				m.prompt, m.reply = "", nil
			}
			m.input.Reset()
			return m, nil
		}
		if m.reply == nil {
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// question handles a key while the input holds a question to the operator:
// Enter puts it, Esc goes back to the prompt.
func (m model) question(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		syscall.Kill(syscall.Getpid(), syscall.SIGINT)
		return m, nil
	case tea.KeyEnter:
		if q := strings.TrimSpace(m.input.Value()); q != "" {
			// The TUI repaints through Send, which waits on this loop.
			go m.askOperator(q)
		}
		fallthrough
	case tea.KeyEsc:
		m.questioning = false
		m.input.Reset()
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m model) View() string {
	top, bottom := m.s.frame(m.width, m.color)
	switch {
	case m.questioning:
		if m.reply != nil {
			lines := m.askLines()
			bottom = append(bottom, lines[:len(lines)-1]...)
		}
		in := m.input
		in.Prompt = operatorPrompt + "(Esc to go back) "
		bottom = append(bottom, "", in.View())
	case m.reply != nil:
		bottom = append(bottom, m.askLines()...)
	}
	if room := m.height - 1 - len(bottom); m.height > 0 && len(top) > room {
		top = top[:min(len(top), max(room, 3))]
	}
	return strings.Join(append(top, bottom...), "\n")
}

// askLines is the prompt's question, wrapped to the window, and the input
// line. The prompt's last line labels the input; a long one goes above it.
func (m model) askLines() []string {
	paint := term.Painter(m.color)
	lines := strings.Split(strings.TrimRight(m.prompt, " "), "\n")
	label := lines[len(lines)-1]
	out := []string{""}
	for _, l := range lines[:len(lines)-1] {
		for _, w := range term.Wrap(l, m.width) {
			if !strings.Contains(w, "\x1b") {
				w = paint(yellow+bold, w)
			}
			out = append(out, w)
		}
	}
	in := m.input
	in.Prompt = label + " "
	if m.width > 0 && len([]rune(label)) > m.width/2 {
		out = append(out, term.Wrap(label, m.width)...)
		in.Prompt = "> "
	}
	return append(out, in.View())
}
