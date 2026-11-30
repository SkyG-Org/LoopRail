package render

import (
	"strings"
	"testing"
)

// The live page carries the script and the styles that answer the run,
// and the shell of its modals, and the static page carries none of them.
func TestLiveRequestsAssets(t *testing.T) {
	for _, want := range []string{"live-requests.js lets the live page answer the run", ".lrq-sheet {", "live-modal.js is the shell", ".lm-ov {"} {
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

// The live page reviews a new run before it starts: the inputs, the models
// and the limits filled in, each section edited in place and reset,
// Failover or Pin model of the configured models, a wrong value that keeps
// Start from sending, a refusal beside its field, Start unchanged, Cancel,
// and the command line, as testdata/live-confirm.js says.
func TestLiveConfirm(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-confirm.js", "390,844", "1400,1000")
}

// The live page draws a question of each kind a step's agent asks with its
// own control, its files, a file sent with the answer and the operator's
// proposal, and answers each in its kind's shape, as testdata/live-ask.js
// says.
func TestLiveAsk(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-ask.js")
}
