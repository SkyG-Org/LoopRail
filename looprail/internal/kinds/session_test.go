package kinds

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/acptest"
	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// pool stands in for the engine's session pool: one slot per lifetime key.
type pool struct {
	mu     sync.Mutex
	slots  map[string]*slot
	closed int
}

type slot struct {
	p *pool
	s engine.Session
}

func (s *slot) Live() engine.Session {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	return s.s
}

func (s *slot) Hold(x engine.Session) {
	s.p.mu.Lock()
	defer s.p.mu.Unlock()
	s.s = x
}

func (s *slot) Drop() {
	s.p.mu.Lock()
	held := s.s
	s.s = nil
	if held != nil {
		s.p.closed++
	}
	s.p.mu.Unlock()
	if held != nil {
		held.Close()
	}
}

func (p *pool) slot(t *engine.Task) engine.SessionSlot {
	name := t.Step.Agent.Name
	a := t.File.NamedAgent(name)
	if a == nil {
		return nil
	}
	key := fmt.Sprintf("%s/%d", name, t.Index)
	if a.Lifetime == looprail.LifetimeStep {
		key += "/" + t.Step.Name
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.slots == nil {
		p.slots = map[string]*slot{}
	}
	if p.slots[key] == nil {
		p.slots[key] = &slot{p: p}
	}
	return p.slots[key]
}

func (p *pool) closeAll() {
	for _, s := range p.slots {
		s.Drop()
	}
}

type pooledAgent struct {
	Agent
	p *pool
}

func (a pooledAgent) Run(ctx context.Context, t *engine.Task) engine.Result {
	t.Session = a.p.slot(t)
	return a.Agent.Run(ctx, t)
}

func (a pooledAgent) Failover(ctx context.Context, t *engine.Task, failure error) engine.Result {
	t.Session = a.p.slot(t)
	return a.Agent.Failover(ctx, t, failure)
}

type sessionRun struct {
	agentRun
	calls []string
	// closed counts the sessions a slot closed before the run ended.
	closed int
}

// runSessions runs text with the agent steps on a pool of sessions. Each
// fake records its calls in one log, read back as calls.
func runSessions(t *testing.T, text string, flags map[string][]string, prepare func(*looprail.File) error, answers ...string) sessionRun {
	t.Helper()
	log := filepath.Join(t.TempDir(), "calls")
	for name, f := range flags {
		flags[name] = append([]string{"-log", log}, f...)
	}
	p := &pool{}
	runners := Runners()
	runners[looprail.KindAgent] = pooledAgent{p: p}
	runners[looprail.KindAgentGate] = pooledAgent{p: p}
	r := runAgentsOn(t, runners, text, flags, prepare, answers...)
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	p.closeAll()
	return sessionRun{agentRun: r, calls: acptest.Calls(t, log), closed: closed}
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
	if !slices.Equal(r.calls[:2], []string{"session/new", "session/prompt"}) || r.closed != 0 {
		t.Errorf("calls %q, %d closed", r.calls, r.closed)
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
	if r.closed != 1 || count(r.calls, "session/new") != 2 {
		t.Fatalf("%d closed, calls %q", r.closed, r.calls)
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

func TestANamedAgentWithNoSlotStartsAndClosesASessionPerStep(t *testing.T) {
	r := runAgents(t, fmt.Sprintf(coder, "item")+namedCode, map[string][]string{"CODE": {"-reply", `{"message":"done"}`}})
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed || len(r.prompts) != 1 {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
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
