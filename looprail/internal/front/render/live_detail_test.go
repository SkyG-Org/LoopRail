package render

import (
	"strings"
	"testing"
)

// The live page carries live-detail.js and live-detail.css, and the
// static pages do not.
func TestLiveDetailAssets(t *testing.T) {
	page, static := livePage(t), filePage(t)
	for _, want := range []string{"live-detail.js shows what each step", "What each step does in the run, from live-detail.js"} {
		if !strings.Contains(page, want) {
			t.Errorf("the live page has no %q", want)
		}
		if strings.Contains(static, want) {
			t.Errorf("the static page has %q", want)
		}
	}
}

// What each step does shows on its card, in its own view and under its
// open stop of the Line view.
func TestLiveDetail(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-detail.js")
}

// Each item of a for_each step shows with its own state and lines.
func TestLiveDetailItems(t *testing.T) {
	browserTest(t)
	liveScenario(t, "fanout.toml", "live-detail.js")
}
