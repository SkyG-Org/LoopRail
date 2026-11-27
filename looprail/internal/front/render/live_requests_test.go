package render

import (
	"strings"
	"testing"
)

// The live page carries the script and the styles that answer the run,
// and the static page carries neither.
func TestLiveRequestsAssets(t *testing.T) {
	for _, want := range []string{"live-requests.js lets the live page answer the run", ".lrq-ov {"} {
		if !strings.Contains(livePage(t), want) {
			t.Errorf("the live page has no %s", want)
		}
		if strings.Contains(filePage(t), want) {
			t.Errorf("the static page has %s", want)
		}
	}
}

// The live page answers the inputs form, a question, a checkpoint, a
// proceed and failed steps through the failure bar and modal, as
// testdata/live-requests.js says.
func TestLiveRequests(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-requests.js")
}
