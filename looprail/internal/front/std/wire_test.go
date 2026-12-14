package std

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/events.golden.jsonl")

// The question, wait and status events built from values with every field
// set are the bytes they were, so a change to the types they pass through
// loses no field. internal/run/rundir's records test holds the same values.
func TestTheEventsOfEveryFieldAreTheirGoldenBytes(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	item := 3
	q := engine.Question{Step: "code", Item: &item, Ask: "Step code failed. Which plan?", Choices: []string{"retry", "skip", "stop", "fix"},
		Source: engine.SourceAgent, Prompt: "Pick a plan.", Kind: engine.QuestionMultiChoice,
		Failure: &engine.Failure{Error: "exit 1", Output: "FAIL TestLogin", Log: "/w/runs/x/logs/0001/code~1", Summary: "The login test failed.",
			Reply: "It needs a token.", SessionError: "the session timed out",
			Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "The fixture is missing.", LikelyCause: "A rename.",
				Confidence: "high", Recommended: &engine.Recommendation{Choice: "fix", Text: "Restore it.", Evidence: "git log"},
				Fix: &engine.FixProposal{Number: 1, Kind: "commands", Description: "Restore the fixture.", Commands: []string{"git checkout HEAD~1 -- testdata"},
					Script: true, Verify: []string{"go test ./..."}, Brief: "Restore testdata.", Reverts: "git checkout HEAD -- testdata", Checked: []string{"testdata/login.json"}},
				AccessMissing: []engine.AccessRequest{{What: "the CI logs", Why: "to see the first failure"}},
				WouldHelp:     []string{"the CI logs"}, LookedAt: []string{"logs/0001/code~1"}, RuledOut: []string{"a flaky test"}}},
		Options: []engine.Option{{ID: "a", Label: "A", Description: "The first.", Group: "safe", Selected: true}, {ID: "b", Label: "B", Group: "fast"}},
		Schema:  json.RawMessage(`{"type":"array"}`), Default: []any{"a"},
		Attachments: []engine.Attachment{{Path: "/w/plan.md", Label: "plan", Size: 12, Type: "text/markdown"}},
		Proposal:    &engine.Proposal{Value: []any{"b"}, Text: "b is safer", Evidence: "the plan"}}
	timeout, retry, next := at.Add(time.Hour), at.Add(time.Minute), at.Add(5*time.Second)
	w := engine.Wait{Step: "deploy", Item: &item, Description: "Waiting for the deploy", Until: "api", Since: at, Attempt: 2, Attempts: 3,
		Timeout: "1h", TimeoutAt: &timeout, RetryAt: &retry, Signal: true, Command: "curl -f https://example.test/ready",
		API: &engine.WaitAPI{Requests: 7, Status: 503, Unanswered: 3, MaxUnanswered: 5, NextAt: &next}}
	u := engine.StatusUpdate{Posted: at, Headline: "Tests pass; the review is next.", Detail: "Two rounds left.", Worries: []string{"the review"},
		ETA: &engine.ETA{From: at.Add(12 * time.Minute), To: at.Add(20 * time.Minute), Basis: "two review rounds", Source: events.ETAOperator,
			Check: "looprail says 10 to 15 minutes"}, Confidence: "medium"}

	in, _ := io.Pipe()
	t.Cleanup(func() { in.Close() })
	var out lineLog
	s := New(in, &out)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Ask(ctx, q); err == nil {
		t.Fatal("a question asked with a cancelled context was answered")
	}
	s.ShowWait(w).End()
	s.Operator(engine.OperatorEvent{Kind: engine.OperatorStatus, Status: &u})

	out.mu.Lock()
	got := []byte(strings.Join(out.lines, "\n") + "\n")
	out.mu.Unlock()
	path := filepath.Join("testdata", "events.golden.jsonl")
	if *updateGolden {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
