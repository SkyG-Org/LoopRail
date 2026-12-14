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

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/records.golden")

var wireAt = time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

// wireQuestion is a question with every field the record keeps set, its
// failure's log in log.
func wireQuestion(log string) engine.Question {
	item := 3
	return engine.Question{Step: "code", Item: &item, Ask: "Step code failed. Which plan?", Choices: []string{"retry", "skip", "stop", "fix"},
		Source: engine.SourceAgent, Prompt: "Pick a plan.", Kind: engine.QuestionMultiChoice,
		Failure: &engine.Failure{Error: "exit 1", Output: "FAIL TestLogin", Log: log, Summary: "The login test failed.",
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
}

// wireWait is a wait on until.api with every field set.
func wireWait() engine.Wait {
	item := 3
	timeout, retry, next := wireAt.Add(time.Hour), wireAt.Add(time.Minute), wireAt.Add(5*time.Second)
	return engine.Wait{Step: "deploy", Item: &item, Description: "Waiting for the deploy", Until: "api", Since: wireAt, Attempt: 2, Attempts: 3,
		Timeout: "1h", TimeoutAt: &timeout, RetryAt: &retry, Signal: true, Command: "curl -f https://example.test/ready",
		API: &engine.WaitAPI{Requests: 7, Status: 503, Unanswered: 3, MaxUnanswered: 5, NextAt: &next}}
}

// wireStatus is a status update with an estimate.
func wireStatus() engine.StatusUpdate {
	return engine.StatusUpdate{Posted: wireAt, Headline: "Tests pass; the review is next.", Detail: "Two rounds left.", Worries: []string{"the review"},
		ETA: &engine.ETA{From: wireAt.Add(12 * time.Minute), To: wireAt.Add(20 * time.Minute), Basis: "two review rounds", Source: events.ETAOperator,
			Check: "looprail says 10 to 15 minutes"}, Confidence: "medium"}
}

// The question, wait and status records a run folder writes for values
// with every field set are the bytes they were, and the question and the
// status read back as they were written, so a change to the types they
// pass through loses no field.
func TestTheRecordsOfEveryFieldAreTheirGoldenBytes(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: wireAt}, false)
	if err != nil {
		t.Fatal(err)
	}
	q := wireQuestion(filepath.Join(dir, "logs", "0001", "code~1"))
	qid := rec.Question(q)
	w := wireWait()
	wid := rec.Wait(w)
	u := wireStatus()
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStatus, Status: &u})

	act, err := ReadActivity(dir)
	if err != nil || len(act.Open) != 2 {
		t.Fatalf("activity %+v %v", act, err)
	}
	want := QuestionOf(q)
	want.ID = qid
	if !reflect.DeepEqual(act.Open[0], want) {
		t.Errorf("read back\n%+v\nasked\n%+v", act.Open[0], want)
	}
	if got := act.Open[1]; got.ID != wid || !reflect.DeepEqual(got.API, w.API) {
		t.Errorf("wait read back %+v", got)
	}

	folder, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := operator.Status{Time: u.Posted, Headline: u.Headline, Detail: u.Detail, Worries: u.Worries, Confidence: u.Confidence,
		ETA: &operator.Estimate{From: u.ETA.From, To: u.ETA.To, Basis: u.ETA.Basis, Source: u.ETA.Source, Check: u.ETA.Check}}
	if err := folder.AppendStatus(s); err != nil {
		t.Fatal(err)
	}
	if got, err := folder.Statuses(); err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], s) {
		t.Errorf("status read back %+v %v, want %+v", got, err, s)
	}

	var out bytes.Buffer
	recs, err := logs.Tail(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.Kind == logs.KindQuestion || r.Kind == logs.KindWait {
			out.WriteString(r.Kind + "\t" + string(r.Data) + "\n")
		}
	}
	out.WriteString("state.json operator.status\t" + stateStatus(t, dir) + "\n")
	jsonl, err := os.ReadFile(folder.StatusPath())
	if err != nil {
		t.Fatal(err)
	}
	out.WriteString("operator/status.jsonl\t" + string(jsonl))
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
	golden(t, filepath.Join("testdata", "records.golden"), out.Bytes())
}

// stateStatus is the operator's status update in the run folder dir's
// state.json, compacted.
func stateStatus(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, StateFile))
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Operator struct {
			Status json.RawMessage `json:"status"`
		} `json:"operator"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	var c bytes.Buffer
	if err := json.Compact(&c, st.Operator.Status); err != nil {
		t.Fatal(err)
	}
	return c.String()
}

// golden compares got with the file path, which -update rewrites.
func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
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
