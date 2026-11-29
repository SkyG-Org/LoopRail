package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

type summaryCall struct {
	agent, dir, failed, failure string
}

type fixCall struct {
	agent, dir, cwd string
	inv             Investigation
}

// liveFake is a named agent's pooled session that a failure prompts in
// place.
type liveFake struct {
	mu        sync.Mutex
	summaries []summaryCall
	fixes     []fixCall
	summarise func(context.Context) (string, error)
	fix       func(context.Context, Investigation) (string, error)
	closed    atomic.Bool
}

func (s *liveFake) Close() error { s.closed.Store(true); return nil }
func (s *liveFake) Exited() bool { return false }

func (s *liveFake) Summarise(ctx context.Context, t *Task, failed *spec.Step, failure error) (string, error) {
	s.mu.Lock()
	s.summaries = append(s.summaries, summaryCall{t.Step.Name, t.Dir, failed.Name, failure.Error()})
	s.mu.Unlock()
	t.Spent(Spend{In: 5, Out: 3, Ended: true})
	return s.summarise(ctx)
}

func (s *liveFake) Fix(ctx context.Context, t *Task, inv Investigation) (string, error) {
	s.mu.Lock()
	s.fixes = append(s.fixes, fixCall{t.Step.Name, t.Dir, t.Cwd, inv})
	s.mu.Unlock()
	return s.fix(ctx, inv)
}

// pooledAgent keeps live in the lease of each step that names an agent,
// then runs the step's fn.
type pooledAgent struct {
	*fake
	live *liveFake
}

func (p pooledAgent) Run(ctx context.Context, t *Task) Result {
	if t.Session != nil {
		sessSpec := SessionSpec{Cwd: t.Cwd}
		if t.Session.Session(sessSpec) == nil {
			t.Session.Keep(sessSpec, p.live)
		}
	}
	return p.fake.Run(ctx, t)
}

// inlineAgentStep is a step on an inline agent, which starts no session: the tests
// of an agent with no live session use it, and task 2.1 removes them with the
// inline agent.
func inlineAgentStep(name, body string) string {
	return "\n[[step." + name + "]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { command = [\"x\"] }\nbrief = \"b.md\"\n" + body + "\n"
}

// liveHarness runs text with a pooled session for its named agents, and
// answers the questions in turn with answers; further ones are answered
// stop.
func liveHarness(t *testing.T, text string, answers ...Answer) (*harness, *liveFake, *[]Question) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("do it"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"t\"\n"+text), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	live := &liveFake{
		summarise: func(context.Context) (string, error) { return "a summary", nil },
		fix:       func(context.Context, Investigation) (string, error) { return "fixed it", nil },
	}
	h.extra = map[string]Runner{spec.KindAgent: pooledAgent{h.fake, live}}
	asked := &[]Question{}
	h.att = answering(asked, answers...)
	return h, live, asked
}

func TestAFailedShellStepGetsASummaryFromTheLiveSessionOfTheAgentItNeeds(t *testing.T) {
	h, live, asked := liveHarness(t, named("run")+coderStep("code", "")+shell("lint", `needs = ["code"]`)+shell("ci", `needs = ["lint"]`)+shell("after", `needs = ["ci"]`), Answer{Action: ActionSkip})
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result {
		return Result{Err: &CommandError{Msg: "run[0] exited 1", Output: "FAIL TestLogin"}}
	}
	live.summarise = func(context.Context) (string, error) {
		return "TestLogin fails: the login handler lost its nil check.\n", nil
	}
	if code := h.run(); code != 0 || h.fake.calls["after"] != 1 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if len(*asked) != 1 || (*asked)[0].Failure.Summary != "TestLogin fails: the login handler lost its nil check." {
		t.Fatalf("asked %+v", *asked)
	}
	ciDir := filepath.Join(h.runDir, "steps", "ci", "1")
	want := summaryCall{agent: "code", dir: filepath.Join(ciDir, "summary-1"), failed: "ci", failure: "run[0] exited 1\nFAIL TestLogin"}
	if len(live.summaries) != 1 || live.summaries[0] != want {
		t.Errorf("summarise calls %+v, want %+v", live.summaries, want)
	}
	b, err := os.ReadFile(filepath.Join(ciDir, FailureSummaryFile))
	if err != nil || string(b) != "TestLogin fails: the login handler lost its nil check.\n" {
		t.Errorf("%s: %v %q", FailureSummaryFile, err, b)
	}
	if tok := h.state("code").Tokens; tok == nil || tok.In != 5 || tok.Out != 3 {
		t.Errorf("the summary's tokens count on the agent step: %+v", tok)
	}
}

func TestASummaryThatTimesOutCouldNotBeGenerated(t *testing.T) {
	h, live, asked := liveHarness(t, named("run")+coderStep("code", "")+shell("ci", `needs = ["code"]`)+shell("after", `needs = ["ci"]`), Answer{Action: ActionSkip})
	h.summaryWait = 50 * time.Millisecond
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("exit 1")} }
	live.summarise = func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}
	if code := h.run(); code != 0 || h.fake.calls["after"] != 1 {
		t.Fatalf("exit %d, calls %v", code, h.fake.calls)
	}
	if len(*asked) != 1 || *(*asked)[0].Failure != (Failure{Error: "exit 1", Log: filepath.Join(h.runDir, "logs", "0001", "ci~1"), Summary: NoSummary}) || !strings.HasPrefix((*asked)[0].Ask, "Step ci failed: exit 1.") {
		t.Fatalf("asked %+v", *asked)
	}
	if _, err := os.Stat(filepath.Join(h.runDir, "steps", "ci", "1", FailureSummaryFile)); !os.IsNotExist(err) {
		t.Errorf("%s: %v", FailureSummaryFile, err)
	}
}

func TestAFailureWithNoAgentUpstreamHasNoSummary(t *testing.T) {
	h, live, asked := liveHarness(t, named("run")+coderStep("code", "")+shell("ci", ""), Answer{Action: ActionSkip})
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("exit 1")} }
	if code := h.run(); code != 0 || len(*asked) != 1 || (*asked)[0].Failure.Summary != "" || len(live.summaries) != 0 {
		t.Fatalf("exit %d, asked %+v, summarise calls %+v", code, *asked, live.summaries)
	}
}

func TestAnUpstreamAgentWithNoLiveSessionGivesNoSummary(t *testing.T) {
	h, live, asked := liveHarness(t, inlineAgentStep("code", "")+shell("ci", `needs = ["code"]`), Answer{Action: ActionSkip})
	h.fake.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("exit 1")} }
	if code := h.run(); code != 0 || len(*asked) != 1 || (*asked)[0].Failure.Summary != "" || len(live.summaries) != 0 {
		t.Fatalf("exit %d, asked %+v, summarise calls %+v", code, *asked, live.summaries)
	}
	if _, err := os.Stat(filepath.Join(h.runDir, "steps", "ci", "1", "summary-1")); !os.IsNotExist(err) {
		t.Errorf("a summary folder: %v", err)
	}
}

func TestALimitedFailureGetsAFixedSummaryWithoutAPrompt(t *testing.T) {
	h, live, asked := liveHarness(t, named("run")+coderStep("code", ""), Answer{Action: ActionSkip})
	h.fake.fn["code"] = func(context.Context, *Task, int) Result {
		return Result{Err: errors.New("the harness hit a usage limit: rate limited"), Limited: true}
	}
	if code := h.run(); code != 0 || len(*asked) != 1 || (*asked)[0].Failure.Summary != LimitedSummary {
		t.Fatalf("exit %d, asked %+v", code, *asked)
	}
	if len(live.summaries) != 0 || len(live.fixes) != 0 {
		t.Errorf("the session was prompted: %+v %+v", live.summaries, live.fixes)
	}
}

func TestAFailedAgentStepAsksItsOwnSessionForASummary(t *testing.T) {
	h, live, asked := liveHarness(t, named("step")+coderStep("code", ""), Answer{Action: ActionSkip})
	var wait time.Duration
	h.fake.fn["code"] = func(_ context.Context, task *Task, _ int) Result {
		wait = task.SummaryWait
		return Result{Err: errors.New("no JSON"), Summary: "it ran out of turns"}
	}
	if code := h.run(); code != 0 || len(*asked) != 1 || (*asked)[0].Failure.Summary != "it ran out of turns" || len(live.summaries) != 0 {
		t.Fatalf("exit %d, asked %+v, summarise calls %+v", code, *asked, live.summaries)
	}
	if wait != DefaultSummaryWait || DefaultSummaryWait != 10*time.Second {
		t.Errorf("summary wait %v", wait)
	}
}

func TestAnAgentStepOnFailSendsBackIsNotSummarised(t *testing.T) {
	h, _, _ := liveHarness(t, named("step")+shell("fix", "")+coderStep("code", `needs = ["fix"]`+"\non_fail = \"fix\"\nmax_loops = 1"), Answer{Action: ActionSkip})
	var waits []time.Duration
	h.fake.fn["code"] = func(_ context.Context, task *Task, _ int) Result {
		waits = append(waits, task.SummaryWait)
		return Result{Err: errors.New("no JSON")}
	}
	h.run()
	if len(waits) != 2 || waits[0] != 0 || waits[1] != DefaultSummaryWait {
		t.Errorf("summary waits %v: only the run on_fail no longer takes should summarise", waits)
	}
}
