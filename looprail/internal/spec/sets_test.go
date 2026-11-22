package spec

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/bgtask"
)

func TestParseSet(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, tt := range []struct {
		step, text string
		want       AgentSet
		err        string
	}{
		{step: "code", text: "model=opus", want: AgentSet{Model: str("opus")}},
		{step: "code", text: "model=", want: AgentSet{Model: str("")}},
		{step: "*", text: "command=codex-acp", want: AgentSet{Command: []string{"codex-acp"}}},
		{step: "code", text: "model=sonnet,command=npx -y claude-agent-acp", want: AgentSet{Model: str("sonnet"), Command: []string{"npx", "-y", "claude-agent-acp"}}},
		{step: "code", text: `command=["my agent", "a,b"],model=opus`, want: AgentSet{Model: str("opus"), Command: []string{"my agent", "a,b"}}},
		{step: "code", text: `command=["x"]`, want: AgentSet{Command: []string{"x"}}},
		{step: "", text: "model=opus", err: "name a step"},
		{step: "code", text: "opus", err: "write it as model=<model>,command=<command>"},
		{step: "code", text: "temperature=1", err: `"temperature" is not a key; use model, command, idle_limit or env.<NAME>`},
		{step: "code", text: "model=a,model=b", err: "model is given twice"},
		{step: "code", text: "command=", err: "command is empty"},
		{step: "code", text: "command=[]", err: "command is empty"},
		{step: "code", text: `command=[""]`, err: "empty argument"},
		{step: "code", text: `command=["x"]model=y`, err: "a comma must follow the array"},
		{step: "code", text: `command=[1]`, err: "not a JSON array of strings"},
		{step: "code", text: "model=opus,", err: "write it as"},
		{step: "code", text: "idle_limit=10m", want: AgentSet{IdleLimit: str("10m")}},
		{step: "*", text: "model=opus,idle_limit=unlimited", want: AgentSet{Model: str("opus"), IdleLimit: str("unlimited")}},
		{step: "code", text: "idle_limit=soon", err: `"soon" is not a duration such as 30m or 2h, or unlimited`},
		{step: "code", text: "idle_limit=0s", err: "is not a duration"},
		{step: "code", text: "idle_limit=1h,idle_limit=2h", err: "idle_limit is given twice"},
	} {
		got, err := ParseSet(tt.step, tt.text)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) || !strings.HasPrefix(err.Error(), "--set "+tt.step+" "+tt.text+": ") {
				t.Errorf("%s %s: %v, want %q", tt.step, tt.text, err, tt.err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s %s = %+v %v", tt.step, tt.text, got, err)
		}
	}
}

func setsFixture(t *testing.T) *File {
	t.Helper()
	dir := writeFiles(t, map[string]string{
		"brief.md": "do it",
		"parent.toml": `[metadata]
spec_version = "0.1.0"
name = "p"
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = ["claude-agent-acp"], model = "opus" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { command = ["claude-agent-acp"], model = "sonnet" }
brief = "brief.md"
accept = "ok"
` + shellStep + `
[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = "child.toml"
[[step.run.override]]
match = { label = "needs-evidence" }
agent = { command = ["codex-acp"], model = "gpt-5.5" }
`,
		"child.toml": `[metadata]
spec_version = "0.1.0"
name = "c"
[[step.fix]]
kind = "agent"
description = "Runs fix."
agent = { command = ["claude-agent-acp"], model = "haiku" }
brief = "brief.md"
` + shellStep,
	})
	f, err := loadWithRuns(t, dir, "parent.toml")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestParseSetFile(t *testing.T) {
	str := func(s string) *string { return &s }
	got, err := ParseSetFile([]byte(`{
		"*": ["env.TOKEN=star", "env.TOKEN=star-again,with a comma"],
		"code": ["model=opus,command=[\"my agent\"]", "env.URL=http://relay/u/a,b"],
		"@coder": ["llm=1"],
		"none": []
	}`))
	want := Sets{
		"*":      {Env: map[string]string{"TOKEN": "star-again,with a comma"}},
		"code":   {Model: str("opus"), Command: []string{"my agent"}, Env: map[string]string{"URL": "http://relay/u/a,b"}},
		"@coder": {LLM: new(1)},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v %v", got, err)
	}
	for text, want := range map[string]string{
		`{"code": ["env.SECRET-VALUE"]`:            "not JSON, at byte",
		`{"code": "env.A=SECRET-VALUE"}`:           "write it as a JSON object of a step to a list of its settings",
		`["env.A=SECRET-VALUE"]`:                   "write it as a JSON object",
		`{"code": ["env.A=x"]} SECRET-VALUE`:       "not JSON, at byte",
		`{"code": ["env.PATH=SECRET-VALUE"]}`:      "--set code env.PATH: PATH is reserved",
		`{"code": ["bogus=1,env.A=SECRET-VALUE"]}`: `"bogus" is not a key`,
		`{"": ["model=x"]}`:                        "name a step",
	} {
		_, err := ParseSetFile([]byte(text))
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "SECRET-VALUE") {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
}

func TestApplySets(t *testing.T) {
	f := setsFixture(t)
	sets := Sets{}
	for _, s := range []struct{ step, text string }{
		{"*", "model=default"},
		{"code", "command=codex-acp"},
		{"run/fix", "model=fable"},
		{"code", "model=gpt-5.5"},
	} {
		a, err := ParseSet(s.step, s.text)
		if err != nil {
			t.Fatal(err)
		}
		sets.Add(s.step, a)
	}
	if err := f.ApplySets(sets); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Agent{
		"code":   {Command: []string{"codex-acp"}, Model: "gpt-5.5"},
		"review": {Command: []string{"claude-agent-acp"}, Model: "default"},
	} {
		if got := *f.Step(name).Agent; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	run := f.Step("run")
	if got := *run.Child.Step("fix").Agent; got.Model != "fable" || got.Command[0] != "claude-agent-acp" {
		t.Errorf("run/fix: %+v", got)
	}
	if got := *run.WithOverrides(map[string]any{"label": "needs-evidence"}).Step("fix").Agent; got.Model != "fable" || got.Command[0] != "codex-acp" {
		t.Errorf("run/fix under the override: %+v", got)
	}
	if code := f.Step("code"); code.LimitKey() != "agent.codex-acp" {
		t.Errorf("code limit key %s", code.LimitKey())
	}
	var override []Agent
	for _, a := range f.Agents() {
		if a.Kind == "override" {
			override = append(override, a.Agent)
		}
	}
	if len(override) != 1 || override[0].Model != "fable" || override[0].Command[0] != "codex-acp" {
		t.Errorf("override agents %+v", override)
	}
}

func TestApplySetsIdleLimit(t *testing.T) {
	f := setsFixture(t)
	sets := Sets{}
	for _, s := range []struct{ step, text string }{
		{"*", "idle_limit=unlimited"},
		{"code", "idle_limit=10m"},
	} {
		a, err := ParseSet(s.step, s.text)
		if err != nil {
			t.Fatal(err)
		}
		sets.Add(s.step, a)
	}
	if got := f.Step("code").IdleWait(); got != bgtask.DefaultIdleLimit {
		t.Errorf("code waits %v before any --set", got)
	}
	if err := f.ApplySets(sets); err != nil {
		t.Fatal(err)
	}
	if got := f.Step("code").IdleWait(); got != 10*time.Minute {
		t.Errorf("code waits %v", got)
	}
	if got := f.Step("review").IdleWait(); got != 0 {
		t.Errorf("review waits %v, want unlimited", got)
	}
	if got := f.Step("run").WithOverrides(map[string]any{"label": "needs-evidence"}).Step("fix").IdleWait(); got != 0 {
		t.Errorf("run/fix under the override waits %v", got)
	}
}

func TestApplySetsErrors(t *testing.T) {
	for _, tt := range []struct {
		step string
		err  string
	}{
		{"nope", `--set nope: no step is named "nope"; the agent steps are code, review, run/fix`},
		{"s", "--set s: s is a shell step; only agent and agent-gate steps take --set"},
		{"run", "--set run: run is a looprail step; name its steps as run/<step>; only agent and agent-gate steps take --set"},
		{"run/s", "--set run/s: run/s is a shell step"},
	} {
		f := setsFixture(t)
		err := f.ApplySets(Sets{tt.step: {Model: new(string)}})
		if err == nil || !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: %v, want %q", tt.step, err, tt.err)
		}
		if f.Step("code").Agent.Model != "opus" {
			t.Errorf("%s: a failed --set changed the file", tt.step)
		}
	}
	f, err := parse(t, "[metadata]\nspec_version = \"0.1.0\"\nname = \"x\"\n"+shellStep)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ApplySets(Sets{AllSteps: {Model: new(string)}}); err == nil || !strings.Contains(err.Error(), "has no agent or agent-gate step") {
		t.Errorf("* on a file with no agent: %v", err)
	}
}
