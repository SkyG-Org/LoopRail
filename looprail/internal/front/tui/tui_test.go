package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// screen is the terminal: it keeps what the TUI wrote and lets a test wait
// for text to appear.
type screen struct {
	t       *testing.T
	mu      sync.Mutex
	b       bytes.Buffer
	from    int
	changed chan struct{}
}

func newScreen(t *testing.T) *screen {
	return &screen{t: t, changed: make(chan struct{}, 1)}
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.Write(p)
	select {
	case s.changed <- struct{}{}:
	default:
	}
	return len(p), nil
}

// wait returns once text appears after what the last wait matched.
func (s *screen) wait(text string) {
	s.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		s.mu.Lock()
		rest := s.b.String()[s.from:]
		i := strings.Index(rest, text)
		if i >= 0 {
			s.from += i + len(text)
		}
		s.mu.Unlock()
		if i >= 0 {
			return
		}
		select {
		case <-s.changed:
		case <-deadline:
			s.t.Fatalf("the screen never showed %q; it shows:\n%s", text, rest)
		}
	}
}

func (s *screen) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func start(t *testing.T) (*TUI, *io.PipeWriter, *screen) {
	inR, inW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	sc := newScreen(t)
	return New(inR, sc, "wf.toml", "2026.11.10-abc1234"), inW, sc
}

func typeLine(t *testing.T, w io.Writer, line string) {
	t.Helper()
	if _, err := io.WriteString(w, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func intp(n spec.Int) *spec.Int { return &n }

func floatp(f float64) *float64 { return &f }

func TestCollectAsksAgainNamingTheBound(t *testing.T) {
	f, err := spec.Parse([]byte(`
[metadata]
spec_version = "0.1.0"
name = "x"
[inputs.static]
title = { type = "string", description = "The title.", min_length = 1, max_length = 5 }
count = { type = "int", description = "The count.", min = 1, max = 3, default = 2 }
mode = { type = "enum", description = "The mode.", values = ["fast", "slow"] }
given = { type = "bool", description = "The given." }
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`), spec.Source{Dir: "."})
	if err != nil {
		t.Fatal(err)
	}
	tu, in, sc := start(t)
	given := map[string]any{"given": true}
	var values map[string]any
	done := make(chan error, 1)
	go func() {
		done <- tu.Collect(context.Background(), f.Static, given, nil, func(reply map[string]any) []spec.InputError {
			merged := map[string]any{"given": given["given"]}
			for k, v := range reply {
				merged[k] = v
			}
			v, errs := f.CheckInputs(merged)
			if len(errs) == 0 {
				values = v
			}
			return errs
		})
	}()
	const title = "title (string, min_length 1, max_length 5): "
	const count = "count (int, min 1, max 3, default 2): "
	const mode = "mode (one of fast, slow): "
	for _, step := range []struct {
		show, answer string
		prompt       bool
	}{
		{show: title, answer: "too long", prompt: true},
		{show: `title: "too long" is 8 characters, above max_length 5`},
		{show: title, answer: "short", prompt: true},
		{show: count, answer: "7", prompt: true},
		{show: "count: 7 is above max 3"},
		{show: count, answer: "two", prompt: true},
		{show: `count: "two" is not a whole number`},
		{show: count, answer: "", prompt: true},
		{show: mode, answer: "medium", prompt: true},
		{show: `mode: "medium" is not one of fast, slow`},
		{show: mode, answer: "slow", prompt: true},
	} {
		sc.wait(step.show)
		if step.prompt {
			typeLine(t, in, step.answer)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"title": "short", "count": int64(2), "mode": "slow", "given": true}
	for k, v := range want {
		if values[k] != v {
			t.Errorf("%s is %#v, want %#v", k, values[k], v)
		}
	}
	if strings.Contains(sc.String(), "given (") {
		t.Errorf("asked for an input the command line gave:\n%s", sc)
	}
}

func TestCollectStopsOnAnInputTheFileLacks(t *testing.T) {
	tu, _, _ := start(t)
	bad := []spec.InputError{{Field: "nope", Msg: "is not an input of this looprail"}}
	err := tu.Collect(context.Background(), nil, map[string]any{"nope": 1}, bad, func(map[string]any) []spec.InputError {
		return bad
	})
	if err == nil || !strings.Contains(err.Error(), "nope is not an input") {
		t.Fatalf("error %v", err)
	}
}

func TestQuestionsTakeTurns(t *testing.T) {
	tu, in, sc := start(t)
	tu.Changed(engine.Event{Step: "a"}, []engine.StepState{
		{Name: "a", Status: engine.Running},
		{Name: "b", Status: engine.Running},
	})
	answers := make(chan string, 2)
	ask := func(step string) {
		a, err := tu.Ask(context.Background(), engine.Question{Step: step, Ask: "Ship " + step + "?"})
		if err != nil {
			a.Text = "error: " + err.Error()
		}
		answers <- step + "=" + a.Text
	}
	go ask("a")
	sc.wait("a asks: Ship a?\n> ")
	go ask("b")
	sc.wait("Waiting for an answer: a, b")
	typeLine(t, in, "yes a")
	first := <-answers
	sc.wait("b asks: Ship b?\n> ")
	typeLine(t, in, "  yes b  ")
	second := <-answers
	if first != "a=yes a" || second != "b=yes b" {
		t.Errorf("answers %q, %q", first, second)
	}
	in.Close()
	if _, err := tu.Ask(context.Background(), engine.Question{Step: "c", Ask: "?"}); err != errClosed {
		t.Errorf("after the input closed: %v", err)
	}
}

func TestALineTypedWithNoQuestionIsDropped(t *testing.T) {
	tu, in, sc := start(t)
	typeLine(t, in, "stray")
	// The pipe hands over "g" only once the scanner is done with "stray".
	io.WriteString(in, "g")
	answer := make(chan string, 1)
	go func() {
		a, _ := tu.Ask(context.Background(), engine.Question{Step: "q", Ask: "Go?"})
		answer <- a.Text
	}()
	sc.wait("q asks: Go?")
	typeLine(t, in, "o")
	if a := <-answer; a != "go" {
		t.Errorf("answer %q", a)
	}
}

func TestAFailureShowsItsExplanationAndChoices(t *testing.T) {
	tu, in, sc := start(t)
	answer := make(chan engine.Answer, 1)
	go func() {
		a, _ := tu.Ask(context.Background(), engine.Question{Step: "gate", Ask: "Step gate failed: no. Continue, or stop?",
			Choices: append(slices.Clone(engine.FailureChoices), engine.ActionFeedback, engine.ActionAsk),
			Failure: &engine.Failure{Error: "no", Summary: "could not generate summary", Reply: "The test needs a fixture."}})
		answer <- a
	}()
	sc.wait("gate failed: no\nExplanation: could not generate summary\nThe agent replied:\nThe test needs a fixture.\n" +
		"Choose retry, skip, stop, feedback, ask, or type an answer.\n" +
		"Type feedback: and your feedback to send it to the agent that did the work and run the step again.\n" +
		"Type ask: and your question to ask the agent that did the work.\n> ")
	typeLine(t, in, "feedback: add the fixture")
	if a := <-answer; a != (engine.Answer{Action: engine.ActionFeedback, Text: "add the fixture"}) {
		t.Errorf("answer %+v", a)
	}
	if strings.Contains(sc.String(), "nvestigat") {
		t.Error("the prompt offers investigate")
	}
}

func TestResume(t *testing.T) {
	tu, in, sc := start(t)
	got := make(chan bool, 1)
	go func() {
		cont, _ := tu.Resume(context.Background(), flow.CheckpointInfo{Dir: "runs/x", Saved: time.Now(), Finished: []string{"a", "b"}})
		got <- cont
	}()
	sc.wait("Finished: a, b.\nContinue from it? [y/n]: ")
	typeLine(t, in, "maybe")
	sc.wait("Answer y to continue")
	sc.wait("Continue from it?")
	typeLine(t, in, "Y")
	if !<-got {
		t.Error("Y did not continue")
	}
}

func TestStepLines(t *testing.T) {
	for _, c := range []struct {
		s    engine.StepState
		want string
	}{
		{engine.StepState{Name: "code", Status: engine.Passed}, "  ok passed   code"},
		{engine.StepState{Name: "review", Status: engine.Passed, Loops: 2, Accepted: true}, "  ok passed   review  loop 2  accepted"},
		{engine.StepState{Name: "fix", Status: engine.Failed, Outcome: engine.Limited, Error: "usage limit"}, "  !! failed   fix  limited: usage limit"},
		{engine.StepState{Name: "file", Status: engine.Running, Items: []engine.ItemState{{Status: engine.Passed}, {Status: engine.Running}}}, "  .. running  file  1/2 items"},
	} {
		if got := StepLine(c.s); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}

func TestDescribe(t *testing.T) {
	d := spec.Decl{Type: "float", Min: floatp(0), Max: floatp(1.5)}
	if got := Describe(d); got != "float, min 0, max 1.5" {
		t.Errorf("got %q", got)
	}
	d = spec.Decl{Type: "string", MaxLength: intp(40), Default: "x"}
	if got := Describe(d); got != "string, max_length 40, default x" {
		t.Errorf("got %q", got)
	}
}

func TestOutputShowsInThePaneUnderEverything(t *testing.T) {
	tu, _, sc := start(t)
	io.WriteString(tu, "before the screen\n")
	sc.wait("before the screen\n")
	tu.Changed(engine.Event{Step: "a"}, []engine.StepState{{Name: "a", Status: engine.Running}})
	io.WriteString(tu, "one\ntw")
	io.WriteString(tu, "o\n")
	tu.Changed(engine.Event{Step: "run[0]/code", Status: engine.Passed}, nil)
	sc.wait("STATUS")
	sc.wait("run[0]/code\n\n▸ output\n  before the screen\n  one\n  two\n")
	tu.Done(1)
	sc.wait("looprail: exit 1, a step failed")
}

func TestTableShowsElapsedModelBriefInputOutput(t *testing.T) {
	start := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	end := start.Add(3*time.Minute + 7*time.Second)
	got := Table([]engine.StepState{
		{Name: "code", Status: engine.Passed, Started: &start, Finished: &end, Model: "claude-agent-acp opus", Brief: "/w/briefs/code.md", Input: "brief code.md", Output: "branch=x", Tokens: &engine.Tokens{In: 120400, Out: 6100}},
		{Name: "build", Status: engine.Running, Started: &start, Input: "make", Tokens: &engine.Tokens{Context: 38200}},
		{Name: "ship", Status: engine.Pending},
	}, start.Add(12*time.Second))
	for _, want := range []string{"ELAPSED", "TOKENS", "120.4k in / 6.1k out", "38.2k context", "3m07s", "claude-agent-acp opus", "file:///w/briefs/code.md", "brief code.md", "branch=x", "12s"} {
		if !strings.Contains(got, want) {
			t.Errorf("table lacks %q:\n%s", want, got)
		}
	}
}

func TestTitleShowsTheVersionAtTheRightEdge(t *testing.T) {
	s := snapshot{title: "w.toml", version: "2026.11.10-abc1234",
		steps: []engine.StepState{{Name: "code", Status: engine.Running}}}
	top, _ := s.frame(60, false)
	if n := len([]rune(top[0])); n != 60 || !strings.HasSuffix(top[0], "2026.11.10-abc1234") {
		t.Errorf("title %q is %d columns wide", top[0], n)
	}
	if top, _ := s.frame(0, false); top[0] != "looprail  w.toml  2026.11.10-abc1234" {
		t.Errorf("title with no window width %q", top[0])
	}
	if top, _ := s.frame(20, false); top[0] != "looprail  w.toml  2026.11.10-abc1234" {
		t.Errorf("title in a narrow window %q", top[0])
	}
}

func TestTitleShowsTheRunsTokens(t *testing.T) {
	s := snapshot{title: "w.toml", steps: []engine.StepState{
		{Name: "code", Status: engine.Passed, Tokens: &engine.Tokens{In: 1000, Out: 200}},
		{Name: "review", Status: engine.Running, Tokens: &engine.Tokens{Context: 5000}},
	}}
	top, _ := s.frame(0, false)
	if top[0] != "looprail  w.toml  tokens: 1.0k in / 200 out, 5.0k context" {
		t.Errorf("title %q", top[0])
	}
	s.steps = []engine.StepState{{Name: "code", Status: engine.Running}}
	if top, _ := s.frame(0, false); top[0] != "looprail  w.toml" {
		t.Errorf("title with no tokens %q", top[0])
	}
}

func TestTitleShowsTheRunsTitleBeforeTheFile(t *testing.T) {
	s := snapshot{title: "w.toml", version: "v1", op: opView{title: "Fix flaky V2 trail test"}}
	if top, _ := s.frame(0, false); top[0] != "looprail  Fix flaky V2 trail test  w.toml  v1" {
		t.Errorf("title %q", top[0])
	}
	top, _ := s.frame(60, false)
	if n := len([]rune(top[0])); n != 60 || !strings.HasPrefix(top[0], "looprail  Fix flaky V2 trail test  w.toml") {
		t.Errorf("title %q is %d columns wide", top[0], n)
	}
	s.op.title = "\x1b[2J\x1b[HFix\tit"
	if top, _ := s.frame(0, false); top[0] != "looprail  [2J[HFix it  w.toml  v1" {
		t.Errorf("a title with escape codes shows as %q", top[0])
	}
}

func keys(m tea.Model, text string) tea.Model {
	for _, r := range text {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

func TestTypingSurvivesRepaints(t *testing.T) {
	var m tea.Model = newModel(true)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	reply := make(chan string, 1)
	m, _ = m.Update(promptMsg{text: "code asks: Step code: the model \"opus\" is not offered by claude-agent-acp. It offers: default, opus[1m], claude-fable-5[1m], sonnet, haiku. Which model should it use? (or stop)\n> ", reply: reply})
	m = keys(m, "opus")
	start := time.Now()
	for range 3 {
		m, _ = m.Update(stateMsg{title: "wf.toml", steps: []engine.StepState{{Name: "code", Status: engine.Running, Started: &start}}})
		m, _ = m.Update(tickMsg(time.Now()))
	}
	m = keys(m, "[1m]")
	view := m.View()
	if !strings.Contains(view, "opus[1m]") || !strings.Contains(view, "haiku") || !strings.Contains(view, "code") {
		t.Errorf("the question, the typed line or the steps are gone:\n%s", view)
	}
	for _, l := range strings.Split(view, "\n") {
		if n := len([]rune(stripANSI(l))); n > 80 {
			t.Errorf("a line is %d columns: %q", n, l)
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := <-reply; got != "opus[1m]" {
		t.Errorf("answer %q", got)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if strings.Contains(m.View(), "haiku") {
		t.Error("the answered question is still shown")
	}
}

func TestKeysWithNoPromptAreDropped(t *testing.T) {
	var m tea.Model = newModel(false)
	m = keys(m, "stray")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	reply := make(chan string, 1)
	m, _ = m.Update(promptMsg{text: "> ", reply: reply})
	m = keys(m, "yes")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := <-reply; got != "yes" {
		t.Errorf("answer %q", got)
	}
}

func TestErrorsGoUnderTheTable(t *testing.T) {
	tu, _, _ := start(t)
	tu.steps = []engine.StepState{{Name: "a", Status: engine.Failed, Error: "model opus is not offered"}}
	top, _ := tu.frame(0, false)
	if !strings.Contains(top[len(top)-1], "a: model opus is not offered") {
		t.Errorf("frame %q", top)
	}
	for _, l := range top[:len(top)-1] {
		if strings.Contains(l, "not offered") {
			t.Errorf("the error stretches the table: %q", l)
		}
	}
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

func stripANSI(s string) string { return ansi.ReplaceAllString(s, "") }

func TestFrameFitsTheWindow(t *testing.T) {
	tu, _, _ := start(t)
	tu.steps = []engine.StepState{{Name: "code", Status: engine.Pending, Model: "claude-agent-acp opus", Brief: "/very/long/path/to/briefs/code.md",
		Input: strings.Repeat("x", 90), Output: strings.Repeat("y", 90)}}
	top, _ := tu.frame(100, false)
	for _, l := range top {
		if n := len([]rune(l)); n > 100 {
			t.Errorf("a line is %d columns: %q", n, l)
		}
	}
	if !strings.Contains(strings.Join(top, "\n"), "code.md") {
		t.Error("the brief is gone")
	}
}

func TestProceedAsksBeforeContinuingPastAChange(t *testing.T) {
	tu, in, sc := start(t)
	got := make(chan bool, 1)
	go func() {
		ok, _ := tu.Proceed(context.Background(), "/run", "the brief a.md changed since the checkpoint")
		got <- ok
	}()
	sc.wait("Proceed anyway?")
	typeLine(t, in, "y")
	if !<-got {
		t.Error("y did not proceed")
	}
	go func() {
		ok, _ := tu.Proceed(context.Background(), "/run", "x")
		got <- ok
	}()
	sc.wait("Proceed anyway?")
	typeLine(t, in, "")
	if <-got {
		t.Error("an empty answer proceeded")
	}
}

func TestRunningAgentShowsItsLastThoughtLines(t *testing.T) {
	tu := &TUI{title: "wf.toml", steps: []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Running}}}
	for i := range 15 {
		tu.Live("code", nil, engine.LiveThought, fmt.Sprintf("thought %d is a fairly long line about the code", i))
		tu.Live("code", nil, engine.LiveThought, "\n")
	}
	tu.Live("code", nil, engine.LiveThought, "still typ")
	_, bottom := tu.frame(30, false)
	if bottom[1] != "▸ code — thinking" {
		t.Errorf("heading %q", bottom[1])
	}
	body := bottom[2:]
	if len(body) != liveLines {
		t.Errorf("%d lines under the heading, want %d: %q", len(body), liveLines, body)
	}
	if body[len(body)-1] != "  still typ" {
		t.Errorf("last line %q", body[len(body)-1])
	}
	for _, l := range bottom {
		if n := len([]rune(l)); n > 30 {
			t.Errorf("%q is %d columns wide", l, n)
		}
	}
}

func TestRunningAgentShowsWhatItSays(t *testing.T) {
	tu := &TUI{title: "wf.toml", steps: []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Running}}}
	tu.Live("code", nil, engine.LiveThought, "I will read the code")
	tu.Live("code", nil, engine.LiveMessage, "Reading main.go\n")
	tu.Live("code", nil, engine.LiveMessage, "It builds.")
	_, bottom := tu.frame(0, false)
	want := []string{"", "▸ code — saying", "  I will read the code", "  Reading main.go", "  It builds."}
	if !slices.Equal(bottom, want) {
		t.Errorf("bottom %q, want %q", bottom, want)
	}
}

func TestRunningCommandShowsItAndItsLogs(t *testing.T) {
	tu := &TUI{title: "wf.toml", steps: []engine.StepState{{Name: "build", Kind: "shell", Status: engine.Running}}}
	tu.Live("build", nil, engine.LiveCommand, "make test")
	for i := range 12 {
		tu.Live("build", nil, engine.LiveLog, fmt.Sprintf("log %d", i))
	}
	_, bottom := tu.frame(0, false)
	want := []string{"", "▸ build — $ make test"}
	for i := 2; i < 12; i++ {
		want = append(want, fmt.Sprintf("  log %d", i))
	}
	if !slices.Equal(bottom, want) {
		t.Errorf("bottom %q, want %q", bottom, want)
	}
	tu.Live("build", nil, engine.LiveCommand, "make lint")
	if _, bottom := tu.frame(0, false); !slices.Equal(bottom, []string{"", "▸ build — $ make lint"}) {
		t.Errorf("a new command keeps the old logs: %q", bottom)
	}
}

func TestThePaneSitsUnderEverything(t *testing.T) {
	tu := &TUI{title: "wf.toml", notes: []string{"a note"},
		steps:   []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Running}},
		waiting: []string{"one", "two"}}
	tu.Live("code", nil, engine.LiveThought, "weighing it up\n")
	_, bottom := tu.frame(0, false)
	want := []string{"", "Waiting for an answer: one, two", "", "a note", "", "▸ code — thinking", "  weighing it up"}
	if !slices.Equal(bottom, want) {
		t.Errorf("bottom %q, want %q", bottom, want)
	}
}

func TestDetailFollowsTheLatestRunningUnit(t *testing.T) {
	tu := &TUI{title: "wf.toml", out: io.Discard, tail: []string{"old"}, steps: []engine.StepState{
		{Name: "a", Status: engine.Running}, {Name: "b", Status: engine.Running},
	}}
	tu.Live("a", nil, engine.LiveCommand, "one")
	tu.Live("b", nil, engine.LiveCommand, "two")
	if _, bottom := tu.frame(0, false); bottom[1] != "▸ b — $ two" {
		t.Errorf("heading %q, want b's", bottom[1])
	}
	tu.Changed(engine.Event{Step: "b"}, []engine.StepState{{Name: "a", Status: engine.Running}, {Name: "b", Status: engine.Passed}})
	if _, bottom := tu.frame(0, false); bottom[1] != "▸ a — $ one" {
		t.Errorf("heading %q after b passed, want a's", bottom[1])
	}
	tu.Changed(engine.Event{Step: "a"}, []engine.StepState{{Name: "a", Status: engine.Passed}, {Name: "b", Status: engine.Passed}})
	if _, bottom := tu.frame(0, false); !slices.Equal(bottom, []string{"", "▸ output", "  old"}) || len(tu.live) != 0 {
		t.Errorf("with nothing running: %q, %d live", bottom, len(tu.live))
	}
}

// held is how many lines a unit holds.
func held(l *live) int {
	n := len(l.says) + len(l.logs)
	if l.partial != "" {
		n++
	}
	return n
}

func TestARunningUnitHoldsAtMostTenLinesAndAnEndedOneNone(t *testing.T) {
	tu := &TUI{title: "wf.toml", out: io.Discard, steps: []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Running}, {Name: "build", Kind: "shell", Status: engine.Running},
	}}
	check := func(when string) {
		t.Helper()
		for name, l := range tu.live {
			if n := held(l); n > liveLines {
				t.Fatalf("%s: %s holds %d lines", when, name, n)
			}
		}
	}
	tu.Live("build", nil, engine.LiveCommand, "make test")
	for i := range 30 {
		tu.Live("build", nil, engine.LiveLog, fmt.Sprintf("log %d", i))
		tu.Live("code", nil, engine.LiveTool, fmt.Sprintf("call: read %d", i))
		check("a command's logs and an agent's tools")
	}
	for i := range 30 {
		tu.Live("code", nil, engine.LiveThought, fmt.Sprintf("thought %d\n", i))
		tu.Live("code", nil, engine.LiveTool, fmt.Sprintf("call: edit %d", i))
		tu.Live("code", nil, engine.LiveMessage, fmt.Sprintf("message %d", i))
		check("an agent thinking, calling tools and saying")
	}
	if got := held(tu.live["code"]); got != liveLines {
		t.Errorf("the agent holds %d lines, want %d", got, liveLines)
	}
	tu.Changed(engine.Event{Step: "code"}, []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Passed}, {Name: "build", Kind: "shell", Status: engine.Running},
	})
	if _, ok := tu.live["code"]; ok {
		t.Error("an ended unit keeps its lines")
	}
	tu.Live("code", nil, engine.LiveMessage, "a late line\n")
	if _, ok := tu.live["code"]; ok {
		t.Error("a late line brings back an ended unit")
	}
	if got := held(tu.live["build"]); got != liveLines {
		t.Errorf("the running command holds %d lines, want %d", got, liveLines)
	}
}

func TestCutDropsTabsAndControlCharacters(t *testing.T) {
	got := cut("ok  \texample/x\t(cached)\r")
	if want := "ok   example/x (cached)"; got != want {
		t.Errorf("cut = %q, want %q", got, want)
	}
}

func TestASuccessfulRunEndsWithItsOutputsAndTheBanner(t *testing.T) {
	tu, _, sc := start(t)
	tu.Changed(engine.Event{Step: "write"}, []engine.StepState{
		{Name: "write", Status: engine.Passed, Outputs: map[string]any{"lines": 2, "path": "out.txt"}},
		{Name: "tag", Status: engine.Passed, Entries: []any{map[string]any{"each": "a"}}},
		{Name: "final", Status: engine.Passed},
	})
	tu.Done(0)
	sc.wait("  Outputs\n  STEP    OUTPUT  VALUE\n  write   lines   2\n  write   path    out.txt\n  tag[0]  each    a\n")
	sc.wait("S U C C E S S F U L L Y")
	sc.wait("F I N I S H E D")
}

func TestAFailedRunEndsWithoutTheBanner(t *testing.T) {
	tu, _, sc := start(t)
	tu.Changed(engine.Event{Step: "write"}, []engine.StepState{{Name: "write", Status: engine.Failed, Error: "no"}})
	tu.Done(1)
	sc.wait("looprail: exit 1, a step failed")
	if strings.Contains(sc.String(), "F I N I S H E D") {
		t.Error("a failed run showed the banner")
	}
}

func TestTypedStopStopsAHumanStepThatDeclaresStop(t *testing.T) {
	a := choose([]string{"Go", "Stop"}, " stop ")
	if a.Action != "Stop" || !a.Stops() {
		t.Errorf("answer %+v stops %v", a, a.Stops())
	}
	if a := choose([]string{"Go", "Stop"}, "go"); a.Action != "Go" || a.Stops() {
		t.Errorf("answer %+v stops %v", a, a.Stops())
	}
}

func TestTypedRetrySendsNoText(t *testing.T) {
	if a := choose(engine.FailureChoices, " Retry "); a != (engine.Answer{Action: engine.ActionRetry}) {
		t.Errorf("answer %+v", a)
	}
	if a := choose(engine.FailureChoices, "retry: use the fixture"); a != (engine.Answer{Text: "retry: use the fixture"}) {
		t.Errorf("a retry took text: %+v", a)
	}
}

func TestTypedFeedbackAndAskCarryTheirText(t *testing.T) {
	choices := append(slices.Clone(engine.FailureChoices), engine.ActionFeedback, engine.ActionAsk)
	if a := choose(choices, "Feedback: use the fixture "); a != (engine.Answer{Action: engine.ActionFeedback, Text: "use the fixture"}) {
		t.Errorf("answer %+v", a)
	}
	if a := choose(choices, "ask: why did it fail?"); a != (engine.Answer{Action: engine.ActionAsk, Text: "why did it fail?"}) {
		t.Errorf("answer %+v", a)
	}
	if a := choose(choices, "ask"); a != (engine.Answer{Action: engine.ActionAsk}) {
		t.Errorf("answer %+v", a)
	}
	if a := choose(engine.FailureChoices, "feedback: again"); a != (engine.Answer{Text: "feedback: again"}) {
		t.Errorf("feedback not offered: %+v", a)
	}
	if a := choose(engine.FailureChoices, "investigate"); a != (engine.Answer{Text: "investigate"}) {
		t.Errorf("investigate not offered: %+v", a)
	}
}
