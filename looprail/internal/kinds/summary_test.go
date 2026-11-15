package kinds

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/acptest"
	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
)

func TestAFailedAgentStepIsSummarisedByItsOwnSession(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{"not json", "still not json", "no json again", "I never wrote the final JSON: the brief's output was unclear."}, acptest.ReplySeparator)
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "big", "-calls", calls, "-replies", replies}})
	if r.code == 0 || len(r.asks) != 1 || r.asks[0].Failure == nil {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	const want = "I never wrote the final JSON: the brief's output was unclear."
	if !strings.Contains(r.asks[0].Failure.Summary, want) {
		t.Errorf("summary %q", r.asks[0].Failure.Summary)
	}
	if len(r.prompts) != 4 || !strings.HasPrefix(r.prompts[3], "This step failed: ") {
		t.Errorf("prompts %q", r.prompts)
	}
	b, err := os.ReadFile(filepath.Join(r.runDir, "steps", "code", "1", engine.FailureSummaryFile))
	if err != nil || !strings.Contains(string(b), want) {
		t.Errorf("%s: %v %q", engine.FailureSummaryFile, err, b)
	}
}

func TestAFailedShellStepIsSummarisedByTheAgentItNeeds(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{`{"message": "done"}`, "TestLogin fails because the change dropped a nil check."}, acptest.ReplySeparator)
	r := runAgents(t, codeStep+`
[[step.ci]]
kind = "shell"
description = "Runs ci."
needs = ["code"]
run = ["echo FAIL TestLogin; exit 1"]
`, map[string][]string{"CODE": {"-models", "big", "-calls", calls, "-replies", replies}})
	if r.code == 0 || len(r.asks) != 1 || r.asks[0].Failure == nil {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	const want = "TestLogin fails because the change dropped a nil check."
	if !strings.Contains(r.asks[0].Failure.Summary, want) {
		t.Errorf("summary %q\n%s", r.asks[0].Failure.Summary, r.output)
	}
	if len(r.prompts) != 2 {
		t.Fatalf("prompts %q", r.prompts)
	}
	for _, part := range []string{"Step ci of this looprail failed after step code", "Fix issue 7.", `{"message": "done"}`, "FAIL TestLogin", "change nothing"} {
		if !strings.Contains(r.prompts[1], part) {
			t.Errorf("the summary prompt lacks %q:\n%s", part, r.prompts[1])
		}
	}
	b, err := os.ReadFile(filepath.Join(r.runDir, "steps", "ci", "1", engine.FailureSummaryFile))
	if err != nil || !strings.Contains(string(b), want) {
		t.Errorf("%s: %v %q", engine.FailureSummaryFile, err, b)
	}
}

func TestAFailedShellStepIsInvestigatedThenFixedBeforeItsRetry(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{`{"message": "done"}`, "the first summary", "# Report\nThe test expects the old clock.", "I fixed the clock.", "the second summary"}, acptest.ReplySeparator)
	r := runAgentsAnswering(t, codeStep+`
[[step.ci]]
kind = "shell"
description = "Runs ci."
needs = ["code"]
run = ["echo FAIL TestLogin; exit 1"]
max_retries = 1
`, map[string][]string{"CODE": {"-models", "big", "-calls", calls, "-replies", replies}}, "investigate|look at the clock", "retry|fix the clock")
	if r.code == 0 || len(r.asks) != 3 {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	if got := r.asks[0].Choices; strings.Join(got, ",") != "retry,skip,stop,investigate" {
		t.Errorf("choices %v", got)
	}
	const report = "# Report\nThe test expects the old clock."
	if !strings.HasSuffix(r.asks[1].Failure.Investigation, report) {
		t.Errorf("the second ask's investigation %q", r.asks[1].Failure.Investigation)
	}
	ciDir := filepath.Join(r.runDir, "steps", "ci", "1")
	if b, err := os.ReadFile(filepath.Join(ciDir, engine.InvestigationFile)); err != nil || !strings.HasSuffix(string(b), report+"\n") {
		t.Errorf("%s: %v %q", engine.InvestigationFile, err, b)
	}
	if len(r.prompts) != 5 {
		t.Fatalf("prompts %q", r.prompts)
	}
	for _, part := range []string{"asked you to investigate", "Fix issue 7.", `{"message": "done"}`, "FAIL TestLogin", "the first summary", "look at the clock", ciDir, "change nothing"} {
		if !strings.Contains(r.prompts[2], part) {
			t.Errorf("the investigation prompt lacks %q:\n%s", part, r.prompts[2])
		}
	}
	for _, part := range []string{"fix what made it fail", "fix the clock", report, "echo FAIL TestLogin; exit 1"} {
		if !strings.Contains(r.prompts[3], part) {
			t.Errorf("the fix prompt lacks %q:\n%s", part, r.prompts[3])
		}
	}
	if _, err := os.Stat(filepath.Join(ciDir, "retry-1", "run-0.log")); err != nil {
		t.Errorf("the retry did not run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ciDir, "fix-1", "prompt.md")); err != nil {
		t.Errorf("the fix session's prompt: %v", err)
	}
}
