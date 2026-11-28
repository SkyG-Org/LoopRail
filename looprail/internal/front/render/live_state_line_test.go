package render

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The Line view shows what each step does with the run's state: chips on
// each stop, pips on the small nodes of the item rows, Its state buttons,
// and the trace of one entry with its bar, as testdata/live-state-line.js
// checks on a run of testdata/looprails/state.toml that
// testdata/live-state-run.js sets.
func TestLiveStateOnTheLine(t *testing.T) {
	browserTest(t)
	liveScenarioWith(t, "state.toml", "live-state-run.js", "live-state-line.js")
}

// A looprail that declares no state, and runs looprails that declare
// none, shows no chip, pip, button or bar on its Line.
func TestLiveStateOnTheLineOfALooprailWithNone(t *testing.T) {
	browserTest(t)
	liveScenarioWith(t, "rows.toml", "live-state-line.js")
}

// Every rule of live-state-line.css names one of the pieces
// live-state-line.js draws, so a page whose run keeps no state shows none
// of its styles.
func TestLiveStateLineStylesOnlyItsPieces(t *testing.T) {
	css, err := os.ReadFile("assets/css/live-state-line.css")
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(css), "")
	rules := regexp.MustCompile(`([^{}]+)\{[^{}]*\}`).FindAllStringSubmatch(text, -1)
	if len(rules) == 0 {
		t.Fatal("live-state-line.css holds no rule")
	}
	for _, r := range rules {
		for sel := range strings.SplitSeq(r[1], ",") {
			if sel = strings.TrimSpace(sel); !strings.Contains(sel, ".lsl-") {
				t.Errorf("live-state-line.css styles %q, which is none of its pieces", sel)
			}
		}
	}
}
