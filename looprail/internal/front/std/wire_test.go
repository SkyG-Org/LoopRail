package std

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

var update = flag.Bool("update", false, "rewrite testdata/wire.golden.jsonl")

// The question, wait and operator events built from what the engine hands
// the front end, with every field set, are the bytes they were.
func TestTheEventsOfTheEnginesTypesKeepTheirBytes(t *testing.T) {
	in, _ := io.Pipe()
	t.Cleanup(func() { in.Close() })
	var out lineLog
	s := New(in, &out)
	item := 2
	q := engine.Question{Step: "ci", Item: &item, Ask: "Step ci failed. Continue, or stop?", Choices: []string{"retry", "fix", "stop"},
		Failure: &engine.Failure{Error: "run[0] exited 1", Output: "FAIL TestLogin", Log: "/w/logs/0001/ci~1~2",
			Summary: "TestLogin fails", Reply: "The fixture is missing.", SessionError: "the session timed out",
			Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "The fixture went missing.", LikelyCause: "a rename",
				Confidence: "high", Recommended: &engine.Recommendation{Choice: "fix", Text: "restore it", Evidence: "git log"},
				Fix: &engine.FixProposal{Number: 1, Kind: "shell", Description: "Restore the fixture", Commands: []string{"git checkout fixture"},
					Script: true, Verify: []string{"go test"}, Brief: "b", Reverts: "nothing", Checked: []string{"the diff"}},
				AccessMissing: []engine.AccessRequest{{What: "the CI logs", Why: "to see the first failure"}},
				WouldHelp:     []string{"a trace"}, LookedAt: []string{"ci.sh"}, RuledOut: []string{"a flake"}}},
		Source: "agent", Prompt: "Which one?", Kind: "choice",
		Options: []engine.Option{
			{ID: "a", Label: "A", Description: "the first", Group: "letters", Selected: true},
			{ID: "b", Label: "B", Description: "the second", Group: "letters"},
		},
		Schema: json.RawMessage(`{"type":"object"}`), Default: "a",
		Attachments: []engine.Attachment{{Path: "/w/report.md", Label: "the report", Size: 120, Type: "text/markdown"}},
		Proposal:    &engine.Proposal{Value: "a", Text: "take a", Evidence: "it passed before"}}
	s.emit(questionEvent("q1", q))

	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	timeout, next := at.Add(time.Hour), at.Add(time.Minute)
	s.ShowWait(engine.Wait{Step: "deploy", Description: "Waiting for the deploy", Until: "api", Since: at, Attempt: 2, Attempts: 3,
		Timeout: "1h", TimeoutAt: &timeout, Signal: true, Command: "curl",
		API: &engine.WaitAPI{Requests: 7, Status: 503, Unanswered: 3, MaxUnanswered: 5, NextAt: &next}})

	s.Operator(engine.OperatorEvent{Kind: engine.OperatorStatus, Status: &engine.StatusUpdate{Posted: at, Headline: "Tests pass.", Detail: "d",
		Worries: []string{"w"}, Confidence: "medium",
		ETA: &engine.ETA{From: at.Add(12 * time.Minute), To: at.Add(20 * time.Minute), Basis: "two rounds", Source: "operator", Check: "looprail says 30m"}}})

	out.mu.Lock()
	got := strings.Join(out.lines, "\n") + "\n"
	out.mu.Unlock()
	golden := filepath.Join("testdata", "wire.golden.jsonl")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the events are\n%s\nwant\n%s", got, want)
	}
}
