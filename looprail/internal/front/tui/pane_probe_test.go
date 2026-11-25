package tui

import tea "github.com/charmbracelet/bubbletea"

// probes holds panes that register from this file alone, as a pane of its
// own does: the program draws each with no edit of its own. One stands in
// for the detail pane, beside the steps it opens for, and one is a view of
// its own on the tab line.
var probes = NewRegistry(PaneNames...)

func init() {
	probes.Register(PaneDef{Name: "detail", Place: PlaceDetail,
		Opens: func(st *State) bool { return st.Opened != "" },
		New:   func() Pane { return probePane{} }})
	probes.Register(PaneDef{Name: "setup", Place: PlaceView, Order: 100, Title: "Probe",
		New: func() Pane { return probePane{view: true} }})
}

type probePane struct{ view bool }

func (probePane) Update(tea.Msg, *State) tea.Cmd { return nil }

func (p probePane) View(st *State, _, _ int) string {
	if p.view {
		return "the probe's own view"
	}
	return "probe of " + st.Opened
}
