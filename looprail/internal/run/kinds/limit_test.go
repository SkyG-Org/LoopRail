package kinds

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// limitRows is claudeRows with a second agent whose first row is the same
// Claude model as the coder's.
const limitRows = `
[agents.reviewer]
lifetime = "step"

[[agents.reviewer.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.reviewer.llm]]
provider = "codex"
`

const limitSteps = `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"
on_fail = "code"

[step.code.outputs]
message = { type = "string", description = "The message." }

[[step.again]]
kind = "agent"
description = "Runs code again."
agent = { name = "coder" }
brief = "brief.md"
needs = ["code"]

[step.again.outputs]
message = { type = "string", description = "The message." }

[[step.review]]
kind = "agent"
description = "Reviews."
agent = { name = "reviewer" }
brief = "brief.md"
needs = ["again"]

[step.review.outputs]
message = { type = "string", description = "The message." }
`

func limitFile() string {
	return fmt.Sprintf(claudeRows, "claude-opus-5-5") + limitRows + limitSteps
}

func pinRow(i int) func(*spec.File) error {
	return func(f *spec.File) error {
		sets := spec.Sets{}
		set, err := spec.ParseSet("@coder", fmt.Sprintf("llm=%d", i))
		if err != nil {
			return err
		}
		sets.Add("@coder", set)
		return f.ApplySets(sets)
	}
}

func TestAUsageLimitMovesTheAgentToItsNextRow(t *testing.T) {
	r := runSessions(t, limitFile(), map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-limit"},
		"CODEX":  {"-reply", `{"message":"codex"}`},
	}, nil)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.output)
	}
	if len(r.asks) != 0 {
		t.Errorf("a person was asked: %+v", r.asks)
	}
	code := r.st.get("code")
	if code.Status != engine.Passed || code.Outputs["message"] != "codex" || code.Loops != 1 || code.Retry != 0 || code.Returns != 0 {
		t.Errorf("code %+v", code)
	}
	if !strings.Contains(code.Session, "llm[0]") || !strings.Contains(code.Session, "hit a usage limit") || !strings.Contains(code.Session, "llm[1]") {
		t.Errorf("code's session says %q", code.Session)
	}
	if !strings.Contains(r.output, "hit a usage limit, so it runs on llm[1]") {
		t.Errorf("the output does not show the switch:\n%s", r.output)
	}
	for _, name := range []string{"code", "again", "review"} {
		if st := r.st.get(name); !strings.HasSuffix(st.Model, "default model") {
			t.Errorf("%s shows the model as %q, not the codex row", name, st.Model)
		}
	}
	want := []string{
		"session/new", "session/set_config_option model=opus", "session/prompt",
		"session/new", "session/prompt",
		"session/new", "session/prompt",
		"session/new", "session/prompt",
	}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls %q, want %q", r.calls, want)
	}
	if len(r.prompts) != 4 || !strings.Contains(r.prompts[1], "Fix issue 7.") || !strings.Contains(r.prompts[1], "usage limit") {
		t.Errorf("prompts %q", r.prompts)
	}
}

func TestAPinnedRowGoesToFailoverOnAUsageLimit(t *testing.T) {
	r := runSessions(t, limitFile(), map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-limit"},
		"CODEX":  {"-reply", `{"message":"codex"}`},
	}, pinRow(0))
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != engine.Limited || st.Returns != 0 {
		t.Fatalf("%+v", st)
	}
	if len(r.asks) != 1 {
		t.Errorf("asks %+v", r.asks)
	}
	if count(r.calls, "session/new") != 1 {
		t.Errorf("a pinned row switched: %q", r.calls)
	}
}

func TestEveryRowLimitedFailsAsLimited(t *testing.T) {
	r := runSessions(t, limitFile(), map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-limit"},
		"CODEX":  {"-limit"},
	}, nil)
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != engine.Limited || st.Returns != 0 || st.Loops != 1 {
		t.Fatalf("%+v", st)
	}
	if strings.Contains(st.Error, "no llm row started") {
		t.Errorf("the step failed as a start failure: %s", st.Error)
	}
	if len(r.asks) != 1 || len(r.prompts) != 2 {
		t.Errorf("asks %+v, prompts %q", r.asks, r.prompts)
	}
}

func TestARetryAfterAUsageLimitRunsTheLastRowOnce(t *testing.T) {
	r := runSessions(t, limitFile(), map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-limit"},
		"CODEX":  {"-limit"},
	}, nil, "retry|")
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != engine.Limited || st.Retry != 1 {
		t.Fatalf("%+v", st)
	}
	want := []string{
		"session/new", "session/set_config_option model=opus", "session/prompt",
		"session/new", "session/prompt",
		"session/new", "session/prompt",
	}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls %q, want %q", r.calls, want)
	}
	if len(r.asks) != 2 {
		t.Errorf("asks %+v", r.asks)
	}
}

func TestAFailoverAgentStartsNoExhaustedRow(t *testing.T) {
	text := strings.Replace(limitFile(), "on_fail = \"code\"\n", "failover = \"agent\"\n", 1)
	r := runSessions(t, text, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-limit"},
		"CODEX":  {"-limit"},
	}, nil)
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != engine.Limited {
		t.Fatalf("%+v", st)
	}
	if count(r.calls, "session/new") != 2 {
		t.Errorf("the failover started a session on an exhausted row: %q", r.calls)
	}
}

func TestACrashMentioningAQuotaDoesNotSwitch(t *testing.T) {
	text := strings.Replace(limitFile(), "on_fail = \"code\"\n", "", 1)
	r := runSessions(t, text, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-error", "upstream answered 429: you've hit your quota"},
		"CODEX":  {"-reply", `{"message":"codex"}`},
	}, nil)
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != "" {
		t.Fatalf("%+v", st)
	}
	if count(r.calls, "session/new") != 1 {
		t.Errorf("a crash switched rows: %q", r.calls)
	}
}
