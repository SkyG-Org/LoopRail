package tui

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// The controls pane is the page's pause, resume and kill: p pauses a
// running run and resumes a paused one, and K kills it after a confirm. It
// is open only while the run takes controls, so the keys do nothing, and
// the help does not list them, on a run that ended or one replayed
// read-only. A refusal shows on its line.
var controlKeys = struct {
	Toggle, Kill, Confirm key.Binding
}{
	Toggle:  key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "pause or resume the run")),
	Kill:    key.NewBinding(key.WithKeys("K"), key.WithHelp("K", "kill the run")),
	Confirm: key.NewBinding(key.WithKeys("y")),
}

// killConfirm is what the confirm says, as the page's does.
const killConfirm = "Kill the run? Its running steps end at once, with no grace. The run keeps its checkpoint, so you can continue it later. Press y to kill, any other key to cancel."

func init() {
	panes.Register(PaneDef{Name: "controls", Place: PlaceHeader, Order: 10,
		Always: []key.Binding{controlKeys.Toggle, controlKeys.Kill},
		Opens:  controlsAvailable,
		New:    func() Pane { return &controlsPane{} }})
}

// controlsAvailable says the model offers the controls: the run takes them,
// it has not ended, a runner still runs it and a reply can be appended.
func controlsAvailable(st *State) bool {
	return st.Run.Controls && st.Run.Exit == nil && !st.Over && st.Reply != nil
}

type controlsPane struct {
	// confirming is set while the kill waits for its confirm.
	confirming bool
	// sent counts the replies this pane appended, and last is the id of the
	// latest. failed is why appending it failed.
	sent   int
	last   string
	failed string
}

func (p *controlsPane) Update(msg tea.Msg, st *State) tea.Cmd {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	if p.confirming {
		p.confirming = false
		st.Release()
		if key.Matches(k, controlKeys.Confirm) {
			p.send(st, events.ControlKill)
		}
		return nil
	}
	switch {
	case key.Matches(k, controlKeys.Toggle):
		action := events.ControlPause
		if st.Run.Pause != "" {
			action = events.ControlResume
		}
		p.send(st, action)
	case key.Matches(k, controlKeys.Kill):
		p.confirming = true
		st.Grab("controls")
	}
	return nil
}

// send appends the control reply for action. The run answers a refusal with
// an error event that names the reply.
func (p *controlsPane) send(st *State, action string) {
	p.sent++
	p.last = fmt.Sprintf("tui%d-%d", os.Getpid(), p.sent)
	p.failed = ""
	reply, err := json.Marshal(events.ControlReply{ReplyMeta: events.ReplyMeta{ID: p.last}, Control: action})
	if err == nil {
		err = st.Reply(reply)
	}
	if err != nil {
		p.failed = "could not send the " + action + ": " + err.Error()
	}
}

var (
	refusedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	confirmStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
)

func (p *controlsPane) View(st *State, _, _ int) string {
	if p.confirming {
		return confirmStyle.Render(killConfirm)
	}
	if p.failed != "" {
		return refusedStyle.Render(p.failed)
	}
	if why := p.refusal(st); why != "" {
		return refusedStyle.Render(why)
	}
	toggle := "p pause"
	if st.Run.Pause != "" {
		toggle = "p resume"
	}
	return faint.Render("run controls: " + toggle + " · K kill")
}

// refusal is why the run refused the latest reply, empty when it did not.
func (p *controlsPane) refusal(st *State) string {
	if p.last == "" {
		return ""
	}
	for _, e := range st.Run.Errors {
		if e.Reply != p.last {
			continue
		}
		if e.Message != "" {
			return e.Error + ": " + e.Message
		}
		return e.Error
	}
	return ""
}
