package tui

import (
	"encoding/json"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// The controls pane is the page's pause, resume and kill: the action
// table's p pauses a running run and resumes a paused one, and K kills it
// after a confirm in the box. It is open only while the run takes
// controls, so the keys do nothing, and the footer does not list them, on
// a run that ended or one replayed read-only. Its line says what came of
// the latest control: a refusal, or why it could not be appended.
func init() {
	panes.Register(PaneDef{Name: "controls", Place: PlaceHeader, Order: 10,
		Opens: controlsAvailable,
		New:   func() Pane { return &controlsPane{} }})
}

const controlKill = events.ControlKill

// controlsAvailable says the model offers the controls: the run takes them,
// it has not ended, a runner still runs it and a reply can be appended.
func controlsAvailable(st *State) bool {
	return st.Run.Controls && st.Run.Exit == nil && !st.Over && st.Reply != nil
}

type controlsPane struct {
	// sent counts the replies this pane appended, and last is the id of the
	// latest. failed is why appending it failed.
	sent   int
	last   string
	failed string
}

func (p *controlsPane) Update(tea.Msg, *State) tea.Cmd { return nil }

// toggle pauses a running run and resumes a paused one.
func (p *controlsPane) toggle(st *State) {
	action := events.ControlPause
	if st.Run.Pause != "" {
		action = events.ControlResume
	}
	p.send(st, action)
}

// send appends the control reply for action. The run answers a refusal with
// an error event that names the reply.
func (p *controlsPane) send(st *State, action string) {
	if !controlsAvailable(st) {
		return
	}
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

var refusedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))

func (p *controlsPane) View(st *State, _, _ int) string {
	if p.failed != "" {
		return refusedStyle.Render(p.failed)
	}
	if why := p.refusal(st); why != "" {
		return refusedStyle.Render(why)
	}
	return ""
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
