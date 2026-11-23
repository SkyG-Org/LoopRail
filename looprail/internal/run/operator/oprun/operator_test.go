package oprun

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

func TestFixSteps(t *testing.T) {
	for step, want := range map[string]bool{"fix-1": true, "w/fix-12": true, "fix-": false, "fix-a": false, "fixer-1": false, "w/fix-1/code": false, "code": false} {
		if got := isFixStep(step); got != want {
			t.Errorf("isFixStep(%q) = %v", step, got)
		}
	}
}

func TestIsGitRepo(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if !isGitRepo(deep) {
		t.Error("a folder in a repo is no repo")
	}
	if dir := t.TempDir(); isGitRepo(dir) && !isGitRepo(filepath.Dir(dir)) {
		t.Errorf("%s is a repo", dir)
	}
}

func TestTheNewestFailureIsTakenFirst(t *testing.T) {
	o := &Operator{queue: []*job{
		{kind: operator.TurnNote, step: "a"},
		{kind: operator.TurnInvestigation, step: "b"},
		{kind: operator.TurnNote, step: "c"},
		{kind: operator.TurnInvestigation, step: "d"},
	}}
	var order []string
	for j := o.pop(); j != nil; j = o.pop() {
		order = append(order, j.step)
	}
	if got := strings.Join(order, ""); got != "dbac" {
		t.Errorf("taken in order %s", got)
	}
}

func TestTheRunStartedPromptAsksForATitleFromTheInputs(t *testing.T) {
	p := runStartedPrompt()
	for _, want := range []string{"run.inputs", "notes.title", "title"} {
		if !strings.Contains(p, want) {
			t.Errorf("the prompt does not say %s:\n%s", want, p)
		}
	}
	if !strings.Contains(defaultBrief, "`notes.title`") {
		t.Error("the default brief does not name notes.title")
	}
}

// TestATitleEventDropsControlCharacters reads a title entry that carries
// escape codes, as a journal written by other than the tool could, and
// emits only its printable text.
func TestATitleEventDropsControlCharacters(t *testing.T) {
	ts := &turnState{hide: func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.TOKEN]") }}
	ev, ok := ts.event(operator.Entry{Kind: operator.EntryTitle, Title: &operator.Title{Text: "\x1b[2JFix\nit s3cret"}})
	if !ok || ev.Kind != engine.OperatorTitle || ev.Text != "[2JFix it [env.TOKEN]" {
		t.Errorf("event %+v, %v", ev, ok)
	}
}

func TestALimitedStepsPromptGivesTheResetTime(t *testing.T) {
	p := stepLimitedPrompt(engine.Event{Step: "code", Error: "the harness hit a usage limit: You've hit your limit · resets 5pm (UTC)"})
	if !strings.HasPrefix(p, headStepLimited+"code") || !strings.Contains(p, "When the limit resets: resets 5pm (UTC).") {
		t.Errorf("prompt:\n%s", p)
	}
	if p := stepLimitedPrompt(engine.Event{Step: "code", Error: "rate limited"}); !strings.Contains(p, "unknown") {
		t.Errorf("prompt with no reset time:\n%s", p)
	}
}

// TestARetrysFailureIsInvestigatedAgain asks about one failure twice, then
// about the failure of a person's retry of the same loop, and counts the
// investigations queued.
func TestARetrysFailureIsInvestigatedAgain(t *testing.T) {
	o := &Operator{loops: map[string]int{}, retries: map[string]int{}, status: map[string]string{}, investigated: map[string]bool{}, timers: map[string]*time.Timer{}}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	q := engine.Question{Step: "ci", Failure: &engine.Failure{Error: "exit 1"}}
	queued := func() int {
		n := 0
		for _, j := range o.queue {
			if j.kind == operator.TurnInvestigation {
				n++
			}
		}
		return n
	}
	o.Changed(engine.Event{Step: "ci", Status: engine.Failed, Loops: 1}, nil)
	o.Investigate(gone, q)
	o.Investigate(gone, q)
	if n := queued(); n != 1 {
		t.Fatalf("%d investigations of one failure", n)
	}
	o.Changed(engine.Event{Step: "ci", Status: engine.Failed, Loops: 1, Retry: 1}, nil)
	o.Investigate(gone, q)
	if n := queued(); n != 2 {
		t.Errorf("%d investigations after the retry failed, want 2", n)
	}
}
