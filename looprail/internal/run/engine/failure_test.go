package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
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
	h.att = answering(&asked, answers...)
	code := h.run()
	return h, code, asked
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
	if !strings.HasPrefix(q.Ask, "Step ci failed: item 0: run[0] (sh ci.sh) exited 1\nFAIL TestLogin") || !strings.HasSuffix(q.Ask, "\nexit status 1. Continue, or stop?") {
		t.Errorf("ask %q", q.Ask)
	}
}

func TestAnAgentFailureNamesItsLogFolder(t *testing.T) {
	dir := t.TempDir()
	if err := writeFile(dir+"/b.md", "do it"); err != nil {
		t.Fatal(err)
	}
	text := named("step") + coderStep("ci", "") + shell("src", "[step.src.outputs]\nl = { description = \"The list.\", schema = { type = \"array\" } }") +
		coderStep("each", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\"")
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+text), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	h.fake.fn["src"] = func(context.Context, *Task, int) Result { return Result{Outputs: map[string]any{"l": []any{"x"}}} }
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("the agent gave up")} }
	h.fake.fn["each"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("the item failed")} }
	var asked []Question
	h.att = answering(&asked, Answer{Action: ActionSkip}, Answer{Action: ActionSkip})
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
}

// A refused answer is asked again, and the second answer skips.
func TestAFailureAnswers(t *testing.T) {
	const noAction = "the answer names no action"
	for _, c := range []struct {
		answer  Answer
		code    int
		refusal string
	}{
		{Answer{Action: ActionStop}, 1, ""},
		{Answer{Action: ActionSkip, Text: "known flake"}, 0, ""},
		{Answer{Text: "stop"}, 1, ""},
		{Answer{Text: " STOP "}, 1, ""},
		{Answer{Text: "continue"}, 0, noAction},
		{Answer{Text: "skip it"}, 0, noAction},
		{Answer{Text: "skip"}, 0, noAction},
		{Answer{}, 0, noAction},
		{Answer{Action: "investigate"}, 0, `"investigate" is not an action offered`},
		{Answer{Action: "continue", Text: "go on"}, 0, `"continue" is not an action offered`},
		{Answer{Action: ActionFeedback, Text: "fix it"}, 0, `"feedback" is not an action offered`},
		{Answer{Action: ActionAsk}, 0, `"ask" is not an action offered`},
	} {
		h, code, asked := failing(t, c.answer, Answer{Action: ActionSkip})
		wantAsked, wantAfter := 1, 1-c.code
		if c.refusal != "" {
			wantAsked = 2
		}
		if code != c.code || len(asked) != wantAsked || h.fake.calls["ci"] != 1 || h.fake.calls["after"] != wantAfter {
			t.Errorf("%+v: exit %d, asked %d times, calls %v", c.answer, code, len(asked), h.fake.calls)
		}
		refused := "looprail: step ci: " + c.refusal + "; choose retry, skip, stop. Asking again.\n"
		if got := strings.Contains(h.out.String(), refused); got != (c.refusal != "") {
			t.Errorf("%+v: the output, refusing %v:\n%s", c.answer, got, h.out.String())
		}
	}
}

func TestFailureChoices(t *testing.T) {
	for _, c := range []struct {
		canRetry, live bool
		want           []string
	}{
		{true, false, []string{"retry", "skip", "stop"}},
		{false, false, []string{"skip", "stop"}},
		{true, true, []string{"retry", "skip", "stop", "feedback", "ask"}},
		{false, true, []string{"skip", "stop", "ask"}},
	} {
		if got := failureChoices(c.canRetry, c.live); !slices.Equal(got, c.want) {
			t.Errorf("canRetry %v, live %v: %v, want %v", c.canRetry, c.live, got, c.want)
		}
	}
	failureChoices(true, true)
	if !slices.Equal(FailureChoices, []string{"retry", "skip", "stop"}) || !slices.Equal(FinalChoices, []string{"skip", "stop"}) {
		t.Errorf("failureChoices changed the shared lists: %v, %v", FailureChoices, FinalChoices)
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

// answering records each question in asked and answers them in turn with
// answers, and with stop once they run out. The engine asks from a
// goroutine per failed step, so steps failing at once ask at once; read
// asked once the run has ended.
func answering(asked *[]Question, answers ...Answer) Attention {
	var mu sync.Mutex
	return answerFunc(func(_ context.Context, q Question) (Answer, error) {
		mu.Lock()
		defer mu.Unlock()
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
	for i, task := range p.runner.sessions[0].tasks {
		if task == nil || task.Step.Name != "code" || task.Log == nil {
			t.Errorf("talk %d was bound to %+v, want a task of the code step", i+1, task)
		}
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

// perItemGate is a for_each step code of the named agent coder and a
// for_each gate ci over the same list, sending the run back to it once:
// gate is ci's kind and the rest of its table, and after any steps that
// follow it.
func perItemGate(lifetime, gate, after string) string {
	return named(lifetime) + shell("src", "[step.src.outputs]\nl = { description = \"The list.\", schema = { type = \"array\" } }") +
		coderStep("code", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\"") +
		"\n[[step.ci]]\ndescription = \"Runs it.\"\nneeds = [\"code\"]\nfor_each = \"{{ steps.src.outputs.l }}\"\non_fail = \"code\"\nmax_loops = 1\n" + gate + "\n" + after
}

// A failed item's session lives on while its gate asks about it: the gate's
// own, under "step", and the one a later step of the item still needs,
// under "item". The person talks to that item's session.
func TestAPerItemGateOffersAskAndFeedback(t *testing.T) {
	each := "for_each = \"{{ steps.src.outputs.l }}\""
	for name, c := range map[string]struct {
		text   string
		talker string
	}{
		"step": {text: perItemGate("step", "kind = \"agent-gate\"\nagent = { name = \"coder\" }\nbrief = \"b.md\"\naccept = \"it passes\"", ""), talker: "ci"},
		"item": {text: perItemGate("item", "kind = \"shell-gate\"\nrun = [\"true\"]\naccept_exit = [0]", coderStep("fix", "needs = [\"ci\"]\n"+each)), talker: "code"},
		"run":  {text: perItemGate("run", "kind = \"shell-gate\"\nrun = [\"true\"]\naccept_exit = [0]", ""), talker: "code"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPoolRun(t, c.text)
			p.e.Runners[spec.KindAgentGate] = p.runner
			p.shell.fn["src"] = func(context.Context, *Task, int) Result {
				return Result{Outputs: map[string]any{"l": []any{"a", "b", "c"}}}
			}
			var mu sync.Mutex
			sessions := map[int]*fakeSession{}
			ci := func(_ context.Context, task *Task, _ int) Result {
				if task.Index == 1 {
					return Result{Err: errors.New("tests failed")}
				}
				return Result{Accepted: true}
			}
			record := func(next func(context.Context, *Task, int) Result) func(context.Context, *Task, int) Result {
				return func(ctx context.Context, task *Task, call int) Result {
					s, _ := task.Session.Session(SessionSpec{Cwd: task.Cwd}).(*fakeSession)
					mu.Lock()
					sessions[task.Index] = s
					mu.Unlock()
					return next(ctx, task, call)
				}
			}
			pass := func(context.Context, *Task, int) Result { return Result{} }
			if c.talker == "ci" {
				p.runner.fn["ci"] = record(ci)
			} else {
				p.shell.fn["ci"], p.runner.fn["code"] = ci, record(pass)
			}
			var asked []Question
			p.e.Attention = answering(&asked, Answer{Action: ActionAsk, Text: "why?"})
			if code := p.run(); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if len(asked) != 2 || !slices.Contains(asked[0].Choices, ActionAsk) || !slices.Contains(asked[0].Choices, ActionFeedback) || asked[1].Failure.Reply != "reply 1" {
				t.Fatalf("asked %+v", asked)
			}
			steps := filepath.Join(p.e.RunDir, "steps", c.talker)
			if name == "run" {
				if len(p.runner.sessions) != 1 || len(p.runner.sessions[0].heard) != 1 {
					t.Fatalf("the run's one coder did not hear the question")
				}
				if dir := p.runner.sessions[0].tasks[0].Dir; filepath.Base(dir) != "ask-1" || filepath.Dir(filepath.Dir(dir)) != steps {
					t.Errorf("the run's talk logged in %s, want ask-1 in the folder of a loop of %s", dir, steps)
				}
				return
			}
			for i, s := range sessions {
				if want := map[bool]int{true: 1}[i == 1]; len(s.heard) != want {
					t.Errorf("item %d's session heard %q", i, s.heard)
				}
			}
			if task := sessions[1].tasks[0]; task.Step.Name != c.talker || !task.HasItem || task.Index != 1 {
				t.Errorf("the talk was bound to %s item %d, want %s item 1", task.Step.Name, task.Index, c.talker)
			}
			if dir := sessions[1].tasks[0].Dir; !strings.HasSuffix(dir, filepath.Join("items", "1", "ask-1")) || !strings.HasPrefix(dir, steps+string(filepath.Separator)) {
				t.Errorf("item 1's talk logged in %s, want ask-1 in its folder under %s", dir, steps)
			}
		})
	}
}

// coderSession makes the code step's fn record its session's talks with
// onTalk.
func coderSession(p *poolRun, onTalk func()) {
	p.runner.fn["code"] = func(_ context.Context, task *Task, _ int) Result {
		s, _ := task.Session.Session(SessionSpec{Cwd: task.Cwd}).(*fakeSession)
		s.onTalk = onTalk
		return Result{}
	}
}

func TestATalkHoldsTheAgentsSlots(t *testing.T) {
	const key = "agent.claude-agent-acp"
	p := newPoolRun(t, gateAfterCoder("step", ""))
	p.e.Slots = NewSlots(map[string]int{key: 1})
	p.e.KindSlots = &KindSlots{Dir: t.TempDir(), Limits: map[string]int{spec.KindLimitAgent: 1}, Poll: 5 * time.Millisecond}
	p.shell.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("tests failed")} }
	var during Usage
	var duringKind int
	coderSession(p, func() {
		during = p.e.Slots.Usage()[key]
		duringKind = p.e.KindSlots.Running(spec.KindLimitAgent, 1)
	})
	var asked []Question
	p.e.Attention = answering(&asked, Answer{Action: ActionAsk}, Answer{Action: ActionSkip})
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if during.InUse != 1 || duringKind != 1 {
		t.Errorf("the talk held %d limit slots and %d agent kind slots, want 1 each", during.InUse, duringKind)
	}
	if after := p.e.Slots.Usage()[key]; after.InUse != 0 || p.e.KindSlots.Running(spec.KindLimitAgent, 1) != 0 {
		t.Errorf("the run ended holding %d limit slots", after.InUse)
	}
}

func TestATalkWaitsForAFreeSlot(t *testing.T) {
	const key = "agent.claude-agent-acp"
	p := newPoolRun(t, gateAfterCoder("step", ""))
	p.e.Slots = NewSlots(map[string]int{key: 1})
	p.shell.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("tests failed")} }
	var freed, talkedAfter atomic.Bool
	waited := make(chan bool, 1)
	coderSession(p, func() { talkedAfter.Store(freed.Load()) })
	answers := []Answer{{Action: ActionAsk}, {Action: ActionSkip}}
	var asks int
	p.e.Attention = answerFunc(func(ctx context.Context, _ Question) (Answer, error) {
		asks++
		if asks == 1 {
			release, err := p.e.Slots.Acquire(ctx, key)
			if err != nil {
				return Answer{}, err
			}
			go func() {
				waited <- waitfor.Until(func() bool { return p.e.Slots.Usage()[key].Waiting == 1 })
				freed.Store(true)
				release()
			}()
		}
		return answers[min(asks, len(answers))-1], nil
	})
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !<-waited {
		t.Error("the talk never waited for the slot")
	}
	if !talkedAfter.Load() {
		t.Error("the talk ran while another held the agent's only slot")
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

// The wording of a failed step's question is part of what --std clients see.
func TestFailedAskWording(t *testing.T) {
	if got, want := FailedAsk("ci", spec.KindShell, errors.New("exit 1")), "Step ci failed: exit 1. Continue, or stop?"; got != want {
		t.Errorf("FailedAsk = %q, want %q", got, want)
	}
	want := "Step w failed: child.toml exited 1. If you stop, the looprail it runs keeps its checkpoint, and --continue (or runs resume) resumes it where it stopped. Continue, or stop?"
	if got := FailedAsk("w", spec.KindLooprail, errors.New("child.toml exited 1")); got != want {
		t.Errorf("FailedAsk of a looprail step = %q, want %q", got, want)
	}
}

// Review.toml's sort takes each finding whose audit answered a category, and
// its unanswered each finding sort does not: an item whose failure a person
// skipped has no answer in its entry, and no answer equals no category. This
// runs the two whens of .agents/looprails/review.toml on a finding of every
// category of its audit and on one whose audit a person skipped.
func TestReviewSortAndUnansweredSplitTheAuditsFindings(t *testing.T) {
	var review struct {
		Step map[string][]struct {
			When      string
			Questions map[string]struct{ Criteria map[string]string }
		}
	}
	if _, err := toml.DecodeFile(filepath.Join("..", "..", "..", "..", ".agents", "looprails", "review.toml"), &review); err != nil {
		t.Fatal(err)
	}
	categories := slices.Sorted(maps.Keys(review.Step["audit"][0].Questions["audit"].Criteria))
	if len(categories) == 0 {
		t.Fatal("review.toml's audit has no categories")
	}
	enum, _ := json.Marshal(categories)
	h := newHarness(t, "[limits.shell]\nmax_parallel = 1\n"+
		shell("review", "[step.review.outputs]\nclean = { description = \"Whether it is clean.\", schema = { type = \"boolean\" } }")+
		shell("slice", "needs = [\"review\"]\n[step.slice.outputs]\nfindings = { description = \"The findings.\", schema = { type = \"array\" } }")+
		shell("audit", "needs = [\"slice\"]\nfor_each = \"{{ steps.slice.outputs.findings }}\"\n[step.audit.outputs]\naudit = { description = \"The category.\", schema = { type = \"string\", enum = "+string(enum)+" } }")+
		shell("sort", "needs = [\"audit\"]\nfor_each = \"{{ steps.audit.outputs }}\"\nwhen = "+strconv.Quote(review.Step["sort"][0].When))+
		shell("unanswered", "needs = [\"audit\"]\nfor_each = \"{{ steps.audit.outputs }}\"\nwhen = "+strconv.Quote(review.Step["unanswered"][0].When)))
	h.fake.fn["review"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"clean": false}}
	}
	// The skipped finding comes last: a failed item stops the items not yet
	// run, which then have no answer either.
	var findings []any
	for _, c := range categories {
		findings = append(findings, map[string]any{"title": c})
	}
	findings = append(findings, map[string]any{"title": "skipped"})
	h.fake.fn["slice"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"findings": findings}}
	}
	h.fake.fn["audit"] = func(_ context.Context, t *Task, _ int) Result {
		title := t.Item.(map[string]any)["title"]
		if title == "skipped" {
			return Result{Err: errors.New("the decision model did not answer")}
		}
		return Result{Outputs: map[string]any{"audit": title}}
	}
	var mu sync.Mutex
	ran := map[string][]string{}
	record := func(_ context.Context, t *Task, _ int) Result {
		mu.Lock()
		defer mu.Unlock()
		ran[t.Step.Name] = append(ran[t.Step.Name], t.Item.(map[string]any)["title"].(string))
		return Result{}
	}
	h.fake.fn["sort"], h.fake.fn["unanswered"] = record, record
	var asked []Question
	h.att = answering(&asked, Answer{Action: ActionSkip})
	if code := h.run(); code != 0 || len(asked) != 1 {
		t.Fatalf("exit %d, asked %+v", code, asked)
	}
	entries := h.state("audit").Entries
	if got := entries[len(entries)-1]; !reflect.DeepEqual(got, map[string]any{"title": "skipped"}) {
		t.Errorf("the skipped finding's entry %v holds an answer", got)
	}
	slices.Sort(ran["sort"])
	if want := map[string][]string{"sort": categories, "unanswered": {"skipped"}}; !reflect.DeepEqual(ran, want) {
		t.Errorf("ran %v, want %v", ran, want)
	}
}
