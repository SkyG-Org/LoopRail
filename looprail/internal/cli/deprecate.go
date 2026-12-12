package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
)

// deprecationTerminal says whether w reaches a person, the only place the
// hint is printed; a test replaces it.
var deprecationTerminal = installTerminal

// deprecation is an old name a call used: the name, the command that
// replaces it, the date it works until, empty when the table gives none,
// and whether it was removed.
type deprecation struct {
	old, now, until string
	removed         bool
}

// deprecationOf is the old name the call of n used, through the alias
// typed or because n is replaced, and false for a call by the current
// name.
func deprecationOf(n *node, typed *alias) (deprecation, bool) {
	switch {
	case typed != nil:
		return deprecation{old: typed.path, now: n.path, until: typed.until, removed: typed.removed}, true
	case n.replacedBy != "":
		return deprecation{old: n.path, now: n.replacedBy, until: n.until}, true
	}
	return deprecation{}, false
}

// line says what replaced the old name, and until when it works. A removed
// name has no date: nothing expires by the clock, and the date is only what
// the hint prints.
func (d deprecation) line() string {
	s := fmt.Sprintf("looprail: %q is now %q", d.old, d.now)
	switch {
	case d.removed:
		return s
	case d.until == "":
		return s + "."
	}
	return s + "; the old name works until " + d.until + "."
}

// command is the first word of the current name, which telemetry records.
func (d deprecation) command() string {
	if w := strings.Fields(d.now); len(w) > 0 {
		return w[0]
	}
	return commandUnknown
}

// deprecationHint prints d's line before n runs, at a terminal only, at
// most once a day for each old name, and never for a quiet command. Like
// the install notice, it shows only when it could be recorded under
// ~/.looprail/, so a home it cannot write to never shows it on every
// command.
func deprecationHint(env environ, n *node, d deprecation, stderr io.Writer) {
	if n.isQuiet() || !deprecationTerminal(stderr) {
		return
	}
	home, err := env.home()
	if err != nil {
		return
	}
	key := "deprecated " + d.old
	now := time.Now()
	if install.NoticeDue(home, key, now) && install.MarkNotice(home, key, now) {
		fmt.Fprintln(stderr, d.line())
	}
}
