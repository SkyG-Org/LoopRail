package tui

import (
	"io"
	"os"

	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"

	// Imported for its init, which runs before bubbletea's and keeps it
	// from querying the terminal; front/termquery says why the order holds.
	// Every binary that links bubbletea through looprail's packages links
	// this package.
	_ "github.com/SkyG-Org/Looprail/looprail/internal/front/termquery"
)

// detectBackground asks the terminal out for its background and stores the
// answer for lipgloss's adaptive colours. The textarea of the input form
// draws with them: its cursor line and blurred text differ on a light
// background. front/termquery stored a dark background, so that no command
// that draws no screen queries the terminal; Follow and Run ask here,
// before their program takes out. An out that is no terminal is not asked,
// and the stored background stays. On a terminal that never answers this
// waits for termenv's OSCTimeout, as bubbletea's init did.
func detectBackground(out io.Writer) {
	f, ok := out.(*os.File)
	if !ok || !term.IsTerminal(f) {
		return
	}
	lipgloss.SetHasDarkBackground(lipgloss.NewRenderer(f).HasDarkBackground())
}
