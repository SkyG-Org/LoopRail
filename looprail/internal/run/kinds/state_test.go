package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const stateDecls = `
[state.errors]
description = "The open errors."
schema = {
  type = "array",
  items = {
    type = "object",
    required = ["file", "message"],
    properties = { file = { type = "string" }, message = { type = "string" } }
  }
}

[state.passes]
description = "How many times the check ran."
schema = { type = "integer" }
`

var _ engine.StateObserver = (*stateStates)(nil)

type stateStates struct {
	states
	smu   sync.Mutex
	state map[string]any
	// dir is the run folder.
	dir string
}

func (s *stateStates) StateChanged(st map[string]any, _ *engine.StateChange) {
	s.smu.Lock()
	defer s.smu.Unlock()
	s.state = st
}

func (s *stateStates) last() map[string]any {
	s.smu.Lock()
	defer s.smu.Unlock()
	return s.state
}

// runState runs a looprail of this spec with the runners given over the
// real ones, and returns its exit, what it wrote and its last state.
func runState(t *testing.T, text string, over map[string]engine.Runner) (int, *stateStates, string) {
	t.Helper()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+text), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	runners := Runners()
	for k, r := range over {
		runners[k] = r
	}
	st := &stateStates{dir: t.TempDir()}
	var out bytes.Buffer
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: runners, Observer: st, RunDir: st.dir, Output: &out}
	return e.Run(context.Background()), st, out.String()
}

func TestEveryKindKeepsTheStateItStartedWith(t *testing.T) {
	r := &toolRunner{calls: func(c *mcp.ClientSession) []toolResult {
		return []toolResult{call(c, StateSetTool, map[string]any{"name": "passes", "value": 4})}
	}}
	code, st, out := runState(t, stateDecls+`
[[step.check]]
kind = "shell"
description = "Checks."
run = ["echo passes=1 >> $LOOPRAIL_STATE_UPDATES", "grep -q '\"passes\":1' $LOOPRAIL_STATE"]

[[step.gate]]
kind = "shell-gate"
description = "Gates."
needs = ["check"]
run = ["true"]
accept_exit = [0]

[[step.fix]]
kind = "agent"
description = "Fixes."
needs = ["gate"]
agent = { name = "claude" }
brief = "brief.md"
`+claudeAgent, map[string]engine.Runner{spec.KindAgent: r})
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := st.last()["passes"]; got != int64(4) {
		t.Fatalf("passes %v, want 4", got)
	}
	for _, tt := range []struct {
		step   string
		passes float64
	}{{"check", 0}, {"gate", 1}, {"fix", 1}} {
		rel := "steps/" + tt.step + "/1/" + engine.StartStateFile
		b, err := os.ReadFile(filepath.Join(st.dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("%s: %v", tt.step, err)
			continue
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("%s: %s: %v", tt.step, b, err)
		}
		if want := map[string]any{"errors": []any{}, "passes": tt.passes}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s's start state %v, want %v", tt.step, got, want)
		}
		st.mu.Lock()
		named := slices.ContainsFunc(st.events, func(ev engine.Event) bool { return ev.Step == tt.step && ev.StartState == rel })
		st.mu.Unlock()
		if !named {
			t.Errorf("no event of %s names its start state %s", tt.step, rel)
		}
	}
	b, err := os.ReadFile(filepath.Join(st.dir, "steps", "check", "1", "state.json"))
	if err != nil || !bytes.Contains(b, []byte(`"passes":1`)) {
		t.Errorf("check's state.json holds %s (%v), want the state after its change", b, err)
	}
}

func TestShellChangesTheState(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "seen.json")
	code, st, out := runState(t, stateDecls+`
[[step.check]]
kind = "shell"
description = "Checks."
run = [
  "echo 'errors=[{\"file\": \"a.go\", \"message\": \"bad\"}]' >> $LOOPRAIL_STATE_UPDATES",
  "echo 'errors+={\"file\": \"b.go\", \"message\": \"worse\"}' >> $LOOPRAIL_STATE_UPDATES; echo passes=1 >> $LOOPRAIL_STATE_UPDATES",
  "P={{ state.passes }}; test \"$P\" = 1",
  "grep -q '\"passes\":1' $LOOPRAIL_STATE",
  "test ! -s $LOOPRAIL_STATE_UPDATES",
]

[[step.show]]
kind = "shell"
description = "Shows the state."
needs = ["check"]
run = ["cp $LOOPRAIL_STATE `+seen+`"]
`, nil)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	errs := []any{map[string]any{"file": "a.go", "message": "bad"}, map[string]any{"file": "b.go", "message": "worse"}}
	if want := map[string]any{"errors": errs, "passes": int64(1)}; !reflect.DeepEqual(st.last(), want) {
		t.Errorf("state %v, want %v", st.last(), want)
	}
	b, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	if got["passes"] != float64(1) || len(got["errors"].([]any)) != 2 {
		t.Errorf("$LOOPRAIL_STATE of the next step holds %s", b)
	}
}

func TestABadStateLineFailsTheStepAtItsCommand(t *testing.T) {
	for _, tt := range []struct{ line, want string }{
		{"errors=oops", `line 2: state errors: "oops" is not an array`},
		{`errors+={"file": "a.go"}`, "line 2: state errors is an array: [0]: has no message"},
		{"passes=many", `line 2: state passes: "many" is not a whole number`},
		{"passes+=1", "line 2: state passes is a whole number, and only a list takes append"},
		{"nope=1", "line 2: state nope is not declared; the looprail declares errors, passes"},
		{"no equals sign", `line 2: "no equals sign" is not KEY=value or KEY+=value`},
	} {
		t.Run(tt.line, func(t *testing.T) {
			lines := filepath.Join(t.TempDir(), "lines")
			if err := os.WriteFile(lines, []byte("passes=2\n"+tt.line+"\npasses=3\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			code, st, out := runState(t, stateDecls+`
[[step.check]]
kind = "shell"
description = "Checks."
run = ["true", "cat `+lines+` >> $LOOPRAIL_STATE_UPDATES", "echo after"]
`, nil)
			if code == 0 {
				t.Fatal("the step passed")
			}
			if got := st.get("check").Error; !strings.HasPrefix(got, "run[1] (cat ") || !strings.Contains(got, StateUpdatesEnv+": "+tt.want) {
				t.Errorf("error %q, want run[1] failing with %q", got, tt.want)
			}
			if strings.Contains(out, "after") {
				t.Errorf("the step ran on past the bad line:\n%s", out)
			}
			if got := st.last()["passes"]; got != int64(2) {
				t.Errorf("passes %v, want 2: the line before the bad one applies, and none after", got)
			}
		})
	}
}

func TestShellGateReadsButCannotChangeTheState(t *testing.T) {
	t.Setenv(StateUpdatesEnv, "")
	code, st, out := runState(t, stateDecls+`
[[step.gate]]
kind = "shell-gate"
description = "Gates."
run = ["test -s \"$LOOPRAIL_STATE\"", "test -z \"$LOOPRAIL_STATE_UPDATES\""]
accept_exit = [0]
`, nil)
	if code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, st.get("gate").Error)
	}
}

func TestAFileWithNoStateGetsEmptyStateFiles(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["test -f \"$LOOPRAIL_STATE\" && test ! -s \"$LOOPRAIL_STATE\" && test -f \"$LOOPRAIL_STATE_UPDATES\" && test ! -s \"$LOOPRAIL_STATE_UPDATES\""]
`, nil)
	if r.code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", r.code, r.output, r.st.get("a").Error)
	}
	if _, err := os.Stat(filepath.Join(r.runDir, "steps", "a", "1", engine.StartStateFile)); !os.IsNotExist(err) {
		t.Errorf("a file with no [state] wrote %s: %v", engine.StartStateFile, err)
	}
}

// toolRunner runs an agent step by calling the state tools through the
// bridge its session would have, as an MCP client in the harness would.
// The bridge reports each call's end to a count of the same failing call
// made again, as the session's harness.Session.Answered counts it, and ended
// holds each error that count ended the turn with.
type toolRunner struct {
	calls   func(c *mcp.ClientSession) []toolResult
	mu      sync.Mutex
	got     []toolResult
	repeats harness.Repeats
	ended   []error
}

type toolResult struct {
	text  string
	isErr bool
}

func (r *toolRunner) Run(ctx context.Context, t *engine.Task) engine.Result {
	b := &binding{}
	b.bind(&unit{t: t})
	bridge, err := startStateBridge(b)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer bridge.close()
	bridge.reporting(func(tool, args, msg string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if err := r.repeats.Answered(tool, args, msg); err != nil {
			r.ended = append(r.ended, err)
		}
	})
	tools, err := DialStateTools(bridge.socket())
	if err != nil {
		return engine.Result{Err: err}
	}
	defer tools.Close()
	server := mcp.NewServer(&mcp.Implementation{Name: StateToolsServerName, Version: "test"}, nil)
	tools.Register(server)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer cs.Close()
	got := r.calls(cs)
	r.mu.Lock()
	r.got = append(r.got, got...)
	r.mu.Unlock()
	return engine.Result{Accepted: t.Step.Kind == spec.KindAgentGate}
}

func call(c *mcp.ClientSession, name string, args map[string]any) toolResult {
	res, err := c.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return toolResult{text: "call failed: " + err.Error(), isErr: true}
	}
	var b strings.Builder
	for _, content := range res.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return toolResult{text: b.String(), isErr: res.IsError}
}

func TestTheStateToolsChangeTheState(t *testing.T) {
	r := &toolRunner{calls: func(c *mcp.ClientSession) []toolResult {
		return []toolResult{
			call(c, StateSetTool, map[string]any{"name": "errors", "value": "oops"}),
			call(c, StateAppendTool, map[string]any{"name": "errors", "entries": []any{map[string]any{"file": "a.go", "message": "bad"}}}),
			call(c, StateAppendTool, map[string]any{"name": "errors", "entries": []any{map[string]any{"file": "b.go"}}}),
			call(c, StateSetTool, map[string]any{"name": "passes", "value": 4}),
			call(c, StateGetTool, map[string]any{"name": "passes"}),
			call(c, StateGetTool, map[string]any{}),
			call(c, StateGetTool, map[string]any{"name": "nope"}),
		}
	}}
	code, st, out := runState(t, stateDecls+`
[[step.fix]]
kind = "agent"
description = "Fixes."
agent = { name = "claude" }
brief = "brief.md"
`+claudeAgent, map[string]engine.Runner{spec.KindAgent: r})
	if code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, st.get("fix").Error)
	}
	want := []struct {
		isErr bool
		has   string
	}{
		{true, `state errors is an array: "oops" is not an array`},
		{false, `"file":"a.go"`},
		{true, "state errors is an array: [1]: has no message"},
		{false, `"value":4`},
		{false, `"value":4`},
		{false, `"passes":4`},
		{true, "state nope is not declared; the looprail declares errors, passes"},
	}
	if len(r.got) != len(want) {
		t.Fatalf("got %d results, want %d: %v", len(r.got), len(want), r.got)
	}
	for i, w := range want {
		if r.got[i].isErr != w.isErr || !strings.Contains(r.got[i].text, w.has) {
			t.Errorf("call %d: %+v, want error %v holding %q", i, r.got[i], w.isErr, w.has)
		}
	}
	errs := []any{map[string]any{"file": "a.go", "message": "bad"}}
	if want := map[string]any{"errors": errs, "passes": int64(4)}; !reflect.DeepEqual(st.last(), want) {
		t.Errorf("state %v, want %v", st.last(), want)
	}
}

// state_set reads a string as the true, false or number it holds when the
// entry takes only those, and sets a string that holds none, or one of
// another type, as it came: it fails with the error that names the type.
func TestStateSetReadsAStringAsTheTrueFalseOrNumberItHolds(t *testing.T) {
	r := &toolRunner{calls: func(c *mcp.ClientSession) []toolResult {
		return []toolResult{
			call(c, StateSetTool, map[string]any{"name": "approved", "value": "true"}),
			call(c, StateSetTool, map[string]any{"name": "approved", "value": "yes"}),
			call(c, StateSetTool, map[string]any{"name": "passes", "value": "42"}),
			call(c, StateSetTool, map[string]any{"name": "passes", "value": "1.5"}),
			call(c, StateSetTool, map[string]any{"name": "ratio", "value": "1.5"}),
			call(c, StateSetTool, map[string]any{"name": "note", "value": "true"}),
		}
	}}
	code, st, out := runState(t, `
[state.approved]
description = "Whether it is approved."
schema = { type = "boolean" }

[state.passes]
description = "How many times the check ran."
schema = { type = "integer" }

[state.ratio]
description = "A ratio."
schema = { type = "number" }

[state.note]
description = "A note."
schema = { type = "string" }

[[step.fix]]
kind = "agent"
description = "Fixes."
agent = { name = "claude" }
brief = "brief.md"
`+claudeAgent, map[string]engine.Runner{spec.KindAgent: r})
	if code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, st.get("fix").Error)
	}
	want := []toolResult{
		{text: `{"value":true}`},
		{text: `state approved is true or false: "yes" is not true or false`, isErr: true},
		{text: `{"value":42}`},
		{text: `state passes is a whole number: "1.5" is not a whole number`, isErr: true},
		{text: `{"value":1.5}`},
		{text: `{"value":"true"}`},
	}
	if len(r.got) != len(want) {
		t.Fatalf("got %d results, want %d: %v", len(r.got), len(want), r.got)
	}
	for i, w := range want {
		if r.got[i].isErr != w.isErr || !strings.Contains(r.got[i].text, w.text) {
			t.Errorf("call %d: %+v, want error %v holding %q", i, r.got[i], w.isErr, w.text)
		}
	}
	if want := map[string]any{"approved": true, "passes": int64(42), "ratio": 1.5, "note": "true"}; !reflect.DeepEqual(st.last(), want) {
		t.Errorf("state %v, want %v", st.last(), want)
	}
}

// The bridge reports each state call's end with its error, whatever status
// its harness gives the call, so the turn of an agent that makes the same
// failing state call 10 times in a row ends with the tool's own name, and
// not one that makes it 9 times, or that makes another call between.
func TestTheSameFailingStateCallTenTimesInARowEndsTheTurn(t *testing.T) {
	yes := map[string]any{"name": "approved", "value": "yes"}
	no := map[string]any{"name": "approved", "value": "no"}
	repeat := func(n int, args map[string]any) []map[string]any {
		out := make([]map[string]any, n)
		for i := range out {
			out[i] = args
		}
		return out
	}
	for _, tc := range []struct {
		name  string
		calls []map[string]any
		ends  bool
	}{
		{"nine", repeat(9, yes), false},
		{"ten", repeat(10, yes), true},
		{"another call between", append(append(repeat(9, yes), no), repeat(9, yes)...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &toolRunner{calls: func(c *mcp.ClientSession) []toolResult {
				var got []toolResult
				for _, args := range tc.calls {
					got = append(got, call(c, StateSetTool, args))
				}
				return got
			}}
			code, st, out := runState(t, `
[state.approved]
description = "Whether it is approved."
schema = { type = "boolean" }

[[step.fix]]
kind = "agent"
description = "Fixes."
agent = { name = "claude" }
brief = "brief.md"
`+claudeAgent, map[string]engine.Runner{spec.KindAgent: r})
			if code != 0 {
				t.Fatalf("exit %d:\n%s\n%s", code, out, st.get("fix").Error)
			}
			if !tc.ends {
				if len(r.ended) != 0 {
					t.Fatalf("the turn ended with %v", r.ended)
				}
				return
			}
			want := `the agent repeated a failing call to state_set 10 times: state approved is true or false: "yes" is not true or false`
			if len(r.ended) != 1 || r.ended[0].Error() != want {
				t.Fatalf("the turn ended with %v, want once with %q", r.ended, want)
			}
		})
	}
}

// claudeAgent is the named agent of the steps that run on a fake runner, so its
// command is never started.
const claudeAgent = `
[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
command = ["claude-agent-acp"]
`

func TestAnAgentGateGetsNoStateTools(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+stateDecls+`
[[step.fix]]
kind = "agent"
description = "Fixes."
agent = { name = "claude" }
brief = "brief.md"

[[step.judge]]
kind = "agent-gate"
description = "Judges."
agent = { name = "claude" }
brief = "brief.md"
accept = "yes"
`+claudeAgent), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	gate := &toolRunner{calls: func(c *mcp.ClientSession) []toolResult {
		return []toolResult{call(c, StateSetTool, map[string]any{"name": "passes", "value": 1})}
	}}
	var prompts []string
	var mu sync.Mutex
	runners := Runners()
	runners[spec.KindAgent] = runnerFunc(func(_ context.Context, t *engine.Task) engine.Result {
		mu.Lock()
		defer mu.Unlock()
		prompts = append(prompts, StatePrompt(t))
		return engine.Result{}
	})
	runners[spec.KindAgentGate] = runnerFunc(func(ctx context.Context, t *engine.Task) engine.Result {
		mu.Lock()
		prompts = append(prompts, StatePrompt(t))
		mu.Unlock()
		return gate.Run(ctx, t)
	})
	st := &stateStates{}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: runners, Observer: st, RunDir: t.TempDir(), Output: &bytes.Buffer{}}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if len(gate.got) != 1 || !gate.got[0].isErr || !strings.Contains(gate.got[0].text, "cannot change it") {
		t.Errorf("the gate's state_set: %+v, want it refused", gate.got)
	}
	if st.last()["passes"] != int64(0) {
		t.Errorf("the gate changed the state: %v", st.last())
	}
	slices.Sort(prompts)
	if len(prompts) != 2 || prompts[0] != "" || !strings.Contains(prompts[1], "- errors: matches the JSON Schema {\"items\"") || !strings.Contains(prompts[1], StateAppendTool) {
		t.Errorf("prompts %q, want the agent's alone to list the state and the tools", prompts)
	}
}

func TestStateToolsJoinTheSession(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"t\"\n"+stateDecls+"\n[[step.fix]]\nkind = \"agent\"\ndescription = \"Fixes.\"\nagent = { name = \"claude\" }\nbrief = \"brief.md\"\n"+claudeAgent), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	tk := &engine.Task{Step: f.Steps[0], File: f}
	u := unit{t: tk, servers: []harness.MCPServer{{Name: "tools", Command: "tools-mcp"}}, stateTools: true}
	servers, bridge, err := Agent{self: []string{"/bin/looprail", "--quiet"}}.withStateTools(u, &binding{})
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	if len(servers) != 2 || servers[1].Name != StateToolsServerName || servers[1].Command != "/bin/looprail" ||
		!reflect.DeepEqual(servers[1].Args, []string{"--quiet", StateToolsCommand, bridge.socket()}) {
		t.Errorf("servers %+v, want the state tools after the run's own", servers)
	}
	if spec := sessionSpec(u); !slices.Contains(spec.MCP, StateToolsServerName) {
		t.Errorf("session spec %+v leaves the state tools out, so a session without them could be reused", spec)
	}
	u.stateTools = false
	if servers, bridge, _ := (Agent{}).withStateTools(u, &binding{}); len(servers) != 1 || bridge != nil {
		t.Errorf("a session with no state tools got %+v", servers)
	}
}

type runnerFunc func(context.Context, *engine.Task) engine.Result

func (f runnerFunc) Run(ctx context.Context, t *engine.Task) engine.Result { return f(ctx, t) }

func briefDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Fix it.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

const foundFiles = `{ description = "Files.", schema = { type = "array", items = { type = "object", required = ["file", "message"], properties = { file = { type = "string" }, message = { type = "string" } } } } }`

// allSaves keeps every checkpoint a run saves.
type allSaves struct {
	mu  sync.Mutex
	all []engine.Checkpoint
}

func (s *allSaves) Save(cp engine.Checkpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all = append(s.all, cp)
	return nil
}

func TestAContinuedShellStepNeverRunsACommandAgainOnTheStateItChanged(t *testing.T) {
	tmp := t.TempDir()
	ran, pass := filepath.Join(tmp, "ran"), filepath.Join(tmp, "pass")
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+stateDecls+`
[[step.count]]
kind = "shell"
description = "Counts, then fails until it may pass."
run = ["P={{ state.passes }}; echo passes=$((P + 1)) >> $LOOPRAIL_STATE_UPDATES; echo $P >> `+ran+`", "test -f `+pass+`"]
`), spec.Source{Dir: tmp})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sv := &allSaves{}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: &states{}, RunDir: dir, Output: io.Discard, Checkpoints: sv}
	if code := e.Run(context.Background()); code == 0 {
		t.Fatal("the run passed; run[1] fails")
	}
	var crash *engine.Checkpoint
	for i, cp := range sv.all {
		c := cp.Steps["count"]
		if c == nil || !c.Active {
			continue
		}
		recorded := c.Units["step"] != nil && slices.Contains(c.Units["step"].Commands, 0)
		if changed := cp.State["passes"] == int64(1); changed != recorded {
			t.Errorf("save %d: passes %v, run[0] recorded %v; want the change and the record in the same save", i, cp.State["passes"], recorded)
		}
		if recorded {
			crash = &sv.all[i]
		}
	}
	if crash == nil {
		t.Fatal("no save recorded run[0]")
	}

	if err := os.WriteFile(pass, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	st := &stateStates{dir: dir}
	var out bytes.Buffer
	e = &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: st, RunDir: dir, Output: &out, Resume: crash, Checkpoints: &allSaves{}}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("continue: exit %d:\n%s", code, out.String())
	}
	if b, _ := os.ReadFile(ran); string(b) != "0\n" {
		t.Errorf("run[0] ran with passes %q, want once, with 0", b)
	}
	if got := st.last()["passes"]; got != int64(1) {
		t.Errorf("passes %v, want 1", got)
	}
	want := map[string]any{"errors": []any{}, "passes": float64(1)}
	var got map[string]any
	if b, err := os.ReadFile(filepath.Join(dir, "steps", "count", "1", engine.StartStateFile)); err != nil || json.Unmarshal(b, &got) != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("the continued step's start state is %s (%v), want %v, the state it started from again", b, err, want)
	}
}

func TestShellRetriesApplyTheUpdateOnceForTheLastAttempt(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "tried")
	code, st, out := runState(t, stateDecls+`
[[step.check]]
kind = "shell"
description = "Finds an error, failing its first attempt."
retries = 2
run = [
  "test -f `+marker+` && F=b.go || F=a.go; echo '{\"found\": [{\"file\": \"'$F'\", \"message\": \"bad\"}]}' > \"$LOOPRAIL_OUTPUTS\"",
  "test -f `+marker+` || { touch `+marker+`; exit 1; }",
]
state_update = { append = [{ errors = "{{ outputs.found }}" }] }

[step.check.outputs]
found = `+foundFiles+`
`, nil)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got, want := st.last()["errors"], []any{map[string]any{"file": "b.go", "message": "bad"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("errors %v, want only the last attempt's %v", got, want)
	}
}

func TestARejectedShellGateKeepsItsOutputsForItsUpdate(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "rejected")
	code, st, out := runState(t, stateDecls+`
[[step.code]]
kind = "shell"
description = "Codes."
run = ["true"]

[[step.review]]
kind = "shell-gate"
description = "Rejects once, with a finding each time."
needs = ["code"]
run = [
  "test -f `+marker+` && F=b.go || F=a.go; echo '{\"found\": [{\"file\": \"'$F'\", \"message\": \"bad\"}]}' > \"$LOOPRAIL_OUTPUTS\"",
  "test -f `+marker+` || { touch `+marker+`; exit 1; }",
]
accept_exit = [0]
on_fail = "code"
max_loops = 1
state_update = { append = [{ errors = "{{ outputs.found }}" }] }

[step.review.outputs]
found = `+foundFiles+`
`, nil)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	want := []any{map[string]any{"file": "a.go", "message": "bad"}, map[string]any{"file": "b.go", "message": "bad"}}
	if got := st.last()["errors"]; !reflect.DeepEqual(got, want) {
		t.Errorf("errors %v, want the rejection's then the pass's %v", got, want)
	}
}

// Each state tool refuses an entry the looprail never declared, in the
// words the spec uses, whether the looprail declares other entries or none.
// The tools ask from an agent step of a run, whose state they may change,
// so set and append reach the declaration check, not the read-only one.
func TestTheStateToolsAndTheSpecNameAnUndeclaredEntryAlike(t *testing.T) {
	for _, decls := range []string{stateDecls, ""} {
		for _, req := range []stateRequest{
			{Op: stateGet, Name: "nope"},
			{Op: spec.StateSet, Name: "nope", Value: json.RawMessage("1")},
			{Op: spec.StateAppend, Name: "nope", Value: json.RawMessage("[1]")},
		} {
			var got stateReply
			var want error
			agent := runnerFunc(func(_ context.Context, tk *engine.Task) engine.Result {
				if !tk.State.Writable() {
					return engine.Result{Err: fmt.Errorf("the agent step's state is read-only")}
				}
				want = tk.File.UndeclaredState(req.Name)
				sb := &stateBridge{b: &binding{u: &unit{t: tk}}}
				got = sb.answer(req)
				return engine.Result{}
			})
			code, st, out := runState(t, decls+`
[[step.fix]]
kind = "agent"
description = "Fixes."
agent = { name = "claude" }
brief = "brief.md"
`+claudeAgent, map[string]engine.Runner{spec.KindAgent: agent})
			if code != 0 {
				t.Fatalf("exit %d:\n%s\n%s", code, out, st.get("fix").Error)
			}
			if want == nil {
				t.Fatalf("the agent step never ran %s", req.Op)
			}
			if got.Error != want.Error() {
				t.Errorf("state %s of an undeclared entry says %q, want %q as the spec says", req.Op, got.Error, want)
			}
		}
	}
}

// stateConv is a session whose turn calls state_get, then state_set of
// passes, on the state server it was given, as the agent's calls would,
// and keeps what each answered.
type stateConv struct {
	socket string
	got    []string
}

func (c *stateConv) Prompt(context.Context, string) (harness.Turn, error) {
	tools, err := DialStateTools(c.socket)
	if err != nil {
		return harness.Turn{}, err
	}
	defer tools.Close()
	v, err := tools.call(stateRequest{Op: stateGet})
	c.got = append(c.got, fmt.Sprintf("get %v %v", v, err))
	_, err = tools.call(stateRequest{Op: spec.StateSet, Name: "passes", Value: json.RawMessage("1")})
	c.got = append(c.got, fmt.Sprintf("set %v", err))
	return harness.Turn{Text: "done"}, nil
}

func (c *stateConv) BackgroundTasks() bool      { return false }
func (c *stateConv) SetIdleLimit(time.Duration) {}
func (c *stateConv) Exited() bool               { return false }
func (c *stateConv) Close() error               { return nil }

// A turn about a failure, which the engine binds to a task holding the
// state, is served by the session's state tools while it lasts.
func TestTheStateToolsServeATurnAboutAFailure(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+stateDecls+"\n[[step.fix]]\nkind = \"agent\"\ndescription = \"Fixes.\"\nagent = { name = \"claude\" }\nbrief = \"brief.md\"\n"+claudeAgent), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	b := &binding{}
	bridge, err := startStateBridge(b)
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.close()
	log, err := logs.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	w := log.Step("fix", 1, nil, nil)
	defer w.Close()
	conv := &stateConv{socket: bridge.socket()}
	l := &live{conversation: conv, b: b, state: bridge}
	tk := &engine.Task{Step: f.Steps[0], File: f, Dir: t.TempDir(), Log: w, State: &engine.State{}}
	if _, err := l.ask(context.Background(), tk, "Step check failed."); err != nil {
		t.Fatal(err)
	}
	want := []string{"get <nil> <nil>", "set " + engine.ErrStateReadOnly.Error()}
	if !slices.Equal(conv.got, want) {
		t.Errorf("the turn's state tools answered %q, want %q: the turn's task holds the state", conv.got, want)
	}
	if got := bridge.answer(stateRequest{Op: stateGet}); !strings.Contains(got.Error, "no step of this session is running") {
		t.Errorf("after the turn the state tools answered %+v, want no state", got)
	}
}
