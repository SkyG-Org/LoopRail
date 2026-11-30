package flow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// fakeOperator stands in for a run's operator: it keeps the seat it was
// made with, the steps and questions it hears, and writes a note on each
// step that passed.
type fakeOperator struct {
	mu    sync.Mutex
	seat  OperatorSeat
	made  int
	steps []string
	asked []engine.Question
}

func (o *fakeOperator) make(s OperatorSeat) Operator {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.seat = s
	o.made++
	return o
}

func (o *fakeOperator) Investigate(_ context.Context, q engine.Question) (*engine.OperatorResponse, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.asked = append(o.asked, q)
	return &engine.OperatorResponse{Verdict: engine.VerdictGiveUp}, nil
}

func (o *fakeOperator) Changed(ev engine.Event, _ []engine.StepState) {
	o.mu.Lock()
	o.steps = append(o.steps, ev.Step)
	emit := o.seat.Emit
	o.mu.Unlock()
	if ev.Status == engine.Passed && ev.Item == nil {
		emit(engine.OperatorEvent{Kind: engine.OperatorNote, Step: ev.Step, Text: "note on " + ev.Step})
	}
}

// operatorFront is a front end that hears the operator and revisions, and
// whose Ask waits for the answer the test hands it on answers.
type operatorFront struct {
	childFront
	ops     []engine.OperatorEvent
	revised []engine.Question
	asking  chan engine.Question
	answers chan engine.Answer
	handle  operator.Handle
}

func (f *operatorFront) SetOperator(h operator.Handle) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handle = h
}

func newOperatorFront() *operatorFront {
	return &operatorFront{childFront: childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}},
		asking: make(chan engine.Question, 1), answers: make(chan engine.Answer, 1)}
}

func (f *operatorFront) Operator(ev engine.OperatorEvent) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ops = append(f.ops, ev)
}

func (f *operatorFront) Revise(q engine.Question) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revised = append(f.revised, q)
}

func (f *operatorFront) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	f.asking <- q
	select {
	case a := <-f.answers:
		return a, nil
	case <-ctx.Done():
		return engine.Answer{}, ctx.Err()
	}
}

// askingRunner is a step that asks a failure question through its task's
// attention, which it hands to the test first, and passes when the answer
// is fix.
type askingRunner struct {
	attention chan engine.Attention
}

func (r askingRunner) Run(ctx context.Context, t *engine.Task) engine.Result {
	r.attention <- t.Attention
	a, err := t.Attention.Ask(ctx, engine.Question{Step: t.Step.Name, Ask: "Step ci failed: exit 1. Continue, or stop?",
		Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}})
	if err != nil || a.Action != engine.ActionFix {
		return engine.Result{Err: fmt.Errorf("answer %+v, %v", a, err)}
	}
	return engine.Result{}
}

func loadFile(t *testing.T, text string) *spec.File {
	t.Helper()
	path := filepath.Join(t.TempDir(), "w.toml")
	if err := os.WriteFile(path, []byte(fmt.Sprintf(head, "w")+text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func runRecords(t *testing.T, dir, kind string) []logs.Record {
	t.Helper()
	page, err := logs.Search(dir, logs.Query{}, logs.NoNested(), logs.OnlyProducer(logs.RunProducer))
	if err != nil {
		t.Fatal(err)
	}
	var out []logs.Record
	for _, r := range slices.Backward(page.Records) {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

func TestOperatorEventsReachTheLogTheStateAndTheFront(t *testing.T) {
	f := loadFile(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
	op := &fakeOperator{}
	front := newOperatorFront()
	dir := filepath.Join(t.TempDir(), "run")
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: dir, Mode: Fresh, Front: front, Output: io.Discard,
		operator: op.make})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	if op.made != 1 || op.seat.Dir != dir || op.seat.File != f || !slices.Contains(op.steps, "a") {
		t.Errorf("operator made %d times, seat %+v, heard %v", op.made, op.seat, op.steps)
	}
	if len(front.ops) != 1 || front.ops[0].Step != "a" || front.ops[0].Text != "note on a" {
		t.Errorf("the front heard %+v", front.ops)
	}
	st, err := rundir.Read(dir)
	if err != nil || st.Operator == nil || st.Operator.Notes["a"] != "note on a" || st.Operator.State != rundir.OperatorStopped {
		t.Errorf("state %+v %v", st.Operator, err)
	}
	var d logs.OperatorData
	if recs := runRecords(t, dir, logs.KindOperator); len(recs) != 1 || recs[0].Step != "a" || recs[0].Text != "note on a" ||
		json.Unmarshal(recs[0].Data, &d) != nil || d.Event != engine.OperatorNote {
		t.Errorf("operator records %+v", recs)
	}
}

func TestARevisedQuestionIsRecordedAndAnswered(t *testing.T) {
	f := loadFile(t, `
[[step.ci]]
kind = "shell"
description = "Runs ci."
run = ["true"]
`)
	runner := askingRunner{attention: make(chan engine.Attention, 1)}
	front := newOperatorFront()
	dir := filepath.Join(t.TempDir(), "run")
	type exit struct {
		code int
		err  error
	}
	done := make(chan exit, 1)
	go func() {
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: dir, Mode: Fresh, Front: front, Output: io.Discard,
			runners: map[string]engine.Runner{spec.KindShell: runner}})
		done <- exit{code, err}
	}()
	attention := <-runner.attention
	asked := <-front.asking
	act, err := rundir.ReadActivity(dir)
	if err != nil || len(act.Open) != 1 {
		t.Fatalf("activity %+v %v", act, err)
	}
	id := act.Open[0].ID

	response := &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "ci failed.", LikelyCause: "A fixture is missing.", Confidence: "high",
		Recommended: &engine.Recommendation{Choice: engine.ActionFix},
		Fix:         &engine.FixProposal{Number: 1, Kind: spec.KindShell, Description: "Copies the fixture.", Commands: []string{"cp a b"}}}
	revised := asked
	revised.Choices = append(slices.Clone(asked.Choices), engine.ActionFix)
	revised.Failure = &engine.Failure{Error: "exit 1", Operator: response}
	reviser, ok := attention.(engine.Reviser)
	if !ok {
		t.Fatal("the run's attention revises no question")
	}
	reviser.Revise(revised)
	act, err = rundir.ReadActivity(dir)
	if err != nil || len(act.Open) != 1 {
		t.Fatalf("activity after the revision %+v %v", act, err)
	}
	if q := act.Open[0]; q.ID != id || !slices.Contains(q.Choices, engine.ActionFix) || q.Failure == nil || !reflect.DeepEqual(q.Failure.Operator, response) {
		t.Errorf("the revised question %+v", q)
	}
	front.mu.Lock()
	if len(front.revised) != 1 || front.revised[0].Step != "ci" {
		t.Errorf("the front heard the revisions %+v", front.revised)
	}
	front.mu.Unlock()

	front.answers <- engine.Answer{Action: engine.ActionFix}
	if got := <-done; got.err != nil || got.code != 0 {
		t.Fatalf("exit %d, %v", got.code, got.err)
	}
	var a logs.AnswerData
	if recs := runRecords(t, dir, logs.KindAnswer); len(recs) != 1 || json.Unmarshal(recs[0].Data, &a) != nil || a.ID != id || a.Choice != engine.ActionFix {
		t.Errorf("answers %+v", recs)
	}
	if recs := runRecords(t, dir, logs.KindQuestion); len(recs) != 2 {
		t.Errorf("questions %+v", recs)
	}
}

func TestAResolutionIsRecordedForEachAnswer(t *testing.T) {
	for _, action := range []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop} {
		t.Run(action, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "failed")
			f := loadFile(t, fmt.Sprintf(`
[[step.ci]]
kind = "shell"
description = "Fails once."
run = ["test -f %s || { touch %s; exit 1; }"]
`, marker, marker))
			front := &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{},
				answer: func(engine.Question) engine.Answer { return engine.Answer{Action: action} }}
			dir := filepath.Join(t.TempDir(), "run")
			if _, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: dir, Mode: Fresh, Front: front, Output: io.Discard}); err != nil {
				t.Fatal(err)
			}
			questions := runRecords(t, dir, logs.KindQuestion)
			var q logs.QuestionData
			if len(questions) != 1 || json.Unmarshal(questions[0].Data, &q) != nil {
				t.Fatalf("questions %+v", questions)
			}
			recs := runRecords(t, dir, logs.KindResolution)
			var d logs.ResolutionData
			if len(recs) != 1 || recs[0].Step != "ci" || recs[0].Text != action || json.Unmarshal(recs[0].Data, &d) != nil {
				t.Fatalf("resolutions %+v", recs)
			}
			if d.ID != q.ID || d.Answer != action || d.Recommended != "" || d.Matched || d.Failed.After(d.Asked) || d.Asked.After(d.Answered) ||
				d.ToAnswer < 0 || d.ToMoving < d.ToAnswer {
				t.Errorf("resolution %s", recs[0].Data)
			}
		})
	}
}

func TestAChildRunsStepsReachTheParentsOperator(t *testing.T) {
	p := newParent(t, `
[[step.w]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
`, `
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["true"]
`, true)
	op := &fakeOperator{}
	code, err := Run(context.Background(), Config{File: p.file, Static: map[string]any{}, Dir: p.runDir(), Mode: Fresh, Front: p.front, Output: io.Discard,
		operator: op.make})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	if op.made != 1 || !slices.Contains(op.steps, "w/probe") || slices.Contains(op.steps, "probe") {
		t.Errorf("operator made %d times, heard %v", op.made, op.steps)
	}
	st, err := rundir.Read(p.runDir())
	if err != nil || st.Operator == nil || st.Operator.Notes["w/probe"] != "note on w/probe" || st.Operator.Notes["w"] != "note on w" {
		t.Errorf("the parent's operator state %+v %v", st.Operator, err)
	}
	children, _ := filepath.Glob(filepath.Join(p.runDir(), "steps", "*", "*", "run", rundir.StateFile))
	for _, path := range children {
		if child, err := rundir.Read(filepath.Dir(path)); err != nil || child.Operator != nil {
			t.Errorf("the child's record %s has operator state %+v %v", path, child.Operator, err)
		}
	}
	if len(children) == 0 {
		t.Error("found no child run folder")
	}
	child := childOperator{op: op, prefix: "w/"}
	if _, err := child.Investigate(context.Background(), engine.Question{Step: "probe"}); err != nil || op.asked[0].Step != "w/probe" {
		t.Errorf("the child's question reached the operator as %+v, %v", op.asked, err)
	}
}

// endingOperator is a fakeOperator that ends as its run does: it reads the
// run's record as it ends, asks the seat's front end the question of the
// turns it has queued, and records the answer.
type endingOperator struct {
	fakeOperator
	dir   string
	state rundir.State
	read  error
	kept  bool
}

func (o *endingOperator) make(s OperatorSeat) Operator {
	o.fakeOperator.make(s)
	return o
}

func (o *endingOperator) End(ctx context.Context, _ int) {
	o.state, o.read = rundir.Read(o.dir)
	_, err := os.Stat(filepath.Join(o.dir, rundir.CheckpointFile))
	o.kept = err == nil
	a, err := o.seat.Ask.Ask(ctx, engine.Question{About: engine.AboutOperatorQueue, Ask: "2 turns queued", Choices: []string{engine.OperatorFinish, engine.OperatorClose}})
	if err == nil {
		o.seat.Emit(engine.OperatorEvent{Kind: engine.OperatorQueueAnswer, Text: a.Action + ": a person answered"})
	}
}

// TestTheRunsResultIsRecordedBeforeItsOperatorEnds ends a run whose
// operator asks its front end a question as it ends, and finds the exit
// code and the end in state.json and the checkpoint gone before the answer,
// and the answer recorded in the run's log.
func TestTheRunsResultIsRecordedBeforeItsOperatorEnds(t *testing.T) {
	f := loadFile(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`)
	dir := filepath.Join(t.TempDir(), "run")
	op := &endingOperator{dir: dir}
	front := newOperatorFront()
	done := make(chan int, 1)
	go func() {
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: dir, Mode: Fresh, Front: front, Output: io.Discard,
			operator: op.make})
		if err != nil {
			t.Error(err)
		}
		done <- code
	}()
	asked := <-front.asking
	if asked.About != engine.AboutOperatorQueue || asked.Step != "" {
		t.Errorf("asked %+v", asked)
	}
	front.answers <- engine.Answer{Action: engine.OperatorFinish}
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
	if op.read != nil || op.state.Finished == nil || op.state.Exit == nil || *op.state.Exit != 0 || op.state.End != rundir.EndPassed || op.kept {
		t.Errorf("as the operator ended, state %+v %v, checkpoint kept %v", op.state, op.read, op.kept)
	}
	recs := runRecords(t, dir, logs.KindOperator)
	var d logs.OperatorData
	if len(recs) != 2 || recs[1].Text != "finish: a person answered" || json.Unmarshal(recs[1].Data, &d) != nil || d.Event != engine.OperatorQueueAnswer {
		t.Errorf("operator records %+v", recs)
	}
	if recs := runRecords(t, dir, logs.KindAnswer); len(recs) != 1 || recs[0].Step != "" || recs[0].Text != engine.OperatorFinish {
		t.Errorf("answer records %+v", recs)
	}
	if st, err := rundir.Read(dir); err != nil || st.Finished == nil || !st.Finished.Equal(*op.state.Finished) {
		t.Errorf("the run finished at %v, recorded first at %v: %v", st.Finished, op.state.Finished, err)
	}
}

// proposingOperator is a fakeOperator that proposes "b" to each agent's
// question, and keeps the questions it proposed on.
type proposingOperator struct {
	fakeOperator
	proposed []engine.Question
}

func (o *proposingOperator) make(s OperatorSeat) Operator {
	o.fakeOperator.make(s)
	return o
}

func (o *proposingOperator) Propose(_ context.Context, q engine.Question) (*engine.Proposal, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.proposed = append(o.proposed, q)
	return &engine.Proposal{Value: "b", Evidence: "the plan"}, nil
}

// postingFront is an operatorFront whose Ask posts each question, as a
// front end does once it sent it.
type postingFront struct{ *operatorFront }

func (f postingFront) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	if q.Sent != nil {
		q.Sent("q1")
	}
	return f.operatorFront.Ask(ctx, q)
}

// agentAsking is a step whose agent asks a person which option to take, and
// passes once a person answers.
type agentAsking struct{}

func (agentAsking) Run(ctx context.Context, t *engine.Task) engine.Result {
	a, err := t.Attention.Ask(ctx, engine.Question{Step: t.Step.Name, Ask: "Which?", Source: engine.SourceAgent, Kind: engine.QuestionChoice,
		Choices: []string{"a", "b"}, Options: []engine.Option{{ID: "a"}, {ID: "b"}}})
	if err != nil {
		return engine.Result{Err: err}
	}
	return engine.Result{Outputs: map[string]any{"answer": a.Values}}
}

func TestAChildsAgentQuestionCarriesTheProposalUnderTheLooprailStep(t *testing.T) {
	p := newParent(t, `
[[step.w]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
`, `
[[step.probe]]
kind = "shell"
description = "Asks."
run = ["true"]
`, true)
	op := &proposingOperator{}
	front := postingFront{newOperatorFront()}
	done := make(chan error, 1)
	go func() {
		code, err := Run(context.Background(), Config{File: p.file, Static: map[string]any{}, Dir: p.runDir(), Mode: Fresh, Front: front, Output: io.Discard,
			operator: op.make, runners: map[string]engine.Runner{spec.KindShell: agentAsking{}}})
		if err == nil && code != 0 {
			err = fmt.Errorf("exit %d", code)
		}
		done <- err
	}()
	asked := <-front.asking
	if asked.Step != "w/probe" || asked.Proposal != nil {
		t.Fatalf("asked %+v", asked)
	}
	var revised []engine.Question
	waitfor.WaitFor(t, "the revision", func() bool {
		front.mu.Lock()
		defer front.mu.Unlock()
		revised = slices.Clone(front.revised)
		return len(revised) > 0
	})
	if q := revised[0]; q.Step != "w/probe" || q.Proposal == nil || q.Proposal.Value != "b" || q.Source != engine.SourceAgent {
		t.Errorf("revised %+v", q)
	}
	children, _ := filepath.Glob(filepath.Join(p.runDir(), "steps", "*", "*", "run"))
	if len(children) != 1 {
		t.Fatalf("child run folders %v", children)
	}
	act, err := rundir.ReadActivity(children[0])
	if err != nil || len(act.Open) != 1 || act.Open[0].Step != "probe" || act.Open[0].Proposal == nil || act.Open[0].Proposal.Value != "b" {
		t.Errorf("the record's open questions %+v %v", act.Open, err)
	}
	front.answers <- engine.Answer{Values: "a"}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	op.mu.Lock()
	defer op.mu.Unlock()
	if len(op.proposed) != 1 || op.proposed[0].Step != "w/probe" {
		t.Errorf("proposed on %+v", op.proposed)
	}
}
