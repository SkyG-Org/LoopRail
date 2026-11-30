package engine

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var shellAfterAgent = named("run") + coderStep("code", "") +
	"\n[[step.ci]]\nkind = \"shell\"\ndescription = \"Runs ci.\"\nrun = [\"true\"]\nneeds = [\"code\"]\ncwd = \"work\"\n" +
	"\n[[step.after]]\nkind = \"shell\"\ndescription = \"Runs after.\"\nrun = [\"true\"]\nneeds = [\"ci\"]\n"

func failCI(h *harness) {
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		return Result{Err: &CommandError{Msg: "run[0] exited 1", Output: "FAIL TestLogin"}}
	}
}

func TestARetryWithFeedbackOfAShellStepIsFixedFirst(t *testing.T) {
	h, live, asked := liveHarness(t, strings.Replace(shellAfterAgent, "cwd = \"work\"", "cwd = \"work\"\nmax_retries = 2", 1),
		Answer{Action: ActionRetry, Text: "the clock is mocked wrong"}, Answer{Action: ActionRetry}, Answer{Action: ActionSkip})
	var order []string
	live.fix = func(_ context.Context, i Investigation) (string, error) {
		order = append(order, "fix")
		return "fixed the clock", nil
	}
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		order = append(order, "ci")
		return Result{Err: errors.New("exit 1")}
	}
	if code := h.run(); code != 0 || len(*asked) != 3 {
		t.Fatalf("exit %d, asked %+v", code, *asked)
	}
	if want := []string{"ci", "fix", "ci", "ci"}; !slices.Equal(order, want) {
		t.Errorf("order %v, want %v: only the retry with feedback is fixed first", order, want)
	}
	c := live.fixes[0]
	if c.inv.Text != "the clock is mocked wrong" || c.cwd != "work" || c.dir != filepath.Join(h.runDir, "steps", "ci", "1", "fix-1") {
		t.Errorf("fix call %+v", c)
	}
}

func TestAFixThatFailsAsksAgainWithoutARetry(t *testing.T) {
	h, live, asked := liveHarness(t, strings.Replace(shellAfterAgent, "cwd = \"work\"", "cwd = \"work\"\nmax_retries = 1", 1),
		Answer{Action: ActionRetry, Text: "fix it"}, Answer{Action: ActionSkip})
	failCI(h)
	live.fix = func(context.Context, Investigation) (string, error) { return "", errors.New("the harness crashed") }
	if code := h.run(); code != 0 || h.fake.calls["ci"] != 1 || len(*asked) != 2 {
		t.Fatalf("exit %d, calls %v, asked %+v", code, h.fake.calls, *asked)
	}
	q := (*asked)[1]
	if !strings.Contains(q.Failure.SessionError, "the harness crashed") || !slices.Contains(q.Choices, ActionRetry) {
		t.Errorf("question %+v, failure %+v", q, q.Failure)
	}
}

func TestARetryWithFeedbackOfAnAgentStepIsNotFixedFirst(t *testing.T) {
	h, live, asked := liveHarness(t, named("step")+coderStep("code", "max_retries = 1"),
		Answer{Action: ActionRetry, Text: "try harder"}, Answer{Action: ActionSkip})
	h.fake.fn["code"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("no JSON")} }
	if code := h.run(); code != 0 || h.fake.calls["code"] != 2 || len(*asked) != 2 {
		t.Fatalf("exit %d, calls %v, asked %+v", code, h.fake.calls, *asked)
	}
	if len(live.fixes) != 0 {
		t.Errorf("calls %+v", live.fixes)
	}
}

func TestAFailureOffersNoInvestigation(t *testing.T) {
	h, _, asked := liveHarness(t, shellAfterAgent, Answer{Action: ActionSkip})
	failCI(h)
	if code := h.run(); code != 0 || len(*asked) != 1 || !slices.Equal((*asked)[0].Choices, FailureChoices) {
		t.Fatalf("exit %d, asked %+v", code, *asked)
	}
}

func TestARetryAfterAnAgentWithNoLiveSessionIsNotFixedFirst(t *testing.T) {
	h, live, asked := liveHarness(t, named("step")+coderStep("code", "")+shell("ci", `needs = ["code"]`),
		Answer{Action: ActionRetry, Text: "fix it"}, Answer{Action: ActionSkip})
	live.exited.Store(true)
	failCI(h)
	if code := h.run(); code != 0 || h.fake.calls["ci"] != 2 || len(*asked) != 2 || len(live.fixes) != 0 {
		t.Fatalf("exit %d, calls %v, asked %+v, fixes %+v", code, h.fake.calls, *asked, live.fixes)
	}
}
