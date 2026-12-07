package tui

import (
	"io"
	"os"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

// The colours of the screen. Each is the output package's (ui), by what it
// marks, so the screen, looprail runs status and looprail doctor agree on
// what green, red and yellow mean.
var (
	// goodColor is ok: a step or a run that passed, a line a diff adds.
	goodColor = ui.Good.Lipgloss()
	// badColor is an error or a failure.
	badColor = ui.Bad.Lipgloss()
	// warnColor is what waits on a person: a request, a notice, a hit.
	warnColor = ui.Warn.Lipgloss()
	// commandColor is what a person can type or pick, and what is going
	// on: the running step, the chosen choice, the focused box, a diff's
	// hunk.
	commandColor = ui.Command.Lipgloss()
)

// The colours of the screen the palette does not have.
var (
	// operatorColor is magenta: the mark of the operator's lines.
	operatorColor = lipgloss.Color("5")
	// borderColor is bright black: the border of a box out of focus.
	borderColor = lipgloss.Color("8")
)

// colour says whether the screen and its Markdown are drawn in colour. Run
// and Follow set it from the output package's decision before the screen
// starts.
var colour = true

// sym is the form of s the screen draws: its glyph in colour, its plain
// form without, as the output package's Out.Sym picks.
func sym(s ui.Symbol) string {
	if colour {
		return s.Glyph
	}
	return s.Plain
}

// colours is the output package's decision on whether out is drawn in
// colour, under the process's environment.
func colours(out io.Writer) bool {
	return ui.Decide(feature.Terminal(out), os.Getenv).Color
}

// decideColour has the output package decide whether out is drawn in
// colour, under the process's environment, and has lipgloss draw by it.
func decideColour(out io.Writer) {
	colour = colours(out)
	switch {
	case !colour:
		lipgloss.SetColorProfile(termenv.Ascii)
	case lipgloss.ColorProfile() == termenv.Ascii:
		lipgloss.SetColorProfile(termenv.ANSI)
	}
}
