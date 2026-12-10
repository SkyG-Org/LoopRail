package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func at(i int) *int { return &i }

// A looprail and the child looprail it runs share the exhausted rows, but
// not the row a same-named agent of the other was last limited on.
func TestLastLimitedRowIsKeptPerLooprail(t *testing.T) {
	x := NewExhaustion()
	row := spec.LLM{Provider: "claude", Model: "opus"}
	child := AgentScope("coder", []Place{{Step: "child", Item: at(1)}})
	x.Exhaust(child, 0, row)
	if !x.Has(row) {
		t.Error("the row is not exhausted run-wide")
	}
	if i, ok := x.Last(child); !ok || i != 0 {
		t.Errorf("the child's last row: %d, %v", i, ok)
	}
	for _, scope := range []string{AgentScope("coder", nil), AgentScope("coder", []Place{{Step: "child", Item: at(2)}}), AgentScope("coder", []Place{{Step: "other"}})} {
		if i, ok := x.Last(scope); ok {
			t.Errorf("%s shares the child's last row %d", scope, i)
		}
	}
}

// Loops and retries are not inputs of a session key, so a step finds its
// session again after either; the engine tests below show both.
func TestSessionKeysTakeNoLoopOrRetry(t *testing.T) {
	under := []Place{{Step: "run", Item: at(0)}}
	cases := []struct {
		name string
		a, b string
		same bool
	}{
		{"a step key names a looprail step with no items", SessionKey("step", "coder", []Place{{Step: "outer"}}, "code", nil), SessionKey("step", "coder", nil, "code", nil), false},
		{"an item key ignores a looprail step with no items", SessionKey("item", "coder", []Place{{Step: "outer"}}, "code", nil), SessionKey("item", "coder", nil, "code", nil), true},
		{"sibling items of a step differ", SessionKey("step", "coder", nil, "code", at(0)), SessionKey("step", "coder", nil, "code", at(1)), false},
		{"two steps differ", SessionKey("step", "coder", nil, "code", nil), SessionKey("step", "coder", nil, "docs", nil), false},
		{"other agents differ", SessionKey("step", "coder", nil, "code", nil), SessionKey("step", "fixer", nil, "code", nil), false},
		{"a step under nested items differs per item", SessionKey("step", "coder", under, "code", nil), SessionKey("step", "coder", []Place{{Step: "run", Item: at(1)}}, "code", nil), false},
		{"steps of one item share", SessionKey("item", "coder", under, "code", nil), SessionKey("item", "coder", under, "docs", nil), true},
		{"sibling items differ", SessionKey("item", "coder", under, "code", nil), SessionKey("item", "coder", []Place{{Step: "run", Item: at(1)}}, "code", nil), false},
		{"an item ignores a looprail step with no items", SessionKey("item", "coder", []Place{{Step: "outer"}, {Step: "run", Item: at(0)}}, "code", nil), SessionKey("item", "coder", under, "docs", nil), true},
		{"a nested for_each item is its own", SessionKey("item", "coder", under, "code", at(2)), SessionKey("item", "coder", under, "code", at(3)), false},
		{"item agents differ by name", SessionKey("item", "coder", under, "code", nil), SessionKey("item", "fixer", under, "code", nil), false},
		{"a run agent is one session everywhere", SessionKey("run", "coder", under, "code", at(1)), SessionKey("run", "coder", nil, "docs", nil), true},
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
	closed, killed, exited atomic.Bool
	mu                     sync.Mutex
	heard                  []string
	tasks                  []*Task
	onTalk                 func()
	// turn, when set, runs in each talk with the task it is bound to
	// and the text it heard.
	turn func(*Task, string)
}

func (s *fakeSession) Close() error { s.closed.Store(true); return nil }
func (s *fakeSession) Kill() error  { s.killed.Store(true); return nil }
func (s *fakeSession) Exited() bool { return s.exited.Load() }

func (s *fakeSession) Talk(_ context.Context, t *Task, text string) (string, error) {
	if s.onTalk != nil {
		s.onTalk()
	}
	if s.turn != nil {
		s.turn(t, text)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heard = append(s.heard, text)
	s.tasks = append(s.tasks, t)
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
	// mcp names the MCP servers a step's session is given, as the agent
	// runner reads them from its environment.
	mcp map[string][]string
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
	if t.Session == nil {
		return r.call(ctx, t, call, fn)
	}
	sessSpec := SessionSpec{Cwd: t.Cwd, Env: t.Step.Env, MCP: r.mcp[t.Step.Name]}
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
	return r.call(ctx, t, call, fn)
}

func (r *sessionRunner) call(ctx context.Context, t *Task, call int, fn func(context.Context, *Task, int) Result) Result {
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
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+text), spec.Source{Dir: dir})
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

// start runs the engine on its own goroutine, so the test's goroutine can
// wait on what its steps do, and sends its exit code. Should the test end
// first, its cleanup cancels the run and waits for it.
func (p *poolRun) start(ctx context.Context) <-chan int {
	ctx, cancel := context.WithCancel(ctx)
	done, ended := make(chan int, 1), make(chan struct{})
	go func() {
		defer close(ended)
		done <- p.e.Run(ctx)
	}()
	p.t.Cleanup(func() {
		cancel()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			p.t.Error("the run did not end once cancelled")
		}
	})
	return done
}

// hold is a step fn that signals it started and blocks until the test calls
// let, or the run is cancelled.
func hold(then Result) (fn func(context.Context, *Task, int) Result, started <-chan struct{}, let func()) {
	start, release := make(chan struct{}), make(chan struct{})
	var once, freed sync.Once
	let = func() { freed.Do(func() { close(release) }) }
	fn = func(ctx context.Context, _ *Task, _ int) Result {
		once.Do(func() { close(start) })
		select {
		case <-release:
			return then
		case <-ctx.Done():
			return Result{Err: ctx.Err()}
		}
	}
	return fn, start, let
}

// startedOrFatal waits for started, failing the test should the run end
// first.
func startedOrFatal(t *testing.T, what string, started <-chan struct{}, done <-chan int) {
	t.Helper()
	select {
	case <-started:
	case code := <-done:
		t.Fatalf("the run exited %d before %s", code, what)
	}
}

func TestARunAgentIsUsedByOneStepAtATime(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("a", "")+coderStep("b", ""))
	p.e.Pool = NewPool()
	key := SessionKey("run", "coder", nil, "", nil)
	var first atomic.Bool
	held, started, let := hold(Result{})
	wait := func(ctx context.Context, task *Task, call int) Result {
		if first.CompareAndSwap(false, true) {
			return held(ctx, task, call)
		}
		return Result{}
	}
	p.runner.fn["a"], p.runner.fn["b"] = wait, wait
	done := p.start(context.Background())
	startedOrFatal(t, "a step used the coder", started, done)
	waitfor.WaitFor(t, "the other step to wait for the coder", func() bool { return p.e.Pool.Waiting(key) == 1 })
	let()
	if code := <-done; code != 0 {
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
	held, started, let := hold(Result{Err: errors.New("broken")})
	p.runner.fn["a"] = held
	done := p.start(context.Background())
	startedOrFatal(t, "step a started", started, done)
	waitfor.WaitFor(t, "step b to start its session", func() bool {
		p.runner.mu.Lock()
		defer p.runner.mu.Unlock()
		return len(p.runner.sessions) == 2
	})
	let()
	<-done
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
	p.wantRenewed("docs", "cwd")
}

// wantRenewed checks that step ran on a new session, the first closed, and
// that its event says the session's what differed.
func (p *poolRun) wantRenewed(step, what string) {
	p.t.Helper()
	if len(p.runner.sessions) != 2 || !p.runner.sessions[0].closed.Load() {
		p.t.Fatalf("%d sessions, the first closed %v; want a new one for %s", len(p.runner.sessions), p.runner.sessions[0].closed.Load(), step)
	}
	var why string
	for _, ev := range p.ev.list {
		if ev.Step == step && ev.Session != "" {
			why = ev.Session
		}
	}
	if !strings.Contains(why, what) {
		p.t.Errorf("the %s step event says %q, want that its %s differ", step, why, what)
	}
}

func TestADifferentEnvStartsANewSession(t *testing.T) {
	p := newPoolRun(t, named("item")+coderStep("code", `env = { MODE = "a" }`)+coderStep("docs", "needs = [\"code\"]\nenv = { MODE = \"b\" }"))
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	p.wantRenewed("docs", "env")
}

func TestTheSameEnvKeepsTheSession(t *testing.T) {
	p := newPoolRun(t, named("item")+coderStep("code", `env = { MODE = "a" }`)+coderStep("docs", "needs = [\"code\"]\nenv = { MODE = \"a\" }"))
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(p.runner.sessions) != 1 {
		t.Errorf("%d sessions, want docs on code's", len(p.runner.sessions))
	}
}

func TestDifferentMCPServersStartANewSession(t *testing.T) {
	p := newPoolRun(t, named("item")+coderStep("code", "")+coderStep("docs", `needs = ["code"]`))
	p.runner.mcp = map[string][]string{"code": {"github"}, "docs": {"github", "linear"}}
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	p.wantRenewed("docs", "MCP servers")
}

func TestARetryKeepsTheSession(t *testing.T) {
	p := newPoolRun(t, named("step")+coderStep("code", "max_retries = 1")+shell("after", `needs = ["code"]`))
	p.runner.fn["code"] = func(_ context.Context, _ *Task, call int) Result {
		if call == 1 {
			return Result{Err: errors.New("broken")}
		}
		return Result{}
	}
	var asked int
	p.e.Attention = answerFunc(func(context.Context, Question) (Answer, error) {
		asked++
		return Answer{Action: ActionRetry}, nil
	})
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if asked != 1 || p.runner.calls["code"] != 2 {
		t.Fatalf("asked %d times, code ran %d times; want one retry", asked, p.runner.calls["code"])
	}
	if len(p.runner.sessions) != 1 || p.runner.used["code"][1] != p.runner.sessions[0] {
		t.Errorf("%d sessions, want the retry on the first", len(p.runner.sessions))
	}
}

func TestACancelledSlotWaitReleasesTheSessionKey(t *testing.T) {
	p := newPoolRun(t, "\n[agents.coder]\nlifetime = \"run\"\n\n[[agents.coder.llm]]\ncommand = [\"x\"]\n"+
		"\n[agents.busy]\nlifetime = \"step\"\n\n[[agents.busy.llm]]\ncommand = [\"x\"]\n"+
		strings.Replace(coderStep("busy", ""), `name = "coder"`, `name = "busy"`, 1)+shell("ready", "")+coderStep("code", `needs = ["ready"]`))
	p.e.Pool = NewPool()
	p.e.Slots = NewSlots(map[string]int{"agent.x": 1})
	key := SessionKey("run", "coder", nil, "", nil)
	// The run cancels each step's context in turn, in no set order. Busy keeps
	// its slot until code has given up its wait, so code never sees a free
	// slot before its own cancel.
	gaveUp := make(chan struct{})
	var waited, closed bool
	p.e.Slots.Observe(func(usage map[string]Usage) {
		if usage["agent.x"].Waiting > 0 {
			waited = true
		} else if waited && !closed {
			closed = true
			close(gaveUp)
		}
	})
	started := make(chan struct{})
	p.runner.fn["busy"] = func(ctx context.Context, _ *Task, _ int) Result {
		close(started)
		<-ctx.Done()
		<-gaveUp
		return Result{Err: ctx.Err()}
	}
	p.shell.fn["ready"] = func(ctx context.Context, _ *Task, _ int) Result {
		select {
		case <-started:
			return Result{}
		case <-ctx.Done():
			return Result{Err: ctx.Err()}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := p.start(ctx)
	startedOrFatal(t, "busy took the slot", started, done)
	waitfor.WaitFor(t, "code to wait for the slot while it holds its key", func() bool {
		p.e.Pool.mu.Lock()
		locked := len(p.e.Pool.locks[key]) == 1
		p.e.Pool.mu.Unlock()
		return locked && p.e.Slots.Usage()["agent.x"].Waiting == 1
	})
	cancel()
	if code := <-done; code == 0 {
		t.Fatal("a cancelled run passed")
	}
	pool := p.e.Pool
	pool.mu.Lock()
	entry, locked, waiting := pool.entries[key], len(pool.locks[key]), pool.waiting[key]
	pool.mu.Unlock()
	if entry != nil || locked != 0 || waiting != 0 {
		t.Errorf("the cancelled wait left an entry %v, the key locked %v and %d waiting", entry != nil, locked != 0, waiting)
	}
	// Busy, a named agent too, opened the one session; code opened none.
	if pool.Live() != 0 || p.runner.calls["code"] != 0 || len(p.runner.sessions) != 1 || len(p.runner.used["code"]) != 0 {
		t.Errorf("%d live, code ran %d times on %d sessions, want busy's one and none for code", pool.Live(), p.runner.calls["code"], len(p.runner.sessions))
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

func TestAnIdleLiveSessionHoldsNoAgentSlot(t *testing.T) {
	p := newPoolRun(t, named("run")+coderStep("code", "")+shell("idle", `needs = ["code"]`)+coderStep("again", `needs = ["idle"]`))
	p.e.Slots = NewSlots(map[string]int{"agent.claude-agent-acp": 1})
	p.e.KindSlots = &KindSlots{Dir: t.TempDir(), Limits: map[string]int{spec.KindLimitAgent: 4}, Poll: 5 * time.Millisecond}
	var idle, again Usage
	var idleKind, againKind int
	p.shell.fn["idle"] = func(context.Context, *Task, int) Result {
		idle = p.e.Slots.Usage()["agent.claude-agent-acp"]
		idleKind = p.e.KindSlots.Running(spec.KindLimitAgent, 4)
		return Result{}
	}
	p.runner.fn["again"] = func(context.Context, *Task, int) Result {
		again = p.e.Slots.Usage()["agent.claude-agent-acp"]
		againKind = p.e.KindSlots.Running(spec.KindLimitAgent, 4)
		return Result{}
	}
	if code := p.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if idle.InUse != 0 || idleKind != 0 {
		t.Errorf("between steps the idle coder holds %d limit slots and %d agent kind slots, want none", idle.InUse, idleKind)
	}
	if again.InUse != 1 || againKind != 1 {
		t.Errorf("the coder's next step holds %d limit slots and %d agent kind slots, want 1 each", again.InUse, againKind)
	}
	if len(p.runner.sessions) != 1 || p.runner.used["again"][0] != p.runner.sessions[0] {
		t.Errorf("%d sessions, want the coder's next step on its first session", len(p.runner.sessions))
	}
	if u := p.e.Slots.Usage()["agent.claude-agent-acp"]; u.InUse != 0 {
		t.Errorf("the run ended holding %d slots", u.InUse)
	}
}

func TestAResumedSessionWaitsForAFreeSlot(t *testing.T) {
	text := named("run") + "\n[agents.reviewer]\nlifetime = \"step\"\n\n[[agents.reviewer.llm]]\nprovider = \"claude\"\n" +
		coderStep("code", "") +
		"\n[[step.review]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { name = \"reviewer\" }\nbrief = \"b.md\"\nneeds = [\"code\"]\n" +
		shell("ready", `needs = ["code"]`) +
		coderStep("fix", `needs = ["ready"]`)
	p := newPoolRun(t, text)
	p.e.Slots = NewSlots(map[string]int{"agent.claude-agent-acp": 1})
	held, reviewing, let := hold(Result{})
	var reviewed atomic.Bool
	p.runner.fn["review"] = func(ctx context.Context, task *Task, call int) Result {
		res := held(ctx, task, call)
		reviewed.Store(true)
		return res
	}
	p.shell.fn["ready"] = func(ctx context.Context, _ *Task, _ int) Result {
		select {
		case <-reviewing:
			return Result{}
		case <-ctx.Done():
			return Result{Err: ctx.Err()}
		}
	}
	var fixWaited bool
	p.runner.fn["fix"] = func(context.Context, *Task, int) Result {
		fixWaited = reviewed.Load()
		return Result{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := p.start(ctx)
	startedOrFatal(t, "the reviewer started", reviewing, done)
	waitfor.WaitFor(t, "the coder's next step to wait for the slot", func() bool {
		return p.e.Slots.Usage()["agent.claude-agent-acp"].Waiting == 1
	})
	let()
	if code := <-done; code != 0 {
		t.Fatalf("exit %d: the idle coder starved the reviewer", code)
	}
	if p.runner.most != 1 {
		t.Errorf("%d agent steps ran at once, want 1", p.runner.most)
	}
	if !fixWaited {
		t.Error("the coder's next step ran before the reviewer gave the slot back")
	}
	if len(p.runner.sessions) != 2 || p.runner.used["fix"][0] != p.runner.used["code"][0] {
		t.Errorf("%d sessions, want fix on code's session", len(p.runner.sessions))
	}
}

func TestPausedItemSessionsDoNotStarveTheItemsSteps(t *testing.T) {
	const items, slots = 4, 3
	text := named("item") + "\n[agents.reviewer]\nlifetime = \"step\"\n\n[[agents.reviewer.llm]]\nprovider = \"claude\"\n" +
		shell("src", "[step.src.outputs]\nl = { description = \"The list.\", schema = { type = \"array\" } }") +
		coderStep("code", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\"") +
		"\n[[step.review]]\nkind = \"agent\"\ndescription = \"Runs it.\"\nagent = { name = \"reviewer\" }\nbrief = \"b.md\"\nneeds = [\"code\"]\nfor_each = \"{{ steps.src.outputs.l }}\"\n" +
		coderStep("fix", "needs = [\"review\"]\nfor_each = \"{{ steps.src.outputs.l }}\"")
	p := newPoolRun(t, text)
	p.e.Slots = NewSlots(map[string]int{"agent.claude-agent-acp": slots})
	p.shell.fn["src"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"l": []any{"a", "b", "c", "d"}}}
	}
	var mu sync.Mutex
	coded, fixed := map[int]*fakeSession{}, map[int]*fakeSession{}
	record := func(to map[int]*fakeSession) func(context.Context, *Task, int) Result {
		return func(_ context.Context, task *Task, _ int) Result {
			s, _ := task.Session.Session(SessionSpec{Cwd: task.Cwd}).(*fakeSession)
			mu.Lock()
			to[task.Index] = s
			mu.Unlock()
			return Result{}
		}
	}
	p.runner.fn["code"], p.runner.fn["fix"] = record(coded), record(fixed)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if code := p.e.Run(ctx); code != 0 {
		t.Fatalf("exit %d: the paused coders starved the reviews", code)
	}
	if p.runner.most > slots {
		t.Errorf("%d agent steps ran at once, want at most %d", p.runner.most, slots)
	}
	for i := range items {
		if coded[i] == nil || fixed[i] != coded[i] {
			t.Errorf("item %d fixed on another session than it coded on", i)
		}
	}
}

func TestFinishedItemsCloseTheirSessions(t *testing.T) {
	for _, lifetime := range []string{"step", "item"} {
		t.Run(lifetime, func(t *testing.T) {
			p := newPoolRun(t, named(lifetime)+shell("src", "[step.src.outputs]\nl = { description = \"The list.\", schema = { type = \"array\" } }")+
				coderStep("code", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\"")+shell("after", `needs = ["code"]`))
			p.e.Pool = NewPool()
			p.shell.fn["src"] = func(context.Context, *Task, int) Result {
				return Result{Outputs: map[string]any{"l": []any{"x", "y", "z"}}}
			}
			var open []int
			live := -1
			p.shell.fn["after"] = func(context.Context, *Task, int) Result {
				for i, s := range p.runner.sessions {
					if !s.closed.Load() {
						open = append(open, i)
					}
				}
				live = p.e.Pool.Live()
				return Result{}
			}
			if code := p.run(); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if len(p.runner.sessions) != 3 {
				t.Fatalf("%d sessions, want one per item", len(p.runner.sessions))
			}
			if len(open) != 0 || live != 0 {
				t.Errorf("while the run went on, sessions %v were open and the pool held %d live, want every item's closed", open, live)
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
	for range 5 {
		if err := p.Define(map[string]*spec.NamedAgent{"coder": agentOf(spec.LifetimeRun, "opus"), "a": agentOf(spec.LifetimeRun, ""), "b": agentOf(spec.LifetimeStep, ""), "c": agentOf(spec.LifetimeItem, "")}); err == nil {
			t.Fatal("a conflicting child was accepted")
		}
	}
	for _, name := range []string{"a", "b", "c"} {
		if p.agents[name] != nil {
			t.Errorf("a rejected child left agent %s defined", name)
		}
	}
	if err := p.Define(map[string]*spec.NamedAgent{"a": agentOf(spec.LifetimeStep, "")}); err != nil || p.agents["a"] == nil {
		t.Errorf("a new agent after a rejected child: %v", err)
	}
}

func TestItemPaths(t *testing.T) {
	within := []Place{{Step: "w", Item: at(2)}, {Step: "loop"}}
	cases := []struct {
		within []Place
		step   string
		item   *int
		want   string
	}{
		{nil, "code", nil, ""},
		{nil, "each", at(1), "each[1]"},
		{within, "code", nil, "w[2]"},
		{within, "x", nil, "w[2]"},
		{within, "x", at(0), "w[2]/x[0]"},
	}
	for _, c := range cases {
		item := "nil"
		if c.item != nil {
			item = fmt.Sprint(*c.item)
		}
		if got := ItemPath(c.within, c.step, c.item); got != c.want {
			t.Errorf("ItemPath(%d places, %q, %s) = %q, want %q", len(c.within), c.step, item, got, c.want)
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

func TestASessionServesAStepThatKeepsEveryTmpdirPath(t *testing.T) {
	live := SessionSpec{Tmpdirs: map[string]string{"TMPDIR": "/l/0", "GOCACHE": "/l/1"}}
	for _, tc := range []struct {
		name    string
		step    map[string]string
		differs string
		unseen  []string
	}{
		{"the same folders", map[string]string{"TMPDIR": "/l/0", "GOCACHE": "/l/1"}, "", nil},
		{"an extra folder", map[string]string{"TMPDIR": "/l/0", "GOCACHE": "/l/1", "EXTRA": "/c/0"}, "", []string{"EXTRA"}},
		{"a folder moved", map[string]string{"TMPDIR": "/c/0", "GOCACHE": "/l/1"}, "tmpdirs", nil},
		{"a folder missing", map[string]string{"TMPDIR": "/l/0", "EXTRA": "/c/0"}, "tmpdirs", []string{"EXTRA"}},
		{"no folders", nil, "tmpdirs", nil},
	} {
		step := SessionSpec{Tmpdirs: tc.step}
		if got := live.differs(step); got != tc.differs {
			t.Errorf("%s: differs %q, want %q", tc.name, got, tc.differs)
		}
		if got := live.unseen(step); !slices.Equal(got, tc.unseen) {
			t.Errorf("%s: unseen %q, want %q", tc.name, got, tc.unseen)
		}
	}
	if got := (SessionSpec{}).differs(SessionSpec{Tmpdirs: map[string]string{"TMPDIR": "/c/0"}}); got != "" {
		t.Errorf("a session with no folders serves a step with some: differs %q", got)
	}
}
