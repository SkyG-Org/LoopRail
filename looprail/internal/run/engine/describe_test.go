package engine

import (
	"strings"
	"testing"
)

// A step's input and output keep summaryWidth characters on one line, and
// a longer one ends in an ellipsis.
func TestASummaryLineIsOneLineCutToItsWidth(t *testing.T) {
	long := "é\n\t" + strings.Repeat("é", 2*summaryWidth)
	if got, want := summaryLine(long), "é "+strings.Repeat("é", summaryWidth-2)+"…"; got != want {
		t.Errorf("summaryLine = %q, want %q", got, want)
	}
	if got := summaryLine("  short\n line "); got != "short line" {
		t.Errorf("summaryLine = %q, want %q", got, "short line")
	}
}
