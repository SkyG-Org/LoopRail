package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// person is an Attention whose answers the test gives: answer answers each
// question, once Sent has named it q<n>.
type person struct {
	answer func(context.Context, engine.Question) (engine.Answer, error)
	mu     sync.Mutex
	asked  []engine.Question
}

func (p *person) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	p.mu.Lock()
	p.asked = append(p.asked, q)
	n := len(p.asked)
	p.mu.Unlock()
	if q.Sent != nil {
		q.Sent(fmt.Sprintf("q%d", n))
	}
	return p.answer(ctx, q)
}

func (p *person) questions() []engine.Question {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

// askBench is a step unit whose session has ask_human, reached as its
// harness would, through the bridge and the tool server.
type askBench struct {
	cs       *mcp.ClientSession
	u        *unit
	cancel   context.CancelFunc
	turn     context.Context
	runDir   string
	cwd      string
	waitings *[]string
}

// newAskBench starts a unit of step that asks p, in a run whose bridge
// answers a call pending after pendingAfter, 0 for never.
func newAskBench(t *testing.T, step *spec.Step, p engine.Attention, pendingAfter time.Duration) *askBench {
	t.Helper()
	runDir, cwd := t.TempDir(), t.TempDir()
	l, err := logs.Open(runDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	w := l.Step(step.Name, 1, nil, nil)
	hideSecrets(w, step, nil)
	var waitMu sync.Mutex
	var waitings []string
	tk := &engine.Task{Step: step, Attention: p, RunDir: runDir, Cwd: cwd, Log: w, Loop: 1,
		Waiting: func(s string) { waitMu.Lock(); waitings = append(waitings, s); waitMu.Unlock() }}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	turn, stop := context.WithCancelCause(ctx)
	u := &unit{t: tk, log: newAgentLog(w), askTools: true}
	u.asker = newAsker(ctx, stop, tk, nil, runDir)
	bench := &askBench{u: u, cancel: cancel, turn: turn, runDir: runDir, cwd: cwd, waitings: &waitings}
	bench.cs = dialAsk(t, u, pendingAfter)
	return bench
}

// dialAsk connects an MCP client to ask_human for the unit u, through a
// bridge of its own.
func dialAsk(t *testing.T, u *unit, pendingAfter time.Duration) *mcp.ClientSession {
	t.Helper()
	b := &binding{}
	b.bind(u)
	ab, err := startAskBridge(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	ab.pendingAfter = pendingAfter
	t.Cleanup(ab.close)
	tools, err := NewAskTools(ab.socket())
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: AskToolsServerName, Version: "test"}, nil)
	tools.Register(server)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// result reads a call's askhuman.Result, failing the test on a tool error.
func result(t *testing.T, r toolResult) askhuman.Result {
	t.Helper()
	if r.isErr {
		t.Fatalf("tool error: %s", r.text)
	}
	var res askhuman.Result
	if err := json.Unmarshal([]byte(r.text), &res); err != nil {
		t.Fatalf("%s: %v", r.text, err)
	}
	return res
}

func askStep() *spec.Step { return &spec.Step{Name: "fix", Kind: spec.KindAgent} }

func TestAskHumanAsksEachKindAndReturnsTheAnswer(t *testing.T) {
	p := &person{answer: func(_ context.Context, q engine.Question) (engine.Answer, error) {
		switch {
		case q.Ask == "Leave it to me?":
			return engine.Answer{Action: engine.ActionDecline, Declined: true}, nil
		case q.Kind == string(askhuman.KindText):
			return engine.Answer{Text: "blue"}, nil
		case q.Kind == string(askhuman.KindConfirm):
			return engine.Answer{Action: "yes", Text: "go ahead"}, nil
		case q.Kind == string(askhuman.KindChoice):
			return engine.Answer{Values: "b"}, nil
		case q.Kind == string(askhuman.KindMultiChoice):
			return engine.Answer{Text: "a, c"}, nil
		}
		return engine.Answer{Values: map[string]any{"name": "x", "count": float64(2)}, Text: "both"}, nil
	}}
	bench := newAskBench(t, askStep(), p, 0)
	opts := []any{map[string]any{"id": "a"}, map[string]any{"id": "b", "label": "Bee"}, map[string]any{"id": "c"}}
	form := map[string]any{"type": "object", "required": []any{"name"},
		"properties": map[string]any{"name": map[string]any{"type": "string"}, "count": map[string]any{"type": "integer"}}}
	for _, tt := range []struct {
		args  map[string]any
		value any
		text  string
	}{
		{map[string]any{"prompt": "Which colour?"}, "blue", ""},
		{map[string]any{"prompt": "Merge?", "kind": "confirm"}, true, "go ahead"},
		{map[string]any{"prompt": "Which one?", "kind": "choice", "options": opts}, "b", ""},
		{map[string]any{"prompt": "Which ones?", "kind": "multi_choice", "options": opts}, []any{"a", "c"}, ""},
		{map[string]any{"prompt": "Fill it in.", "kind": "form", "schema": form}, map[string]any{"name": "x", "count": float64(2)}, "both"},
	} {
		res := result(t, call(bench.cs, AskHumanTool, tt.args))
		if res.Status != askhuman.StatusAnswered || !reflect.DeepEqual(res.Value, tt.value) || res.Text != tt.text {
			t.Errorf("%v: %+v, want the value %v and the text %q", tt.args["prompt"], res, tt.value, tt.text)
		}
	}
	if res := result(t, call(bench.cs, AskHumanTool, map[string]any{"prompt": "Leave it to me?"})); res.Status != askhuman.StatusDeclined || res.Guidance != askhuman.Guidance {
		t.Errorf("a declined question: %+v", res)
	}
	qs := p.questions()
	if len(qs) != 6 {
		t.Fatalf("%d questions, want 6", len(qs))
	}
	if q := qs[2]; q.Source != engine.SourceAgent || q.Step != "fix" || !slices.Equal(q.Choices, []string{"a", "b", "c"}) ||
		len(q.Options) != 3 || q.Options[1].Label != "Bee" || !strings.Contains(q.Ask, "`b`: Bee") || q.Check == nil {
		t.Errorf("the choice question %+v", q)
	}
	if q := qs[4]; q.Kind != "form" || len(q.Schema) == 0 || !strings.Contains(q.Ask, "`name` (string, required)") {
		t.Errorf("the form question %+v", q)
	}
	recs := stepRecords(t, bench.runDir, "fix", logs.KindQuestion)
	answers := stepRecords(t, bench.runDir, "fix", logs.KindAnswer)
	if len(recs) != 6 || len(answers) != 6 || !strings.Contains(string(recs[0].Data), `"id":"q1"`) || answers[0].Text != "blue" {
		t.Errorf("the step's log holds %d questions and %d answers: %+v %+v", len(recs), len(answers), recs, answers)
	}
	w := *bench.waitings
	if len(w) < 3 || w[1] != "a person's answer to question q1" || w[2] != "" {
		t.Errorf("waiting %q", w)
	}
}

func TestAskHumanRefusesABadRequestAndAsksNothing(t *testing.T) {
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) { return engine.Answer{Text: "x"}, nil }}
	bench := newAskBench(t, askStep(), p, 0)
	for _, args := range []map[string]any{
		{"prompt": "Fill it in.", "kind": "form", "schema": map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "object"}}}},
		{"prompt": "Which?", "kind": "choice"},
		{"prompt": "Which?", "kind": "choice", "options": []any{map[string]any{"id": "a", "group": "Now"}}},
		{"prompt": "Which?", "kind": "choice", "options": []any{map[string]any{"id": "a", "selected": true}}},
		{"prompt": " "},
	} {
		if r := call(bench.cs, AskHumanTool, args); !r.isErr {
			t.Errorf("%v: %+v, want a tool error", args, r)
		}
	}
	if qs := p.questions(); len(qs) != 0 {
		t.Errorf("asked %+v", qs)
	}
}

func TestAskHumanRefusesAValueOfTheWrongShapeAndStillWaits(t *testing.T) {
	var refused []error
	p := &person{answer: func(_ context.Context, q engine.Question) (engine.Answer, error) {
		for _, bad := range []engine.Answer{{Values: map[string]any{"count": "many"}}, {Values: "nope"}} {
			refused = append(refused, q.Check(bad))
		}
		good := engine.Answer{Values: map[string]any{"count": float64(3)}}
		if err := q.Check(good); err != nil {
			return engine.Answer{}, err
		}
		return good, nil
	}}
	bench := newAskBench(t, askStep(), p, 0)
	form := map[string]any{"type": "object", "properties": map[string]any{"count": map[string]any{"type": "integer"}}}
	res := result(t, call(bench.cs, AskHumanTool, map[string]any{"prompt": "How many?", "kind": "form", "schema": form}))
	if !reflect.DeepEqual(res.Value, map[string]any{"count": float64(3)}) {
		t.Errorf("result %+v", res)
	}
	var first, second *engine.BadAnswer
	if len(refused) != 2 || !errors.As(refused[0], &first) || first.Field != "values.count" || !errors.As(refused[1], &second) || second.Field != "values" {
		t.Errorf("refused %v, want the field and then the value named", refused)
	}
}

// openAll is an Attention that answers no question until want are open at
// once, then answers each with its step and item.
type openAll struct {
	want int
	mu   sync.Mutex
	open []string
	all  chan struct{}
}

func (o *openAll) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	key := q.Step
	if q.Item != nil {
		key = fmt.Sprintf("%s[%d]", q.Step, *q.Item)
	}
	o.mu.Lock()
	o.open = append(o.open, key)
	if len(o.open) == o.want {
		close(o.all)
	}
	o.mu.Unlock()
	select {
	case <-o.all:
		return engine.Answer{Text: key}, nil
	case <-ctx.Done():
		return engine.Answer{}, ctx.Err()
	case <-time.After(20 * time.Second):
		o.mu.Lock()
		defer o.mu.Unlock()
		return engine.Answer{}, fmt.Errorf("only %v were open at once", o.open)
	}
}

func TestAskHumanHoldsAQuestionPerStepAndItem(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+`
[[step.list]]
kind = "shell"
description = "Lists."
run = ["echo '{\"items\": [\"x\", \"y\"]}' > \"$LOOPRAIL_OUTPUTS\""]

[step.list.outputs]
items = { description = "The items.", schema = { type = "array", items = { type = "string" } } }

[[step.a]]
kind = "agent"
description = "Asks a."
agent = { name = "claude" }
brief = "brief.md"

[[step.b]]
kind = "agent-gate"
description = "Asks b."
agent = { name = "claude" }
brief = "brief.md"
accept = "yes"

[[step.each]]
kind = "agent"
description = "Asks for each."
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
agent = { name = "claude" }
brief = "brief.md"
`+claudeAgent), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := map[string]string{}
	asking := runnerFunc(func(ctx context.Context, tk *engine.Task) engine.Result {
		turn, stop := context.WithCancelCause(ctx)
		defer stop(nil)
		u := &unit{t: tk, log: newAgentLog(tk.Log), askTools: true}
		u.asker = newAsker(turn, stop, tk, nil, tk.RunDir)
		defer u.asker.end()
		cs := dialAsk(t, u, 0)
		r := call(cs, AskHumanTool, map[string]any{"prompt": "Which?"})
		key := tk.Step.Name
		if tk.HasItem {
			key = fmt.Sprintf("%s[%d]", key, tk.Index)
		}
		mu.Lock()
		got[key] = r.text
		mu.Unlock()
		return engine.Result{Accepted: tk.Step.Kind == spec.KindAgentGate}
	})
	runners := Runners()
	runners[spec.KindAgent], runners[spec.KindAgentGate] = asking, asking
	att := &openAll{want: 4, all: make(chan struct{})}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: runners, Attention: att, Observer: &states{}, RunDir: t.TempDir(), Output: &bytes.Buffer{}}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d: %v", code, got)
	}
	for _, key := range []string{"a", "b", "each[0]", "each[1]"} {
		if !strings.Contains(got[key], `"value":"`+key+`"`) {
			t.Errorf("%s got %q, want its own answer", key, got[key])
		}
	}
}

func TestAskHumanEndsWhenTheRunIsCancelledOrTheCallWithdrawn(t *testing.T) {
	withdrawn := make(chan error, 1)
	p := &person{answer: func(ctx context.Context, q engine.Question) (engine.Answer, error) {
		<-ctx.Done()
		if q.Ask == "Withdrawn?" {
			withdrawn <- ctx.Err()
		}
		return engine.Answer{}, ctx.Err()
	}}
	bench := newAskBench(t, askStep(), p, 0)
	callCtx, withdraw := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := bench.cs.CallTool(callCtx, &mcp.CallToolParams{Name: AskHumanTool, Arguments: map[string]any{"prompt": "Withdrawn?"}})
		done <- err
	}()
	waitFor(t, func() bool { return len(p.questions()) == 1 })
	if r := call(bench.cs, AskHumanTool, map[string]any{"prompt": "And this?"}); !r.isErr || !strings.Contains(r.text, "already has a question open") {
		t.Errorf("a second question while one is open: %+v", r)
	}
	withdraw()
	select {
	case err := <-withdrawn:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the withdrawn question ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("closing the call's connection did not withdraw the question")
	}
	<-done
	// The call returns once withdrawn, before the asker frees the question.
	waitFor(t, func() bool {
		a := bench.u.asker
		a.mu.Lock()
		defer a.mu.Unlock()
		return !a.open
	})

	results := make(chan toolResult, 1)
	go func() { results <- call(bench.cs, AskHumanTool, map[string]any{"prompt": "Cancelled?"}) }()
	waitFor(t, func() bool { return len(p.questions()) == 2 })
	bench.cancel()
	select {
	case r := <-results:
		if res := result(t, r); res.Status != askhuman.StatusCancelled || res.Guidance != askhuman.Guidance {
			t.Errorf("the cancelled question: %+v", res)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelling the run did not end the call")
	}
}

// A failure to ask that is no cancel is not the person cancelling: the agent
// gets it as a tool error, not a cancelled result telling it to guess on.
func TestAskHumanGivesAFailureToAskAsAToolError(t *testing.T) {
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) {
		return engine.Answer{}, errors.New("boom")
	}}
	bench := newAskBench(t, askStep(), p, 0)
	r := call(bench.cs, AskHumanTool, map[string]any{"prompt": "Which?"})
	if !r.isErr || !strings.Contains(r.text, "asking a person failed: boom") || strings.Contains(r.text, string(askhuman.StatusCancelled)) {
		t.Errorf("the failed question: %+v, want a tool error", r)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
	}
}

func TestAskHumanRefusesAttachmentsOutsideTheRoots(t *testing.T) {
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) { return engine.Answer{Text: "seen"}, nil }}
	bench := newAskBench(t, askStep(), p, 0)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(bench.cwd, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bench.cwd, "plan.md"), []byte("# Plan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(bench.cwd, outside)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{rel, "link.txt", outside} {
		r := call(bench.cs, AskHumanTool, map[string]any{"prompt": "Look?", "attachments": []any{map[string]any{"path": path}}})
		if !r.isErr || !strings.Contains(r.text, "outside the working directory and the run folder") {
			t.Errorf("%s: %+v, want it refused", path, r)
		}
	}
	result(t, call(bench.cs, AskHumanTool, map[string]any{"prompt": "Look?", "attachments": []any{map[string]any{"path": "plan.md", "label": "The plan"}}}))
	qs := p.questions()
	if len(qs) != 1 || len(qs[0].Attachments) != 1 {
		t.Fatalf("questions %+v", qs)
	}
	if a := qs[0].Attachments[0]; !strings.HasSuffix(a.Path, "plan.md") || a.Label != "The plan" || a.Size != 7 || a.Type == "" {
		t.Errorf("attachment %+v", a)
	}
}

func TestAskHumanHidesTheStepsSecrets(t *testing.T) {
	const secret = "s3cr3t-looprail-value"
	t.Setenv("LR_ASK_SECRET", secret)
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) {
		return engine.Answer{Action: "yes", Text: "use " + secret}, nil
	}}
	step := askStep()
	step.EnvRefs = []string{"LR_ASK_SECRET"}
	bench := newAskBench(t, step, p, 0)
	result(t, call(bench.cs, AskHumanTool, map[string]any{"prompt": "Is " + secret + " the key?", "kind": "choice",
		"options": []any{map[string]any{"id": "yes", "label": "Yes, " + secret}}, "default": "yes"}))
	qs := p.questions()
	if len(qs) != 1 {
		t.Fatalf("questions %+v", qs)
	}
	q := qs[0]
	if b, _ := json.Marshal(q.Options); strings.Contains(q.Ask, secret) || strings.Contains(string(b), secret) || !strings.Contains(q.Ask, "[env.LR_ASK_SECRET]") {
		t.Errorf("the question holds the secret: %q %s", q.Ask, b)
	}
	if q.Hide == nil || q.Hide(secret) != "[env.LR_ASK_SECRET]" {
		t.Error("the question hides no secret in its answer")
	}
	filepath.WalkDir(bench.runDir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(path); bytes.Contains(b, []byte(secret)) {
				t.Errorf("%s holds the secret:\n%s", path, b)
			}
		}
		return nil
	})
}

func TestAskHumanStopsTheUnitWhenNobodyCanBeAsked(t *testing.T) {
	nobody := &engine.NobodyError{Step: "fix", Ask: "Which?"}
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) { return engine.Answer{}, nobody }}
	bench := newAskBench(t, askStep(), p, 0)
	if r := call(bench.cs, AskHumanTool, map[string]any{"prompt": "Which?"}); !r.isErr || strings.Contains(r.text, "status") {
		t.Errorf("the call got %+v, want no result", r)
	}
	if err := bench.u.asker.nobodyErr(); err != nobody {
		t.Errorf("the unit's error %v", err)
	}
	if cause := context.Cause(bench.turn); cause != nobody {
		t.Errorf("the turn ended with %v, want the NobodyError", cause)
	}
}

func TestAskHumanAnswersPendingWhenTheHarnessCapsACall(t *testing.T) {
	release := make(chan struct{})
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) {
		<-release
		return engine.Answer{Text: "blue"}, nil
	}}
	bench := newAskBench(t, askStep(), p, 50*time.Millisecond)
	res := result(t, call(bench.cs, AskHumanTool, map[string]any{"prompt": "Which colour?"}))
	if res.Status != StatusPending || res.Guidance == "" {
		t.Fatalf("result %+v, want pending", res)
	}
	if r := call(bench.cs, AskHumanTool, map[string]any{"prompt": "Another?"}); !r.isErr {
		t.Errorf("a second question while the pending one waits: %+v", r)
	}
	close(release)
	prompt, ok := bench.u.asker.awaitLater(context.Background())
	if !ok || !strings.Contains(prompt, `"status":"answered","value":"blue"`) {
		t.Errorf("the follow-up %q (%v)", prompt, ok)
	}
	if _, ok := bench.u.asker.awaitLater(context.Background()); ok {
		t.Error("the answer came twice")
	}
}

func TestAskHumanStoresTheAnswersFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	var missing error
	p := &person{answer: func(_ context.Context, q engine.Question) (engine.Answer, error) {
		missing = q.Check(engine.Answer{Text: "here", Files: []string{filepath.Join(t.TempDir(), "gone.txt")}})
		return engine.Answer{Text: "here", Files: []string{file}}, nil
	}}
	bench := newAskBench(t, askStep(), p, 0)
	res := result(t, call(bench.cs, AskHumanTool, map[string]any{"prompt": "Send the notes."}))
	want := filepath.Join(bench.runDir, "questions", "q1", "notes.txt")
	if !slices.Equal(res.Files, []string{want}) {
		t.Fatalf("files %v, want %s", res.Files, want)
	}
	if b, err := os.ReadFile(want); err != nil || string(b) != "notes" {
		t.Errorf("the stored file holds %q (%v)", b, err)
	}
	var bad *engine.BadAnswer
	if !errors.As(missing, &bad) || bad.Field != "files" {
		t.Errorf("a missing file: %v, want it refused", missing)
	}
}

func TestOnlyAStepsOwnTurnGetsAskHuman(t *testing.T) {
	att := &person{}
	for _, tt := range []struct {
		kind string
		att  engine.Attention
		want bool
	}{
		{spec.KindAgent, att, true},
		{spec.KindAgentGate, att, true},
		{spec.KindAgent, nil, false},
		{spec.KindShell, att, false},
	} {
		tk := &engine.Task{Step: &spec.Step{Name: "s", Kind: tt.kind}, Attention: tt.att}
		if got := hasAskTools(tk); got != tt.want || (AskPrompt(tk) != "") != tt.want {
			t.Errorf("%s with attention %v: tool %v, prompt %q", tt.kind, tt.att != nil, got, AskPrompt(tk))
		}
	}

	tk := &engine.Task{Step: askStep(), Attention: att}
	u := unit{t: tk, askTools: true}
	servers, bridge, err := Agent{self: []string{"/bin/looprail", "--quiet"}}.withAskTools(u, &binding{}, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	if len(servers) != 1 || servers[0].Name != AskToolsServerName || !slices.Equal(servers[0].Args, []string{"--quiet", AskToolsCommand, bridge.socket()}) {
		t.Errorf("servers %+v", servers)
	}
	if !slices.Contains(sessionSpec(u).MCP, AskToolsServerName) {
		t.Error("the session spec leaves ask_human out, so a session without it could be reused")
	}

	// A summary's turn binds the step's session to a unit with no asker.
	summary := &unit{t: tk}
	cs := dialAsk(t, summary, 0)
	if r := call(cs, AskHumanTool, map[string]any{"prompt": "Which?"}); !r.isErr || !strings.Contains(r.text, "nobody can be asked during this turn") {
		t.Errorf("a summary's call: %+v", r)
	}

	r := runAgentsAnswering(t, codeStep, map[string][]string{"CODE": {"-models", "small,big", "-reply", `{"message":"fixed it"}`}})
	if len(r.prompts) != 1 || !strings.Contains(r.prompts[0], AskHumanTool) {
		t.Errorf("an agent step's prompt does not name %s: %q", AskHumanTool, r.prompts)
	}
}

// askingConv is a session whose turn asks the question on the ask server it
// was given, as the agent's call would, then waits for its context. Its
// next turns reply with replies, in turn.
type askingConv struct {
	socket  string
	replies []string
	mu      sync.Mutex
	prompts []string
	called  error
}

func (c *askingConv) Prompt(ctx context.Context, text string) (harness.Turn, error) {
	c.mu.Lock()
	c.prompts = append(c.prompts, text)
	n := len(c.prompts)
	c.mu.Unlock()
	if n > 1 {
		return harness.Turn{Text: c.replies[n-2]}, nil
	}
	tools, err := NewAskTools(c.socket)
	if err != nil {
		return harness.Turn{}, err
	}
	_, err = tools.call(ctx, askhuman.Request{Prompt: "Which?"})
	c.mu.Lock()
	c.called = err
	c.mu.Unlock()
	<-ctx.Done()
	return harness.Turn{}, ctx.Err()
}

func (c *askingConv) BackgroundTasks() bool      { return false }
func (c *askingConv) SetIdleLimit(time.Duration) {}
func (c *askingConv) Exited() bool               { return false }
func (c *askingConv) Close() error               { return nil }

func TestAnAgentStepStopsWhenNobodyCanBeAsked(t *testing.T) {
	conv := &askingConv{}
	var servers []string
	agent := Agent{self: []string{"/bin/looprail"}, spawn: func(_ context.Context, sp harness.Spec) (conversation, error) {
		for _, m := range sp.MCPServers {
			servers = append(servers, m.Name)
			if m.Name == AskToolsServerName {
				conv.socket = m.Args[len(m.Args)-1]
			}
		}
		return conv, nil
	}}
	nobody := &engine.NobodyError{Step: "code", Ask: "Which?"}
	p := &person{answer: func(context.Context, engine.Question) (engine.Answer, error) { return engine.Answer{}, nobody }}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+strings.ReplaceAll(codeStep, "%CODE", `["fake-acp"]`)), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	runners := Runners()
	runners[spec.KindAgent] = agent
	st := &states{}
	e := &engine.Engine{File: f, Inputs: map[string]any{"issue": int64(1)}, Runners: runners, Attention: p, Observer: st, RunDir: t.TempDir(), Output: &bytes.Buffer{}}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if code := e.Run(ctx); code == 0 {
		t.Fatal("the run passed")
	}
	if !slices.Equal(servers, []string{AskToolsServerName}) {
		t.Errorf("the session's servers %v", servers)
	}
	if got := st.get("code"); got.Status != engine.Failed || got.Error != nobody.Error() {
		t.Errorf("step %+v, want it failed with %q", got, nobody.Error())
	}
	if conv.called == nil {
		t.Error("the call got a result")
	}
}

func TestATurnOnAPendingQuestionIsFollowedByItsAnswer(t *testing.T) {
	tk := &engine.Task{Step: &spec.Step{Name: "code", Kind: spec.KindAgent}, Dir: t.TempDir()}
	a := newAsker(context.Background(), func(error) {}, tk, nil, t.TempDir())
	defer a.end()
	later := make(chan askReply, 1)
	a.later = later
	r := askhuman.Answered("blue", "", nil)
	later <- askReply{Result: &r}
	close(later)
	conv := &askingConv{replies: []string{"I asked, and wait for the answer.", "{}"}}
	conv.prompts = []string{"the first turn"}
	res := turns(context.Background(), tk, conv, "the brief", a)
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(conv.prompts) != 3 || !strings.Contains(conv.prompts[2], `"value":"blue"`) {
		t.Errorf("prompts %q, want the answer sent after the turn", conv.prompts)
	}
}
