package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

type answerFunc func(context.Context, Question) (Answer, error)

func (a answerFunc) Ask(ctx context.Context, q Question) (Answer, error) { return a(ctx, q) }

// failing runs a failing step ci, answering its questions in turn with
// answers, and with stop once they run out.
func failing(t *testing.T, answers ...Answer) (*harness, int, []Question) {
	h := newHarness(t, shell("ci", "")+shell("after", `needs = ["ci"]`))
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		return Result{Err: fmt.Errorf("item 0: %w", &CommandError{Msg: "run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin\nexit status 1", Log: "/runs/ci/logs/0001/ci~1"})}
	}
	var asked []Question
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		asked = append(asked, q)
		if len(asked) > len(answers) {
			return Answer{Action: ActionStop}, nil
		}
		return answers[len(asked)-1], nil
	})
	return h, h.run(), asked
}

func TestAFailureAsksWithItsErrorAndChoices(t *testing.T) {
	_, _, asked := failing(t, Answer{Action: ActionSkip})
	if len(asked) != 1 {
		t.Fatalf("asked %+v", asked)
	}
	q := asked[0]
	want := &Failure{Error: "item 0: run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin\nexit status 1", Log: "/runs/ci/logs/0001/ci~1"}
	if !reflect.DeepEqual(q.Failure, want) {
		t.Errorf("failure %+v, want %+v", q.Failure, want)
	}
	if !reflect.DeepEqual(q.Choices, []string{"retry", "skip", "stop"}) {
		t.Errorf("choices %v", q.Choices)
	}
	if !strings.HasPrefix(q.Ask, "Step ci failed: item 0: run[0] (sh ci.sh) exited 1\nFAIL TestLogin") || !strings.HasSuffix(q.Ask, "log: /runs/ci/logs/0001/ci~1. Continue, or stop?") {
		t.Errorf("ask %q", q.Ask)
	}
}

func TestAnAgentFailureNamesItsLogFolder(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir+"/b.md", "do it"); err != nil {
		t.Fatal(err)
	}
	text := agentStep("ci", "") + shell("src", "[step.src.outputs]\nl = { type = \"list\", description = \"The list.\" }") +
		agentStep("each", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\"")
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"t\"\n"+text), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	h.fake.fn["src"] = func(context.Context, *Task, int) Result { return Result{Outputs: map[string]any{"l": []any{"x"}}} }
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("the agent gave up")} }
	h.fake.fn["each"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("the item failed")} }
	var asked []Question
	h.att = answerFunc(func(_ context.Context, q Question) (Answer, error) {
		asked = append(asked, q)
		return Answer{Action: ActionSkip}, nil
	})
	h.run()
	session := filepath.Join(h.runDir, "logs", "0001")
	want := map[string]*Failure{
		"ci":   {Error: "the agent gave up", Log: filepath.Join(session, "ci~1")},
		"each": {Error: "item 0: the item failed", Log: filepath.Join(session, "each~1~0")},
	}
	if len(asked) != len(want) {
		t.Fatalf("asked %+v", asked)
	}
	for _, q := range asked {
		if !reflect.DeepEqual(q.Failure, want[q.Step]) {
			t.Errorf("%s failure %+v, want %+v", q.Step, q.Failure, want[q.Step])
		}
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
}

func TestAFailureSkipsOnlyOnAnExplicitSkip(t *testing.T) {
	for _, a := range []Answer{{Text: "go on"}, {Text: "skip"}, {}, {Action: "investigate"}, {Action: "continue", Text: "go on"}, {Action: ActionFeedback, Text: "fix it"}, {Action: ActionAsk}} {
		h, code, asked := failing(t, a, Answer{Action: ActionSkip})
		if code != 0 || len(asked) != 2 || h.fake.calls["ci"] != 1 || h.fake.calls["after"] != 1 {
			t.Errorf("%+v: exit %d, asked %d times, calls %v", a, code, len(asked), h.fake.calls)
		}
		if !strings.Contains(h.out.String(), "Asking again") {
			t.Errorf("%+v: no line says the answer was refused:\n%s", a, h.out.String())
		}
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

// gateAfterCoder is a step code of the named agent coder, with lifetime
// lifetime, and a shell gate ci that sends the run back to it once.
func gateAfterCoder(lifetime, ci string) string {
	return named(lifetime) + coderStep("code", "") +
		"\n[[step.ci]]\nkind = \"shell-gate\"\ndescription = \"Runs it.\"\nrun = [\"true\"]\naccept_exit = [0]\nneeds = [\"code\"]\non_fail = \"code\"\nmax_loops = 1\n" + ci + "\n" +
		shell("after", `needs = ["ci"]`)
}

func answering(asked *[]Question, answers ...Answer) Attention {
	return answerFunc(func(_ context.Context, q Question) (Answer, error) {
		*asked = append(*asked, q)
		if len(*asked) > len(answers) {
			return Answer{Action: ActionStop}, nil
		}
		return answers[len(*asked)-1], nil
	})
}

func TestAGateWithALiveAgentTakesAsksAndFeedback(t *testing.T) {
	p := newPoolRun(t, gateAfterCoder("step", "max_retries = 1"))
	p.shell.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("tests failed")} }
	var asked []Question
	p.e.Attention = answering(&asked, Answer{Action: ActionAsk, Text: "why?"}, Answer{Action: ActionFeedback, Text: " fix the nil check "}, Answer{Action: ActionSkip})
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(asked) != 3 {
		t.Fatalf("asked %d times", len(asked))
	}
	want := [][]string{{"retry", "skip", "stop", "feedback", "ask"}, {"retry", "skip", "stop", "feedback", "ask"}, {"skip", "stop", "ask"}}
	for i, q := range asked {
		if !slices.Equal(q.Choices, want[i]) {
			t.Errorf("question %d offers %v, want %v", i+1, q.Choices, want[i])
		}
	}
	if asked[0].Failure.Reply != "" || asked[1].Failure.Reply != "reply 1" {
		t.Errorf("replies %q, %q", asked[0].Failure.Reply, asked[1].Failure.Reply)
	}
	if len(p.runner.sessions) != 1 {
		t.Fatalf("%d sessions", len(p.runner.sessions))
	}
	heard := p.runner.sessions[0].heard
	if len(heard) != 2 || !strings.Contains(heard[0], "asks: why?") || !strings.Contains(heard[0], "tests failed") ||
		!strings.Contains(heard[1], "A person reviewed the failure and says: fix the nil check") {
		t.Errorf("the session heard %q", heard)
	}
	if p.runner.calls["code"] != 2 || p.shell.calls["ci"] != 3 || p.shell.calls["after"] != 1 {
		t.Errorf("code ran %d times, calls %v", p.runner.calls["code"], p.shell.calls)
	}
	var retries int
	for _, ev := range p.ev.list {
		if ev.Step == "ci" {
			retries = ev.Retry
		}
	}
	if retries != 1 {
		t.Errorf("ci spent %d retries, want the feedback's one", retries)
	}
}

func TestAnAskWithNoTextAsksAboutTheError(t *testing.T) {
	p := newPoolRun(t, gateAfterCoder("run", ""))
	p.shell.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("tests failed")} }
	var asked []Question
	p.e.Attention = answering(&asked, Answer{Action: ActionAsk}, Answer{Action: ActionFeedback}, Answer{Action: ActionStop})
	if code := p.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	heard := p.runner.sessions[0].heard
	if len(heard) != 1 || !strings.Contains(heard[0], "Step ci failed: tests failed") || !strings.Contains(heard[0], "Why did it fail?") {
		t.Errorf("the session heard %q: feedback with no text must not reach it", heard)
	}
	if len(asked) != 3 || p.shell.calls["ci"] != 2 {
		t.Errorf("asked %d times, ci ran %d times", len(asked), p.shell.calls["ci"])
	}
}

func TestOnlyAGateWithALiveAgentOffersFeedbackAndAsk(t *testing.T) {
	for name, c := range map[string]struct {
		text string
		fail string
		exit bool
	}{
		"a shell step after the agent": {text: named("run") + coderStep("code", "") + shell("ci", `needs = ["code"]`), fail: "ci"},
		"the agent step itself":        {text: named("run") + coderStep("code", ""), fail: "code"},
		"a gate whose agent exited":    {text: gateAfterCoder("run", ""), fail: "ci", exit: true},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPoolRun(t, c.text)
			fail := func(context.Context, *Task, int) Result {
				p.runner.mu.Lock()
				for _, s := range p.runner.sessions {
					s.exited.Store(c.exit)
				}
				p.runner.mu.Unlock()
				return Result{Err: errors.New("broken")}
			}
			if c.fail == "code" {
				p.runner.fn["code"] = fail
			} else {
				p.shell.fn[c.fail] = fail
			}
			var asked []Question
			p.e.Attention = answering(&asked, Answer{Action: ActionSkip})
			if code := p.run(); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if len(asked) != 1 || !slices.Equal(asked[0].Choices, FailureChoices) {
				t.Errorf("asked %+v", asked)
			}
		})
	}
}
