package oprun

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/operator"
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

func TestALimitedStepsPromptGivesTheResetTime(t *testing.T) {
	p := stepLimitedPrompt(engine.Event{Step: "code", Error: "the harness hit a usage limit: You've hit your limit · resets 5pm (UTC)"})
	if !strings.HasPrefix(p, headStepLimited+"code") || !strings.Contains(p, "When the limit resets: resets 5pm (UTC).") {
		t.Errorf("prompt:\n%s", p)
	}
	if p := stepLimitedPrompt(engine.Event{Step: "code", Error: "rate limited"}); !strings.Contains(p, "unknown") {
		t.Errorf("prompt with no reset time:\n%s", p)
	}
}
