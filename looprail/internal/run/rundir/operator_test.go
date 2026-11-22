package rundir

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
)

func TestAFreshRunArchivesTheOperatorFolder(t *testing.T) {
	dir := t.TempDir()
	first := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rec, err := Open(dir, State{Looprail: "w", Started: first}, false)
	if err != nil {
		t.Fatal(err)
	}
	notes := Operator(dir).Notes()
	if err := os.MkdirAll(filepath.Dir(notes), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notes, []byte("a note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
	rec, err = Open(dir, State{Looprail: "w", Started: first.Add(time.Hour)}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Finish(0, EndPassed)
	if b, err := os.ReadFile(filepath.Join(dir, "previous", "20261107T100000Z", OperatorDir, "notes.md")); err != nil || string(b) != "a note\n" {
		t.Errorf("the previous notes %q %v", b, err)
	}
	if _, err := os.Stat(Operator(dir).Dir); err == nil {
		t.Error("the new run sees the old operator folder")
	}
}

func TestOperatorEventsAreRecords(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("é", 400)
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStarted, Text: "run started"})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "code", Text: long})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Text: "the run goes"})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorInvestigation, Step: "test", Text: "the fixture is missing",
		Tokens: &engine.Tokens{In: 1200, Out: 300}, Seconds: 42, Verdict: engine.VerdictAnswer})
	st, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if op := st.Operator; op == nil || op.State != OperatorRunning || op.Note != "the run goes" ||
		len([]rune(op.Notes["code"])) != noteLimit || !strings.HasSuffix(op.Notes["code"], "…") {
		t.Errorf("operator state %+v", st.Operator)
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: "the harness exited"})
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
	st, _ = Read(dir)
	if op := st.Operator; op.State != OperatorFailed || op.Error != "the harness exited" {
		t.Errorf("a failed operator's state %+v", op)
	}
	if rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Text: "too late"}) {
		t.Error("a finished record took an operator event")
	}
	recs, err := logs.Tail(dir, 10)
	if err != nil || len(recs) != 5 {
		t.Fatalf("records %+v %v", recs, err)
	}
	var d logs.OperatorData
	if r := recs[3]; r.Kind != logs.KindOperator || r.Source != logs.SourceOperator || r.Step != "test" || r.Text != "the fixture is missing" ||
		json.Unmarshal(r.Data, &d) != nil || d.Event != engine.OperatorInvestigation || d.Tokens.In != 1200 || d.Seconds != 42 || d.Verdict != engine.VerdictAnswer {
		t.Errorf("investigation record %+v %s", r, r.Data)
	}
}

func TestARunWithNoOperatorKeepsNoOperatorState(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Finish(0, EndPassed)
	b, err := os.ReadFile(filepath.Join(dir, StateFile))
	if err != nil || bytes.Contains(b, []byte(`"operator"`)) {
		t.Errorf("state %s %v", b, err)
	}
}

func TestARevisedQuestionKeepsItsID(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	q := engine.Question{Step: "ci", Ask: "Step ci failed. Continue, or stop?", Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}}
	id := rec.Question(q)
	response := &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "A test failed.", LikelyCause: "The fixture is missing.",
		Confidence: "high", Recommended: &engine.Recommendation{Choice: engine.ActionFix, Text: "Copy it.", Evidence: "open testdata/x: no such file"},
		Fix: &engine.FixProposal{Number: 1, Kind: "shell", Description: "Copies the fixture.", Commands: []string{"cp testdata/x .tmp/"}}}
	revised := q
	revised.Choices = append(append([]string{}, q.Choices...), engine.ActionFix)
	revised.Failure = &engine.Failure{Error: "exit 1", Operator: response}
	if got, ok := rec.Revise(revised); !ok || got != id {
		t.Fatalf("revise %q %v, want %q", got, ok, id)
	}
	if _, ok := rec.Revise(engine.Question{Step: "other"}); ok {
		t.Error("revised a question that was never asked")
	}
	act, err := ReadActivity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(act.Open) != 1 {
		t.Fatalf("open %+v", act.Open)
	}
	if got := act.Open[0]; got.ID != id || !reflect.DeepEqual(got.Choices, revised.Choices) || got.Failure == nil ||
		!reflect.DeepEqual(got.Failure.Operator, response) {
		t.Errorf("open question %+v, failure %+v", got, got.Failure)
	}
	rec.Answer(id, q, engine.Answer{Action: engine.ActionSkip})
	if _, ok := rec.Revise(revised); ok {
		t.Error("revised an answered question")
	}
	now := time.Now()
	rec.Resolution(engine.Resolution{Step: "ci", Failed: now.Add(-time.Minute), Asked: now.Add(-50 * time.Second), Answered: now, Moving: now,
		Answer: engine.ActionSkip, Recommended: engine.ActionFix})
	rec.Finish(0, EndPassed)
	recs, _ := logs.Tail(dir, 1)
	var d logs.ResolutionData
	if len(recs) != 1 || recs[0].Kind != logs.KindResolution || json.Unmarshal(recs[0].Data, &d) != nil ||
		d.ID != id || d.Answer != engine.ActionSkip || d.Matched || d.ToAnswer != 50 || d.ToMoving != 60 {
		t.Errorf("resolution %+v %s", recs, recs[0].Data)
	}
}

func TestAnOperatorRecordJoinsAnEndedRun(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC(), Steps: []engine.StepState{{Name: "ci", Kind: "shell", Status: engine.Failed}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Question(engine.Question{Step: "ci", Ask: "Step ci failed. Continue, or stop?", Choices: engine.FailureChoices})
	if err := AppendOperator(dir, engine.OperatorEvent{Kind: engine.OperatorNote, Text: "too early"}); err == nil {
		t.Error("an operator record joined a run that still goes")
	}
	cw := &CheckpointWriter{Dir: dir, Head: Checkpoint{Looprail: "w", Hash: "h", Briefs: map[string]string{}}}
	if err := cw.Save(engine.Checkpoint{Steps: map[string]*engine.StepCheckpoint{"ci": {Status: engine.Pending, Loops: 1}}}); err != nil {
		t.Fatal(err)
	}
	// The run dies, as a killed process would, leaving its checkpoint.
	rec.log.Close()
	rec.lock.Close()
	checkpoint, _ := os.ReadFile(filepath.Join(dir, CheckpointFile))
	before, err := ReadActivity(dir)
	if err != nil || len(before.Open) != 1 {
		t.Fatalf("activity %+v %v", before, err)
	}
	stBefore, _ := Read(dir)

	if err := AppendOperator(dir, engine.OperatorEvent{Kind: engine.OperatorReflect, Text: "the reflection"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, CheckpointFile)); !bytes.Equal(b, checkpoint) {
		t.Errorf("the checkpoint changed:\n%s", b)
	}
	after, err := ReadActivity(dir)
	if err != nil || !reflect.DeepEqual(after, before) {
		t.Errorf("activity %+v, was %+v (%v)", after, before, err)
	}
	st, _ := Read(dir)
	if st.Operator == nil || st.Operator.State != OperatorReflected || !Interrupted(dir, st) || !reflect.DeepEqual(st.Steps, stBefore.Steps) {
		t.Errorf("state %+v", st)
	}
	recs, err := logs.Tail(dir, 1)
	if err != nil || len(recs) != 1 || recs[0].Kind != logs.KindOperator || recs[0].Session != 1 || recs[0].Text != "the reflection" {
		t.Fatalf("records %+v %v", recs, err)
	}

	rec, err = Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !HasCheckpoint(dir) || rec.Log().Session() != 2 {
		t.Errorf("the continued run: checkpoint %v, session %d", HasCheckpoint(dir), rec.Log().Session())
	}
	rec.Changed(engine.Event{Step: "ci", Status: engine.Running, Loops: 1}, nil)
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}
	recs, _ = logs.Tail(dir, 1)
	if len(recs) != 1 || recs[0].Session != 2 || recs[0].Seq <= 2 {
		t.Errorf("the continue's records %+v", recs)
	}
}
