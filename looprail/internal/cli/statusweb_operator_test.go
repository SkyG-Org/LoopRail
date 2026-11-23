package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// status --web on a run folder whose operator wrote a note and responded
// to a failure shows both, from the record, and offers no ask and no
// reflect.
func TestStatusWebShowsTheOperatorsNotesAndResponses(t *testing.T) {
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

	r := startStatusWeb(t, nil, dir)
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

// status --web follows the operator's turns from operator/turns/: one that
// ended goes to the page's history, and the newest, while it has not
// ended, shows as the turn it takes, with the lines its transcript holds.
func TestStatusWebFollowsTheOperatorsTurns(t *testing.T) {
	parent, _, dir := openStatusRun(t)
	parent.set("build", engine.Failed, nil)
	parent.rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStarted})
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, r := range []operator.TurnRecord{
		{Kind: operator.TurnNote, Queued: now, Started: &now, Ended: &now, Outcome: operator.OutcomeDone, Result: "The run started."},
		{Kind: operator.TurnInvestigation, Step: "build", Queued: now, Started: &now},
	} {
		turn, err := f.NewTurn(r.Kind)
		if err != nil {
			t.Fatal(err)
		}
		r.N = turn.N
		if err := f.WriteTurn(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(f.TurnDir(2), "transcript.md"), []byte("### thought\n\nReading the log.\n\n### tool\n\ncall: log_read\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := startStatusWeb(t, nil, dir)
	snap := snapshotOf(t, r.url)
	turns, _ := snap["turns"].([]any)
	if len(turns) != 1 || turns[0].(map[string]any)["result"] != "The run started." {
		t.Errorf("the status page's past turns %v", snap["turns"])
	}
	work, _ := snap["work"].(map[string]any)
	cur, _ := work["current"].(map[string]any)
	lines, _ := cur["lines"].([]any)
	if cur == nil || cur["step"] != "build" || cur["kind"] != "investigation" || len(lines) != 2 ||
		lines[0].(map[string]any)["text"] != "Reading the log." || lines[1].(map[string]any)["text"] != "call: log_read" {
		t.Errorf("the status page's current turn %v", work)
	}
	run, _ := snap["run"].(map[string]any)
	if o, _ := run["operator"].(map[string]any); o == nil || o["stop"] != nil {
		t.Errorf("the status page's operator %v: want no stop", run["operator"])
	}
}
