package kinds

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/acptest"
	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

type sessionRun struct {
	agentRun
	calls []string
}

// runSessions runs text on the engine's session pool. Each fake records its
// calls in one log, read back as calls.
func runSessions(t *testing.T, text string, flags map[string][]string, prepare func(*looprail.File) error, answers ...string) sessionRun {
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
agent = { command = %REVIEW }
brief = "brief.md"
accept = "ok"
on_fail = "code"
max_loops = 1
`, map[string][]string{
		"CODE":   {"-reply", `{"message":"fixed it"}`},
		"REVIEW": {"-calls", filepath.Join(dir, "reviews"), "-replies", `{"verdict":"no"}` + acptest.ReplySeparator + `{"verdict":"ok"}`},
	}, nil)
	if st := r.st.get("review"); r.code != 0 || st.Status != engine.Passed || !st.Accepted {
		t.Fatalf("exit %d, review %+v\n%s", r.code, st, r.output)
	}
	// The coder opens one session and the review, inline, one per run.
	if got := count(r.calls, "session/new"); got != 3 {
		t.Errorf("%d session/new, want 1 for the coder and 2 for the review: %q", got, r.calls)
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

func TestAPinnedRowIsTheOnlyOneTried(t *testing.T) {
	pin := func(f *looprail.File) error {
		sets := looprail.Sets{}
		set, err := looprail.ParseSet("@coder", "llm=0,config.effort=low")
		if err != nil {
			return err
		}
		sets.Add("@coder", set)
		return f.ApplySets(sets)
	}
	r := runSessions(t, configRows+namedCode, map[string][]string{"CODE": {"-config", "effort=low|high,ultrafast=bool", "-reply", `{"message":"done"}`}}, pin)
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	want := []string{"session/new", "session/set_config_option effort=low", "session/prompt"}
	if !slices.Equal(r.calls, want) {
		t.Errorf("calls %q, want %q", r.calls, want)
	}
}

func TestNoRowStartedNamesEachRowsError(t *testing.T) {
	r := runSessions(t, configRows+namedCode, map[string][]string{"CODE": {"-reply", `{"message":"done"}`}}, nil)
	st := r.st.get("code")
	for _, want := range []string{"agent coder: no llm row started", "llm[0]:", "llm[1]:", "config option effort is not offered"} {
		if !strings.Contains(st.Error, want) {
			t.Errorf("the error lacks %q: %s", want, st.Error)
		}
	}
}
