package model

import (
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// ChangesText is what the run's agents changed and read, as an event
// carries it, on one line, so every front says it the same way: "+12 -3, 2
// files edited, 4 files read", or "-" for nothing.
func ChangesText(c *events.Changes) string {
	if c == nil || *c == (events.Changes{}) {
		return "-"
	}
	edited := ""
	if c.FilesEdited > 0 {
		edited = plural(c.FilesEdited, "file edited", "files edited") + ", "
	}
	return "+" + strconv.Itoa(c.Added) + " -" + strconv.Itoa(c.Removed) + ", " + edited + plural(c.FilesRead, "file read", "files read")
}
