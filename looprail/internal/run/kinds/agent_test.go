package kinds

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/tmpdirs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

type askLog struct {
	mu   sync.Mutex
	asks []engine.Question
	// answers are given in turn as text, or, as "<action>|<text>", as that
	// action with the rest as its text.
	answers []string
}

func (a *askLog) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asks = append(a.asks, q)
	if len(a.answers) >= len(a.asks) {
		answer := a.answers[len(a.asks)-1]
		if action, text, ok := strings.Cut(answer, "|"); ok {
			return engine.Answer{Action: action, Text: text}, nil
		}
		return engine.Answer{Text: answer}, nil
	}
	return engine.Answer{Text: "stop"}, nil
}

type agentRun struct {
	runResult
	asks    []engine.Question
	prompts []string
}

// fakeAgent writes the TOML for an agent vector that starts the fake.
func fakeAgent(t *testing.T, flags ...string) string {
	cmd := acptest.Command(t, "TestFakeAgent", flags...)
	quoted := make([]string, len(cmd))
	for i, a := range cmd {
		quoted[i] = fmt.Sprintf("%q", a)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// runAgents runs a looprail whose agents record their prompts; %AGENT(...)
// stands for the fake with those flags.
func runAgents(t *testing.T, text string, flags map[string][]string) agentRun {
	t.Helper()
	return runAgentsAnswering(t, text, flags)
}

// runAgentsAnswering is runAgents with the answers a person gives to the
// questions in turn; further questions are answered stop.
func runAgentsAnswering(t *testing.T, text string, flags map[string][]string, answers ...string) agentRun {
	t.Helper()
	return runAgentsWith(t, Runners(), text, flags, answers...)
}

// runAgentsWith is runAgentsAnswering with the runners given.
func runAgentsWith(t *testing.T, runners map[string]engine.Runner, text string, flags map[string][]string, answers ...string) agentRun {
	t.Helper()
	return runAgentsOn(t, runners, text, flags, nil, answers...)
}

// runAgentsOn is runAgentsWith with prepare, when it is not nil, given the
// parsed file before the run.
func runAgentsOn(t *testing.T, runners map[string]engine.Runner, text string, flags map[string][]string, prepare func(*spec.File) error, answers ...string) agentRun {
	t.Helper()
	return runEngine(t, runners, text, flags, prepare, nil, answers...)
}

// runEngine is runAgentsOn with configure, when it is not nil, given the
// engine before it runs.
func runEngine(t *testing.T, runners map[string]engine.Runner, text string, flags map[string][]string, prepare func(*spec.File) error, configure func(*engine.Engine), answers ...string) agentRun {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	prompts := filepath.Join(dir, "prompts")
	for name, f := range flags {
		text = strings.ReplaceAll(text, "%"+name, fakeAgent(t, append([]string{"-prompts", prompts}, f...)...))
	}
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Fix issue {{ inputs.issue }}.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n[inputs.static]\nissue = { description = \"The issue.\", schema = { type = \"integer\" } }\n"+text), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		if err := prepare(f); err != nil {
			t.Fatal(err)
		}
	}
	st := &states{}
	asks := &askLog{answers: answers}
	var out lockedBuffer
	runDir := t.TempDir()
	tmp, err := tmpdirs.Open(nil, f.Config.Tmpdirs)
	if err != nil {
		t.Fatal(err)
	}
	defer tmp.Close()
	e := &engine.Engine{File: f, Inputs: map[string]any{"issue": int64(7)}, Runners: runners, Observer: st, Attention: asks, RunDir: runDir, Output: &out, Tmpdirs: tmp}
	if configure != nil {
		configure(e)
		runDir = e.RunDir
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	code := e.Run(ctx)
	r := agentRun{runResult: runResult{code: code, st: st, output: out.String(), runDir: runDir}, asks: asks.asks}
	if b, err := os.ReadFile(prompts); err == nil {
		r.prompts = strings.Split(strings.TrimSuffix(string(b), acptest.PromptSeparator), acptest.PromptSeparator)
	}
	return r
}

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

const codeStep = `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string", minLength = 1, maxLength = 12 } }
` + codeAgent + `model = "big"
`

// codeAgent, reviewAgent and fixAgent are the named agents of the steps below:
// each lives for a step and has one llm row that starts the fake which the
// flags %CODE, %REVIEW or %FIX stand for. A const that appends a line to the
// row sets its model.
const (
	codeAgent = `
[agents.code]
lifetime = "step"

[[agents.code.llm]]
command = %CODE
`
	reviewAgent = `
[agents.review]
lifetime = "step"

[[agents.review.llm]]
command = %REVIEW
`
	fixAgent = `
[agents.fix]
lifetime = "step"

[[agents.fix.llm]]
command = %FIX
`
)

func TestAgentOutputsMatch(t *testing.T) {
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "small,big", "-reply", `{"message":"fixed it"}`}})
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "fixed it" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if len(r.prompts) != 1 || !strings.HasPrefix(r.prompts[0], "Fix issue 7.") || !strings.Contains(r.prompts[0], `- message: matches the JSON Schema {"maxLength":12,"minLength":1,"type":"string"}. The message.`) {
		t.Errorf("prompts %q", r.prompts)
	}
	if st.Usage == nil {
		t.Error("no usage recorded")
	}
	unit := filepath.Join(r.runDir, "steps", "code", "1")
	for _, name := range []string{"prompt.md", "reply.md", "usage.json"} {
		if _, err := os.Stat(filepath.Join(unit, name)); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(unit, "harness.log")); !os.IsNotExist(err) {
		t.Errorf("harness.log: %v", err)
	}
	if recs := stepRecords(t, r.runDir, "code", logs.KindStderr); len(recs) == 0 || recs[0].Text != "fake agent: started" {
		t.Errorf("stderr records %+v", recs)
	}
	if !strings.Contains(r.output, "fake agent: started") {
		t.Errorf("the harness's stderr did not reach the output: %q", r.output)
	}
	if b, _ := os.ReadFile(filepath.Join(unit, "usage.json")); !strings.Contains(string(b), `"lower_bound": true`) {
		t.Errorf("usage.json %s", b)
	}
}

func TestAgentStartsTheHarnessItsProviderNames(t *testing.T) {
	text := "\n[harnesses.fake]\ncommand = %CODE\n" + strings.Replace(codeStep, "command = %CODE", `provider = "fake"`, 1)
	r := runAgents(t, text, map[string][]string{"CODE": {"-models", "small,big", "-reply", `{"message":"fixed it"}`}})
	if st := r.st.get("code"); r.code != 0 || st.Status != engine.Passed || len(r.prompts) != 1 {
		t.Fatalf("exit %d, %+v, prompts %q\n%s", r.code, st, r.prompts, r.output)
	}
}

func TestAgentOutputsMismatch(t *testing.T) {
	for name, reply := range map[string]string{
		"too long":   `{"message":"this is far too long"}`,
		"wrong type": `{"message":5}`,
		"extra":      `{"message":"ok","more":1}`,
		"missing":    `{}`,
		"no JSON":    `all done`,
	} {
		t.Run(name, func(t *testing.T) {
			r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "big", "-reply", reply}})
			st := r.st.get("code")
			if r.code != 1 || st.Status != engine.Failed || st.Outcome != "" {
				t.Fatalf("exit %d, %+v", r.code, st)
			}
			if !strings.Contains(st.Error, "does not match the outputs") && !strings.Contains(st.Error, "does not end with a JSON object") {
				t.Errorf("error %q", st.Error)
			}
		})
	}
}

func TestAgentAsksAgainForJSONItCannotUse(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	replies := strings.Join([]string{"Done.\n```json\n{\"message\": \"fixed it\",\n}\n```", `{"message": 5}`, `{"message": "fixed it"}`}, acptest.ReplySeparator)
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "big", "-calls", calls, "-replies", replies}})
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "fixed it" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if len(r.prompts) != 3 {
		t.Fatalf("prompts %q", r.prompts)
	}
	for i, want := range []string{"its JSON does not parse: invalid character '}'", "does not match the outputs"} {
		if p := r.prompts[i+1]; !strings.Contains(p, want) || !strings.Contains(p, "Do not redo the work.") || strings.Contains(p, "Fix issue 7.") {
			t.Errorf("prompt %d %q", i+2, p)
		}
	}
	unit := filepath.Join(r.runDir, "steps", "code", "1")
	for name, want := range map[string]string{"reply-1.md": `"fixed it",`, "reply-2.md": `{"message": 5}`, "reply.md": `{"message": "fixed it"}`} {
		if b, err := os.ReadFile(filepath.Join(unit, name)); err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s %q, %v", name, b, err)
		}
	}
}

func TestAgentFailsWhenAskingAgainForJSONDoesNotHelp(t *testing.T) {
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "big", "-reply", "all done"}})
	st := r.st.get("code")
	if r.code != 1 || st.Status != engine.Failed || !strings.Contains(st.Error, "does not end with a JSON object") || !strings.Contains(st.Error, "still after asking 2 times") {
		t.Fatalf("exit %d, %+v", r.code, st)
	}
	if len(r.prompts) != 4 || !strings.HasPrefix(r.prompts[3], "This step failed: ") {
		t.Errorf("prompts %q: want the prompt, two asks for the JSON and the summary", r.prompts)
	}
}

func TestLastJSONSaysWhyItsJSONDoesNotParse(t *testing.T) {
	_, err := LastJSON("Found two.\n```json\n{\"findings\": [{\"title\": \"a\",\n}]}\n```")
	if err == nil || !errors.Is(err, errNoJSON) || !strings.Contains(err.Error(), "its JSON does not parse: invalid character '}'") {
		t.Errorf("err %v", err)
	}
	if _, err := LastJSON("I give up."); err != errNoJSON {
		t.Errorf("err %v", err)
	}
}

func TestAgentModelNotApplied(t *testing.T) {
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "small,big", "-no-apply", "-reply", `{"message":"x"}`}})
	st := r.st.get("code")
	if st.Status != engine.Failed || !strings.Contains(st.Error, "model big was not applied") {
		t.Fatalf("%+v", st)
	}
	if len(r.prompts) != 0 {
		t.Error("the brief was sent though the model was not applied")
	}
}

const reviewStep = `
[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "review" }
brief = "brief.md"
accept = "no blockers"

[step.review.outputs]
findings = { description = "The findings.", schema = { type = "array" } }
` + reviewAgent

func TestAgentGate(t *testing.T) {
	r := runAgents(t, reviewStep, map[string][]string{"REVIEW": {"-reply", `{"verdict":"no blockers","findings":[{"n":1}]}`}})
	st := r.st.get("review")
	if r.code != 0 || !st.Accepted || st.Outputs["verdict"] != "no blockers" {
		t.Fatalf("exit %d, %+v", r.code, st)
	}
	if f := st.Outputs["findings"].([]any); f[0].(map[string]any)["n"] != int64(1) {
		t.Errorf("findings %#v", f)
	}
	if !strings.Contains(r.prompts[0], `write exactly "no blockers"`) || !strings.Contains(r.prompts[0], "edit, write and delete no file") {
		t.Errorf("prompt %q", r.prompts[0])
	}

	r = runAgents(t, reviewStep, map[string][]string{"REVIEW": {"-reply", `{"verdict":"blockers","findings":[]}`}})
	st = r.st.get("review")
	if r.code != 1 || st.Accepted || st.Status != engine.Failed || !strings.Contains(st.Error, `the verdict is "blockers"`) {
		t.Fatalf("exit %d, %+v", r.code, st)
	}
	if st.Outputs["findings"] == nil {
		t.Error("a rejected gate lost its outputs")
	}
}

func TestAgentGateMayMakeAnyCallForNow(t *testing.T) {
	for _, flags := range [][]string{{"-edit"}, {"-ask", "execute"}, {"-ask", "other"}} {
		r := runAgents(t, reviewStep, map[string][]string{"REVIEW": append(flags, "-reply", `{"verdict":"no blockers","findings":[]}`)})
		if st := r.st.get("review"); st.Status != engine.Passed || !st.Accepted || len(r.asks) != 0 {
			t.Errorf("%v: %+v, asks %+v", flags, st, r.asks)
		}
		if strings.Contains(r.output, "looprail: refused") {
			t.Errorf("%v: refused: %s", flags, r.output)
		}
	}
}

func TestAgentReportsTokens(t *testing.T) {
	r := runAgents(t, reviewStep, map[string][]string{"REVIEW": {"-context", "4321", "-reply", `{"verdict":"no blockers","findings":[]}`}})
	if got := r.st.get("review").Tokens; got == nil || *got != (engine.Tokens{In: 110, Out: 5}) {
		t.Errorf("tokens %+v", got)
	}
}

// limitCases are what claude-agent-acp sends for each usage limit it was
// seen to send (see TestClaudeUsageLimits), and a 5xx API error as cmd acp
// sent one, as the fake sends them.
var limitCases = map[string][]string{
	"500 in the error's data":        {"-error-status", "500", "-error", "Failed after 3 attempts. Last error: GLM 5.3 Flash is temporarily paused."},
	"usage limit error":              {"-limit"},
	"429 with kind rate_limit":       {"-error-kind", "rate_limit", "-error", "API Error: Server is temporarily limiting requests (not your usage limit) · Number of request tokens has exceeded your per-minute rate limit"},
	"529 with kind server_error":     {"-error-kind", "server_error", "-error", "API Error: 529 Overloaded. This is a server-side issue, usually temporary — try again in a moment."},
	"end_turn with a limit notice":   {"-reply", "You've hit your limit · resets 3pm"},
	"end_turn with JSON then notice": {"-reply", "{}\nYou've hit your limit · resets 3pm"},
}

func TestAgentLimited(t *testing.T) {
	for name, flags := range limitCases {
		t.Run(name, func(t *testing.T) {
			r := runAgents(t, `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"
on_fail = "code"
`+codeAgent, map[string][]string{"CODE": flags})
			st := r.st.get("code")
			if st.Status != engine.Failed || st.Outcome != engine.Limited || st.Returns != 0 {
				t.Fatalf("%+v", st)
			}
			if len(r.prompts) != 1 {
				t.Errorf("on_fail looped on a usage limit, or its session was asked for a summary: %d prompts", len(r.prompts))
			}
			if len(r.asks) != 1 || r.asks[0].Failure == nil || r.asks[0].Failure.Summary != engine.LimitedSummary {
				t.Errorf("asks %+v", r.asks)
			}
			if ev := r.st.lastEvent(t, "code"); !strings.Contains(ev, `"status":"failed"`) || !strings.Contains(ev, `"outcome":"limited"`) {
				t.Errorf("the last step event %s", ev)
			}
			var status strings.Builder
			rundir.Format(&status, rundir.State{Looprail: "t", Steps: r.st.last})
			if !strings.Contains(status.String(), "outcome: limited") {
				t.Errorf("status:\n%s", status.String())
			}
		})
	}
}

func TestAgentCrashIsNotLimited(t *testing.T) {
	r := runAgents(t, codeStep, map[string][]string{"CODE": {"-models", "big", "-crash"}})
	st := r.st.get("code")
	if st.Status != engine.Failed || st.Outcome != "" || !strings.Contains(st.Error, "the harness exited") {
		t.Fatalf("%+v", st)
	}
}

func TestPromptDescribesListItems(t *testing.T) {
	s := &spec.Step{Kind: spec.KindAgentGate, Accept: "ok", Out: map[string]*spec.Declaration{
		"verdict": schemaDecl(t, map[string]any{"type": "string"}),
		"findings": schemaDecl(t, map[string]any{"type": "array", "items": map[string]any{
			"type": "object", "required": []any{"title", "verdict"},
			"properties": map[string]any{
				"title":   map[string]any{"type": "string", "description": "What is wrong."},
				"verdict": map[string]any{"type": "boolean"},
			},
		}}),
	}}
	got := Prompt(s, "Review it.", nil)
	want := `- findings: matches the JSON Schema {"items":{"properties":{"title":{"description":"What is wrong.","type":"string"},"verdict":{"type":"boolean"}},"required":["title","verdict"],"type":"object"},"type":"array"}`
	if !strings.Contains(got, want) {
		t.Errorf("prompt %q does not hold %q", got, want)
	}
}

func TestPromptShowsOutputDescriptions(t *testing.T) {
	s := &spec.Step{Kind: spec.KindAgent, Out: map[string]*spec.Declaration{
		"summary": schemaDecl(t, map[string]any{"type": "string"}),
		"n":       schemaDecl(t, map[string]any{"type": "integer"}),
	}}
	s.Out["summary"].Description = "What you changed, in one sentence."
	got := Prompt(s, "Do it.", nil)
	for _, want := range []string{"- summary: matches the JSON Schema {\"type\":\"string\"}. What you changed, in one sentence.\n", "- n: matches the JSON Schema {\"type\":\"integer\"}\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt %q does not hold %q", got, want)
		}
	}
}

// schemaDecl is the declaration of a schema written as a table.
func schemaDecl(t *testing.T, table map[string]any) *spec.Declaration {
	t.Helper()
	s, problems := schema.Parse(table)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	return &spec.Declaration{Schema: s}
}

const reviewLoop = `
[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "review" }
brief = "brief.md"
accept = "no blockers"
on_fail = "fixed"
max_loops = 2

[step.review.outputs]
findings = {
  description = "The findings.",
  schema = {
    type = "array",
    items = { type = "object", required = ["title"], properties = { title = { type = "string" } } }
  }
}

[[step.fix]]
kind = "agent"
description = "Runs fix."
needs = ["review"]
for_each = "{{ steps.review.outputs.findings }}"
agent = { name = "fix" }
brief = "brief.md"

[step.fix.outputs]
done = { description = "The done.", schema = { type = "string" } }

[[step.fixed]]
kind = "shell"
description = "Runs fixed."
needs = ["fix"]
run = ["true"]

[[step.unresolved]]
kind = "human"
description = "Runs unresolved."
needs = ["fixed"]
when = "{{ steps.review.accepted == false }}"
ask = "Review still has blockers. Continue, or stop?"

[[step.pr]]
kind = "shell"
description = "Runs pr."
needs = ["unresolved"]
run = ["true"]
` + reviewAgent + fixAgent

const blockers = `{"verdict": "blockers", "findings": [{"title": "a"}, {"title": "b"}]}`

func runReviewLoop(t *testing.T, replies ...string) (agentRun, int, int) {
	dir := t.TempDir()
	reviews, fixes := filepath.Join(dir, "reviews"), filepath.Join(dir, "fixes")
	r := runAgents(t, reviewLoop, map[string][]string{
		"REVIEW": {"-calls", reviews, "-replies", strings.Join(replies, acptest.ReplySeparator)},
		"FIX":    {"-calls", fixes, "-replies", `{"done": "fixed it"}`},
	})
	return r, lines(t, reviews), lines(t, fixes)
}

func lines(t *testing.T, path string) int {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

func TestReviewLoopFixesThenPasses(t *testing.T) {
	r, reviews, fixes := runReviewLoop(t, blockers, `{"verdict": "no blockers", "findings": []}`)
	if r.code != 0 || reviews != 2 || fixes != 2 || len(r.asks) != 0 {
		t.Fatalf("exit %d, %d reviews, %d fixes, asks %+v\n%s", r.code, reviews, fixes, r.asks, r.output)
	}
	if st := r.st.get("review"); st.Status != engine.Passed || !st.Accepted || st.Returns != 1 {
		t.Errorf("review %+v", st)
	}
	if st := r.st.get("unresolved"); st.Status != engine.Skipped {
		t.Errorf("unresolved %+v", st)
	}
	if st := r.st.get("pr"); st.Status != engine.Passed {
		t.Errorf("pr %+v", st)
	}
}

func TestReviewLoopStopsAtTheCapAndAsks(t *testing.T) {
	r, reviews, fixes := runReviewLoop(t, blockers)
	if reviews != 3 || fixes != 6 {
		t.Fatalf("%d reviews, %d fixes\n%s", reviews, fixes, r.output)
	}
	if len(r.asks) != 1 || r.asks[0].Step != "unresolved" {
		t.Fatalf("asks %+v", r.asks)
	}
	if st := r.st.get("review"); st.Status != engine.Passed || st.Accepted || st.Outcome != engine.Rejected || st.Returns != 2 {
		t.Errorf("review %+v", st)
	}
	if r.code != 1 || r.st.get("pr").Status != engine.Pending {
		t.Errorf("exit %d, pr %+v: the person answered stop", r.code, r.st.get("pr"))
	}
}

func TestAgentEnv(t *testing.T) {
	t.Setenv("LOOPRAIL_TEST_KEPT", "kept")
	t.Setenv("WF_TEST_SHADOW", "old")
	envFile := filepath.Join(t.TempDir(), "env")
	r := runAgentsOn(t, Runners(), `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"
env = { FAKE_RELAY = "http://relay", EMPTY = "", WF_TEST_SHADOW = "new", GOCACHE = "mine" }
`+codeAgent, map[string][]string{"CODE": {"-env-file", envFile, "-reply", "{}"}}, func(f *spec.File) error {
		f.Config.Tmpdirs = map[string]spec.Tmpdir{"TMPDIR": {}, "GOCACHE": {}}
		return nil
	})
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.output)
	}
	b, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range []string{"FAKE_RELAY=http://relay", "EMPTY=", "LOOPRAIL_TEST_KEPT=kept", CurrentRunDirEnv + "=" + r.runDir} {
		if !slices.Contains(env, want) {
			t.Errorf("the harness's env has no %s", want)
		}
	}
	var tmpdir string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "TMPDIR="); ok {
			tmpdir = v
		}
	}
	// The run sees its temp folders through a short link, lr-<random>, which
	// is gone with the run.
	if !strings.HasPrefix(filepath.Base(filepath.Dir(tmpdir)), "lr-") || tmpdir == os.Getenv("TMPDIR") {
		t.Errorf("TMPDIR is %q, not a folder of the run through its short link", tmpdir)
	}
	if !slices.Contains(env, "GOCACHE=mine") {
		t.Errorf("the step's env did not win over the run's GOCACHE folder")
	}
	if slices.Contains(env, "WF_TEST_SHADOW=old") || !slices.Contains(env, "WF_TEST_SHADOW=new") {
		t.Errorf("the step's env did not replace WF_TEST_SHADOW: %q", env)
	}
}

func TestKindsEnvIsReserved(t *testing.T) {
	for _, name := range []string{OutputsEnv, CurrentRunDirEnv} {
		if !spec.EnvReserved(name) {
			t.Errorf("%s, which looprail sets itself, is not reserved for a step's env", name)
		}
	}
}

func TestARetriedAgentGetsTheErrorAndTheFeedback(t *testing.T) {
	r := runAgentsAnswering(t, `
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }
`+codeAgent, map[string][]string{"CODE": {"-reply", `not json`, "-failover-reply", `{"message":"second try"}`}}, "retry|End with the message field.")
	st := r.st.get("code")
	if r.code != 0 || st.Status != engine.Passed || st.Outputs["message"] != "second try" || st.Loops != 1 || st.Retry != 1 {
		t.Fatalf("exit %d, %+v", r.code, st)
	}
	if len(r.asks) != 1 || !slices.Equal(r.asks[0].Choices, engine.FailureChoices) {
		t.Fatalf("asks %+v", r.asks)
	}
	last := r.prompts[len(r.prompts)-1]
	for _, want := range []string{"Fix issue 7.", "does not end with a JSON object", "A person reviewed the failure and says: End with the message field."} {
		if !strings.Contains(last, want) {
			t.Errorf("the retry's prompt lacks %q:\n%s", want, last)
		}
	}
	b, err := os.ReadFile(filepath.Join(r.runDir, "steps", "code", "1", "retry-1", "prompt.md"))
	if err != nil || !strings.Contains(string(b), "End with the message field.") {
		t.Errorf("the retry's prompt.md: %v %q", err, b)
	}
}

func TestARetriedShellStepRunsAgain(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "marker")
	r := runAgentsAnswering(t, fmt.Sprintf(`
[[step.ci]]
kind = "shell"
description = "Runs ci."
run = ["test -e %[1]s || { touch %[1]s; exit 1; }"]
`, marker), nil, "retry|it was a flake")
	st := r.st.get("ci")
	if r.code != 0 || st.Status != engine.Passed || st.Retry != 1 || st.Feedback != "it was a flake" {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	if len(r.asks) != 1 {
		t.Errorf("asks %+v", r.asks)
	}
}

// failingOver is an Agent runner that runs its step, then fails it over to
// a new session with a retry, keeping the task it ran.
type failingOver struct {
	Agent
	task *engine.Task
}

func (f *failingOver) Run(ctx context.Context, t *engine.Task) engine.Result {
	f.task = t
	if res := f.Agent.Run(ctx, t); res.Err != nil {
		return res
	}
	retried := *t
	retried.Retry = &engine.Retry{Error: "exit 1\n"}
	return f.Failover(ctx, &retried, errors.New("the session crashed"))
}

// An agent step's prompt.md lists the questions answered in an earlier
// session of the run between AskPrompt and RetryPrompt, on its first run and
// on a failover, and a step with none gets the prompt it got before.
func TestAnAgentStepGetsTheQuestionsAlreadyAnswered(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+strings.ReplaceAll(codeStep, "%CODE", `["fake-acp"]`)), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	// prompts runs the step in runDir and gives the prompts its two
	// sessions got, and the task it ran.
	prompts := func(runDir string) ([]string, *engine.Task) {
		t.Helper()
		var convs []*replyConv
		runner := &failingOver{Agent: Agent{self: []string{"/bin/looprail"}, spawn: func(context.Context, harness.Spec) (conversation, error) {
			c := &replyConv{reply: `{"message":"fixed it"}`}
			convs = append(convs, c)
			return c, nil
		}}}
		runners := Runners()
		runners[spec.KindAgent] = runner
		e := &engine.Engine{File: f, Inputs: map[string]any{"issue": int64(1)}, Runners: runners, Attention: &person{}, Observer: &states{}, RunDir: runDir, Output: &bytes.Buffer{}}
		if code := e.Run(context.Background()); code != 0 || len(convs) != 2 {
			t.Fatalf("exit %d, %d sessions", code, len(convs))
		}
		b, err := os.ReadFile(filepath.Join(runner.task.Dir, "prompt.md"))
		if err != nil || string(b) != convs[1].prompt {
			t.Fatalf("prompt.md %q, %v, the failover got %q", b, err, convs[1].prompt)
		}
		return []string{convs[0].prompt, convs[1].prompt}, runner.task
	}

	answered := t.TempDir()
	q := agentQ("1-1", "choice", logs.QuestionOption{ID: "main"}, logs.QuestionOption{ID: "dev"})
	q.Prompt = "Which base?"
	writeSession(t, answered, askRecord{step: "code", text: "Which base?\n\nAnswer with one option's id.\n\n- `main`\n- `dev`",
		q: q, answer: &logs.AnswerData{ID: "1-1", Choice: "dev"}, answerText: "dev"})
	got, tk := prompts(answered)
	brief, err := tk.Step.BriefT.Plain(tk.Scope)
	if err != nil {
		t.Fatal(err)
	}
	section := "\nAn earlier run of this step asked a person these questions with ask_human, and they were answered. Do not ask them again: use these answers.\n" +
		"\n- Question (choice): Which base?\n  Answer: \"dev\"\n"
	failure := errors.New("the session crashed")
	retry := RetryPrompt(&engine.Retry{Error: "exit 1\n"})
	head := Prompt(tk.Step, brief, nil) + StatePrompt(tk) + AskPrompt(tk)
	if want := head + section; got[0] != want {
		t.Errorf("the first prompt\n%s\nwant\n%s", got[0], want)
	}
	if want := Prompt(tk.Step, brief, failure) + StatePrompt(tk) + AskPrompt(tk) + section + retry; got[1] != want {
		t.Errorf("the failover's prompt\n%s\nwant\n%s", got[1], want)
	}

	none, _ := prompts(t.TempDir())
	if none[0] != head {
		t.Errorf("with no answered question\n%s\nwant\n%s", none[0], head)
	}
	if want := Prompt(tk.Step, brief, failure) + StatePrompt(tk) + AskPrompt(tk) + retry; none[1] != want {
		t.Errorf("the failover with no answered question\n%s\nwant\n%s", none[1], want)
	}
}

func TestRetryPrompt(t *testing.T) {
	if got := RetryPrompt(nil); got != "" {
		t.Errorf("no retry: %q", got)
	}
	got := RetryPrompt(&engine.Retry{Error: "exit 1\n", Summary: "a test fails"})
	for _, want := range []string{failedMarker + ": exit 1\n", "Summary of what went wrong: a test fails", "A person reviewed the failure and says: nothing more"} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt lacks %q:\n%s", want, got)
		}
	}
}

// TestATimedOutAgentStepRecordsUnknownTokens hangs an agent step until its
// context's deadline passes, as a stop of the run cuts a turn off: the
// harness reports nothing of the cancelled turn, so the step's usage.json,
// its result's usage and the run's tokens say they are unknown.
func TestATimedOutAgentStepRecordsUnknownTokens(t *testing.T) {
	play := filepath.Join(t.TempDir(), "play.json")
	acptest.WritePlays(t, play, acptest.Plays{Plays: []acptest.Play{{When: "Fix issue", Context: 4321, Hang: true}}})
	runners := Runners()
	agent := runners[spec.KindAgent]
	runners[spec.KindAgent] = runnerFunc(func(ctx context.Context, tk *engine.Task) engine.Result {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		return agent.Run(ctx, tk)
	})
	r := runAgentsWith(t, runners, codeStep, map[string][]string{"CODE": {"-models", "small,big", "-play", play}})
	st := r.st.get("code")
	if r.code == 0 || st.Status != engine.Failed {
		t.Fatalf("exit %d, %+v\n%s", r.code, st, r.output)
	}
	b, err := os.ReadFile(filepath.Join(r.runDir, "steps", "code", "1", "usage.json"))
	if err != nil || !strings.Contains(string(b), `"unknown": true`) {
		t.Errorf("usage.json %s, %v", b, err)
	}
	if u, ok := st.Usage.(harness.Usage); !ok || !u.Unknown {
		t.Errorf("the step's usage %#v", st.Usage)
	}
	if total := engine.TotalTokens(r.st.last); total == nil || !total.Unknown || total.String() != "unknown (cut off)" {
		t.Errorf("the run's tokens %+v", total)
	}
}
