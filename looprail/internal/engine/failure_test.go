package engine

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type answerFunc func(context.Context, Question) (Answer, error)

func (a answerFunc) Ask(ctx context.Context, q Question) (Answer, error) { return a(ctx, q) }

func failing(t *testing.T, answer Answer) (*harness, int, []Question) {
	h := newHarness(t, shell("ci", "")+shell("after", `needs = ["ci"]`))
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		return Result{Err: fmt.Errorf("item 0: %w", &CommandError{Msg: "run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin\nexit status 1", Log: "/runs/ci/run-0.log"})}
	}
	var asked []Question
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		asked = append(asked, q)
		return answer, nil
	})
	return h, h.run(), asked
}

func TestAFailureAsksWithItsErrorAndChoices(t *testing.T) {
	_, _, asked := failing(t, Answer{Action: ActionSkip})
	if len(asked) != 1 {
		t.Fatalf("asked %+v", asked)
	}
	q := asked[0]
	want := &Failure{Error: "item 0: run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin\nexit status 1", Log: "/runs/ci/run-0.log"}
	if !reflect.DeepEqual(q.Failure, want) {
		t.Errorf("failure %+v, want %+v", q.Failure, want)
	}
	if !reflect.DeepEqual(q.Choices, []string{"retry", "skip", "stop"}) {
		t.Errorf("choices %v", q.Choices)
	}
	if !strings.HasPrefix(q.Ask, "Step ci failed: item 0: run[0] (sh ci.sh) exited 1\nFAIL TestLogin") || !strings.HasSuffix(q.Ask, "log: /runs/ci/run-0.log. Continue, or stop?") {
		t.Errorf("ask %q", q.Ask)
	}
}

func TestAFailureAnswersByAction(t *testing.T) {
	h, code, _ := failing(t, Answer{Action: ActionSkip, Text: "known flake"})
	if code != 0 || h.fake.calls["after"] != 1 {
		t.Fatalf("skip: exit %d, calls %v", code, h.fake.calls)
	}
	if s := h.state("ci"); s.Status != Passed || !strings.Contains(s.Failover, "skipped") || !strings.Contains(s.Failover, "known flake") {
		t.Errorf("ci %+v", s)
	}

	h, code, _ = failing(t, Answer{Action: ActionStop})
	if code != 1 || h.fake.calls["after"] != 0 {
		t.Fatalf("stop: exit %d, calls %v", code, h.fake.calls)
	}
	if s := h.state("ci"); s.Status != Failed || !strings.Contains(s.Error, "a person stopped the run") {
		t.Errorf("ci %+v", s)
	}

	_, code, _ = failing(t, Answer{Text: "STOP"})
	if code != 1 {
		t.Errorf("a plain stop: exit %d", code)
	}
	h, code, _ = failing(t, Answer{Text: "go on"})
	if code != 0 || !strings.Contains(h.state("ci").Failover, `"go on"`) {
		t.Errorf("a plain answer: exit %d, %+v", code, h.state("ci"))
	}
}

func TestFailureOfAPlainError(t *testing.T) {
	if f := FailureOf(errors.New("boom")); !reflect.DeepEqual(f, &Failure{Error: "boom"}) {
		t.Errorf("failure %+v", f)
	}
}

func TestARetryRunsTheStepAgainWithTheFeedback(t *testing.T) {
	h := newHarness(t, shell("ci", "")+shell("after", `needs = ["ci"]`))
	var retry *Retry
	h.fake.fn["ci"] = func(_ context.Context, task *Task, call int) Result {
		if call == 1 {
			return Result{Err: errors.New("TestLogin fails"), Outputs: map[string]any{"summary": "the login fixture is missing"}}
		}
		retry = task.Retry
		return Result{}
	}
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		return Answer{Action: ActionRetry, Text: " use the fixture in testdata "}, nil
	})
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if h.fake.calls["ci"] != 2 || h.fake.calls["after"] != 1 {
		t.Fatalf("calls %v", h.fake.calls)
	}
	want := &Retry{Error: "TestLogin fails", Summary: "the login fixture is missing", Feedback: "use the fixture in testdata"}
	if !reflect.DeepEqual(retry, want) {
		t.Errorf("retry %+v, want %+v", retry, want)
	}
	s := h.state("ci")
	if s.Status != Passed || s.Loops != 1 || s.Retry != 1 || s.Feedback != want.Feedback || s.Failover != "" || s.Error != "" {
		t.Errorf("ci %+v", s)
	}
	if got := h.ev.statuses("ci"); !reflect.DeepEqual(got, []string{"running", "failed", "pending", "running", "passed"}) {
		t.Errorf("statuses %v", got)
	}
	var last Event
	for _, ev := range h.ev.list {
		if ev.Step == "ci" {
			last = ev
		}
	}
	if last.Retry != 1 || last.Feedback != want.Feedback {
		t.Errorf("last ci event %+v", last)
	}
}

func TestRetriesAreCappedByMaxRetries(t *testing.T) {
	for _, c := range []struct {
		body    string
		retries int
	}{
		{"", 3},
		{"max_retries = 1", 1},
		{"max_retries = 0", 0},
	} {
		h := newHarness(t, shell("ci", c.body))
		h.fake.fn["ci"] = func(_ context.Context, _ *Task, call int) Result {
			return Result{Err: fmt.Errorf("failure %d", call)}
		}
		var asked []Question
		h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
			asked = append(asked, q)
			if slices.Contains(q.Choices, ActionRetry) {
				return Answer{Action: ActionRetry}, nil
			}
			return Answer{Action: ActionStop}, nil
		})
		if code := h.run(); code != 1 {
			t.Errorf("%q: exit %d", c.body, code)
		}
		if len(asked) != c.retries+1 || h.fake.calls["ci"] != c.retries+1 {
			t.Fatalf("%q: asked %d times, ran %d times", c.body, len(asked), h.fake.calls["ci"])
		}
		for i, q := range asked {
			want := FailureChoices
			if i == c.retries {
				want = FinalChoices
			}
			if !reflect.DeepEqual(q.Choices, want) {
				t.Errorf("%q: question %d offers %v, want %v", c.body, i, q.Choices, want)
			}
			if q.Failure.Error != fmt.Sprintf("failure %d", i+1) {
				t.Errorf("%q: question %d is about %q", c.body, i, q.Failure.Error)
			}
		}
		if s := h.state("ci"); s.Loops != 1 || s.Retry != c.retries || s.Status != Failed {
			t.Errorf("%q: ci %+v", c.body, s)
		}
	}
}

func TestRetriesDoNotCountAsLoops(t *testing.T) {
	h := newHarness(t, shell("ci", `on_fail = "ci"`+"\nmax_loops = 1\nmax_retries = 1"))
	h.fake.fn["ci"] = func(_ context.Context, _ *Task, call int) Result {
		if call == 3 {
			return Result{}
		}
		return Result{Err: fmt.Errorf("failure %d", call)}
	}
	var asked []Question
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		asked = append(asked, q)
		return Answer{Action: ActionRetry, Text: "again"}, nil
	})
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	// Run 1 fails and on_fail loops; run 2 fails, is asked and retried, and
	// passes on its retry.
	if h.fake.calls["ci"] != 3 || len(asked) != 1 {
		t.Fatalf("ran %d times, asked %d", h.fake.calls["ci"], len(asked))
	}
	if s := h.state("ci"); s.Loops != 2 || s.Retry != 1 || s.Status != Passed {
		t.Errorf("ci %+v", s)
	}
}
