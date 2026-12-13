package engine

import (
	"strings"
	"testing"
)

// A step's input and output keep summaryWidth characters on one line, and
// a longer one ends in the ASCII "..." that --std carries.
func TestASummaryLineIsOneLineCutToItsWidth(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"multi-byte at the cut", "é\n\t" + strings.Repeat("é", 2*summaryWidth), "é " + strings.Repeat("é", summaryWidth-2) + "..."},
		{"one over the width", strings.Repeat("a", summaryWidth+1), strings.Repeat("a", summaryWidth) + "..."},
		{"at the width", strings.Repeat("a", summaryWidth), strings.Repeat("a", summaryWidth)},
		{"short", "  short\n line ", "short line"},
	} {
		if got := summaryLine(tc.in); got != tc.want {
			t.Errorf("%s: summaryLine = %q, want %q", tc.name, got, tc.want)
		}
	}
}
