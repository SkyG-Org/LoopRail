package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

type fake struct {
	mu    sync.Mutex
	calls map[string]int
	order []string
	fn    map[string]func(ctx context.Context, t *Task, call int) Result
}

func newFake() *fake {
	return &fake{calls: map[string]int{}, fn: map[string]func(context.Context, *Task, int) Result{}}
}

func (f *fake) Run(ctx context.Context, t *Task) Result {
	f.mu.Lock()
	f.calls[t.Step.Name]++
	call := f.calls[t.Step.Name]
	f.order = append(f.order, t.Step.Name)
	fn := f.fn[t.Step.Name]
	f.mu.Unlock()
	if fn == nil {
		return Result{}
	}
	return fn(ctx, t, call)
}

type failoverFake struct {
	*fake
	took chan error
}

func (f failoverFake) Failover(ctx context.Context, t *Task, failure error) Result {
	f.took <- failure
	return Result{Outputs: map[string]any{"message": "fixed"}}
}

// askFunc answers with text, as the action it names when it names one of
// the question's choices.
type askFunc func(context.Context, Question) (string, error)

func (a askFunc) Ask(ctx context.Context, q Question) (Answer, error) {
	text, err := a(ctx, q)
	if slices.Contains(q.Choices, text) {
		return Answer{Action: text}, err
	}
	return Answer{Text: text}, err
}

type events struct{ list []Event }

func (e *events) Changed(ev Event, _ []StepState) { e.list = append(e.list, ev) }

func (e *events) statuses(step string) []string {
	var out []string
	for _, ev := range e.list {
		if ev.Step == step && ev.Item == nil {
			out = append(out, ev.Status)
		}
	}
	return out
}

func load(t *testing.T, text string) *spec.File {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"t\"\n"+text), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

type harness struct {
	t      *testing.T
	f      *spec.File
	fake   *fake
	ev     *events
	ask    askFunc
	att    Attention
	limits map[string]int
	extra  map[string]Runner
	states []StepState
	runDir string
	// summaryWait is the engine's SummaryWait.
	summaryWait time.Duration
	// fixWait is the engine's FixWait.
	fixWait time.Duration
	// out holds what the run wrote to its output.
	out bytes.Buffer
	// operator and resolved are the engine's Operator and Resolved.
	operator Operator
	resolved func(Resolution)
}

func newHarness(t *testing.T, text string) *harness {
	return &harness{t: t, f: load(t, text), fake: newFake(), ev: &events{}}
}

type snapshotObserver struct {
	*events
	last *[]StepState
}

func (s snapshotObserver) Changed(ev Event, st []StepState) {
	s.events.Changed(ev, st)
	*s.last = st
}

func (h *harness) run() int {
	return h.engine().Run(context.Background())
}

// engine is the engine run runs, its run folder made.
func (h *harness) engine() *Engine {
	runners := map[string]Runner{spec.KindShell: h.fake, spec.KindShellGate: h.fake, spec.KindAgent: h.fake, spec.KindHuman: h.fake}
	for k, r := range h.extra {
		runners[k] = r
	}
	h.runDir = h.t.TempDir()
	limits := h.limits
	if limits == nil {
		limits = h.f.Limits
	}
	e := &Engine{
		File: h.f, Inputs: map[string]any{}, Runners: runners, Limits: limits,
		Observer: snapshotObserver{h.ev, &h.states}, RunDir: h.runDir, SummaryWait: h.summaryWait,
		FixWait: h.fixWait, Output: &h.out, Operator: h.operator, Resolved: h.resolved,
	}
	if h.ask != nil {
		e.Attention = h.ask
	}
	if h.att != nil {
		e.Attention = h.att
	}
	return e
}

func (h *harness) state(name string) StepState {
	for _, s := range h.states {
		if s.Name == name {
			return s
		}
	}
	h.t.Fatalf("no state for %s", name)
	return StepState{}
}

func shell(name, body string) string {
	return "\n[[step." + name + "]]\nkind = \"shell\"\ndescription = \"Runs it.\"\nrun = [\"true\"]\n" + body + "\n"
}

func TestImplementSendsFailedChecksBackToTheCoder(t *testing.T) {
	for _, passes := range []int{1, 2, 21, 0} {
		t.Run(fmt.Sprint(passes), func(t *testing.T) {
			f, err := spec.Load("../../../../.agents/looprails/implement.toml")
			if err != nil {
				t.Fatal(err)
			}
			fake := newFake()
			fake.fn["init"] = func(context.Context, *Task, int) Result {
				return Result{Outputs: map[string]any{"base": "tree"}}
			}
			fake.fn["list"] = func(context.Context, *Task, int) Result {
				return Result{Outputs: map[string]any{"checks": []any{map[string]any{"name": "vet"}}}}
			}
			// found reports a failure in every round but the one that passes,
			// so fix runs only after a round that failed.
			fake.fn["found"] = func(_ context.Context, _ *Task, call int) Result {
				failed := call != passes
				report := ""
				if failed {
					report = "## vet"
				}
				return Result{Outputs: map[string]any{"failed": failed, "report": report}}
			}
			fake.fn["ci"] = func(_ context.Context, _ *Task, call int) Result {
				if call == passes {
					return Result{Accepted: true}
				}
				return Result{Err: errors.New("checks failed"), Rejected: true}
			}
			var asked []Question
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			e := Engine{
				File: f, RunDir: t.TempDir(),
				Inputs:  map[string]any{"task": "test", "worktree": ".", "feedback": ""},
				Runners: map[string]Runner{spec.KindShell: fake, spec.KindShellGate: fake, spec.KindAgent: fake, spec.KindLooprail: fake},
				Attention: askFunc(func(_ context.Context, q Question) (string, error) {
					asked = append(asked, q)
					return "stop", nil
				}),
			}
			runs, fixes, wantCode, diffs, questions := passes, passes-1, 0, 1, 0
			if passes == 0 {
				runs, fixes, wantCode, diffs, questions = 21, 21, 1, 0, 1
			}
			if code := e.Run(ctx); code != wantCode {
				t.Fatalf("exit %d, want %d; calls %v", code, wantCode, fake.calls)
			}
			for name, want := range map[string]int{"init": 1, "code": 1, "auto-fixes": runs, "list": runs, "checks": runs, "tests": runs, "found": runs, "fix": fixes, "ci": runs, "diff": diffs} {
				if got := fake.calls[name]; got != want {
					t.Errorf("%s ran %d times, want %d", name, got, want)
				}
			}
			if len(asked) != questions || (questions == 1 && asked[0].Step != "ci") {
				t.Errorf("asked %+v, want %d question from ci", asked, questions)
			}
		})
	}
}

func TestCodeSendsReviewFindingsBackToImplementOnce(t *testing.T) {
	for _, passes := range []int{1, 2, 0} {
		t.Run(fmt.Sprint(passes), func(t *testing.T) {
			f, err := spec.Load("../../../../.agents/looprails/code.toml")
			if err != nil {
				t.Fatal(err)
			}
			fake := newCodeFake()
			fake.fn["reviewed"] = func(_ context.Context, _ *Task, call int) Result {
				if call == passes {
					return Result{Accepted: true}
				}
				return Result{Err: errors.New("must_fix findings"), Rejected: true}
			}
			var asked []Question
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			e := codeEngine(t, f, fake, &asked)
			runs, wantCode, questions := passes, 0, 0
			if passes == 0 {
				runs, wantCode, questions = 2, 1, 1
			}
			if code := e.Run(ctx); code != wantCode {
				t.Fatalf("exit %d, want %d; calls %v", code, wantCode, fake.calls)
			}
			for _, name := range []string{"round", "implement", "sync", "settle", "merged", "review", "findings", "reviewed"} {
				if got := fake.calls[name]; got != runs {
					t.Errorf("%s ran %d times, want %d", name, got, runs)
				}
			}
			if len(asked) != questions || (questions == 1 && asked[0].Step != "reviewed") {
				t.Errorf("asked %+v, want %d question from reviewed", asked, questions)
			}
		})
	}
}

// newCodeFake fakes code.toml's steps: round hands implement one item, sync
// merges nothing, list lists no checks and the gates accept, unless the test
// sets them.
func newCodeFake() *fake {
	fake := newFake()
	fake.fn["round"] = func(context.Context, *Task, int) Result {
		item := map[string]any{"task": "test", "worktree": ".", "feedback": "", "handed_notes": "[]"}
		return Result{Outputs: map[string]any{"items": []any{item}}}
	}
	fake.fn["sync"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"conflicted": false, "open": false, "clean": []any{}}}
	}
	fake.fn["list"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"checks": []any{}}}
	}
	fake.fn["merged"] = func(context.Context, *Task, int) Result { return Result{Accepted: true} }
	fake.fn["reviewed"] = func(context.Context, *Task, int) Result { return Result{Accepted: true} }
	return fake
}

func codeEngine(t *testing.T, f *spec.File, fake *fake, asked *[]Question) Engine {
	return Engine{
		File: f, RunDir: t.TempDir(),
		Inputs:  map[string]any{"task": "test", "worktree": ".", "feedback": "", "merge_main": "Test (#1)"},
		Runners: map[string]Runner{spec.KindShell: fake, spec.KindShellGate: fake, spec.KindLooprail: fake},
		Attention: askFunc(func(_ context.Context, q Question) (string, error) {
			*asked = append(*asked, q)
			return "stop", nil
		}),
	}
}

// A merge of origin/main that the coder must finish goes back to implement
// before the review, at most twice, so the one review sees the merged code.
func TestCodeSendsTheMergeBackToImplementBeforeTheReview(t *testing.T) {
	for _, passes := range []int{1, 2, 3, 0} {
		t.Run(fmt.Sprint(passes), func(t *testing.T) {
			f, err := spec.Load("../../../../.agents/looprails/code.toml")
			if err != nil {
				t.Fatal(err)
			}
			fake := newCodeFake()
			fake.fn["merged"] = func(_ context.Context, _ *Task, call int) Result {
				if call == passes {
					return Result{Accepted: true}
				}
				return Result{Err: errors.New("the merge conflicted"), Rejected: true}
			}
			var asked []Question
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			e := codeEngine(t, f, fake, &asked)
			runs, reviews, wantCode, questions := passes, 1, 0, 0
			if passes == 0 {
				runs, reviews, wantCode, questions = 3, 0, 1, 1
			}
			if code := e.Run(ctx); code != wantCode {
				t.Fatalf("exit %d, want %d; calls %v", code, wantCode, fake.calls)
			}
			for name, want := range map[string]int{"round": runs, "implement": runs, "sync": runs, "settle": runs, "merged": runs, "review": reviews, "findings": reviews, "reviewed": reviews} {
				if got := fake.calls[name]; got != want {
					t.Errorf("%s ran %d times, want %d", name, got, want)
				}
			}
			if len(asked) != questions || (questions == 1 && asked[0].Step != "merged") {
				t.Errorf("asked %+v, want %d question from merged", asked, questions)
			}
		})
	}
}

func TestOrderFollowsNeeds(t *testing.T) {
	h := newHarness(t, shell("c", `needs = ["b"]`)+shell("a", "")+shell("b", `needs = ["a"]`))
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !reflect.DeepEqual(h.fake.order, []string{"a", "b", "c"}) {
		t.Errorf("order %v", h.fake.order)
	}
	if got := h.ev.statuses("b"); !reflect.DeepEqual(got, []string{"running", "passed"}) {
		t.Errorf("b went %v", got)
	}
}

// gate blocks every step it is given until the test lets it go, and tracks
// how many run at once.
type gate struct {
	mu       sync.Mutex
	active   int
	most     int
	entered  chan string
	release  chan struct{}
	finished chan string
}

func newGate() *gate {
	return &gate{entered: make(chan string), release: make(chan struct{}), finished: make(chan string, 16)}
}

func (g *gate) fn(ctx context.Context, t *Task, _ int) Result {
	g.mu.Lock()
	g.active++
	g.most = max(g.most, g.active)
	g.mu.Unlock()
	g.entered <- t.Step.Name
	<-g.release
	g.mu.Lock()
	g.active--
	g.mu.Unlock()
	return Result{}
}

func TestLimitCapsConcurrency(t *testing.T) {
	for _, tt := range []struct {
		name   string
		limits map[string]int
		want   int
	}{
		{name: "file limit", want: 2},
		{name: "caller override", limits: map[string]int{"shell": 3}, want: 3},
		{name: "no cap", limits: map[string]int{}, want: 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			text := "[limits.shell]\nmax_parallel = 2\n"
			for _, s := range []string{"a", "b", "c", "d", "e"} {
				text += shell(s, "")
			}
			h := newHarness(t, text)
			h.limits = tt.limits
			g := newGate()
			for _, s := range []string{"a", "b", "c", "d", "e"} {
				h.fake.fn[s] = g.fn
			}
			done := make(chan int)
			go func() { done <- h.run() }()
			for range tt.want {
				<-g.entered
			}
			for range 5 - tt.want {
				g.release <- struct{}{}
				<-g.entered
			}
			for range tt.want {
				g.release <- struct{}{}
			}
			if code := <-done; code != 0 {
				t.Fatalf("exit %d", code)
			}
			if g.most != tt.want {
				t.Errorf("%d ran at once, want %d", g.most, tt.want)
			}
		})
	}
}

func TestHumanTakesNoSlot(t *testing.T) {
	h := newHarness(t, "[limits.shell]\nmax_parallel = 1\n"+shell("busy", "")+"\n[[step.ask]]\nkind = \"human\"\ndescription = \"Runs ask.\"\nask = \"ok?\"\n")
	g := newGate()
	h.fake.fn["busy"] = g.fn
	asked := make(chan string)
	h.fake.fn["ask"] = func(ctx context.Context, t *Task, _ int) Result {
		asked <- t.Step.Name
		return Result{}
	}
	done := make(chan int)
	go func() { done <- h.run() }()
	<-g.entered
	if got := <-asked; got != "ask" {
		t.Fatalf("asked %s", got)
	}
	g.release <- struct{}{}
	if code := <-done; code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestWhenSkips(t *testing.T) {
	h := newHarness(t, shell("a", "")+
		shell("b", "needs = [\"a\"]\nwhen = \"{{ steps.a.loops == 2 }}\"")+
		shell("c", "needs = [\"b\"]\nwhen = \"{{ steps.b.status == 'skipped' }}\""))
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if h.state("b").Status != Skipped || h.state("c").Status != Passed || h.fake.calls["b"] != 0 {
		t.Errorf("b %+v c %+v", h.state("b"), h.state("c"))
	}
}

func TestOnFailLoopsUntilPass(t *testing.T) {
	h := newHarness(t, shell("code", "")+shell("checks", "needs = [\"code\"]\non_fail = \"code\"")+shell("after", `needs = ["checks"]`))
	h.fake.fn["checks"] = func(_ context.Context, _ *Task, call int) Result {
		if call < 3 {
			return Result{Err: errors.New("lint failed")}
		}
		return Result{}
	}
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{"code", "checks", "code", "checks", "code", "checks", "after"}
	if !reflect.DeepEqual(h.fake.order, want) {
		t.Errorf("order %v", h.fake.order)
	}
	if s := h.state("checks"); s.Loops != 3 || s.Returns != 2 || s.Status != Passed {
		t.Errorf("checks %+v", s)
	}
	if got := h.ev.statuses("checks")[:3]; !reflect.DeepEqual(got, []string{"running", "failed", "pending"}) {
		t.Errorf("checks went %v", got)
	}
}

func capped(t *testing.T, answer string) (*harness, int, []Question) {
	h := newHarness(t, shell("review", "")+shell("fix", "needs = [\"review\"]\non_fail = \"review\"\nmax_loops = 2")+shell("after", `needs = ["fix"]`))
	h.fake.fn["fix"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("still broken")} }
	var asked []Question
	h.ask = func(_ context.Context, q Question) (string, error) {
		asked = append(asked, q)
		return answer, nil
	}
	return h, h.run(), asked
}

func TestMaxLoopsCapGoesToHuman(t *testing.T) {
	h, code, asked := capped(t, "stop")
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if h.fake.calls["review"] != 3 || h.fake.calls["fix"] != 3 || h.fake.calls["after"] != 0 {
		t.Errorf("calls %v", h.fake.calls)
	}
	if len(asked) != 1 || asked[0].Step != "fix" || !strings.Contains(asked[0].Ask, "still broken") {
		t.Errorf("asked %+v", asked)
	}
	if s := h.state("fix"); s.Status != Failed || !strings.Contains(s.Error, "a person stopped the run") {
		t.Errorf("fix %+v", s)
	}
	if h.state("after").Status != Pending {
		t.Errorf("after ran")
	}

	h, code, _ = capped(t, "skip")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if s := h.state("fix"); s.Status != Passed || s.Error != "still broken" || !strings.Contains(s.Failover, "skipped") {
		t.Errorf("fix %+v", s)
	}
	if h.fake.calls["after"] != 1 {
		t.Errorf("after did not run")
	}
}

func TestStopEndsTheRun(t *testing.T) {
	h := newHarness(t, shell("a", "")+shell("b", `needs = ["a"]`))
	h.fake.fn["a"] = func(context.Context, *Task, int) Result {
		return Result{Err: errors.New("stopped by a person"), Stop: true}
	}
	h.ask = func(context.Context, Question) (string, error) {
		t.Error("a stop must not fail over")
		return "", nil
	}
	if code := h.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if h.state("b").Status != Pending {
		t.Error("b ran")
	}
}

func TestNoAttentionFails(t *testing.T) {
	h := newHarness(t, shell("a", ""))
	h.fake.fn["a"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("boom")} }
	if code := h.run(); code != 1 || h.state("a").Error != "boom" {
		t.Fatalf("exit %d, %+v", code, h.state("a"))
	}
}

func TestForEach(t *testing.T) {
	h := newHarness(t, shell("review", "[step.review.outputs]\nfindings = { type = \"list\", description = \"The findings.\" }")+
		shell("file", "needs = [\"review\"]\nfor_each = \"{{ steps.review.outputs.findings }}\"\nwhen = \"{{ each.n != 2 }}\"\n[step.file.outputs]\nout = { type = \"string\", description = \"The out.\" }")+
		shell("use", "needs = [\"file\"]\nfor_each = \"{{ steps.file.outputs }}\"\nwhen = \"{{ each.out == 'done-a' }}\"")+
		shell("words", "needs = [\"review\"]\nfor_each = \"{{ steps.review.outputs.findings }}\"")+
		shell("empty", "needs = [\"review\"]\nfor_each = \"{{ steps.review.outputs.none }}\"\n[step.review.outputs.none]\ndescription = \"The none.\"\ntype = \"list\""))
	h.fake.fn["review"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{
			"findings": []any{map[string]any{"title": "a", "n": int64(1)}, map[string]any{"title": "b", "n": int64(2)}, map[string]any{"title": "c", "n": int64(3)}},
			"none":     []any{},
		}}
	}
	var mu sync.Mutex
	seen := map[string][]any{}
	record := func(_ context.Context, t *Task, _ int) Result {
		mu.Lock()
		defer mu.Unlock()
		seen[t.Step.Name] = append(seen[t.Step.Name], t.Item.(map[string]any)["title"])
		if t.Step.Name == "file" {
			title, _, _ := t.Scope.Resolve(refOf("each.title"))
			return Result{Outputs: map[string]any{"out": "done-" + title.(string)}}
		}
		return Result{}
	}
	h.fake.fn["file"], h.fake.fn["use"], h.fake.fn["words"] = record, record, record
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := len(seen["file"]); got != 2 {
		t.Errorf("file ran %d items: %v", got, seen["file"])
	}
	if !reflect.DeepEqual(seen["use"], []any{"a"}) {
		t.Errorf("use ran %v", seen["use"])
	}
	file := h.state("file")
	want := []any{
		map[string]any{"title": "a", "n": int64(1), "out": "done-a"},
		map[string]any{"title": "b", "n": int64(2)},
		map[string]any{"title": "c", "n": int64(3), "out": "done-c"},
	}
	if !reflect.DeepEqual(file.Entries, want) {
		t.Errorf("entries %v", file.Entries)
	}
	if file.Items[1].Status != Skipped || file.Items[0].Status != Passed {
		t.Errorf("items %+v", file.Items)
	}
	if each := h.state("words").Each; len(each) != 3 || each[2].(map[string]any)["title"] != "c" {
		t.Errorf("words runs over %v", each)
	}
	if h.state("empty").Status != Skipped {
		t.Errorf("empty for_each is %s", h.state("empty").Status)
	}
}

func TestForEachItemFailureFailsTheStep(t *testing.T) {
	h := newHarness(t, shell("src", "[step.src.outputs]\nl = { type = \"list\", description = \"The list.\" }")+shell("each", "needs = [\"src\"]\nfor_each = \"{{ steps.src.outputs.l }}\""))
	h.fake.fn["src"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"l": []any{"x", "y"}}}
	}
	h.fake.fn["each"] = func(_ context.Context, t *Task, _ int) Result {
		if t.Item == "y" {
			return Result{Err: errors.New("bad y")}
		}
		return Result{}
	}
	if code := h.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if s := h.state("each"); s.Status != Failed || s.Error != "item 1: bad y" {
		t.Errorf("each %+v", s)
	}
}

func TestAgentFailover(t *testing.T) {
	text := "\n[[step.code]]\nkind = \"agent\"\ndescription = \"Runs code.\"\nagent = { command = [\"x\"] }\nbrief = \"b.md\"\nfailover = \"agent\"\n"
	dir := t.TempDir()
	if err := writeFile(dir+"/b.md", "do it"); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"t\"\n"+text), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	h.fake.fn["code"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("model gave up")} }
	took := make(chan error, 1)
	h.extra = map[string]Runner{spec.KindAgent: failoverFake{h.fake, took}}
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if err := <-took; err.Error() != "model gave up" {
		t.Errorf("failover got %v", err)
	}
	if s := h.state("code"); s.Status != Passed || s.Outputs["message"] != "fixed" || s.Failover != "taken over by an agent" {
		t.Errorf("code %+v", s)
	}

	h = &harness{t: t, f: f, fake: newFake(), ev: &events{}}
	h.fake.fn["code"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("model gave up")} }
	if code := h.run(); code != 1 || !strings.Contains(h.state("code").Error, "not available") {
		t.Errorf("without a failover runner: exit %d, %+v", code, h.state("code"))
	}
}

func TestCancelStops(t *testing.T) {
	f := load(t, shell("a", "")+shell("b", `needs = ["a"]`))
	ctx, cancel := context.WithCancel(context.Background())
	fk := newFake()
	fk.fn["a"] = func(ctx context.Context, _ *Task, _ int) Result {
		cancel()
		<-ctx.Done()
		return Result{Err: ctx.Err()}
	}
	e := &Engine{File: f, Runners: map[string]Runner{spec.KindShell: fk}, RunDir: t.TempDir()}
	if code := e.Run(ctx); code != 1 || fk.calls["b"] != 0 {
		t.Errorf("exit %d, calls %v", code, fk.calls)
	}
}

func refOf(s string) tmpl.Ref { return tmpl.Ref{Parts: strings.Split(s, ".")} }

func writeFile(path, text string) error { return os.WriteFile(path, []byte(text), 0o644) }

func TestContinuePastAFailedGateKeepsItsOutputs(t *testing.T) {
	h := newHarness(t, `
[[step.review]]
kind = "shell-gate"
description = "Runs review."
run = ["true"]
accept_exit = [0]

[step.review.outputs]
findings = { type = "list", description = "The findings." }
`+shell("file", "needs = [\"review\"]\nfor_each = \"{{ steps.review.outputs.findings }}\""))
	h.fake.fn["review"] = func(context.Context, *Task, int) Result {
		return Result{Outputs: map[string]any{"findings": []any{"a", "b"}}, Err: errors.New("exit 1 is not accepted")}
	}
	var items []any
	var mu sync.Mutex
	h.fake.fn["file"] = func(_ context.Context, t *Task, _ int) Result {
		mu.Lock()
		defer mu.Unlock()
		items = append(items, t.Item)
		return Result{}
	}
	h.ask = func(context.Context, Question) (string, error) { return "skip", nil }
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if s := h.state("review"); s.Status != Passed || s.Accepted || len(s.Outputs["findings"].([]any)) != 2 {
		t.Errorf("review %+v", s)
	}
	if len(items) != 2 {
		t.Errorf("file ran on %v", items)
	}
}

const reviewLoop = `
[[step.review]]
kind = "shell-gate"
description = "Runs review."
run = ["true"]
accept_exit = [0]
on_fail = "fixed"
max_loops = 2
` + `
[[step.fix]]
kind = "shell"
description = "Runs fix."
run = ["true"]
needs = ["review"]
` + `
[[step.fixed]]
kind = "shell"
description = "Runs fixed."
run = ["true"]
needs = ["fix"]
` + `
[[step.unresolved]]
kind = "human"
description = "Runs unresolved."
ask = "still blocked"
needs = ["fixed"]
when = "{{ steps.review.accepted == false }}"
` + `
[[step.pr]]
kind = "shell"
description = "Runs pr."
run = ["true"]
needs = ["unresolved"]
`

func reviewHarness(t *testing.T, accepts int) *harness {
	h := newHarness(t, reviewLoop)
	h.fake.fn["review"] = func(_ context.Context, _ *Task, call int) Result {
		if call == accepts {
			return Result{Accepted: true}
		}
		return Result{Err: errors.New("exit 1 is not in accept_exit"), Rejected: true}
	}
	h.ask = func(context.Context, Question) (string, error) {
		t.Error("a failover asked a person")
		return "stop", nil
	}
	return h
}

func TestRejectionGoesAheadAndReturns(t *testing.T) {
	h := reviewHarness(t, 2)
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{"review", "fix", "fixed", "review", "fix", "fixed", "pr"}
	if !reflect.DeepEqual(h.fake.order, want) {
		t.Errorf("order %v", h.fake.order)
	}
	if s := h.state("review"); s.Status != Passed || !s.Accepted || s.Returns != 1 || s.Outcome != "" {
		t.Errorf("review %+v", s)
	}
	if s := h.state("unresolved"); s.Status != Skipped {
		t.Errorf("unresolved %+v", s)
	}
}

func TestRejectionPastTheCapReachesTheHumanStep(t *testing.T) {
	h := reviewHarness(t, 0)
	if code := h.run(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{"review", "fix", "fixed", "review", "fix", "fixed", "review", "fix", "fixed", "unresolved", "pr"}
	if !reflect.DeepEqual(h.fake.order, want) {
		t.Errorf("order %v", h.fake.order)
	}
	if s := h.state("review"); s.Status != Passed || s.Accepted || s.Returns != 2 || s.Loops != 3 || s.Outcome != Rejected {
		t.Errorf("review %+v", s)
	}
}

func TestAheadGateCrashGoesToFailover(t *testing.T) {
	h := newHarness(t, reviewLoop)
	h.fake.fn["review"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("the harness exited")} }
	var asked []Question
	h.ask = func(_ context.Context, q Question) (string, error) {
		asked = append(asked, q)
		return "stop", nil
	}
	if code := h.run(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if len(asked) != 1 || asked[0].Step != "review" || h.fake.calls["fix"] != 0 {
		t.Errorf("asked %+v, calls %v", asked, h.fake.calls)
	}
}

// A gate that rejected is told apart from one that crashed, through on_fail
// and the failover after it.
func TestFailedGateSaysWhetherItRejected(t *testing.T) {
	for _, c := range []struct {
		name       string
		res        Result
		outcome    string
		rejections int
	}{
		{"rejected", Result{Err: errors.New("exit 1 is not in accept_exit"), Rejected: true}, Rejected, 2},
		{"crashed", Result{Err: errors.New("the harness exited")}, "", 0},
		{"limited", Result{Err: errors.New("usage limit"), Limited: true, Rejected: true}, Limited, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, shell("code", "")+shell("checks", "needs = [\"code\"]\non_fail = \"code\"\nmax_loops = 1"))
			h.fake.fn["checks"] = func(context.Context, *Task, int) Result { return c.res }
			h.ask = func(context.Context, Question) (string, error) { return "stop", nil }
			if code := h.run(); code != 1 {
				t.Fatalf("exit %d", code)
			}
			if s := h.state("checks"); s.Status != Failed || s.Outcome != c.outcome || s.Rejections != c.rejections {
				t.Errorf("checks %+v", s)
			}
		})
	}
}

// The context reported after a turn ended is stale and dropped; each step
// event after that carries the totals too.
func TestTokensAddUpOverLoopsAndShowWhileRunning(t *testing.T) {
	h := newHarness(t, shell("code", "")+shell("checks", "needs = [\"code\"]\non_fail = \"code\"\nmax_loops = 1"))
	var live []string
	h.fake.fn["code"] = func(_ context.Context, t *Task, call int) Result {
		t.Spent(Spend{Context: 4000})
		t.Spent(Spend{Context: 9000})
		t.Spent(Spend{In: 10000 * call, Out: 500, Ended: true})
		t.Spent(Spend{Context: 12345})
		return Result{}
	}
	h.fake.fn["checks"] = func(context.Context, *Task, int) Result { return Result{Err: errors.New("red")} }
	h.run()
	for _, ev := range h.ev.list {
		if ev.Step == "code" && ev.Tokens != nil {
			live = append(live, ev.Tokens.String())
		}
	}
	if want := []string{"4.0k context", "9.0k context", "10.0k in / 500 out", "10.0k in / 500 out", "10.0k in / 500 out, 4.0k context", "10.0k in / 500 out, 9.0k context", "30.0k in / 1.0k out", "30.0k in / 1.0k out"}; !reflect.DeepEqual(live, want) {
		t.Errorf("code's tokens went %q", live)
	}
	if got := h.state("code").Tokens; got == nil || *got != (Tokens{In: 30000, Out: 1000}) {
		t.Errorf("code's tokens %+v", got)
	}
	if got := TotalTokens(h.states); got == nil || *got != (Tokens{In: 30000, Out: 1000}) || TotalTokens([]StepState{{}}) != nil {
		t.Errorf("total %+v", got)
	}
}

func TestCountTokens(t *testing.T) {
	for n, want := range map[int]string{0: "0", 850: "850", 12345: "12.3k", 1_240_000: "1.24M"} {
		if got := CountTokens(n); got != want {
			t.Errorf("CountTokens(%d) = %q, want %q", n, got, want)
		}
	}
	if (*Tokens)(nil).String() != "-" || (&Tokens{}).String() != "-" {
		t.Error("no tokens is not -")
	}
}

type liveHeard struct {
	events
	mu    sync.Mutex
	lines []string
}

func (l *liveHeard) Live(step string, item *int, kind LiveKind, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf("%s %v %s %s", step, item != nil, kind, text))
}

func TestLiveObserverHearsCommandsLogsAndThoughts(t *testing.T) {
	h := newHarness(t, shell("build", ""))
	h.fake.fn["build"] = func(_ context.Context, t *Task, _ int) Result {
		t.Command("make")
		io.WriteString(t.Output, "comp")
		io.WriteString(t.Output, "iling\r\ndone\npart")
		t.Thought("hm")
		return Result{}
	}
	heard := &liveHeard{}
	var out strings.Builder
	e := &Engine{File: h.f, Inputs: map[string]any{}, Runners: map[string]Runner{spec.KindShell: h.fake},
		Observer: heard, RunDir: t.TempDir(), Output: &out}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := []string{"build false command make", "build false log compiling", "build false log done", "build false thought hm"}
	if !slices.Equal(heard.lines, want) {
		t.Errorf("heard %q, want %q", heard.lines, want)
	}
	if out.String() != "compiling\r\ndone\npart" {
		t.Errorf("output %q", out.String())
	}
}

func TestStepListsItsFilesAndCommands(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, shell("code", ""))
	h.fake.fn["code"] = func(_ context.Context, t *Task, _ int) Result {
		t.Changed(Change{Read: []string{filepath.Join(wd, "a.go"), filepath.Join(wd, "sub", "b.go")}})
		t.Changed(Change{Added: 2, Edited: []string{filepath.Join(wd, "a.go")}})
		t.Changed(Change{Read: []string{filepath.Join(wd, "a.go"), "/elsewhere/c.go"}})
		t.Changed(Change{Commands: []string{"go test ./..."}})
		return Result{}
	}
	h.run()
	want := Files{Read: []string{"a.go", filepath.Join("sub", "b.go"), "/elsewhere/c.go"}, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}
	st := h.state("code")
	if st.Files == nil || !reflect.DeepEqual(*st.Files, want) {
		t.Errorf("code's files %+v, want %+v", st.Files, want)
	}
	if st.Changes == nil || *st.Changes != (Changes{Added: 2, FilesEdited: 1, FilesRead: 3}) {
		t.Errorf("code's changes %+v", st.Changes)
	}
	var last *Files
	for _, ev := range h.ev.list {
		if ev.Step == "code" && ev.Files != nil {
			last = ev.Files
		}
	}
	if last == nil || !reflect.DeepEqual(*last, want) {
		t.Errorf("the last files an event carried %+v, want %+v", last, want)
	}
}

func TestStepFilesStayWithinTheCap(t *testing.T) {
	h := newHarness(t, shell("code", ""))
	h.fake.fn["code"] = func(_ context.Context, t *Task, _ int) Result {
		for i := range 3000 {
			t.Changed(Change{Read: []string{fmt.Sprintf("/w/f%d", i)}, Commands: []string{"cat"}})
		}
		return Result{}
	}
	h.run()
	st := h.state("code")
	if st.Files == nil || len(st.Files.Read) != FilesCap || st.Files.ReadDropped != 3000-FilesCap ||
		len(st.Files.Commands) != FilesCap || st.Files.CommandsDropped != 3000-FilesCap {
		t.Fatalf("code's files kept %d reads, dropped %d", len(st.Files.Read), st.Files.ReadDropped)
	}
	if st.Changes == nil || st.Changes.FilesRead != 3000 {
		t.Errorf("code's changes %+v", st.Changes)
	}
}
