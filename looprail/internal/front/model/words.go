package model

import (
	"fmt"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Elapsed says how long a step ran as 1h02m, 3m07s or 12s, so every front
// says it the same way: until end, or until now while it has not ended. It
// is "-" for a step that has not started.
func Elapsed(start, end *time.Time, now time.Time) string {
	if start == nil {
		return "-"
	}
	to := now
	if end != nil {
		to = *end
	}
	d := max(to.Sub(*start), 0).Round(time.Second)
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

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
