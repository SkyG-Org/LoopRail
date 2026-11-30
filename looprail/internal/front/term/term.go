package term

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// lineWidth is how many characters Cut keeps of a line.
const lineWidth = 160

// IsTerminal says whether f is a terminal.
func IsTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// Marks is the two-character mark of each step status.
var Marks = map[string]string{
	engine.Pending: "  ", engine.Running: "..", engine.Passed: "ok",
	engine.Failed: "!!", engine.Skipped: "--",
}

// stepLabel is a step's name with its loop, items, accepted, limited and
// failover notes, without the error of a failed step.
func stepLabel(s engine.StepState) string {
	line := s.Name
	if s.Loops > 1 {
		line += fmt.Sprintf("  loop %d", s.Loops)
	}
	if len(s.Items) > 0 {
		done := 0
		for _, it := range s.Items {
			if it.Status == engine.Passed || it.Status == engine.Skipped {
				done++
			}
		}
		line += fmt.Sprintf("  %d/%d items", done, len(s.Items))
	}
	if s.Accepted {
		line += "  accepted"
	}
	if s.Outcome == engine.Limited || s.Outcome == engine.Rejected {
		line += "  " + s.Outcome
	}
	if s.Failover != "" {
		line += "  failover " + s.Failover
	}
	return line
}

// Cut is s on one line, cut to a fixed width.
func Cut(s string) string {
	s = clean(s)
	if len(s) > lineWidth {
		return s[:lineWidth] + "..."
	}
	return s
}

// clean turns tabs and newlines into spaces and drops other control
// characters, so s stays on one line.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
