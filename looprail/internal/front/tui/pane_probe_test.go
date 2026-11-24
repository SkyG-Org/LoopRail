package tui

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// probes holds a pane that registers from this file alone, as a pane of
// its own does: the program draws it, focuses it and routes its keys with
// no edit of its own. It is the detail pane until that pane is built,
// side by side with the steps it opens for.
var probes = NewRegistry(PaneNames...)

var probeKey = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "count"))

func init() {
	probes.Register(PaneDef{Name: "detail", Place: PlaceSide, Keys: []key.Binding{probeKey},
		Opens: func(st *State) bool { return st.Opened != "" },
		New:   func() Pane { return &probePane{} }})
}

type probePane struct{ pressed int }

func (p *probePane) Update(msg tea.Msg, _ *State) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok && key.Matches(k, probeKey) {
		p.pressed++
	}
	return nil
}

func (p *probePane) View(st *State, _, _ int) string {
	return "probe of " + st.Opened + " pressed " + string(rune('0'+p.pressed))
}
