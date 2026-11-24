package render

import (
	"strings"
	"testing"
)

const aheadNote = "a rejection goes on to this step, and the run then returns to the gate"

func TestPagesShowAGateThatSendsItsRejectionAhead(t *testing.T) {
	page, err := HTML(loadFixture(t, "ahead.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-name="review" data-kind="agent-gate"`, `data-fail="step-push-fix" data-fail-label="on_fail x2"`, aheadNote} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the page has no %s", want)
		}
	}
	ship, err := HTML(loadFixture(t, "ship.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ship), aheadNote) {
		t.Error("ship.toml's gates send the run back, but its page says a rejection goes on")
	}
}
