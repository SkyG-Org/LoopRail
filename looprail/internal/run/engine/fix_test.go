package engine

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// fakeOperator responds to the first investigation with resp, and to each
// after it with again when that is set, once release is closed when it is
// set. It keeps the questions it investigated, how many investigations
// were cancelled first, and the events it records.
type fakeOperator struct {
	resp    *OperatorResponse
	again   *OperatorResponse
	release chan struct{}

	mu        sync.Mutex
	asked     []Question
	cancelled int
	recorded  []OperatorEvent
}

func (o *fakeOperator) Investigate(ctx context.Context, q Question) (*OperatorResponse, error) {
	o.mu.Lock()
	o.asked = append(o.asked, q)
	resp := o.resp
	if len(o.asked) > 1 && o.again != nil {
		resp = o.again
	}
	o.mu.Unlock()
	if o.release != nil {
		select {
		case <-o.release:
		case <-ctx.Done():
			o.mu.Lock()
			o.cancelled++
			o.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	return resp, nil
}

func (o *fakeOperator) Record(ev OperatorEvent) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.recorded = append(o.recorded, ev)
}

func (o *fakeOperator) investigations() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.asked)
}

// revising is an Attention and a Reviser. It hands each question and each
// revision to the test, and answers with what the test sends.
type revising struct {
	asked   chan Question
	revised chan Question
	answers chan Answer
}

func newRevising() *revising {
	return &revising{asked: make(chan Question, 1), revised: make(chan Question, 8), answers: make(chan Answer, 1)}
}

func (a *revising) Ask(ctx context.Context, q Question) (Answer, error) {
	a.asked <- q
	select {
	case ans := <-a.answers:
		return ans, nil
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	}
}

func (a *revising) Revise(q Question) { a.revised <- q }

// next waits for what ch hands over.
func next(t *testing.T, ch chan Question, what string) Question {
	t.Helper()
	select {
	case q := <-ch:
		return q
	case <-time.After(10 * time.Second):
		t.Fatalf("no %s came", what)
		return Question{}
	}
}

// operated is a run of ci, which fails on its first call, and after, with
// the operator op and the Attention att. It returns the harness and the
// resolutions reported.
func operated(t *testing.T, op Operator, att Attention) (*harness, *[]Resolution) {
	h := newHarness(t, shell("ci", `cwd = "sub"`)+shell("after", `needs = ["ci"]`))
	h.fake.fn["ci"] = func(_ context.Context, _ *Task, call int) Result {
		if call == 1 {
			return Result{Err: &CommandError{Msg: "run[0] (make test) exited 1", Output: "no fixture", Log: "/runs/ci~1"}}
		}
		return Result{}
	}
	var resolutions []Resolution
	h.operator, h.att = op, att
	h.resolved = func(r Resolution) { resolutions = append(resolutions, r) }
	return h, &resolutions
}

// start runs h's engine on a goroutine of its own and returns where its
// exit code arrives.
func start(h *harness) chan int {
	e := h.engine()
	done := make(chan int, 1)
	go func() { done <- e.Run(context.Background()) }()
	return done
}

func exit(t *testing.T, done chan int) int {
	t.Helper()
	select {
	case code := <-done:
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("the run did not end")
		return 0
	}
}

func shellFix() *OperatorResponse {
	return &OperatorResponse{Verdict: VerdictAnswer, WhatHappened: "the fixture was never copied", LikelyCause: "a setup step", Confidence: "high",
		Recommended: &Recommendation{Choice: ActionFix, Text: "copy it"},
		Fix: &FixProposal{Number: 1, Kind: spec.KindShell, Description: "Copies the fixture.", Commands: []string{"cp testdata/fixture.json .tmp/"},
			Verify: []string{"test -f .tmp/fixture.json"}, Reverts: "rm .tmp/fixture.json"}}
}

func TestTheOperatorsResponseRevisesTheOpenQuestion(t *testing.T) {
	op := &fakeOperator{resp: shellFix(), release: make(chan struct{})}
	att := newRevising()
	h, resolutions := operated(t, op, att)
	done := start(h)
	q := next(t, att.asked, "question")
	if q.Failure.Operator != nil || slices.Contains(q.Choices, ActionFix) {
		t.Errorf("the question carries a response before one came: %+v", q)
	}
	close(op.release)
	rq := next(t, att.revised, "revision")
	if rq.Step != "ci" || rq.Failure.Operator == nil || rq.Failure.Operator.WhatHappened != "the fixture was never copied" || rq.Failure.Error != q.Failure.Error {
		t.Errorf("revision %+v", rq)
	}
	if want := []string{ActionRetry, ActionSkip, ActionStop, ActionFix}; !reflect.DeepEqual(rq.Choices, want) {
		t.Errorf("revised choices %v, want %v", rq.Choices, want)
	}
	att.answers <- Answer{Action: ActionSkip}
	if code := exit(t, done); code != 0 {
		t.Fatalf("exit %d", code)
	}
	op.mu.Lock()
	if len(op.asked) != 1 || op.asked[0].Failure.Error != q.Failure.Error {
		t.Errorf("investigated %+v", op.asked)
	}
	op.mu.Unlock()
	if len(*resolutions) != 1 {
		t.Fatalf("resolutions %+v", *resolutions)
	}
	r := (*resolutions)[0]
	if r.Step != "ci" || r.Answer != ActionSkip || r.Recommended != ActionFix || r.Matched() || r.Verdict != VerdictAnswer || r.Fixed {
		t.Errorf("resolution %+v", r)
	}
}

func TestAnAttentionThatCannotReviseGetsTheResponseOnTheNextAsk(t *testing.T) {
	op := &fakeOperator{resp: shellFix(), release: make(chan struct{})}
	var asked []Question
	att := answerFunc(func(_ context.Context, q Question) (Answer, error) {
		asked = append(asked, q)
		if len(asked) == 1 {
			close(op.release)
		}
		if slices.Contains(q.Choices, ActionFix) {
			return Answer{Action: ActionSkip}, nil
		}
		return Answer{Action: ActionFix}, nil
	})
	h, _ := operated(t, op, att)
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(asked) < 2 || slices.Contains(asked[0].Choices, ActionFix) {
		t.Fatalf("asked %+v", asked)
	}
	last := asked[len(asked)-1]
	if last.Failure.Operator == nil || last.Failure.Operator.Fix == nil || !slices.Contains(last.Choices, ActionFix) {
		t.Errorf("the last question %+v", last)
	}
	if op.investigations() != 1 {
		t.Errorf("investigated %d times over %d asks", op.investigations(), len(asked))
	}
	if !strings.Contains(h.out.String(), `"fix" is not an action offered`) {
		t.Errorf("no line refused fix:\n%s", h.out.String())
	}
}

func TestAnAnswerBeforeTheResponseCancelsTheInvestigation(t *testing.T) {
	op := &fakeOperator{resp: shellFix(), release: make(chan struct{})}
	att := newRevising()
	h, resolutions := operated(t, op, att)
	done := start(h)
	next(t, att.asked, "question")
	att.answers <- Answer{Action: ActionRetry}
	if code := exit(t, done); code != 0 || h.fake.calls["ci"] != 2 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	waitfor.WaitFor(t, "the investigation to be cancelled", func() bool {
		op.mu.Lock()
		defer op.mu.Unlock()
		return op.cancelled == 1
	})
	if len(att.revised) != 0 {
		t.Errorf("a cancelled investigation revised the question: %+v", <-att.revised)
	}
	if len(*resolutions) != 1 {
		t.Fatalf("resolutions %+v", *resolutions)
	}
	if r := (*resolutions)[0]; r.Answer != ActionRetry || r.Recommended != "" || r.Verdict != "" || r.Fixed {
		t.Errorf("resolutions %+v", *resolutions)
	}
}

func TestFixWithoutAProposalIsRefused(t *testing.T) {
	op := &fakeOperator{resp: &OperatorResponse{Verdict: VerdictGiveUp, WhatHappened: "unclear", LookedAt: []string{"the log"}}, release: make(chan struct{})}
	att := newRevising()
	h, _ := operated(t, op, att)
	done := start(h)
	next(t, att.asked, "question")
	close(op.release)
	if rq := next(t, att.revised, "revision"); slices.Contains(rq.Choices, ActionFix) {
		t.Errorf("a response with no fix offers fix: %v", rq.Choices)
	}
	att.answers <- Answer{Action: ActionFix}
	q := next(t, att.asked, "question asked again")
	if q.Failure.Operator == nil || q.Failure.Operator.Verdict != VerdictGiveUp || slices.Contains(q.Choices, ActionFix) {
		t.Errorf("asked again with %+v", q)
	}
	att.answers <- Answer{Action: ActionSkip}
	if code := exit(t, done); code != 0 || h.fake.calls["fix-1"] != 0 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if !strings.Contains(h.out.String(), "Asking again") {
		t.Errorf("no line refused fix:\n%s", h.out.String())
	}
}

// fixed runs the failure of operated to the fix: the response lands on the
// open question, the person answers it with fix, and the question that
// comes back after the fix step is returned with the run's channels.
func fixed(t *testing.T, h *harness, op *fakeOperator, att *revising, fix Answer) (chan int, Question) {
	t.Helper()
	done := start(h)
	next(t, att.asked, "question")
	close(op.release)
	next(t, att.revised, "revision")
	att.answers <- fix
	return done, next(t, att.asked, "question after the fix")
}

func TestAFixRunsItsStepThenAsksAgainWithRetryRecommended(t *testing.T) {
	op := &fakeOperator{resp: shellFix(), release: make(chan struct{})}
	att := newRevising()
	h, resolutions := operated(t, op, att)
	var fixTask *Task
	h.fake.fn["fix-1"] = func(_ context.Context, task *Task, _ int) Result {
		fixTask = task
		return Result{}
	}
	done, q := fixed(t, h, op, att, Answer{Action: ActionFix})
	if slices.Contains(q.Choices, ActionFix) || !slices.Contains(q.Choices, ActionRetry) {
		t.Errorf("choices after the fix %v", q.Choices)
	}
	if rec := q.Failure.Operator.Recommended; rec == nil || rec.Choice != ActionRetry || q.Failure.Operator.Fix != nil {
		t.Errorf("the response after the fix %+v", q.Failure.Operator)
	}
	att.answers <- Answer{Action: ActionRetry}
	if code := exit(t, done); code != 0 || h.fake.calls["ci"] != 2 || h.fake.calls["fix-1"] != 1 || h.fake.calls["after"] != 1 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if want := []string{"cp testdata/fixture.json .tmp/", "test -f .tmp/fixture.json"}; !reflect.DeepEqual(fixTask.Step.Run, want) || fixTask.Step.Kind != spec.KindShell {
		t.Errorf("fix-1 ran %+v", fixTask.Step)
	}
	if fixTask.Cwd != "sub" {
		t.Errorf("fix-1 ran in %q, not in ci's folder", fixTask.Cwd)
	}
	if want := filepath.Join(h.runDir, "steps", "fix-1", "1"); fixTask.Dir != want {
		t.Errorf("fix-1's folder %s, want %s", fixTask.Dir, want)
	}
	if s := h.state("fix-1"); s.Status != Passed || s.Kind != spec.KindShell || s.Loops != 1 {
		t.Errorf("fix-1 %+v", s)
	}
	if got := h.ev.statuses("fix-1"); !reflect.DeepEqual(got, []string{Running, Passed}) {
		t.Errorf("fix-1 events %v", got)
	}
	if op.investigations() != 1 {
		t.Errorf("investigated %d times", op.investigations())
	}
	if len(op.recorded) != 1 || op.recorded[0].Kind != OperatorFix || op.recorded[0].Step != "ci" || op.recorded[0].Edited ||
		!strings.Contains(op.recorded[0].Text, "cp testdata/fixture.json .tmp/") {
		t.Errorf("recorded %+v", op.recorded)
	}
	if len(*resolutions) != 1 {
		t.Fatalf("resolutions %+v", *resolutions)
	}
	if r := (*resolutions)[0]; r.Answer != ActionRetry || r.Recommended != ActionRetry || !r.Matched() || !r.Fixed || r.Asked.After(r.Answered) || r.Failed.After(r.Asked) {
		t.Errorf("resolution %+v", r)
	}
}

// A person's text replaces a shell fix's commands, one per line, or its
// script as one command, and its verify commands still run after it.
func TestAFixWithTextRunsTheEditedCommands(t *testing.T) {
	for _, tc := range []struct {
		name   string
		script bool
		want   []string
	}{
		{"commands", false, []string{"mkdir -p .tmp", "cp other.json .tmp/", "test -f .tmp/fixture.json"}},
		{"script", true, []string{"mkdir -p .tmp\n\n  cp other.json .tmp/", "test -f .tmp/fixture.json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := shellFix()
			resp.Fix.Script = tc.script
			op := &fakeOperator{resp: resp, release: make(chan struct{})}
			att := newRevising()
			h, _ := operated(t, op, att)
			var ran []string
			h.fake.fn["fix-1"] = func(_ context.Context, task *Task, _ int) Result {
				ran = task.Step.Run
				return Result{}
			}
			done, _ := fixed(t, h, op, att, Answer{Action: ActionFix, Text: "mkdir -p .tmp\n\n  cp other.json .tmp/  \n"})
			att.answers <- Answer{Action: ActionSkip}
			if code := exit(t, done); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if !reflect.DeepEqual(ran, tc.want) {
				t.Errorf("fix-1 ran %q, want %q", ran, tc.want)
			}
			if len(op.recorded) != 1 || !op.recorded[0].Edited || !strings.Contains(op.recorded[0].Text, "cp other.json") {
				t.Errorf("recorded %+v", op.recorded)
			}
		})
	}
}

// A failed fix step returns the question with its error and log, and the
// operator investigates the failure once more with that result: its second
// fix step is offered, and once that fails too, no third is.
func TestAFailedFixLeadsToOneMoreInvestigationAndFixStep(t *testing.T) {
	second := shellFix()
	second.Fix = &FixProposal{Number: 2, Kind: spec.KindShell, Description: "Makes the folder first.", Commands: []string{"mkdir -p .tmp", "cp testdata/fixture.json .tmp/"}}
	third := shellFix()
	third.Fix.Number = 3
	op := &fakeOperator{resp: shellFix(), again: second, release: make(chan struct{})}
	att := newRevising()
	h, resolutions := operated(t, op, att)
	for _, name := range []string{"fix-1", "fix-2"} {
		h.fake.fn[name] = func(_ context.Context, task *Task, _ int) Result {
			return Result{Err: &CommandError{Msg: "run[0] (cp) exited 1", Output: "no such file", Log: task.Log.Dir()}}
		}
	}
	done, q := fixed(t, h, op, att, Answer{Action: ActionFix})
	if slices.Contains(q.Choices, ActionFix) || q.Failure.Operator == nil || q.Failure.Operator.Fix != nil || q.Failure.Operator.Recommended != nil {
		t.Errorf("asked again before the second response with %v, %+v", q.Choices, q.Failure.Operator)
	}
	log := filepath.Join(h.runDir, "logs", "0001", "fix-1~1")
	if !strings.Contains(q.Failure.SessionError, "fix-1 failed: run[0] (cp) exited 1") || !strings.Contains(q.Failure.SessionError, log) {
		t.Errorf("session error %q, want the fix's error and %s", q.Failure.SessionError, log)
	}
	rq := next(t, att.revised, "revision with the second fix step")
	if !slices.Contains(rq.Choices, ActionFix) || rq.Failure.Operator.Fix == nil || rq.Failure.Operator.Fix.Number != 2 {
		t.Errorf("the second response offers %v, %+v", rq.Choices, rq.Failure.Operator)
	}
	op.mu.Lock()
	if len(op.asked) != 2 || op.asked[0].Failure.FixFailed != nil || op.asked[1].Step != "ci" ||
		!reflect.DeepEqual(op.asked[1].Failure.FixFailed, &FailedFix{Number: 1, Step: "fix-1", Error: "run[0] (cp) exited 1", Log: log, Tried: 1}) {
		t.Errorf("investigated %+v", op.asked)
	}
	op.again = third
	op.mu.Unlock()

	att.answers <- Answer{Action: ActionFix}
	q = next(t, att.asked, "question after the second fix")
	if slices.Contains(q.Choices, ActionFix) || !strings.Contains(q.Failure.SessionError, "fix-2 failed") {
		t.Errorf("asked after the second fix with %v, %q", q.Choices, q.Failure.SessionError)
	}
	att.answers <- Answer{Action: ActionFix}
	q = next(t, att.asked, "question after fix was refused")
	if slices.Contains(q.Choices, ActionFix) {
		t.Errorf("a third fix step is offered: %v", q.Choices)
	}
	att.answers <- Answer{Action: ActionSkip}
	if code := exit(t, done); code != 0 {
		t.Fatalf("exit %d: a failed fix step fails the run", code)
	}
	for _, name := range []string{"fix-1", "fix-2"} {
		if s := h.state(name); s.Status != Failed {
			t.Errorf("%s %+v", name, s)
		}
	}
	if h.fake.calls["fix-3"] != 0 || op.investigations() != 2 || len(att.revised) != 0 {
		t.Errorf("calls %v, %d investigations, %d revisions left", h.fake.calls, op.investigations(), len(att.revised))
	}
	if len(*resolutions) != 1 {
		t.Fatalf("resolutions %+v", *resolutions)
	}
	if r := (*resolutions)[0]; r.Answer != ActionSkip || !r.Fixed {
		t.Errorf("resolutions %+v", *resolutions)
	}
}

func TestAnAgentFixRunsTheNearestAgent(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir+"/b.md", "do it"); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+named("step")+coderStep("code", "")+shell("ci", `needs = ["code"]`)), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	resp := &OperatorResponse{Verdict: VerdictAnswer, WhatHappened: "a missing file",
		Fix: &FixProposal{Number: 3, Kind: spec.KindAgent, Description: "Adds the file.", Brief: "Add the {{ file }}."}}
	op := &fakeOperator{resp: resp, release: make(chan struct{})}
	att := newRevising()
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}, operator: op, att: att}
	h.fake.fn["ci"] = func(_ context.Context, _ *Task, call int) Result {
		if call == 1 {
			return Result{Err: errors.New("exit 1")}
		}
		return Result{}
	}
	var fixTask *Task
	h.fake.fn["fix-3"] = func(_ context.Context, task *Task, _ int) Result {
		fixTask = task
		return Result{}
	}
	done, _ := fixed(t, h, op, att, Answer{Action: ActionFix})
	att.answers <- Answer{Action: ActionRetry}
	if code := exit(t, done); code != 0 {
		t.Fatalf("exit %d", code)
	}
	brief, err := fixTask.Step.BriefT.Plain(fixTask.Scope)
	if err != nil || brief != "Add the {{ file }}." || fixTask.Step.Kind != spec.KindAgent {
		t.Errorf("fix-3's brief %q, %v", brief, err)
	}
	if fixTask.Step.Agent != f.Steps[0].Agent {
		t.Errorf("fix-3 runs %+v, not code's agent", fixTask.Step.Agent)
	}
}

func TestAResolutionIsReportedForEachAnswerThatMovesTheRun(t *testing.T) {
	for _, action := range []string{ActionRetry, ActionSkip, ActionStop} {
		t.Run(action, func(t *testing.T) {
			resp := &OperatorResponse{Verdict: VerdictAnswer, WhatHappened: "a flake", Recommended: &Recommendation{Choice: ActionSkip}}
			op := &fakeOperator{resp: resp, release: make(chan struct{})}
			att := newRevising()
			h, resolutions := operated(t, op, att)
			done := start(h)
			next(t, att.asked, "question")
			close(op.release)
			next(t, att.revised, "revision")
			att.answers <- Answer{Action: action}
			exit(t, done)
			if len(*resolutions) != 1 {
				t.Fatalf("resolutions %+v", *resolutions)
			}
			r := (*resolutions)[0]
			if r.Step != "ci" || r.Answer != action || r.Recommended != ActionSkip || r.Matched() != (action == ActionSkip) || r.Verdict != VerdictAnswer {
				t.Errorf("resolution %+v", r)
			}
			if r.Failed.After(r.Asked) || r.Asked.After(r.Answered) || r.Answered.After(r.Moving) {
				t.Errorf("times out of order: %+v", r)
			}
		})
	}
}

func TestAResolutionIsReportedWithNoOperator(t *testing.T) {
	h, resolutions := operated(t, nil, answerFunc(func(context.Context, Question) (Answer, error) {
		return Answer{Action: ActionSkip}, nil
	}))
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(*resolutions) != 1 {
		t.Fatalf("resolutions %+v", *resolutions)
	}
	if r := (*resolutions)[0]; r.Answer != ActionSkip || r.Recommended != "" || r.Matched() || r.Verdict != "" {
		t.Errorf("resolutions %+v", *resolutions)
	}
}

func TestACheckpointedStepTheFileDoesNotHaveIsDropped(t *testing.T) {
	f := load(t, shell("a", ""))
	fk := newFake()
	resume := &Checkpoint{Steps: map[string]*StepCheckpoint{
		"fix-1": {Status: Passed, Loops: 1},
	}}
	sv, ev, code := runResume(t, f, fk, resume)
	if code != 0 || fk.calls["a"] != 1 || fk.calls["fix-1"] != 0 {
		t.Fatalf("exit %d, calls %v", code, fk.calls)
	}
	if _, ok := sv.last.Steps["fix-1"]; ok {
		t.Errorf("saved %+v", sv.last.Steps)
	}
	if got := ev.statuses("fix-1"); len(got) != 0 {
		t.Errorf("fix-1 events %v", got)
	}
}
