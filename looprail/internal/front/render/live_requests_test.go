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

// The live page answers a question, a checkpoint, a proceed, a sign-in
// and failed steps through the failure bar and modal, as
// testdata/live-requests.js says.
func TestLiveRequests(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-requests.js")
}

// The live page reviews a new run before it starts, in the request modal:
// the inputs, the models and the limits filled in, each section edited in
// place and reset, Failover or Pin model of the configured models, a wrong
// value that keeps Start from sending, a refusal beside its field, Start
// unchanged, Cancel, the command line, closing it with the run left
// waiting, and the inputs a run asks for in the same modal, with Cancel, as
// testdata/live-confirm.js says.
func TestLiveConfirm(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-confirm.js", "390,844", "1400,1000")
}

// The live page draws the offer to update the files before any design: a
// modal over an empty Line with each file, its counts and its diff, which
// Update and start answers, and the Line once the design comes, as
// testdata/live-migrate.js says.
func TestLiveMigrate(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-migrate.js", "390,844", "1400,1000")
}

// The offer with a step left by hand lists the place and its guide step
// and offers to stop, Cancel posts update false, and a run that ends there
// with no design says it ended and why, as testdata/live-migrate-end.js
// says.
func TestLiveMigrateEnd(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-migrate-end.js")
}

// A page opened after the run ended at the offer, which the snapshot holds
// only as the run's view of it, says the run ended and why: that the run
// was cancelled, or what the update wrote and the places left by hand, as
// testdata/live-migrate-reload.js says.
func TestLiveMigrateReload(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "ship.toml", "live-migrate-reload.js")
	for _, chose := range []string{"cancel", "update"} {
		t.Run(chose, func(t *testing.T) {
			t.Parallel()
			browse(t, "1440,1000", "file://"+file+"?chose="+chose)
		})
	}
}

// The live page draws a question of each kind a step's agent asks with its
// own control, its files, a file sent with the answer and the operator's
// proposal, and answers each in its kind's shape, as testdata/live-ask.js
// says.
func TestLiveAsk(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-ask.js")
}

// The live page draws a human step's typed question as it does an agent's,
// worded for the step, with its options under their groups' headings and
// the selected ones picked, and with no Let the agent decide and no Add
// files, as testdata/live-ask-human.js says.
func TestLiveAskHuman(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-ask-human.js")
}
