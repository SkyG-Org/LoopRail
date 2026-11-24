package term

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// lineWidth is how many characters Cut keeps of a line.
const lineWidth = 160

// IsTerminal says whether f is a terminal.
func IsTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// Describe says an input's type and bounds, as the form shows them.
func Describe(d spec.Decl) string {
	parts := []string{d.Type}
	if d.Type == "enum" {
		parts[0] = "one of " + strings.Join(d.Values, ", ")
	}
	bound := func(name string, v any) { parts = append(parts, fmt.Sprintf("%s %v", name, v)) }
	if d.MinLength != nil {
		bound("min_length", *d.MinLength)
	}
	if d.MaxLength != nil {
		bound("max_length", *d.MaxLength)
	}
	if d.Min != nil {
		bound("min", *d.Min)
	}
	if d.Max != nil {
		bound("max", *d.Max)
	}
	if d.Default != nil {
		bound("default", d.Default)
	}
	return strings.Join(parts, ", ")
}

// Marks is the two-character mark of each step status.
var Marks = map[string]string{
	engine.Pending: "  ", engine.Running: "..", engine.Passed: "ok",
	engine.Failed: "!!", engine.Skipped: "--",
}

// StepLine is one row of the step list: status, name, loops, and whether a
// gate accepted or a harness was limited.
func StepLine(s engine.StepState) string {
	line := fmt.Sprintf("  %-2s %-8s %s", Marks[s.Status], s.Status, StepLabel(s))
	if s.Error != "" && s.Status == engine.Failed {
		line += ": " + Cut(s.Error)
	}
	return line
}

// StepLabel is a step's name with its loop, items, accepted, limited and
// failover notes, without the error of a failed step.
func StepLabel(s engine.StepState) string {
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
	s = Clean(s)
	if len(s) > lineWidth {
		return s[:lineWidth] + "..."
	}
	return s
}

// Clean turns tabs and newlines into spaces and drops other control
// characters, so s stays on one line.
func Clean(s string) string {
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
