package term

import (
	"fmt"
	"os"
	"strings"
	"unicode"

	xterm "golang.org/x/term"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// lineWidth is how many characters Cut keeps of a line, before its ellipsis.
const lineWidth = 160

// IsTerminal says whether f is a terminal: whether it has a terminal's
// settings. A character device that is no terminal, as /dev/null, is not
// one.
func IsTerminal(f *os.File) bool {
	return xterm.IsTerminal(int(f.Fd()))
}

// Marks is the two-character mark of each step status, a passed step's the
// plain form of the output package's Pass.
var Marks = map[string]string{
	model.Pending: "  ", model.Running: "..", model.Passed: ui.Pass.Plain,
	model.Failed: "!!", model.Skipped: "--", model.Waiting: "~~",
}

// stepLabel is a step's name with its loop, items, accepted, limited and
// failover notes, without the error of a failed step.
func stepLabel(s *model.Step) string {
	line := s.Name
	if s.Loops > 1 {
		line += fmt.Sprintf("  loop %d", s.Loops)
	}
	if len(s.Items) > 0 {
		done := 0
		for _, it := range s.Items {
			if it.Status == model.Passed || it.Status == model.Skipped {
				done++
			}
		}
		line += fmt.Sprintf("  %d/%d items", done, len(s.Items))
	}
	if s.Accepted != nil && *s.Accepted {
		line += "  accepted"
	}
	if s.Outcome == model.OutcomeLimited || s.Outcome == model.OutcomeRejected {
		line += "  " + s.Outcome
	}
	if s.Failover != "" {
		line += "  failover " + s.Failover
	}
	return line
}

// Cut is s on one line, cut to lineWidth characters and an ellipsis.
func Cut(s string) string {
	return text.ClipHard(Clean(s), lineWidth+1)
}

// CleanLines is text with each of its lines cleaned as Clean cleans s: it
// keeps its newlines and draws no escape.
func CleanLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = Clean(l)
	}
	return strings.Join(lines, "\n")
}

// Clean turns tabs and newlines into spaces and drops other control
// characters, the escape among them, so text an agent wrote stays on one
// line and cannot move the cursor or repaint the terminal.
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
