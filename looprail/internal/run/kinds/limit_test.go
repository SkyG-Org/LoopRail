package kinds

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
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
	dir := stepDirWith(t, r.runDir, "code", "reply-limited-1.md")
	if got := readFile(t, filepath.Join(dir, "reply-limited-1.md")); strings.Contains(got, "codex") {
		t.Errorf("reply-limited-1.md holds the next row's reply: %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "reply.md")); !strings.Contains(got, `{"message":"codex"}`) {
		t.Errorf("reply.md is not the codex row's: %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "prompt-limited-1.md")); got != r.prompts[0] {
		t.Errorf("prompt-limited-1.md %q, want the first row's prompt %q", got, r.prompts[0])
	}
	if got := readFile(t, filepath.Join(dir, "prompt.md")); got != r.prompts[1] {
		t.Errorf("prompt.md %q, want the codex row's prompt %q", got, r.prompts[1])
	}
}

// stepDirWith is the folder of a run of step that holds the file name.
func stepDirWith(t *testing.T, runDir, step, name string) string {
	t.Helper()
	var found []string
	filepath.WalkDir(filepath.Join(runDir, "steps", step), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == name {
			found = append(found, filepath.Dir(path))
		}
		return nil
	})
	if len(found) != 1 {
		t.Fatalf("%s of step %s is in %q", name, step, found)
	}
	return found[0]
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// heldRows is a run-long coder and a reviewer whose first rows are the same
// Claude model, and three steps: code, then a review that hits a usage limit
// on that model, then code again on the coder's held session.
const heldRows = `
[harnesses.claude]
command = %CLAUDE

[harnesses.codex]
command = %CODEX

[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.coder.llm]]
provider = "codex"

[agents.reviewer]
lifetime = "step"

[[agents.reviewer.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.reviewer.llm]]
provider = "codex"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"

[step.code.outputs]
message = { type = "string", description = "The message." }

[[step.review]]
kind = "agent"
description = "Reviews."
agent = { name = "reviewer" }
brief = "brief.md"
needs = ["code"]

[step.review.outputs]
notes = { type = "string", description = "The notes." }

[[step.again]]
kind = "agent"
description = "Runs code again."
agent = { name = "coder" }
brief = "brief.md"
needs = ["review"]

[step.again.outputs]
message = { type = "string", description = "The message." }
`

const limitMessage = "You've hit your limit · resets 5pm (UTC)"

func TestAHeldSessionOnAnExhaustedRowMovesToTheNextRow(t *testing.T) {
	r := runSessions(t, heldRows, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-reply", `{"message":"claude"}`, "-error", limitMessage, "-error-on", "- notes:"},
		"CODEX":  {"-calls", filepath.Join(t.TempDir(), "codex"), "-replies", `{"notes":"codex"}` + acptest.ReplySeparator + `{"message":"codex"}`},
	}, nil)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.output)
	}
	if code := r.st.get("code"); code.Outputs["message"] != "claude" {
		t.Errorf("code %+v", code)
	}
	again := r.st.get("again")
	if again.Status != engine.Passed || again.Outputs["message"] != "codex" {
		t.Errorf("again %+v", again)
	}
	if !strings.Contains(again.Session, "earlier in this run, so it runs on llm[1]") {
		t.Errorf("again's session says %q", again.Session)
	}
	want := []string{
		"session/new", "session/set_config_option model=opus", "session/prompt",
		"session/new", "session/set_config_option model=opus", "session/prompt",
		"session/new", "session/prompt",
		"session/new", "session/prompt",
	}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls %q, want %q", r.calls, want)
	}
}

func TestASwitchedFailoverKeepsTheOriginalFailure(t *testing.T) {
	text := strings.Replace(limitFile(), "on_fail = \"code\"\n", "failover = \"agent\"\n", 1)
	r := runSessions(t, text, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-reply", "not json", "-error", limitMessage, "-error-on", failedMarker},
		"CODEX":  {"-reply", `{"message":"codex"}`},
	}, nil)
	code := r.st.get("code")
	if r.code != 0 || code.Status != engine.Passed || code.Outputs["message"] != "codex" || code.Failover == "" {
		t.Fatalf("exit %d, code %+v\n%s", r.code, code, r.output)
	}
	dir := stepDirWith(t, r.runDir, "code", "prompt-limited-1.md")
	if got := readFile(t, filepath.Join(dir, "prompt-limited-1.md")); !strings.Contains(got, failedMarker) {
		t.Errorf("the failover's first row was not told the failure:\n%s", got)
	}
	got := readFile(t, filepath.Join(dir, "prompt.md"))
	for _, want := range []string{failedMarker, "does not end with a JSON object", "usage limit"} {
		if !strings.Contains(got, want) {
			t.Errorf("the switched row's prompt.md lacks %q:\n%s", want, got)
		}
	}
	if !slices.Contains(r.prompts, got) {
		t.Errorf("prompt.md is not a prompt the codex row got:\n%s", got)
	}
}

func TestAUsageLimitSkipsTheRowsLooprailModelsForbids(t *testing.T) {
	t.Setenv(ModelsEnv, "claude-opus-5-5, gpt-5")
	r := runSessions(t, `
[harnesses.claude]
command = %CLAUDE

[harnesses.codex]
command = %CODEX

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.coder.llm]]
provider = "claude"
model = "claude-sonnet-5-5"

[[agents.coder.llm]]
provider = "codex"
model = "gpt-5"
`+namedCode, map[string][]string{
		"CLAUDE": {"-models", "default,opus,sonnet", "-limit"},
		"CODEX":  {"-models", "default,gpt-5", "-reply", `{"message":"codex"}`},
	}, nil)
	code := r.st.get("code")
	if r.code != 0 || code.Status != engine.Passed || code.Outputs["message"] != "codex" {
		t.Fatalf("exit %d, code %+v\n%s", r.code, code, r.output)
	}
	if !strings.Contains(code.Session, "so it runs on llm[2]") {
		t.Errorf("code's session says %q", code.Session)
	}
	want := []string{
		"session/new", "session/set_config_option model=opus", "session/prompt",
		"session/new", "session/set_config_option model=gpt-5", "session/prompt",
	}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls %q, want %q: the forbidden sonnet row started", r.calls, want)
	}
}

func TestParallelStepsShareAnExhaustedRow(t *testing.T) {
	steps := strings.ReplaceAll(namedCode, "step.code", "step.one") + strings.ReplaceAll(namedCode, "step.code", "step.two")
	r := runSessions(t, fmt.Sprintf(claudeRows, "claude-opus-5-5")+steps, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-limit"},
		"CODEX":  {"-reply", `{"message":"codex"}`},
	}, nil)
	if r.code != 0 || len(r.asks) != 0 {
		t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
	}
	for _, name := range []string{"one", "two"} {
		st := r.st.get(name)
		if st.Status != engine.Passed || st.Outputs["message"] != "codex" || !strings.HasSuffix(st.Model, "default model") {
			t.Errorf("%s %+v", name, st)
		}
	}
	// Each step runs on codex; the Claude row is tried by a step only while
	// the other has not exhausted it yet, and never again after.
	claude := count(r.calls, "session/set_config_option model=opus")
	if claude < 1 || claude > 2 || count(r.calls, "session/new") != claude+2 || count(r.calls, "session/prompt") != claude+2 {
		t.Errorf("calls %q", r.calls)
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
	text := strings.Replace(limitFile(), "on_fail = \"code\"\n", "on_fail = \"code\"\nmax_loops = 1\n", 1)
	r := runSessions(t, text, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-error", "upstream answered 429: you've hit your quota"},
		"CODEX":  {"-reply", `{"message":"codex"}`},
	}, nil)
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != "" || st.Returns != 1 {
		t.Fatalf("%+v", st)
	}
	if count(r.calls, "session/new") != 1 {
		t.Errorf("a crash switched rows: %q", r.calls)
	}
	if len(r.prompts) != 3 || !strings.HasPrefix(r.prompts[2], "This step failed: ") {
		t.Errorf("on_fail did not loop on a crash, then summarise: %q", r.prompts)
	}
}
