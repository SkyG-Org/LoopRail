// Package termquery stops bubbletea from querying the terminal when a
// program starts. Bubbletea v1's package init calls
// lipgloss.HasDarkBackground, which writes ESC ]11;? and ESC [6n to a
// terminal on stdout and waits for the answers, up to termenv's OSCTimeout
// on a terminal that never answers. Every command of a binary that links
// bubbletea paid for it, looprail version as much as the run screen.
//
// This package's init stores a background first, so that call answers from
// it and writes nothing. The order holds by the Go spec: of the packages
// whose imports are all initialised, the first by import path is
// initialised next. This package imports only lipgloss, as bubbletea does
// among others, so it is ready no later than bubbletea, and its path,
// github.com/SkyG-Org/..., sorts before github.com/charmbracelet/bubbletea
// ('S' before 'c'). Import it for its side effect where bubbletea is
// imported: front/tui does.
package termquery

import "github.com/charmbracelet/lipgloss"

func init() {
	// Dark is what lipgloss and termenv assume when they cannot tell.
	lipgloss.SetHasDarkBackground(true)
}
