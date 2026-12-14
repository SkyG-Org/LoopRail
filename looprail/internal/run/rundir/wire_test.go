package rundir

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

var update = flag.Bool("update", false, "rewrite testdata/wire.golden.jsonl")

// wireQuestion is a question with every field the run folder records set.
func wireQuestion(dir string) engine.Question {
	item := 2
	return engine.Question{Step: "ci", Item: &item, Ask: "Step ci failed. Continue, or stop?", Choices: []string{"retry", "fix", "stop"},
		Failure: &engine.Failure{Error: "run[0] exited 1", Output: "FAIL TestLogin", Log: filepath.Join(dir, "logs", "0001", "ci~1~2"),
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
}

// wireWait is a wait on until.api with what it met set.
func wireWait(at time.Time) engine.Wait {
	timeout, next := at.Add(time.Hour), at.Add(time.Minute)
	return engine.Wait{Step: "deploy", Description: "Waiting for the deploy", Until: "api", Since: at, Attempt: 2, Attempts: 3,
		Timeout: "1h", TimeoutAt: &timeout, Signal: true, Command: "curl",
		API: &engine.WaitAPI{Requests: 7, Status: 503, Unanswered: 3, MaxUnanswered: 5, NextAt: &next}}
}

// The question, wait and status records the run folder writes from what
// the engine hands it are the bytes they were, and the question reads back
// as it was asked.
func TestTheRecordsOfTheEnginesTypesKeepTheirBytes(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	q := wireQuestion(dir)
	id := rec.Question(q)
	rec.Wait(wireWait(at))
	status := engine.StatusUpdate{Posted: at, Headline: "Tests pass.", Detail: "d", Worries: []string{"w"}, Confidence: "medium",
		ETA: &engine.ETA{From: at.Add(12 * time.Minute), To: at.Add(20 * time.Minute), Basis: "two rounds", Source: "operator", Check: "looprail says 30m"}}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStatus, Status: &status})

	act, err := ReadActivity(dir)
	if err != nil || len(act.Open) != 2 {
		t.Fatalf("activity %+v %v", act, err)
	}
	want := QuestionOf(q)
	want.ID = id
	if !reflect.DeepEqual(act.Open[0], want) {
		t.Errorf("the question read back\n%+v\nwant\n%+v", act.Open[0], want)
	}

	var got bytes.Buffer
	recs, err := logs.Tail(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		got.WriteString(r.Kind + "\t" + r.Text + "\t" + string(r.Data) + "\n")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Operator json.RawMessage `json:"operator"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	if err := json.Compact(&got, st.Operator); err != nil {
		t.Fatal(err)
	}
	got.WriteString("\n")
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.AppendStatus(operator.Status{Time: status.Posted, Headline: status.Headline, Detail: status.Detail, Worries: status.Worries,
		ETA:        &operator.Estimate{From: status.ETA.From, To: status.ETA.To, Basis: status.ETA.Basis, Source: status.ETA.Source, Check: status.ETA.Check},
		Confidence: status.Confidence}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.StatusPath())
	if err != nil {
		t.Fatal(err)
	}
	got.Write(b)
	statuses, err := f.Statuses()
	if err != nil || len(statuses) != 1 {
		t.Fatalf("statuses %+v %v", statuses, err)
	}
	if again, err := json.Marshal(statuses[0]); err != nil || string(again)+"\n" != string(b) {
		t.Errorf("status.jsonl reads back as %s %v, want %s", again, err, b)
	}
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}

	golden := filepath.Join("testdata", "wire.golden.jsonl")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wantBytes, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), wantBytes) {
		t.Errorf("the records are\n%s\nwant\n%s", got.Bytes(), wantBytes)
	}
}
