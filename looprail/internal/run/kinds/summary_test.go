package kinds

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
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

const namedCodeThenCI = namedCode + `
[[step.ci]]
kind = "shell"
description = "Runs ci."
needs = ["code"]
run = ["echo FAIL TestLogin; exit 1"]
`

func TestAFailedShellStepIsSummarisedInTheLiveSessionOfTheAgentItNeeds(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{`{"message": "done"}`, "TestLogin fails because the change dropped a nil check."}, acptest.ReplySeparator)
	r := runSessions(t, fmt.Sprintf(coder, "run")+namedCodeThenCI, map[string][]string{"CODE": {"-calls", calls, "-replies", replies}}, nil)
	if r.code == 0 || len(r.asks) != 1 || r.asks[0].Failure == nil {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	const want = "TestLogin fails because the change dropped a nil check."
	if !strings.Contains(r.asks[0].Failure.Summary, want) {
		t.Errorf("summary %q\n%s", r.asks[0].Failure.Summary, r.output)
	}
	if !slices.Equal(r.calls, []string{"session/new", "session/prompt", "session/prompt"}) {
		t.Errorf("calls %q: the summary goes into the agent's session", r.calls)
	}
	if len(r.prompts) != 2 {
		t.Fatalf("prompts %q", r.prompts)
	}
	logDir := filepath.Join(r.runDir, "logs", "0001", "ci~1")
	for _, part := range []string{"Step ci of this looprail failed after you, as step code", "FAIL TestLogin", "change nothing", "at most four sentences", "The folder of its full log, whose output records hold its whole output: " + logDir} {
		if !strings.Contains(r.prompts[1], part) {
			t.Errorf("the summary prompt lacks %q:\n%s", part, r.prompts[1])
		}
	}
	ciDir := filepath.Join(r.runDir, "steps", "ci", "1")
	b, err := os.ReadFile(filepath.Join(ciDir, engine.FailureSummaryFile))
	if err != nil || !strings.Contains(string(b), want) {
		t.Errorf("%s: %v %q", engine.FailureSummaryFile, err, b)
	}
	if _, err := os.Stat(filepath.Join(ciDir, "summary-1", "reply.md")); err != nil {
		t.Errorf("the summary's reply: %v", err)
	}
	if tok := r.st.get("code").Tokens; tok == nil || tok.Out == 0 {
		t.Errorf("the summary's tokens count on the agent step: %+v", tok)
	}
}

func TestAShellStepAfterAnInlineAgentHasNoSummary(t *testing.T) {
	r := runSessions(t, codeStep+`
[[step.ci]]
kind = "shell"
description = "Runs ci."
needs = ["code"]
run = ["exit 1"]
`, map[string][]string{"CODE": {"-models", "big", "-reply", `{"message": "done"}`}}, nil)
	if len(r.asks) != 1 || r.asks[0].Failure.Summary != "" || !slices.Equal(r.asks[0].Choices, engine.FailureChoices) {
		t.Fatalf("asks %+v", r.asks)
	}
	if count(r.calls, "session/new") != 1 || count(r.calls, "session/prompt") != 1 {
		t.Errorf("calls %q", r.calls)
	}
}

func TestALimitedAgentStepGetsTheFixedSummaryWithoutAPrompt(t *testing.T) {
	r := runSessions(t, codeStep, map[string][]string{"CODE": {"-models", "big", "-limit"}}, nil)
	if len(r.asks) != 1 || r.asks[0].Failure.Summary != engine.LimitedSummary {
		t.Fatalf("asks %+v\n%s", r.asks, r.output)
	}
	if count(r.calls, "session/prompt") != 1 {
		t.Errorf("calls %q", r.calls)
	}
}

func TestAFailedShellStepIsFixedBeforeItsRetry(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{`{"message": "done"}`, "the first summary", "I fixed the clock.", "the second summary"}, acptest.ReplySeparator)
	r := runSessions(t, fmt.Sprintf(coder, "run")+namedCodeThenCI+"max_retries = 1\n",
		map[string][]string{"CODE": {"-calls", calls, "-replies", replies}}, nil, "retry|fix the clock")
	if r.code == 0 || len(r.asks) != 2 {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	if got := r.asks[0].Choices; strings.Join(got, ",") != "retry,skip,stop" {
		t.Errorf("choices %v", got)
	}
	ciDir := filepath.Join(r.runDir, "steps", "ci", "1")
	if count(r.calls, "session/new") != 1 || count(r.calls, "session/prompt") != 4 {
		t.Errorf("calls %q: the summaries and the fix go into the agent's session", r.calls)
	}
	if len(r.prompts) != 4 {
		t.Fatalf("prompts %q", r.prompts)
	}
	for _, part := range []string{"fix what made it fail", "fix the clock", "the first summary", "FAIL TestLogin", ciDir} {
		if !strings.Contains(r.prompts[2], part) {
			t.Errorf("the fix prompt lacks %q:\n%s", part, r.prompts[2])
		}
	}
	if calls := shellRecords(t, r.runDir, "ci~1"); countKind(calls, logs.KindCall) != 2 || countKind(calls, logs.KindOutput) != 2 {
		t.Errorf("the retry did not run: %+v", calls)
	}
	if _, err := os.Stat(filepath.Join(ciDir, "fix-1", "prompt.md")); err != nil {
		t.Errorf("the fix's prompt: %v", err)
	}
}
