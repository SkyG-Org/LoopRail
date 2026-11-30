package spec

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
)

func TestParseSet(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, tt := range []struct {
		step, text string
		want       AgentSet
		err        string
	}{
		{step: "code", text: "idle_limit=10m", want: AgentSet{IdleLimit: str("10m")}},
		{step: "*", text: "idle_limit=unlimited", want: AgentSet{IdleLimit: str("unlimited")}},
		{step: "code", text: "env.TOKEN=a,b", want: AgentSet{Env: map[string]string{"TOKEN": "a,b"}}},
		{step: "@coder", text: "model=opus", want: AgentSet{Model: str("opus")}},
		{step: "@coder", text: "command=codex-acp,model=gpt-5.5,llm=1", want: AgentSet{Command: []string{"codex-acp"}, Model: str("gpt-5.5"), LLM: new(1)}},
		{step: "@coder", text: `command=["my agent", "a,b"],model=opus`, want: AgentSet{Model: str("opus"), Command: []string{"my agent", "a,b"}}},
		{step: "@coder", text: "command=[]", err: "command is empty"},
		{step: "@coder", text: "model=a,model=b", err: "model is given twice"},
		{step: "", text: "model=opus", err: "name a step"},
		{step: "code", text: "opus", err: "write it as idle_limit=<limit> or env.<NAME>=<value>"},
		{step: "code", text: "temperature=1", err: `"temperature" is not a key; use idle_limit or env.<NAME>`},
		{step: "code", text: "model=opus", err: "a step has no model: the named agent it uses holds it; set it with --set @<agent>"},
		{step: "*", text: "model=opus", err: "--set @<agent>"},
		{step: "code", text: "command=codex-acp", err: "a step has no command: the named agent it uses holds it; set it with --set @<agent>"},
		{step: "code", text: "idle_limit=10m,model=opus", err: "--set @<agent>"},
		{step: OperatorSet, text: "model=opus", err: "the operator runs on a named agent; set its model, provider or command with --set @<agent>"},
		{step: OperatorSet, text: "command=codex-acp", err: "--set @<agent>"},
		{step: OperatorSet, text: "idle_limit=10m", err: "--set @<agent>"},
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
spec_version = "1.0.0"
name = "p"
[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "reviewer" }
brief = "brief.md"
accept = "ok"
` + shellStep + `
[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = "child.toml"
[[step.run.override]]
match = { label = "needs-evidence" }
agent = { name = "fast" }

[agents.coder]
lifetime = "run"
[[agents.coder.llm]]
provider = "claude"
model = "opus"

[agents.reviewer]
lifetime = "step"
[[agents.reviewer.llm]]
provider = "claude"
model = "sonnet"

[agents.fast]
lifetime = "step"
[[agents.fast.llm]]
provider = "codex"
model = "gpt-5.5"
`,
		"child.toml": `[metadata]
spec_version = "1.0.0"
name = "c"
[[step.fix]]
kind = "agent"
description = "Runs fix."
agent = { name = "fixer" }
brief = "brief.md"
` + shellStep + `
[agents.fixer]
lifetime = "step"
[[agents.fixer.llm]]
provider = "claude"
model = "haiku"
`,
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
		"code": ["idle_limit=10m", "env.URL=http://relay/u/a,b"],
		"@coder": ["llm=1", "model=opus,command=[\"my agent\"]"],
		"none": []
	}`))
	want := Sets{
		"*":      {Env: map[string]string{"TOKEN": "star-again,with a comma"}},
		"code":   {IdleLimit: str("10m"), Env: map[string]string{"URL": "http://relay/u/a,b"}},
		"@coder": {LLM: new(1), Model: str("opus"), Command: []string{"my agent"}},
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
		`{"": ["idle_limit=1h"]}`:                  "name a step",
		`{"code": ["model=x"]}`:                    "--set @<agent>",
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
		{"*", "idle_limit=5m"},
		{"code", "idle_limit=10m"},
		{"run/fix", "env.A=1"},
		{"@coder", "command=codex-acp,model=gpt-5.5"},
		{"@fixer", "model=fable"},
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
	if got, want := f.Step("code").IdleWait(), 10*time.Minute; got != want {
		t.Errorf("code waits %v, want %v", got, want)
	}
	if got, want := f.Step("review").IdleWait(), 5*time.Minute; got != want {
		t.Errorf("review waits %v, want %v", got, want)
	}
	run := f.Step("run")
	if got := run.Child.Step("fix").Env["A"]; got != "1" {
		t.Errorf("run/fix env A = %q", got)
	}
	coder := f.NamedAgent("coder")
	if row := coder.Row(0); row.Model != "gpt-5.5" || !slices.Equal(row.Command, []string{"codex-acp"}) {
		t.Errorf("the coder's row %+v", row)
	}
	if got := f.AgentLimitKey(coder); got != "agent.codex-acp" {
		t.Errorf("the coder's limit key %s", got)
	}
	if row := run.Child.NamedAgent("fixer").Row(0); row.Model != "fable" || row.Command != nil {
		t.Errorf("the fixer's row %+v", row)
	}
	over := run.WithOverrides(map[string]any{"label": "needs-evidence"}).Step("fix")
	if over.Agent.Name != "fast" || over.Env["A"] != "1" {
		t.Errorf("run/fix under the override: agent %+v, env %v", over.Agent, over.Env)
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
		err := f.ApplySets(Sets{tt.step: {IdleLimit: new("1m")}})
		if err == nil || !strings.Contains(err.Error(), tt.err) {
			t.Errorf("%s: %v, want %q", tt.step, err, tt.err)
		}
		if f.Step("code").IdleLimit != "" {
			t.Errorf("%s: a failed --set changed the file", tt.step)
		}
	}
	f, err := parse(t, "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n"+shellStep)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ApplySets(Sets{AllSteps: {IdleLimit: new("1m")}}); err == nil || !strings.Contains(err.Error(), "has no agent or agent-gate step") {
		t.Errorf("* on a file with no agent: %v", err)
	}
}

func TestApplySetsRefusesAModelAndACommandOnAStep(t *testing.T) {
	for _, set := range []Sets{
		{"code": {Model: new("opus")}},
		{"*": {Command: []string{"codex-acp"}}},
		{OperatorSet: {Model: new("opus")}},
	} {
		f := setsFixture(t)
		if err := f.ApplySets(set); err == nil || !strings.Contains(err.Error(), "--set @<agent>") {
			t.Errorf("%v: %v, want an error that names --set @<agent>", set, err)
		}
	}
}
