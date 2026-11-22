package render

import (
	"strings"
	"testing"
)

const aheadNote = "a rejection goes on to this step, and the run then returns to the gate"

// A gate whose on_fail names a later step: the classic graph draws its
// edge on to that step with its max_loops, both designs say a rejection
// goes on to it, and the V2 Line reads where it goes. v2-returns.js checks
// the Line draws it.
func TestPagesShowAGateThatSendsItsRejectionAhead(t *testing.T) {
	classic, err := HTML(loadFixture(t, "ahead.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<path class="e fail" data-from="step-review" data-to="step-push-fix"`, `>on_fail x2<`, aheadNote} {
		if !strings.Contains(string(classic), want) {
			t.Errorf("the classic page has no %s", want)
		}
	}
	if n := strings.Count(string(classic), `<path class="e fail"`); n != 1 {
		t.Errorf("the classic page draws %d on_fail edges, want 1", n)
	}
	v2, err := V2.HTML(loadFixture(t, "ahead.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-name="review" data-kind="agent-gate"`, `data-fail="step-push-fix" data-fail-label="on_fail x2"`, aheadNote} {
		if !strings.Contains(string(v2), want) {
			t.Errorf("the V2 page has no %s", want)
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
