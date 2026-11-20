package render

import (
	"strings"
	"testing"
)

// The live V2 page carries live-detail.js and live-detail.css, and the
// static pages do not.
func TestV2LiveDetailAssets(t *testing.T) {
	page, static := v2Live(t), v2File(t)
	for _, want := range []string{"live-detail.js shows what each step", "What each step does in the run, from live-detail.js"} {
		if !strings.Contains(page, want) {
			t.Errorf("the live V2 page has no %q", want)
		}
		if strings.Contains(static, want) {
			t.Errorf("the static V2 page has %q", want)
		}
	}
}

// What each step does shows on its card, beside the graph, in its own view
// and under its open stop of the Line view.
func TestV2LiveDetail(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-detail.js")
}

// Each item of a for_each step shows with its own state and lines.
func TestV2LiveDetailItems(t *testing.T) {
	liveScenario(t, "fanout.toml", "v2-live-detail.js")
}
