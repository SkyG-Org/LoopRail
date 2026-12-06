package spec

import (
	"strings"
	"testing"
	"time"
)

const opTop = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n" + shellStep

func TestAFileWithoutAnOperatorHasNone(t *testing.T) {
	f, err := parse(t, opTop)
	if err != nil {
		t.Fatal(err)
	}
	if f.Operator != nil || f.OperatorEnabled() {
		t.Errorf("operator %+v, enabled %v; want none", f.Operator, f.OperatorEnabled())
	}
}

func TestOperatorDefaults(t *testing.T) {
	f, err := parse(t, opTop+watcher+"\n[operator]\nagent = { name = \"watcher\" }\n")
	if err != nil {
		t.Fatal(err)
	}
	o := f.Operator
	if !f.OperatorEnabled() {
		t.Error("an [operator] table without enabled is off")
	}
	if o.StuckWait() != 30*time.Minute || o.TurnSeconds() != 300 || o.TokensPerInvestigation() != 200000 {
		t.Errorf("defaults %v, %d, %d", o.StuckWait(), o.TurnSeconds(), o.TokensPerInvestigation())
	}
	if d, on := o.StatusWait(); d != 10*time.Minute || !on {
		t.Errorf("status wait %v, %v; want 10m, on", d, on)
	}
}

func TestOperatorStatusEvery(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  time.Duration
		on    bool
	}{
		{"5m", 5 * time.Minute, true},
		{"1h30m", 90 * time.Minute, true},
		{"off", 0, false},
	} {
		f, err := parse(t, versioned("1.1.2", shellStep+opStatus(tt.value)))
		if err != nil {
			t.Fatalf("%s: %v", tt.value, err)
		}
		if d, on := f.Operator.StatusWait(); d != tt.want || on != tt.on {
			t.Errorf("%s: status wait %v, %v; want %v, %v", tt.value, d, on, tt.want, tt.on)
		}
	}
}

func TestStatusEveryNeedsSpec112(t *testing.T) {
	if _, err := parse(t, versioned("1.1.1", shellStep+watcher+"\n[operator]\nagent = { name = \"watcher\" }\n")); err != nil {
		t.Errorf("1.1.1 without status_every: %v", err)
	}
	_, err := parse(t, versioned("1.1.1", shellStep+opStatus("5m")))
	if got := sinceErrors(err); len(got) != 1 || got[0].Field != "operator.status_every" {
		t.Errorf("1.1.1 with status_every: %v", err)
	}
}

func opStatus(value string) string {
	return watcher + "\n[operator]\nagent = { name = \"watcher\" }\nstatus_every = \"" + value + "\"\n"
}

func TestOperatorFields(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"op.md": "Look at testdata/ first.\n",
		"x.toml": opTop + `
[operator]
enabled = false
agent = { name = "watcher" }
brief = "op.md"
stuck_after = "1h30m"

[operator.budget]
max_turn_seconds = 60
max_tokens_per_investigation = 5000
` + watcher,
	})
	f, err := Load(dir + "/x.toml")
	if err != nil {
		t.Fatal(err)
	}
	o := f.Operator
	if f.OperatorEnabled() {
		t.Error("enabled = false leaves the operator on")
	}
	if o.BriefText != "Look at testdata/ first.\n" {
		t.Errorf("brief text %q", o.BriefText)
	}
	if o.StuckWait() != 90*time.Minute || o.TurnSeconds() != 60 || o.TokensPerInvestigation() != 5000 {
		t.Errorf("fields %v, %d, %d", o.StuckWait(), o.TurnSeconds(), o.TokensPerInvestigation())
	}
	if len(f.Briefs()) != 1 {
		t.Errorf("briefs %v; the operator's brief is part of the checkpoint", f.Briefs())
	}
}

func TestOperatorRules(t *testing.T) {
	for _, tt := range []struct {
		name, table, field, rule string
	}{
		{"no agent", "stuck_after = \"30m\"\n", "operator.agent", "operator-agent-required"},
		{"agent with no name", "agent = {}\n", "operator.agent.name", "agent-name-required"},
		{"an inline command", "agent = { command = [\"x\"], model = \"opus\" }\n", "operator.agent.command", "agent-field-removed"},
		{"an inline model", "agent = { command = [\"x\"], model = \"opus\" }\n", "operator.agent.model", "agent-field-removed"},
		{"no such named agent", "agent = { name = \"nobody\" }\n", "operator.agent.name", "agent-name-missing"},
		{"lifetime on the agent", "agent = { name = \"watcher\", lifetime = \"run\" }\n", "operator.agent.lifetime", "agent-lifetime-on-step"},
		{"an inline provider", "agent = { provider = \"claude\" }\n", "operator.agent.provider", "agent-field-removed"},
		{"missing brief", "agent = { name = \"watcher\" }\nbrief = \"nope.md\"\n", "operator.brief", "brief-read"},
		{"zero wait", "agent = { name = \"watcher\" }\nstuck_after = \"0s\"\n", "operator.stuck_after", "operator-stuck-after"},
		{"unlimited wait", "agent = { name = \"watcher\" }\nstuck_after = \"unlimited\"\n", "operator.stuck_after", "operator-stuck-after"},
		{"not a duration", "agent = { name = \"watcher\" }\nstuck_after = \"soon\"\n", "operator.stuck_after", "operator-stuck-after"},
		{"zero status", "agent = { name = \"watcher\" }\nstatus_every = \"0s\"\n", "operator.status_every", "operator-status-every"},
		{"status not a duration", "agent = { name = \"watcher\" }\nstatus_every = \"soon\"\n", "operator.status_every", "operator-status-every"},
		{"unlimited status", "agent = { name = \"watcher\" }\nstatus_every = \"unlimited\"\n", "operator.status_every", "operator-status-every"},
		{"status of the wrong type", "agent = { name = \"watcher\" }\nstatus_every = 10\n", "operator.status_every", "toml-type"},
		{"turn below 1", "agent = { name = \"watcher\" }\n[operator.budget]\nmax_turn_seconds = 0\n", "operator.budget.max_turn_seconds", "operator-budget-low"},
		{"tokens below 1", "agent = { name = \"watcher\" }\n[operator.budget]\nmax_tokens_per_investigation = -1\n", "operator.budget.max_tokens_per_investigation", "operator-budget-low"},
		{"a fraction", "agent = { name = \"watcher\" }\n[operator.budget]\nmax_turn_seconds = 1.5\n", "operator.budget.max_turn_seconds", "whole-number"},
		{"unknown field", "agent = { name = \"watcher\" }\ntiers = 2\n", "operator.tiers", "unknown-field"},
		{"unknown budget field", "agent = { name = \"watcher\" }\n[operator.budget]\nmax_notes = 2\n", "operator.budget.max_notes", "unknown-field"},
	} {
		_, err := parse(t, opTop+"\n[operator]\n"+tt.table+watcher)
		errs, ok := err.(Errors)
		if !ok || !hasError(errs, tt.field, tt.rule) {
			t.Errorf("%s: %v, want %s from %s", tt.name, err, tt.field, tt.rule)
		}
	}
}

const watcher = "\n[agents.watcher]\nlifetime = \"run\"\n\n[[agents.watcher.llm]]\nprovider = \"claude\"\n"

func TestANamedAgentTheOperatorNamesIsUsed(t *testing.T) {
	if _, err := parse(t, opTop+watcher+"\n[operator]\nagent = { name = \"watcher\" }\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := parse(t, opTop+watcher); err == nil || !strings.Contains(err.Error(), `no step names the agent "watcher"`) {
		t.Errorf("an agent nothing names: %v", err)
	}
}

func TestAChildLooprailWithAnOperatorLoads(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"parent.toml": opTop + "\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n",
		"child.toml":  "[metadata]\nspec_version = \"1.0.0\"\nname = \"child\"\n" + shellStep + watcher + "\n[operator]\nagent = { name = \"watcher\" }\n",
	})
	f, err := loadWithRuns(t, dir, "parent.toml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Operator != nil || f.Step("c").Child.Operator == nil {
		t.Errorf("parent operator %v, child operator %v", f.Operator, f.Step("c").Child.Operator)
	}
}

func TestSetCannotChangeTheOperatorsAgent(t *testing.T) {
	for _, text := range []string{"model=haiku", "command=codex-acp", "model=haiku,command=codex-acp", "idle_limit=10m", "env.TOKEN=x"} {
		_, err := ParseSet(OperatorSet, text)
		if err == nil || !strings.Contains(err.Error(), "--set @<agent>") {
			t.Errorf("%s: %v, want an error that names --set @<agent>", text, err)
		}
	}
	f, err := parse(t, opTop+watcher+"\n[operator]\nagent = { name = \"watcher\" }\n")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ApplySets(Sets{OperatorSet: AgentSet{Model: new("haiku")}}); err == nil || !strings.Contains(err.Error(), "--set @<agent>") {
		t.Errorf("a set of the operator: %v", err)
	}
	set, err := ParseSet(AgentPrefix+"watcher", "model=haiku")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ApplySets(Sets{AgentPrefix + "watcher": set}); err != nil {
		t.Fatalf("--set @watcher: %v", err)
	}
	if got := f.Operator.Agent.Name; got != "watcher" {
		t.Errorf("the operator's agent is %q", got)
	}
}
