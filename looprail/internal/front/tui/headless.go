package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
)

// Panes is the registry each pane's file registers its pane in: the panes
// the screen draws.
func Panes() *Registry { return panes }

// Program is the screen's program over the panes of reg, with no terminal
// of its own, for a test that drives it with teatest: Viewer hands it the
// run's changes, and Draws reads a pane of the model it ended with.
func Program(reg *Registry, version string) tea.Model { return newApp(reg, version) }

// Viewer is the attach.Viewer that hands the program each change of the
// run through send, as following a run on the terminal does.
func Viewer(send func(tea.Msg)) attach.Viewer { return viewer{send: send} }

// Draws is what the pane name of m, a model Program made, draws in a box of
// width by height, and whether the pane is open.
func Draws(m tea.Model, name string, width, height int) (string, bool) {
	a, ok := m.(*app)
	if !ok {
		return "", false
	}
	for _, s := range a.slots {
		if s.def.Name == name && s.def.open(&a.st) {
			return s.pane.View(&a.st, width, height), true
		}
	}
	return "", false
}
