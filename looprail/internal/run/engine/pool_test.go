package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

func at(i int) *int { return &i }

func TestSessionKeys(t *testing.T) {
	run := []Place{{Step: "run", Item: at(0)}}
	cases := []struct {
		name string
		a, b string
		same bool
	}{
		{"a step keeps its key over on_fail loops", SessionKey("step", "coder", nil, "code", nil), SessionKey("step", "coder", nil, "code", nil), true},
		{"a step item keeps its key", SessionKey("step", "coder", nil, "code", at(1)), SessionKey("step", "coder", nil, "code", at(1)), true},
		{"sibling items of a step differ", SessionKey("step", "coder", nil, "code", at(0)), SessionKey("step", "coder", nil, "code", at(1)), false},
		{"two steps differ", SessionKey("step", "coder", nil, "code", nil), SessionKey("step", "coder", nil, "docs", nil), false},
		{"other agents differ", SessionKey("step", "coder", nil, "code", nil), SessionKey("step", "fixer", nil, "code", nil), false},
		{"a step under nested items differs per item", SessionKey("step", "coder", run, "code", nil), SessionKey("step", "coder", []Place{{Step: "run", Item: at(1)}}, "code", nil), false},
		{"steps of one item share", SessionKey("item", "coder", run, "code", nil), SessionKey("item", "coder", run, "docs", nil), true},
		{"sibling items differ", SessionKey("item", "coder", run, "code", nil), SessionKey("item", "coder", []Place{{Step: "run", Item: at(1)}}, "code", nil), false},
		{"an item ignores a looprail step with no items", SessionKey("item", "coder", []Place{{Step: "outer"}, {Step: "run", Item: at(0)}}, "code", nil), SessionKey("item", "coder", run, "docs", nil), true},
		{"a nested for_each item is its own", SessionKey("item", "coder", run, "code", at(2)), SessionKey("item", "coder", run, "code", at(3)), false},
		{"item agents differ by name", SessionKey("item", "coder", run, "code", nil), SessionKey("item", "fixer", run, "code", nil), false},
		{"a run agent is one session everywhere", SessionKey("run", "coder", run, "code", at(1)), SessionKey("run", "coder", nil, "docs", nil), true},
		{"run agents differ by name", SessionKey("run", "coder", nil, "code", nil), SessionKey("run", "fixer", nil, "code", nil), false},
		{"lifetimes differ", SessionKey("run", "coder", nil, "code", nil), SessionKey("item", "coder", nil, "code", nil), false},
	}
	for _, c := range cases {
		if got := c.a == c.b; got != c.same {
			t.Errorf("%s: %q and %q, same %v", c.name, c.a, c.b, got)
		}
	}
}

type fakeSession struct {
	closed, exited atomic.Bool
	mu             sync.Mutex
	heard          []string
}

func (s *fakeSession) Close() error { s.closed.Store(true); return nil }
func (s *fakeSession) Exited() bool { return s.exited.Load() }

func (s *fakeSession) Talk(_ context.Context, text string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heard = append(s.heard, text)
	return fmt.Sprintf(" reply %d \n", len(s.heard)), nil
}

// sessionRunner uses the step's pooled session, starting one when there is
// none, and then runs the step's fn.
type sessionRunner struct {
	mu       sync.Mutex
	sessions []*fakeSession
	used     map[string][]*fakeSession
	busy     int
	most     int
	fn       map[string]func(context.Context, *Task, int) Result
	calls    map[string]int
}

func newSessionRunner() *sessionRunner {
	return &sessionRunner{used: map[string][]*fakeSession{}, fn: map[string]func(context.Context, *Task, int) Result{}, calls: map[string]int{}}
}

func (r *sessionRunner) Run(ctx context.Context, t *Task) Result {
	r.mu.Lock()
	r.busy++
	r.most = max(r.most, r.busy)
	r.calls[t.Step.Name]++
	call, fn := r.calls[t.Step.Name], r.fn[t.Step.Name]
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.busy--
		r.mu.Unlock()
	}()
	sessSpec := SessionSpec{Cwd: t.Cwd}
	s, _ := t.Session.Session(sessSpec).(*fakeSession)
	if s == nil {
		s = &fakeSession{}
		t.Session.Keep(sessSpec, s)
		r.mu.Lock()
		r.sessions = append(r.sessions, s)
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.used[t.Step.Name] = append(r.used[t.Step.Name], s)
	r.mu.Unlock()
	if fn == nil {
		return Result{}
	}
	return fn(ctx, t, call)
}

func named(lifetime string) string {
	return "\n[agents.coder]\nlifetime = \"" + lifetime + "\"\n\n[[agents.coder.llm]]\nprovider = \"claude\"\n"
}

func coderStep(name, body string) string {
	return "\n[[step." + name + "]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { name = \"coder\" }\nbrief = \"b.md\"\n" + body + "\n"
}

type poolRun struct {
	t      *testing.T
	e      *Engine
	runner *sessionRunner
	shell  *fake
	ev     *events
}

func newPoolRun(t *testing.T, text string) *poolRun {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("do it"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"t\"\n"+text), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	p := &poolRun{t: t, runner: newSessionRunner(), shell: newFake(), ev: &events{}}
	p.e = &Engine{
		File: f, Inputs: map[string]any{}, Limits: f.Limits, Observer: p.ev, RunDir: t.TempDir(),
		Runners: map[string]Runner{spec.KindAgent: p.runner, spec.KindShell: p.shell, spec.KindShellGate: p.shell},
	}
	return p
}

func (p *poolRun) run() int { return p.e.Run(context.Background()) }

func TestARunAgentIsUsedByOneStepAtATime(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("a", "")+coderStep("b", ""))
	p.e.Pool = NewPool()
	key := SessionKey("run", "coder", nil, "", nil)
	var first atomic.Bool
	wait := func(context.Context, *Task, int) Result {
		if first.CompareAndSwap(false, true) {
			waitfor.WaitFor(t, "the other step to wait for the coder", func() bool { return p.e.Pool.Waiting(key) == 1 })
		}
		return Result{}
	}
	p.runner.fn["a"], p.runner.fn["b"] = wait, wait
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if p.runner.most != 1 {
		t.Errorf("%d steps used the coder at once", p.runner.most)
	}
	if len(p.runner.sessions) != 1 {
		t.Errorf("%d sessions started, want 1", len(p.runner.sessions))
	}
	if p.e.Pool.Live() != 1 {
		t.Errorf("a shared pool keeps the run session for the run that owns it, %d live", p.e.Pool.Live())
	}
	p.e.Pool.Close()
	if !p.runner.sessions[0].closed.Load() || p.e.Pool.Live() != 0 {
		t.Error("closing the pool left a session open")
	}
}

func TestTheRunClosesEveryPooledSession(t *testing.T) {
	text := named("item") + coderStep("a", "") + "\n[agents.fixer]\nlifetime = \"run\"\n\n[[agents.fixer.llm]]\nprovider = \"codex\"\n" +
		"\n[[step.b]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { name = \"fixer\" }\nbrief = \"b.md\"\n"
	p := newPoolRun(t, text)
	p.runner.fn["a"] = func(context.Context, *Task, int) Result {
		waitfor.WaitFor(t, "step b to start its session", func() bool {
			p.runner.mu.Lock()
			defer p.runner.mu.Unlock()
			return len(p.runner.sessions) == 2
		})
		return Result{Err: errors.New("broken")}
	}
	p.run()
	if len(p.runner.sessions) != 2 {
		t.Fatalf("%d sessions started, want 2", len(p.runner.sessions))
	}
	for i, s := range p.runner.sessions {
		if !s.closed.Load() {
			t.Errorf("session %d is still open after the run", i)
		}
	}
}

func TestACancelledRunClosesItsSessions(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("a", "")+shell("b", `needs = ["a"]`))
	ctx, cancel := context.WithCancel(context.Background())
	p.shell.fn["b"] = func(ctx context.Context, _ *Task, _ int) Result {
		cancel()
		<-ctx.Done()
		return Result{Err: ctx.Err()}
	}
	if code := p.e.Run(ctx); code == 0 {
		t.Fatal("a cancelled run passed")
	}
	if len(p.runner.sessions) != 1 || !p.runner.sessions[0].closed.Load() {
		t.Error("the cancelled run left its session open")
	}
}

func TestAStepSessionLivesThroughTheGateQuestion(t *testing.T) {
	p := newPoolRun(t, named("step")+coderStep("code", "")+
		"\n[[step.ci]]\nkind = \"shell-gate\"\ndescription = \"Runs it.\"\nrun = [\"true\"]\naccept_exit = [0]\nneeds = [\"code\"]\non_fail = \"code\"\nmax_loops = 1\n"+
		shell("after", `needs = ["ci"]`))
	p.shell.fn["ci"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("tests failed")} }
	var liveWhileAsked bool
	p.e.Attention = answerFunc(func(context.Context, Question) (Answer, error) {
		liveWhileAsked = !p.runner.sessions[0].closed.Load()
		return Answer{Action: ActionSkip}, nil
	})
	var closedAfter bool
	p.shell.fn["after"] = func(context.Context, *Task, int) Result {
		closedAfter = p.runner.sessions[0].closed.Load()
		return Result{}
	}
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if p.runner.calls["code"] != 2 || len(p.runner.sessions) != 1 {
		t.Errorf("code ran %d times on %d sessions, want twice on one", p.runner.calls["code"], len(p.runner.sessions))
	}
	if !liveWhileAsked {
		t.Error("the coder closed while the gate asked a person")
	}
	if !closedAfter {
		t.Error("the coder stayed open once the answer settled the gate")
	}
}

func TestAStepSessionClosesOnceItsStepSettles(t *testing.T) {
	p := newPoolRun(t, named("step")+coderStep("code", "")+shell("after", `needs = ["code"]`))
	var closed bool
	p.shell.fn["after"] = func(context.Context, *Task, int) Result {
		closed = p.runner.sessions[0].closed.Load()
		return Result{}
	}
	p.run()
	if !closed {
		t.Error("the step session outlived its step")
	}
}

func TestADifferentCwdStartsANewSession(t *testing.T) {
	p := newPoolRun(t, named("item")+coderStep("code", `cwd = "a"`)+coderStep("docs", "needs = [\"code\"]\ncwd = \"b\""))
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(p.runner.sessions) != 2 || !p.runner.sessions[0].closed.Load() {
		t.Fatalf("%d sessions, the first closed %v; want a new one for docs", len(p.runner.sessions), p.runner.sessions[0].closed.Load())
	}
	var why string
	for _, ev := range p.ev.list {
		if ev.Step == "docs" && ev.Session != "" {
			why = ev.Session
		}
	}
	if !strings.Contains(why, "cwd") {
		t.Errorf("the docs step event says %q, want why the session is new", why)
	}
}

func TestAnExitedHarnessStartsANewSession(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("code", "")+coderStep("docs", `needs = ["code"]`))
	p.runner.fn["code"] = func(context.Context, *Task, int) Result {
		p.runner.sessions[0].exited.Store(true)
		return Result{}
	}
	p.run()
	if len(p.runner.sessions) != 2 {
		t.Fatalf("%d sessions, want a new one after the harness exited", len(p.runner.sessions))
	}
	for _, ev := range p.ev.list {
		if ev.Step == "docs" && strings.Contains(ev.Session, "exited") {
			return
		}
	}
	t.Error("no docs event says the harness exited")
}

func TestAnIdleLiveSessionHoldsItsAgentSlot(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("code", "")+shell("idle", `needs = ["code"]`)+coderStep("again", `needs = ["idle"]`))
	p.e.Slots = NewSlots(map[string]int{"agent.claude-agent-acp": 1})
	var idle, again Usage
	p.shell.fn["idle"] = func(context.Context, *Task, int) Result {
		idle = p.e.Slots.Usage()["agent.claude-agent-acp"]
		return Result{}
	}
	p.runner.fn["again"] = func(context.Context, *Task, int) Result {
		again = p.e.Slots.Usage()["agent.claude-agent-acp"]
		return Result{}
	}
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if idle.InUse != 1 {
		t.Errorf("between steps the live coder holds %d slots, want 1", idle.InUse)
	}
	if again.InUse != 1 || again.Waiting != 0 {
		t.Errorf("the coder's next step took another slot: %+v", again)
	}
	if u := p.e.Slots.Usage()["agent.claude-agent-acp"]; u.InUse != 0 {
		t.Errorf("the run ended holding %d slots", u.InUse)
	}
}

func TestFinishedItemsGiveTheirSlotsToWaitingItems(t *testing.T) {
	for _, lifetime := range []string{"step", "item"} {
		t.Run(lifetime, func(t *testing.T) {
			p := newPoolRun(t, named(lifetime)+shell("src", "[step.src.outputs]\nl = { type = \"list\", description = \"The list.\" }")+
				coderStep("code", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\""))
			p.e.Slots = NewSlots(map[string]int{"agent.claude-agent-acp": 1})
			p.shell.fn["src"] = func(context.Context, *Task, int) Result {
				return Result{Outputs: map[string]any{"l": []any{"x", "y", "z"}}}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if code := p.e.Run(ctx); code != 0 {
				t.Fatalf("exit %d: the items waited on the slots of finished ones", code)
			}
			if len(p.runner.sessions) != 3 {
				t.Fatalf("%d sessions, want one per item", len(p.runner.sessions))
			}
			for i, s := range p.runner.sessions[:2] {
				if !s.closed.Load() {
					t.Errorf("session %d is still open", i)
				}
			}
		})
	}
}

func TestAnItemSessionLivesUntilTheItemsLastStep(t *testing.T) {
	p := newPoolRun(t, named("item")+coderStep("code", "")+shell("idle", `needs = ["code"]`)+coderStep("docs", `needs = ["idle"]`)+shell("after", `needs = ["docs"]`))
	var idle, after bool
	p.shell.fn["idle"] = func(context.Context, *Task, int) Result {
		idle = p.runner.sessions[0].closed.Load()
		return Result{}
	}
	p.shell.fn["after"] = func(context.Context, *Task, int) Result {
		after = p.runner.sessions[0].closed.Load()
		return Result{}
	}
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(p.runner.sessions) != 1 || idle {
		t.Errorf("the item session closed before its last step: %d sessions, closed between %v", len(p.runner.sessions), idle)
	}
	if !after {
		t.Error("the item session outlived its last step")
	}
}

func agentOf(lifetime, model string) *spec.NamedAgent {
	return &spec.NamedAgent{Lifetime: lifetime, LLM: []*spec.LLM{{Provider: "claude", Model: model}}}
}

func TestPoolRefusesAChildThatRedefinesAnAgent(t *testing.T) {
	p := NewPool()
	if err := p.Define(map[string]*spec.NamedAgent{"coder": agentOf(spec.LifetimeItem, "opus")}); err != nil {
		t.Fatal(err)
	}
	if err := p.Define(map[string]*spec.NamedAgent{"coder": agentOf(spec.LifetimeItem, "opus"), "helper": agentOf(spec.LifetimeRun, "")}); err != nil {
		t.Errorf("the same agent and a new one: %v", err)
	}
	if err := p.Define(map[string]*spec.NamedAgent{"coder": agentOf(spec.LifetimeRun, "opus")}); err == nil {
		t.Error("another lifetime was accepted")
	}
	if err := p.Define(map[string]*spec.NamedAgent{"coder": agentOf(spec.LifetimeItem, "sonnet")}); err == nil {
		t.Error("another llm was accepted")
	}
}

func TestItemPaths(t *testing.T) {
	within := []Place{{Step: "w", Item: at(2)}, {Step: "loop"}}
	cases := map[string]string{
		ItemPath(nil, "code", nil):    "",
		ItemPath(nil, "each", at(1)):  "each[1]",
		ItemPath(within, "code", nil): "w[2]",
		ItemPath(within, "x", at(0)):  "w[2]/x[0]",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("item path %q, want %q", got, want)
		}
	}
}

func TestPoolClosesTheSessionsOfAnItem(t *testing.T) {
	p := NewPool()
	sessions := map[string]*fakeSession{}
	for _, scope := range []string{"w[0]", "w[0]/x[1]", "w[1]", "w[10]"} {
		s := &fakeSession{}
		sessions[scope] = s
		p.entries["item/coder/"+scope] = &entry{agent: "coder", lifetime: spec.LifetimeItem, scope: scope, scoped: true, sess: s}
	}
	if err := p.CloseItem("w[0]"); err != nil {
		t.Fatal(err)
	}
	for scope, s := range sessions {
		want := strings.HasPrefix(scope, "w[0]")
		if s.closed.Load() != want {
			t.Errorf("closing item w[0]: the session of %s closed %v", scope, s.closed.Load())
		}
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	for scope, s := range sessions {
		if !s.closed.Load() {
			t.Errorf("the session of %s outlived the pool", scope)
		}
	}
}
