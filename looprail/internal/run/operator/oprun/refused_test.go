package oprun

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// refusedCalls are n calls of a kind the operator's read-only session may not
// make, each with a title of its own.
func refusedCalls(n int) []acptest.PlayCall {
	calls := make([]acptest.PlayCall, n)
	for i := range calls {
		calls[i] = acptest.PlayCall{Tool: fmt.Sprintf("Write file%d.go", i), Kind: "edit"}
	}
	return calls
}

func investigate(t *testing.T, r *fakeRun) *engine.OperatorResponse {
	t.Helper()
	o := r.start(Config{})
	ctx := context.Background()
	resp, err := o.Investigate(ctx, engine.Question{Step: "ci", Ask: "ci failed", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if err != nil {
		t.Fatal(err)
	}
	o.End(ctx, 1)
	return resp
}

// TestAnInvestigationGoesOnAfterRefusedCalls has the agent ask for one call it
// may not make, and for several under the cap, and then respond: the
// investigation answers, its turn is done, and the calls are in its turn's
// transcript and in the access it did not have.
func TestAnInvestigationGoesOnAfterRefusedCalls(t *testing.T) {
	for _, n := range []int{1, 3, 5} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			r := newFakeRun(t)
			r.play(acptest.Play{When: "## Failure: ci", Calls: append(refusedCalls(n), r.respond("It was a typo."))})
			resp := investigate(t, r)
			if resp == nil || resp.Verdict != engine.VerdictAnswer || resp.WhatHappened != "It was a typo." {
				t.Fatalf("the investigation answered %+v", resp)
			}
			if len(resp.AccessMissing) != n || resp.AccessMissing[0].What != `"Write file0.go"` || !strings.Contains(resp.AccessMissing[0].Why, "may only read") {
				t.Errorf("access it did not have: %+v", resp.AccessMissing)
			}
			var tries []operator.TurnRecord
			for _, turn := range r.turns() {
				if turn.Kind == operator.TurnInvestigation {
					tries = append(tries, turn)
				}
			}
			if len(tries) != 1 || tries[0].Outcome != operator.OutcomeDone {
				t.Fatalf("investigation turns %+v", tries)
			}
			b, err := os.ReadFile(filepath.Join(r.dir, operator.Dir, "turns", fmt.Sprint(tries[0].N), "transcript.md"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(string(b), "refused \"Write file"); got != n {
				t.Errorf("the transcript lists %d refused calls, want %d:\n%s", got, n, b)
			}
			if replaced := r.kinds(engine.OperatorReplaced); len(replaced) != 0 {
				t.Errorf("replaced %+v", replaced)
			}
		})
	}
}

// TestAnInvestigationThatKeepsAskingForRefusedCallsGivesUp has the agent ask
// for more refused calls than a turn allows: its turn ends once, with what it
// journalled before kept, as a give-up that lists the calls. Its session
// is not replaced and the turn is not tried again.
func TestAnInvestigationThatKeepsAskingForRefusedCallsGivesUp(t *testing.T) {
	r := newFakeRun(t)
	calls := append([]acptest.PlayCall{r.note("ci", "Read the log.")}, refusedCalls(8)...)
	r.play(acptest.Play{When: "## Failure: ci", Calls: calls})
	resp := investigate(t, r)
	if resp == nil || resp.Verdict != engine.VerdictGiveUp || !strings.Contains(resp.WhatHappened, "asked for 6 calls it may not make") {
		t.Fatalf("the investigation gave %+v", resp)
	}
	if len(resp.AccessMissing) < 6 || resp.AccessMissing[0].What != `"Write file0.go"` {
		t.Errorf("access it did not have: %+v", resp.AccessMissing)
	}
	var tries []operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			tries = append(tries, turn)
		}
	}
	if len(tries) != 1 || tries[0].Outcome != operator.OutcomeRanOut || !strings.Contains(tries[0].Error, `"Write file5.go"`) {
		t.Fatalf("investigation turns %+v", tries)
	}
	if kinds := journalKinds(r.journalOf(tries[0].N)); !strings.Contains(kinds, string(operator.EntryNote)) {
		t.Errorf("the turn kept %s", kinds)
	}
	gave := r.kinds(engine.OperatorGaveUp)
	if len(gave) != 1 || !strings.Contains(gave[0].Text, "it journalled note") || !strings.Contains(gave[0].Text, `"Write file0.go"`) {
		t.Errorf("give-ups %+v", gave)
	}
	if replaced := r.kinds(engine.OperatorReplaced); len(replaced) != 0 {
		t.Errorf("replaced %+v", replaced)
	}
}

// TestAnInvestigationThatRepeatsAFailingCallGivesUp has the agent make the
// same failing read 10 times in a row: its turn ends as one that ran out,
// with what it journalled before kept, as a give-up that names the call and
// its error. Its session is not replaced and the turn is not tried again.
func TestAnInvestigationThatRepeatsAFailingCallGivesUp(t *testing.T) {
	r := newFakeRun(t)
	calls := []acptest.PlayCall{r.note("ci", "Read the log.")}
	for range 12 {
		calls = append(calls, acptest.PlayCall{Tool: "Read", Kind: "read", Input: map[string]any{"file_path": "/w/ci.log"}, Fail: "File does not exist."})
	}
	r.play(acptest.Play{When: "## Failure: ci", Calls: calls})
	resp := investigate(t, r)
	const why = "the agent repeated a failing call to Read 10 times: File does not exist."
	if resp == nil || resp.Verdict != engine.VerdictGiveUp || !strings.Contains(resp.WhatHappened, why) {
		t.Fatalf("the investigation gave %+v", resp)
	}
	var tries []operator.TurnRecord
	for _, turn := range r.turns() {
		if turn.Kind == operator.TurnInvestigation {
			tries = append(tries, turn)
		}
	}
	if len(tries) != 1 || tries[0].Outcome != operator.OutcomeRanOut || !strings.Contains(tries[0].Error, why) {
		t.Fatalf("investigation turns %+v", tries)
	}
	if kinds := journalKinds(r.journalOf(tries[0].N)); !strings.Contains(kinds, string(operator.EntryNote)) {
		t.Errorf("the turn kept %s", kinds)
	}
	if replaced := r.kinds(engine.OperatorReplaced); len(replaced) != 0 {
		t.Errorf("replaced %+v", replaced)
	}
}

func journalKinds(entries []operator.Entry) string {
	kinds := make([]string, len(entries))
	for i, e := range entries {
		kinds[i] = string(e.Kind)
	}
	return strings.Join(kinds, ",")
}
