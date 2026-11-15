package tui

import (
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type (
	stateMsg  snapshot
	tickMsg   time.Time
	promptMsg struct {
		text  string
		reply chan<- string
	}
)

// model is the screen on a terminal: the step list, what goes under it, and
// the prompt with the line being typed, which a repaint keeps.
type model struct {
	s             snapshot
	color         bool
	width, height int
	prompt        string
	reply         chan<- string
	input         textinput.Model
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
		m.prompt, m.reply = msg.text, msg.reply
		m.input.Reset()
		return m, nil
	case tea.KeyMsg:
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

func (m model) View() string {
	top, bottom := m.s.frame(m.width, m.color)
	if m.reply != nil {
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
	paint := painter(m.color)
	lines := strings.Split(strings.TrimRight(m.prompt, " "), "\n")
	label := lines[len(lines)-1]
	out := []string{""}
	for _, l := range lines[:len(lines)-1] {
		for _, w := range wrap(l, m.width) {
			if !strings.Contains(w, "\x1b") {
				w = paint(yellow+bold, w)
			}
			out = append(out, w)
		}
	}
	in := m.input
	in.Prompt = label + " "
	if m.width > 0 && len([]rune(label)) > m.width/2 {
		out = append(out, wrap(label, m.width)...)
		in.Prompt = "> "
	}
	return append(out, in.View())
}
