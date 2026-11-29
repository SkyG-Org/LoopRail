package render

import (
	"strings"
	"testing"
)

// The live page carries the modal shell, its script and its styles, and a
// page looprail render wrote carries neither.
func TestLiveModalAssets(t *testing.T) {
	for _, want := range []string{"live-modal.js is the shared shell of the live page's modals", "window.looprailModal = {", ".lm-ov {"} {
		if !strings.Contains(livePage(t), want) {
			t.Errorf("the live page has no %s", want)
		}
		if strings.Contains(filePage(t), want) {
			t.Errorf("the static page has %s", want)
		}
	}
}

// A modal made on the shell opens and closes as the live page's modals do:
// the page behind is inert and does not scroll, focus moves in, stays in
// and goes back, Esc and the scrim close it, a second modal waits for the
// first, the toast shows, and the sheet fits a phone and a desktop, as
// testdata/live-modal.js says.
func TestLiveModal(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-modal.js")
}
