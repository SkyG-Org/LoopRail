package render

import (
	"strings"
	"testing"
)

// The live V2 page carries the script and the styles that answer the run,
// and the static page carries neither.
func TestV2LiveRequestsAssets(t *testing.T) {
	for _, want := range []string{"live-requests.js lets the live V2 page answer the run", ".lrq-ov {"} {
		if !strings.Contains(v2Live(t), want) {
			t.Errorf("the live V2 page has no %s", want)
		}
		if strings.Contains(v2File(t), want) {
			t.Errorf("the static V2 page has %s", want)
		}
	}
}

// The live V2 page answers the inputs form, a question, a checkpoint, a
// proceed and failed steps through the failure bar and modal, as
// testdata/v2-live-requests.js says.
func TestV2LiveRequests(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-requests.js")
}
