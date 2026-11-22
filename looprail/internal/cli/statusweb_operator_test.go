package cli

import (
	"net/http"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

// status --web2 on a run folder whose operator wrote a note and responded
// to a failure shows both, from the record, and offers no ask and no
// reflect.
func TestStatusWeb2ShowsTheOperatorsNotesAndResponses(t *testing.T) {
	parent, _, dir := openStatusRun(t)
	parent.set("build", engine.Failed, nil)
	parent.rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStarted})
	parent.rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "build", Text: "build failed: a fixture is missing."})
	q := engine.Question{Step: "build", Ask: "Step build failed.", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}}
	parent.rec.Question(q)
	q.Choices = append(append([]string{}, engine.FailureChoices...), engine.ActionFix)
	q.Failure = &engine.Failure{Error: "exit 1", Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "a fixture is missing",
		Recommended: &engine.Recommendation{Choice: engine.ActionRetry}, Fix: &engine.FixProposal{Number: 1, Kind: "shell", Commands: []string{"cp a b"}}}}
	parent.rec.Revise(q)

	r := startStatusWeb(t, nil, "--web2", dir)
	snap := snapshotOf(t, r.url)
	if note := snapshotSteps(snap)["build"]["note"]; note != "build failed: a fixture is missing." {
		t.Errorf("build's note on the status page is %v", note)
	}
	reqs, _ := snap["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("the status page shows %d requests, want the one revised question", len(reqs))
	}
	req := reqs[0].(map[string]any)
	failure, _ := req["failure"].(map[string]any)
	op, _ := failure["operator"].(map[string]any)
	if req["elsewhere"] != true || op["what_happened"] != "a fixture is missing" || len(req["choices"].([]any)) != len(q.Choices) {
		t.Errorf("the question on the status page %v", req)
	}
	run, _ := snap["run"].(map[string]any)
	if o, _ := run["operator"].(map[string]any); o == nil || o["state"] != "running" || o["ask"] != nil {
		t.Errorf("the status page's operator %v: want it running, with no ask", run["operator"])
	}
	for _, sub := range []string{"ask", "reflect"} {
		req, _ := http.NewRequest(http.MethodPost, r.url+sub, strings.NewReader(`{"question":"why?"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://"+req.URL.Host)
		if code, _ := do(t, req); code != http.StatusConflict {
			t.Errorf("a post to %s on the status page: %d", sub, code)
		}
	}
}
