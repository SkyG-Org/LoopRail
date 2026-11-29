package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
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

const forbiddenRows = `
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
`

// rowScript is what a fake harness does: refuse a model it does not offer,
// fail to start, or answer each prompt.
type rowScript struct {
	offered []string
	start   error
	limit   bool
	limitOn string
	crash   error
	// reply answers a prompt, and failoverReply a failover's; either one
	// empty answers with the harness's name in each field the prompt asks for.
	reply, failoverReply string
}

// fakeRows starts the sessions of a run with no process, as scripts says for
// each harness command, and records each start it was asked for, as the
// command and the model, its spec and each prompt.
type fakeRows struct {
	scripts map[string]rowScript
	mu      sync.Mutex
	tried   []string
	specs   []harness.Spec
	prompts []string
}

func (f *fakeRows) spawn(_ context.Context, sp harness.Spec) (conversation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tried = append(f.tried, strings.TrimSpace(sp.Command[0]+" "+sp.Model))
	f.specs = append(f.specs, sp)
	s := f.scripts[sp.Command[0]]
	if len(s.offered) > 0 && !slices.Contains(s.offered, sp.Model) {
		return nil, &harness.ModelNotOfferedError{Model: sp.Model, Offered: s.offered}
	}
	if s.start != nil {
		return nil, s.start
	}
	return &fakeSession{f: f, name: sp.Command[0], s: s}, nil
}

type fakeSession struct {
	f    *fakeRows
	name string
	s    rowScript
}

func (c *fakeSession) Prompt(_ context.Context, text string) (harness.Turn, error) {
	c.f.mu.Lock()
	c.f.prompts = append(c.f.prompts, text)
	c.f.mu.Unlock()
	reply := c.s.reply
	if strings.Contains(text, failedMarker) {
		reply = c.s.failoverReply
	}
	switch {
	case c.s.crash != nil:
		return harness.Turn{}, c.s.crash
	case c.s.limit || c.s.limitOn != "" && strings.Contains(text, c.s.limitOn):
		return harness.Turn{}, &harness.LimitedError{Msg: limitMessage}
	case reply != "":
		return harness.Turn{Text: reply}, nil
	}
	fields := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if name, _, ok := strings.Cut(line, ": a string"); ok && strings.HasPrefix(name, "- ") {
			fields[name[2:]] = c.name
		}
	}
	b, err := json.Marshal(fields)
	return harness.Turn{Text: string(b)}, err
}

func (c *fakeSession) BackgroundTasks() bool      { return false }
func (c *fakeSession) SetIdleLimit(time.Duration) {}
func (c *fakeSession) Exited() bool               { return false }
func (c *fakeSession) Close() error               { return nil }

var harnessVar = regexp.MustCompile(`%[A-Z]+`)

// runRows runs text with every %NAME a harness command ["name"] that rows
// fakes.
func runRows(t *testing.T, text string, scripts map[string]rowScript, prepare func(*spec.File) error, answers ...string) (agentRun, *fakeRows) {
	t.Helper()
	f := &fakeRows{scripts: scripts}
	runners := Runners()
	runners[spec.KindAgent] = Agent{spawn: f.spawn}
	runners[spec.KindAgentGate] = runners[spec.KindAgent]
	text = harnessVar.ReplaceAllStringFunc(text, func(v string) string { return fmt.Sprintf("[%q]", strings.ToLower(v[1:])) })
	r := runAgentsOn(t, runners, text, nil, prepare, answers...)
	r.prompts = f.prompts
	return r, f
}

func pinConfig(f *spec.File) error {
	sets := spec.Sets{}
	set, err := spec.ParseSet("@coder", "llm=0,config.effort=low")
	if err != nil {
		return err
	}
	sets.Add("@coder", set)
	return f.ApplySets(sets)
}

func hasEnv(sp harness.Spec, kv string) bool { return slices.Contains(sp.Env, kv) }

func TestTheRowsAnAgentTries(t *testing.T) {
	failover := strings.Replace(limitFile(), "on_fail = \"code\"\n", "failover = \"agent\"\n", 1)
	limited := map[string]rowScript{"claude": {limit: true}, "codex": {limit: true}}
	claudeLimited := map[string]rowScript{"claude": {limit: true}, "codex": {}}
	claude := func(model string) string { return fmt.Sprintf(claudeRows, model) + namedCode }
	// A model not offered is asked for again only of an inline agent, so these stay inline.
	notOffered := strings.Replace(inlineCodeStep, `model = "big"`, `model = "huge"`, 1)
	offersBig := map[string]rowScript{"code": {offered: []string{"small", "big"}}}
	pinEnv := strings.Replace(namedCode, `brief = "brief.md"`, "brief = \"brief.md\"\nenv = { ANTHROPIC_DEFAULT_OPUS_MODEL = \"claude-opus-5-1\" }", 1)
	for _, c := range []struct {
		name    string
		text    string
		env     map[string]string
		rows    map[string]rowScript
		prepare func(*spec.File) error
		answers []string
		// tried is every start, in order; nil leaves it to check.
		tried []string
		check func(t *testing.T, r agentRun, f *fakeRows)
	}{{
		name: "a usage limit moves the agent and later steps to the next row",
		text: limitFile(), rows: claudeLimited,
		tried: []string{"claude opus", "codex", "codex", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			code := r.st.get("code")
			if code.Status != engine.Passed || code.Outputs["message"] != "codex" || code.Loops != 1 || code.Retry != 0 || code.Returns != 0 || len(r.asks) != 0 {
				t.Errorf("code %+v, asks %+v", code, r.asks)
			}
			if !strings.Contains(code.Session, "llm[0]") || !strings.Contains(code.Session, "hit a usage limit") || !strings.Contains(code.Session, "llm[1]") {
				t.Errorf("code's session says %q", code.Session)
			}
			for _, name := range []string{"code", "again", "review"} {
				if st := r.st.get(name); !strings.HasSuffix(st.Model, "default model") {
					t.Errorf("%s shows the model as %q, not the codex row", name, st.Model)
				}
			}
		},
	}, {
		name: "every row limited fails as limited",
		text: limitFile(), rows: limited,
		tried: []string{"claude opus", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			st := r.st.get("code")
			if st.Status != engine.Failed || st.Outcome != engine.Limited || st.Returns != 0 || st.Loops != 1 || strings.Contains(st.Error, "no llm row started") {
				t.Errorf("%+v", st)
			}
			if len(r.asks) != 1 || len(r.prompts) != 2 {
				t.Errorf("asks %+v, prompts %q", r.asks, r.prompts)
			}
		},
	}, {
		name: "a retry after a usage limit runs the last row once",
		text: limitFile(), rows: limited, answers: []string{"retry|"},
		tried: []string{"claude opus", "codex", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); st.Status != engine.Failed || st.Outcome != engine.Limited || st.Retry != 1 || len(r.asks) != 2 {
				t.Errorf("%+v, asks %+v", st, r.asks)
			}
		},
	}, {
		name: "a held session on a row another step exhausted moves to the next row",
		text: heldRows, rows: map[string]rowScript{"claude": {limitOn: "- notes:"}, "codex": {}},
		tried: []string{"claude opus", "claude opus", "codex", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if code := r.st.get("code"); code.Outputs["message"] != "claude" {
				t.Errorf("code %+v", code)
			}
			again := r.st.get("again")
			if again.Status != engine.Passed || again.Outputs["message"] != "codex" || !strings.Contains(again.Session, "earlier in this run, so it runs on llm[1]") {
				t.Errorf("again %+v", again)
			}
		},
	}, {
		name: "a failover agent starts no exhausted row",
		text: failover, rows: limited,
		tried: []string{"claude opus", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); st.Status != engine.Failed || st.Outcome != engine.Limited {
				t.Errorf("%+v", st)
			}
		},
	}, {
		name: "a switched failover keeps the original failure",
		text: failover, rows: map[string]rowScript{"claude": {reply: "not json", limitOn: failedMarker}, "codex": {}},
		tried: []string{"claude opus", "claude opus", "codex", "codex", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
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
		},
	}, {
		name: "a pinned row goes to failover on a usage limit",
		text: limitFile(), rows: claudeLimited, prepare: pinRow(0),
		tried: []string{"claude opus"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); st.Status != engine.Failed || st.Outcome != engine.Limited || st.Returns != 0 || len(r.asks) != 1 {
				t.Errorf("%+v, asks %+v", st, r.asks)
			}
		},
	}, {
		name: "a pinned row is the only one tried",
		text: configRows + namedCode, rows: map[string]rowScript{"code": {}}, prepare: pinConfig,
		tried: []string{"code"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed || f.specs[0].Config["effort"] != "low" {
				t.Errorf("exit %d, %+v, config %v", r.code, st, f.specs[0].Config)
			}
		},
	}, {
		name: "a usage limit skips the rows looprail models forbids",
		text: forbiddenRows + namedCode, env: map[string]string{ModelsEnv: "claude-opus-5-5, gpt-5"}, rows: claudeLimited,
		tried: []string{"claude opus", "codex gpt-5"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if code := r.st.get("code"); code.Status != engine.Passed || code.Outputs["message"] != "codex" || !strings.Contains(code.Session, "so it runs on llm[2]") {
				t.Errorf("code %+v", code)
			}
		},
	}, {
		name: "parallel steps share an exhausted row",
		text: fmt.Sprintf(claudeRows, "claude-opus-5-5") + strings.ReplaceAll(namedCode, "step.code", "step.one") + strings.ReplaceAll(namedCode, "step.code", "step.two"),
		rows: claudeLimited,
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if r.code != 0 || len(r.asks) != 0 {
				t.Fatalf("exit %d, asks %+v\n%s", r.code, r.asks, r.output)
			}
			for _, name := range []string{"one", "two"} {
				if st := r.st.get(name); st.Status != engine.Passed || st.Outputs["message"] != "codex" || !strings.HasSuffix(st.Model, "default model") {
					t.Errorf("%s %+v", name, st)
				}
			}
			// A step tries the Claude row only while the other has not
			// exhausted it yet.
			claude := count(f.tried, "claude opus")
			if claude < 1 || claude > 2 || count(f.tried, "codex") != 2 || len(r.prompts) != claude+2 {
				t.Errorf("tried %q, prompts %d", f.tried, len(r.prompts))
			}
		},
	}, {
		name: "no row started names each row's error",
		text: configRows + namedCode, rows: map[string]rowScript{"code": {start: errors.New("config option effort is not offered")}},
		tried: []string{"code", "code"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			st := r.st.get("code")
			for _, want := range []string{"agent coder: no llm row started", "llm[0]: code: config option effort is not offered", "llm[1]: code: config option effort is not offered"} {
				if !strings.Contains(st.Error, want) {
					t.Errorf("the error lacks %q: %s", want, st.Error)
				}
			}
		},
	}, {
		name:  "a crash does not switch rows",
		text:  strings.Replace(limitFile(), "on_fail = \"code\"\n", "on_fail = \"code\"\nmax_loops = 1\n", 1),
		rows:  map[string]rowScript{"claude": {crash: errors.New("the harness exited: upstream answered 429: you've hit your quota")}, "codex": {}},
		tried: []string{"claude opus"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); st.Status != engine.Failed || st.Outcome != "" || st.Returns != 1 {
				t.Errorf("%+v", st)
			}
			if len(r.prompts) != 3 || !strings.HasPrefix(r.prompts[2], "This step failed: ") {
				t.Errorf("on_fail did not loop on a crash, then summarise: %q", r.prompts)
			}
		},
	}, {
		name:  "a failover starts a new session told the failure",
		text:  strings.Replace(strings.Replace(codeStep, "model = \"big\"\n", "", 1), `brief = "brief.md"`, "brief = \"brief.md\"\nfailover = \"agent\"", 1),
		rows:  map[string]rowScript{"code": {reply: "not json", failoverReply: `{"message":"second try"}`}},
		tried: []string{"code", "code"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "second try" || st.Failover == "" || len(r.asks) != 0 {
				t.Fatalf("exit %d, %+v, asks %+v", r.code, st, r.asks)
			}
			last := r.prompts[len(r.prompts)-1]
			if len(r.prompts) != 2+jsonFixes || !strings.HasPrefix(last, "Fix issue 7.") || !strings.Contains(last, "does not end with a JSON object") {
				t.Errorf("prompts %q", r.prompts)
			}
		},
	}, {
		name: "a model not offered asks for another",
		text: notOffered, rows: offersBig, answers: []string{"big"},
		tried: []string{"code huge", "code big"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "code" {
				t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
			}
			if len(r.asks) != 1 || r.asks[0].Step != "code" || !strings.Contains(r.asks[0].Ask, `"huge"`) || !strings.Contains(r.asks[0].Ask, "small, big") {
				t.Errorf("asks %+v", r.asks)
			}
		},
	}, {
		name: "a model not offered and stop fails the step",
		text: notOffered, rows: offersBig, answers: []string{"stop"},
		tried: []string{"code huge"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); r.code != 1 || st.Status != engine.Failed || !strings.Contains(st.Error, "model huge is not offered") {
				t.Errorf("exit %d, %+v", r.code, st)
			}
		},
	}, {
		name: "a second model not offered asks again",
		text: notOffered, rows: offersBig, answers: []string{"enormous", "big"},
		tried: []string{"code huge", "code enormous", "code big"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed || len(r.asks) != 2 {
				t.Errorf("exit %d, %+v, %d asks", r.code, st, len(r.asks))
			}
		},
	}, {
		name: "a claude row pins its version in its own env",
		text: claude("claude-opus-5-5"), env: map[string]string{"ANTHROPIC_DEFAULT_OPUS_MODEL": "outer"},
		rows:  map[string]rowScript{"claude": {offered: []string{"default", "opus", "sonnet"}}, "codex": {}},
		tried: []string{"claude opus"},
		check: checkPin("claude-opus-5-5", "outer"),
	}, {
		name: "a claude row's short model pins its version in its own env",
		text: claude("opus-5-5"), env: map[string]string{"ANTHROPIC_DEFAULT_OPUS_MODEL": "outer"},
		rows:  map[string]rowScript{"claude": {offered: []string{"default", "opus", "sonnet"}}, "codex": {}},
		tried: []string{"claude opus"},
		check: checkPin("claude-opus-5-5", "outer"),
	}, {
		name:  "the step's env wins over the row's pin",
		text:  fmt.Sprintf(claudeRows, "claude-opus-5-5") + pinEnv,
		rows:  map[string]rowScript{"claude": {offered: []string{"default", "opus"}}, "codex": {}},
		tried: []string{"claude opus"},
		check: checkPin("claude-opus-5-1", "claude-opus-5-5"),
	}, {
		name: "another row of the agent gets no claude pin",
		text: claude("claude-opus-5-5"), env: map[string]string{"ANTHROPIC_DEFAULT_OPUS_MODEL": "outer"},
		rows:  map[string]rowScript{"claude": {offered: []string{"default", "sonnet"}}, "codex": {}},
		tried: []string{"claude opus", "codex"},
		check: func(t *testing.T, r agentRun, f *fakeRows) {
			if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed {
				t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
			}
			if !hasEnv(f.specs[1], "ANTHROPIC_DEFAULT_OPUS_MODEL=outer") {
				t.Errorf("the codex row got the Claude row's pin: %q", f.specs[1].Env)
			}
		},
	}} {
		t.Run(c.name, func(t *testing.T) {
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			r, f := runRows(t, c.text, c.rows, c.prepare, c.answers...)
			if c.tried != nil && !slices.Equal(f.tried, c.tried) {
				t.Errorf("tried %q, want %q", f.tried, c.tried)
			}
			c.check(t, r, f)
		})
	}
}

// checkPin checks that the step ran on its Claude row, pinned to version and
// not to other.
func checkPin(version, other string) func(*testing.T, agentRun, *fakeRows) {
	return func(t *testing.T, r agentRun, f *fakeRows) {
		st := r.st.get("code")
		if r.code != 0 || st.Status != engine.Passed {
			t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
		}
		if sp := f.specs[0]; sp.Model != "opus" || !hasEnv(sp, "ANTHROPIC_DEFAULT_OPUS_MODEL="+version) || hasEnv(sp, "ANTHROPIC_DEFAULT_OPUS_MODEL="+other) {
			t.Errorf("the Claude row starts with model %q and env %q", sp.Model, sp.Env)
		}
		if !strings.Contains(st.Model, version+" (alias opus)") {
			t.Errorf("the step shows the model as %q", st.Model)
		}
	}
}
