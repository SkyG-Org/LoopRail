package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

type investigateCall struct {
	agent, dir, cwd string
	inv             Investigation
}

type investigatorFake struct {
	*fake
	mu    sync.Mutex
	calls []investigateCall
	say   func(context.Context, Investigation) (string, error)
}

func (f *investigatorFake) Investigate(ctx context.Context, t *Task, inv Investigation) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, investigateCall{t.Step.Name, t.Dir, t.Cwd, inv})
	f.mu.Unlock()
	return f.say(ctx, inv)
}

// investigateHarness runs text, whose agent steps the fake investigates
// with, and answers the questions in turn with answers.
func investigateHarness(t *testing.T, text string, answers ...Answer) (*harness, *investigatorFake, *[]Question) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("do it"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := looprail.Parse([]byte("name = \"t\"\n"+text), looprail.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	inv := &investigatorFake{fake: h.fake, say: func(context.Context, Investigation) (string, error) { return "the report", nil }}
	h.extra = map[string]Runner{looprail.KindAgent: inv}
	asked := &[]Question{}
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		*asked = append(*asked, q)
		if len(*asked) > len(answers) {
			return Answer{Action: ActionStop}, nil
		}
		return answers[len(*asked)-1], nil
	})
	return h, inv, asked
}

const shellAfterAgent = "\n[[step.code]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { command = [\"x\"] }\nbrief = \"b.md\"\n" +
	"\n[[step.ci]]\nkind = \"shell\"\ndescription = \"Runs ci.\"\nrun = [\"true\"]\nneeds = [\"code\"]\ncwd = \"work\"\n" +
	"\n[[step.after]]\nkind = \"shell\"\ndescription = \"Runs after.\"\nrun = [\"true\"]\nneeds = [\"ci\"]\n"

func failCI(h *harness) {
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		return Result{Err: &CommandError{Msg: "run[0] exited 1", Output: "FAIL TestLogin"}}
	}
}

func TestARetryWithFeedbackOfAShellStepGetsAFixSessionFirst(t *testing.T) {
	h, inv, asked := investigateHarness(t, strings.Replace(shellAfterAgent, "cwd = \"work\"", "cwd = \"work\"\nmax_retries = 2", 1),
		Answer{Action: ActionRetry, Text: "the clock is mocked wrong"}, Answer{Action: ActionRetry}, Answer{Action: ActionSkip})
	var order []string
	inv.say = func(_ context.Context, i Investigation) (string, error) {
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
		t.Errorf("order %v, want %v: only the retry with feedback gets a fix session", order, want)
	}
	c := inv.calls[0]
	if c.inv.Text != "the clock is mocked wrong" || c.cwd != "work" || c.dir != filepath.Join(h.runDir, "steps", "ci", "1", "fix-1") {
		t.Errorf("fix call %+v", c)
	}
}

func TestAFixSessionThatFailsAsksAgainWithoutARetry(t *testing.T) {
	h, inv, asked := investigateHarness(t, strings.Replace(shellAfterAgent, "cwd = \"work\"", "cwd = \"work\"\nmax_retries = 1", 1),
		Answer{Action: ActionRetry, Text: "fix it"}, Answer{Action: ActionSkip})
	failCI(h)
	inv.say = func(context.Context, Investigation) (string, error) { return "", errors.New("the harness crashed") }
	if code := h.run(); code != 0 || h.fake.calls["ci"] != 1 || len(*asked) != 2 {
		t.Fatalf("exit %d, calls %v, asked %+v", code, h.fake.calls, *asked)
	}
	q := (*asked)[1]
	if !strings.Contains(q.Failure.SessionError, "the harness crashed") || !slices.Contains(q.Choices, ActionRetry) {
		t.Errorf("question %+v, failure %+v", q, q.Failure)
	}
}

func TestARetryWithFeedbackOfAnAgentStepGetsNoFixSession(t *testing.T) {
	h, inv, asked := investigateHarness(t, agentStep("code", "max_retries = 1"),
		Answer{Action: ActionRetry, Text: "try harder"}, Answer{Action: ActionSkip})
	h.fake.fn["code"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("no JSON")} }
	if code := h.run(); code != 0 || h.fake.calls["code"] != 2 || len(*asked) != 2 {
		t.Fatalf("exit %d, calls %v, asked %+v", code, h.fake.calls, *asked)
	}
	if len(inv.calls) != 0 {
		t.Errorf("calls %+v", inv.calls)
	}
}

func TestAFailureOffersNoInvestigation(t *testing.T) {
	h, _, asked := investigateHarness(t, shellAfterAgent, Answer{Action: ActionSkip})
	failCI(h)
	if code := h.run(); code != 0 || len(*asked) != 1 || !slices.Equal((*asked)[0].Choices, FailureChoices) {
		t.Fatalf("exit %d, asked %+v", code, *asked)
	}
}
