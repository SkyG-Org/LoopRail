package render

import (
	"strings"
	"testing"
)

// The live page carries the script and the styles that answer the run,
// and the static page carries neither.
func TestLiveRequestsAssets(t *testing.T) {
	for _, want := range []string{"live-requests.js lets the live page answer the run", ".lrq-sheet {"} {
		if !strings.Contains(livePage(t), want) {
			t.Errorf("the live page has no %s", want)
		}
		if strings.Contains(filePage(t), want) {
			t.Errorf("the static page has %s", want)
		}
	}
}

// The live page shows each open request as a slim row and opens it in a
// modal: the inputs the run needs, a question, a checkpoint, a proceed and
// the operator's queue, each posting its answer, one request after the other
// and one that waits for a modal to close, a request answered elsewhere
// read-only, and failed steps through the failure bar and modal, as
// testdata/live-requests.js says.
func TestLiveRequests(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-requests.js")
}

// The live page reviews a new run before it starts, in a modal: the inputs,
// the models and the limits filled in, each section edited in place and
// reset, Failover or Pin model of the configured models, a wrong value that
// keeps Start from sending, a refusal beside its field, Start unchanged,
// Cancel, the command line, edits kept over a close, and the inputs request
// in the same modal with only its Inputs, as testdata/live-confirm.js says.
func TestLiveConfirm(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-confirm.js", "390,844", "1400,1000")
}
