package tui

import (
	"context"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// fakeHandle is a run's operator that answers at once.
type fakeHandle struct {
	mu        sync.Mutex
	asked     []string
	reflected int
}

func (f *fakeHandle) Ask(_ context.Context, question string) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, question)
	return "The fixture was never copied.\nCopy it first.", "/run/operator/answers/1.md", nil
}

func (f *fakeHandle) Reflect(context.Context) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reflected++
	return "## build\n\nIt went well.\n", "/run/operator/reflection.md", nil
}

func (f *fakeHandle) reflections() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reflected
}

func (f *fakeHandle) questions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func failureQuestion() engine.Question {
	return engine.Question{Step: "test", Ask: "Step test failed: exit 1. Continue, or stop?",
		Choices: slices.Clone(engine.FailureChoices), Failure: &engine.Failure{Error: "exit 1"}}
}

// responded is q once the operator responded with a fix step.
func responded(q engine.Question) engine.Question {
	f := *q.Failure
	f.Operator = &engine.OperatorResponse{
		Verdict: engine.VerdictAnswer, WhatHappened: "The test could not open testdata/x.", LikelyCause: "The fixture was never copied.",
		Confidence: "high", Recommended: &engine.Recommendation{Choice: engine.ActionFix, Text: "Copy it.", Evidence: "open testdata/x: no such file"},
		Fix:       &engine.FixProposal{Number: 1, Kind: "shell", Description: "Copy the fixture.", Commands: []string{"cp fixtures/x testdata/x"}},
		WouldHelp: []string{"a fixture check"},
	}
	q.Failure = &f
	q.Choices = append(slices.Clone(q.Choices), engine.ActionFix)
	return q
}

func TestANoteDrawsUnderItsStepCutAt300Characters(t *testing.T) {
	tu, _, sc := start(t)
	tu.Changed(engine.Event{Step: "build"}, []engine.StepState{
		{Name: "build", Status: engine.Passed}, {Name: "test", Status: engine.Running},
	})
	note := strings.Repeat("x", 400)
	tu.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "build", Text: note})
	want := "operator: " + strings.Repeat("x", 299) + "…"
	sc.wait(want)
	top, _ := tu.frame(0, false)
	i := slices.IndexFunc(top, func(l string) bool { return strings.Contains(l, "build") })
	if i < 0 || i+1 >= len(top) || !strings.HasSuffix(top[i+1], want) || !strings.Contains(top[i+2], "test") {
		t.Errorf("the note is not on the line under its step:\n%s", strings.Join(top, "\n"))
	}
	if strings.Contains(sc.String(), strings.Repeat("x", 300)) {
		t.Error("the note is not cut at 300 characters")
	}
	tu.Operator(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: "the harness exited"})
	sc.wait("! the operator failed: the harness exited")
}

func TestAFailureShowsTheOperatorsResponseAboveTheChoices(t *testing.T) {
	tu, in, sc := start(t)
	answer := make(chan engine.Answer, 1)
	go func() {
		a, _ := tu.Ask(context.Background(), responded(failureQuestion()))
		answer <- a
	}()
	sc.wait("test failed: exit 1\n" +
		"The operator's response:\n" +
		"  What happened: The test could not open testdata/x.\n" +
		"  Likely cause (high confidence): The fixture was never copied.\n" +
		"  Recommended answer: fix, with: Copy it.\n" +
		"  Evidence: open testdata/x: no such file\n" +
		"  Fix step fix-1 (shell): Copy the fixture.\n" +
		"    $ cp fixtures/x testdata/x\n" +
		"  Access it did not have: none\n" +
		"  What would help: a fixture check\n" +
		"Choose retry, skip, stop, fix (recommended), or type an answer.\n" +
		"Type fix to run the operator's fix step, or fix: and a command to run in its place.\n> ")
	typeLine(t, in, "Fix")
	if a := <-answer; a != (engine.Answer{Action: engine.ActionFix}) {
		t.Errorf("answer %+v", a)
	}
}

func TestAResponseThatFoundNoAnswerSaysWhatItLookedAt(t *testing.T) {
	lines := OperatorLines(&engine.OperatorResponse{Verdict: engine.VerdictGiveUp, WhatHappened: "exit 1",
		LookedAt: []string{"the log", "the brief"}, RuledOut: []string{"the network"}, WouldHelp: []string{"the CI logs"}})
	want := []string{"The operator found no answer.", "  What happened: exit 1", "  What it looked at: the log; the brief",
		"  What it ruled out: the network", "  What would help: the CI logs"}
	if !slices.Equal(lines, want) {
		t.Errorf("lines:\n%s", strings.Join(lines, "\n"))
	}
	if OperatorLines(nil) != nil {
		t.Error("no response has lines")
	}
	if got := OperatorLines(&engine.OperatorResponse{Verdict: engine.VerdictStopped, WhatHappened: "A person stopped the operator before it answered."}); !slices.Equal(got, []string{"The operator was stopped before it answered."}) {
		t.Errorf("a stopped investigation shows as %q", got)
	}
}

func TestARevisedQuestionKeepsWhatIsTyped(t *testing.T) {
	tu, in, sc := start(t)
	q := failureQuestion()
	answer := make(chan engine.Answer, 1)
	go func() {
		a, _ := tu.Ask(context.Background(), q)
		answer <- a
	}()
	sc.wait("Choose retry, skip, stop, or type an answer.\n> ")
	// The pipe hands over the rest only once the scanner holds "fi".
	io.WriteString(in, "fi")
	tu.Revise(responded(q))
	sc.wait("Choose retry, skip, stop, fix (recommended), or type an answer.\n")
	typeLine(t, in, "x: cp other/x testdata/x")
	if a := <-answer; a != (engine.Answer{Action: engine.ActionFix, Text: "cp other/x testdata/x"}) {
		t.Errorf("answer %+v", a)
	}
	// A question no longer open is left alone.
	tu.Revise(responded(q))
}

func TestTypedFixCarriesItsText(t *testing.T) {
	choices := append(slices.Clone(engine.FailureChoices), engine.ActionFix)
	if a := choose(choices, "fix: cp a b"); a != (engine.Answer{Action: engine.ActionFix, Text: "cp a b"}) {
		t.Errorf("answer %+v", a)
	}
	if a := choose(engine.FailureChoices, "fix: cp a b"); a != (engine.Answer{Text: "fix: cp a b"}) {
		t.Errorf("fix not offered: %+v", a)
	}
}

func TestTheAskKeySendsAQuestionToTheOperator(t *testing.T) {
	tu, in, sc := start(t)
	h := &fakeHandle{}
	tu.SetOperator(h)
	tu.Changed(engine.Event{Step: "test"}, []engine.StepState{{Name: "test", Status: engine.Running}})
	sc.wait("Type ? and your question to ask the operator.")
	answer := make(chan engine.Answer, 1)
	go func() {
		a, _ := tu.Ask(context.Background(), engine.Question{Step: "test", Ask: "Ship it?"})
		answer <- a
	}()
	sc.wait("test asks: Ship it?\n> ")
	typeLine(t, in, "? why did it fail?")
	sc.wait("You asked the operator: why did it fail?\noperator: The fixture was never copied.\n  Copy it first.\n  (in /run/operator/answers/1.md)")
	typeLine(t, in, "?")
	sc.wait(operatorPrompt)
	typeLine(t, in, "and now?")
	sc.wait("You asked the operator: and now?\noperator: The fixture was never copied.")
	if got := h.questions(); !slices.Equal(got, []string{"why did it fail?", "and now?"}) {
		t.Errorf("the operator was asked %q", got)
	}
	typeLine(t, in, "yes")
	if a := <-answer; a.Text != "yes" {
		t.Errorf("the question held on was answered %+v", a)
	}
}

func TestWithNoOperatorTheAskKeyIsAnAnswer(t *testing.T) {
	tu, in, sc := start(t)
	answer := make(chan engine.Answer, 1)
	go func() {
		a, _ := tu.Ask(context.Background(), engine.Question{Step: "q", Ask: "Why?"})
		answer <- a
	}()
	sc.wait("q asks: Why?\n> ")
	typeLine(t, in, "? none")
	if a := <-answer; a.Text != "? none" {
		t.Errorf("answer %+v", a)
	}
}

func TestDoneOffersSelfReflectOnATerminal(t *testing.T) {
	tu, _, sc := start(t)
	h := &fakeHandle{}
	tu.SetOperator(h)
	tu.mu.Lock()
	tu.readKey = func() (string, error) { return reflectKey, nil }
	tu.mu.Unlock()
	tu.Changed(engine.Event{Step: "build"}, []engine.StepState{{Name: "build", Status: engine.Failed, Error: "no"}})
	tu.Done(1)
	sc.wait("Press r to have the operator reflect on the run (Self-reflect), or any other key to end.\n")
	sc.wait("## build\n\nIt went well.\n\nThe reflection is in /run/operator/reflection.md\n")
}

func TestDoneWaitsForNoKeyAwayFromATerminal(t *testing.T) {
	tu, _, sc := start(t)
	h := &fakeHandle{}
	tu.SetOperator(h)
	done := make(chan struct{})
	go func() {
		tu.Done(0)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Done waited away from a terminal")
	}
	if h.reflections() != 0 || strings.Contains(sc.String(), "Self-reflect") {
		t.Errorf("Done offered a reflection away from a terminal:\n%s", sc.String())
	}
}

func TestOtherKeysEndWithoutAReflection(t *testing.T) {
	tu, _, sc := start(t)
	h := &fakeHandle{}
	tu.SetOperator(h)
	tu.mu.Lock()
	tu.readKey = func() (string, error) { return "q", nil }
	tu.mu.Unlock()
	tu.Done(0)
	sc.wait("Self-reflect")
	if h.reflections() != 0 {
		t.Error("another key reflected")
	}
}

func TestTheScreenAsksTheOperatorAndEditsTheFix(t *testing.T) {
	var m tea.Model = newModel(false)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	asked := make(chan string, 1)
	m, _ = m.Update(operatorMsg{ask: func(q string) { asked <- q }})
	reply := make(chan string, 1)
	m, _ = m.Update(promptMsg{text: "test failed: exit 1\n> ", reply: reply})
	m = keys(m, "?")
	if !strings.Contains(m.View(), operatorPrompt) {
		t.Fatalf("the ask key opened no input:\n%s", m.View())
	}
	m = keys(m, "why")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if q := <-asked; q != "why" {
		t.Errorf("the operator was asked %q", q)
	}
	if strings.Contains(m.View(), operatorPrompt) || !strings.Contains(m.View(), "test failed") {
		t.Errorf("the question is not back:\n%s", m.View())
	}
	m = keys(m, "ret")
	m, _ = m.Update(promptMsg{text: "test failed: exit 1\nfix offered\n> ", edit: "cp a b", reply: reply})
	if !strings.Contains(m.View(), "fix offered") || !strings.Contains(m.View(), "ret") {
		t.Errorf("the revision lost the typed text:\n%s", m.View())
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlE})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := <-reply; got != "fix: cp a b" {
		t.Errorf("answer %q", got)
	}
}
