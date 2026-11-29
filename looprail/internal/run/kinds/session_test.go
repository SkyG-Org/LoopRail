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
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

type sessionRun struct {
	agentRun
	calls []string
}

// runSessions runs text on the engine's session pool. Each fake records its
// calls in one log, read back as calls.
func runSessions(t *testing.T, text string, flags map[string][]string, prepare func(*spec.File) error, answers ...string) sessionRun {
	t.Helper()
	log := filepath.Join(t.TempDir(), "calls")
	for name, f := range flags {
		flags[name] = append([]string{"-log", log}, f...)
	}
	r := runAgentsOn(t, Runners(), text, flags, prepare, answers...)
	return sessionRun{agentRun: r, calls: acptest.Calls(t, log)}
}

func count(calls []string, call string) int {
	n := 0
	for _, c := range calls {
		if c == call {
			n++
		}
	}
	return n
}

const coder = `
[agents.coder]
lifetime = %q

[[agents.coder.llm]]
command = %%CODE
`

const namedCode = `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"

[step.code.outputs]
message = { type = "string", description = "The message." }
`

func TestAStepSessionTakesTheOnFailRetry(t *testing.T) {
	dir := t.TempDir()
	r := runSessions(t, fmt.Sprintf(coder, "step")+namedCode+`
[[step.review]]
kind = "agent-gate"
description = "Runs review."
needs = ["code"]
agent = { name = "review" }
brief = "brief.md"
accept = "ok"
on_fail = "code"
max_loops = 1
`+reviewAgent, map[string][]string{
		"CODE":   {"-reply", `{"message":"fixed it"}`},
		"REVIEW": {"-calls", filepath.Join(dir, "reviews"), "-replies", `{"verdict":"no"}` + acptest.ReplySeparator + `{"verdict":"ok"}`},
	}, nil)
	if st := r.st.get("review"); r.code != 0 || st.Status != engine.Passed || !st.Accepted {
		t.Fatalf("exit %d, review %+v\n%s", r.code, st, r.output)
	}
	// The coder and the review each open one session, kept through the on_fail loop.
	if got := count(r.calls, "session/new"); got != 2 {
		t.Errorf("%d session/new, want 1 for the coder and 1 for the review: %q", got, r.calls)
	}
	if got := count(r.calls, "session/prompt"); got != 4 {
		t.Errorf("%d session/prompt, want 2 for the coder and 2 for the review: %q", got, r.calls)
	}
	if !slices.Equal(r.calls[:2], []string{"session/new", "session/prompt"}) {
		t.Errorf("calls %q", r.calls)
	}
}

func TestARetryGoesIntoTheStepSession(t *testing.T) {
	r := runSessions(t, fmt.Sprintf(coder, "step")+namedCode,
		map[string][]string{"CODE": {"-reply", `not json`, "-failover-reply", `{"message":"second try"}`}},
		nil, "retry|End with the message field.")
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "second try" || st.Retry != 1 {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	// The first try, its JSON fixes, the summary of its failure, then the retry.
	if count(r.calls, "session/new") != 1 || count(r.calls, "session/prompt") != 1+jsonFixes+1+1 {
		t.Errorf("calls %q", r.calls)
	}
	last := r.prompts[len(r.prompts)-1]
	if !strings.Contains(last, failedMarker) || !strings.Contains(last, "A person reviewed the failure and says: End with the message field.") {
		t.Errorf("the retry's prompt:\n%s", last)
	}
}

func TestAnInlineAgentGetsASessionPerStep(t *testing.T) {
	r := runSessions(t, `
[[step.one]]
kind = "agent"
description = "Runs one."
agent = { command = %CODE }
brief = "brief.md"

[[step.two]]
kind = "agent"
description = "Runs two."
needs = ["one"]
agent = { command = %CODE }
brief = "brief.md"
`, map[string][]string{"CODE": {"-reply", `{}`}}, nil)
	if r.code != 0 || !slices.Equal(r.calls, []string{"session/new", "session/prompt", "session/new", "session/prompt"}) {
		t.Fatalf("exit %d, calls %q\n%s", r.code, r.calls, r.output)
	}
}

func TestAFailoverClosesThePooledSessionAndStartsAnother(t *testing.T) {
	text := fmt.Sprintf(coder, "item") + strings.Replace(namedCode, `brief = "brief.md"`, "brief = \"brief.md\"\nfailover = \"agent\"", 1)
	r := runSessions(t, text, map[string][]string{"CODE": {"-reply", `not json`, "-failover-reply", `{"message":"second try"}`}}, nil)
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "second try" || st.Failover == "" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if count(r.calls, "session/new") != 2 {
		t.Fatalf("calls %q", r.calls)
	}
	second := slices.Index(r.calls[1:], "session/new") + 1
	if got := r.calls[second:]; !slices.Equal(got, []string{"session/new", "session/prompt"}) {
		t.Errorf("after the second session/new: %q", got)
	}
	if !strings.Contains(r.prompts[len(r.prompts)-1], failedMarker) || strings.Contains(r.prompts[len(r.prompts)-2], failedMarker) {
		t.Errorf("the failure went to the old session: %q", r.prompts)
	}
}

func TestTheSecondStepOfAnItemSessionIsAskedForItsOwnFields(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "replies")
	r := runSessions(t, fmt.Sprintf(coder, "item")+namedCode+`
[[step.docs]]
kind = "agent"
description = "Runs docs."
needs = ["code"]
agent = { name = "coder" }
brief = "brief.md"

[step.docs.outputs]
done = { type = "string", description = "The done." }
`, map[string][]string{"CODE": {"-calls", calls, "-replies", strings.Join([]string{`{"message":"a"}`, `{"message":"a"}`, `{"done":"b"}`}, acptest.ReplySeparator)}}, nil)
	if st := r.st.get("docs"); r.code != 0 || st.Status != engine.Passed || st.Outputs["done"] != "b" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if count(r.calls, "session/new") != 1 || count(r.calls, "session/prompt") != 3 {
		t.Fatalf("calls %q", r.calls)
	}
	second, fix := r.prompts[1], r.prompts[2]
	if !strings.Contains(second, "End your final message for this step") || !strings.Contains(second, "- done:") || strings.Contains(second, "- message:") {
		t.Errorf("the second step's prompt:\n%s", second)
	}
	if !strings.Contains(fix, "the fields this step's prompt asked for") || strings.Contains(fix, "start of this session") {
		t.Errorf("the fix prompt:\n%s", fix)
	}
}

const configRows = `
[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
command = %CODE
config = { effort = "max" }

[[agents.coder.llm]]
command = %CODE
config = { effort = "high", ultrafast = true }
`

func TestTheRowsConfigIsSetAndAnUnknownOneFallsThrough(t *testing.T) {
	r := runSessions(t, configRows+namedCode, map[string][]string{"CODE": {"-config", "effort=low|high,ultrafast=bool", "-reply", `{"message":"done"}`}}, nil)
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	want := []string{"session/new", "session/new", "session/set_config_option effort=high", "session/set_config_option ultrafast=true", "session/prompt"}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls %q, want %q", r.calls, want)
	}
}

// claudeRows is a coder whose Claude row pins a version and whose codex row
// follows it; both harnesses are the fake, through [harnesses].
const claudeRows = `
[harnesses.claude]
command = %%CLAUDE

[harnesses.codex]
command = %%CODEX

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = %q

[[agents.coder.llm]]
provider = "codex"
`

func TestAPinnedUnknownClaudeFamilyFailsTheRow(t *testing.T) {
	pin := func(f *spec.File) error {
		sets := spec.Sets{}
		set, err := spec.ParseSet("@coder", "llm=0,model=claude-foo-1-0")
		if err != nil {
			return err
		}
		sets.Add("@coder", set)
		return f.ApplySets(sets)
	}
	r := runSessions(t, fmt.Sprintf(claudeRows, "opus")+namedCode, map[string][]string{
		"CLAUDE": {"-models", "default,opus", "-reply", `{"message":"done"}`},
		"CODEX":  {"-reply", `{"message":"done"}`},
	}, pin)
	if st := r.st.get("code"); st.Status != engine.Failed || !strings.Contains(st.Error, "family foo") || !strings.Contains(st.Error, "opus, sonnet, haiku") {
		t.Errorf("%+v", st)
	}
}

const namedCodeThenGate = namedCode + `
[[step.ci]]
kind = "shell-gate"
description = "Runs ci."
needs = ["code"]
run = ["echo FAIL TestLogin; exit 1"]
accept_exit = [0]
on_fail = "code"
max_loops = 1
`

// A person's ask about a gate's failure is a turn of the agent step whose
// session answers: its tokens, its messages and its prompt and reply count
// and land on that step.
func TestATalkTurnIsBoundToItsStep(t *testing.T) {
	const why = "The nil check went missing."
	run := func(answers ...string) sessionRun {
		replies := strings.Join([]string{`{"message": "done"}`, `{"message": "done"}`, "the summary", why}, acptest.ReplySeparator)
		return runSessions(t, fmt.Sprintf(coder, "run")+namedCodeThenGate,
			map[string][]string{"CODE": {"-calls", filepath.Join(t.TempDir(), "calls"), "-replies", replies}}, nil, answers...)
	}
	skipped, asked := run("skip|"), run("ask|why?", "skip|")
	if len(asked.asks) != 2 || !strings.Contains(asked.asks[1].Failure.Reply, why) {
		t.Fatalf("asks %+v\n%s", asked.asks, asked.output)
	}
	before, after := skipped.st.get("code").Tokens, asked.st.get("code").Tokens
	if before == nil || after == nil || after.In <= before.In || after.Out <= before.Out {
		t.Errorf("code's tokens %+v without the ask, %+v with it", before, after)
	}
	matches, _ := filepath.Glob(filepath.Join(asked.runDir, "steps", "code", "*", "ask-1"))
	if len(matches) != 1 {
		t.Fatalf("ask folders %q", matches)
	}
	for _, f := range []string{"prompt.md", "reply.md"} {
		if _, err := os.Stat(filepath.Join(matches[0], f)); err != nil {
			t.Errorf("the ask's %s: %v", f, err)
		}
	}
	text := ""
	for _, m := range stepRecords(t, asked.runDir, "code", logs.KindMessage) {
		text += m.Text
	}
	if !strings.Contains(text, why) {
		t.Errorf("code's messages %q lack the ask's reply", text)
	}
}
