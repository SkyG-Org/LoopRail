package tui

import (
	"os"
	"sync"

	"github.com/charmbracelet/lipgloss"

	// Imported for its init, which runs before bubbletea's and keeps it
	// from querying the terminal; front/termquery says why the order holds.
	// Every binary that links bubbletea through looprail's packages links
	// this package.
	_ "github.com/SkyG-Org/Looprail/looprail/internal/front/termquery"
)

var detectOnce sync.Once

// detectBackground asks the terminal on stdout for its background, once,
// and stores the answer for lipgloss's adaptive colours, which the
// textarea of the input form draws with. front/termquery stored a dark
// background so that no other command queries the terminal; the run screen
// asks before its program takes the terminal, as bubbletea's init did.
func detectBackground() {
	detectOnce.Do(func() {
		lipgloss.SetHasDarkBackground(lipgloss.NewRenderer(os.Stdout).HasDarkBackground())
	})
}
