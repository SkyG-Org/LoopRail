package spec

import (
	"strings"
	"testing"
	"time"
)

const opTop = "[metadata]\nspec_version = \"0.1.2\"\nname = \"x\"\n" + shellStep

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
	f, err := parse(t, opTop+"\n[operator]\nagent = { provider = \"claude\" }\n")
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
	if len(o.Agent.Command) == 0 {
		t.Error("an inline agent by provider gets no command, as a step's does")
	}
}

func TestOperatorFields(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"op.md": "Look at testdata/ first.\n",
		"x.toml": opTop + `
[operator]
enabled = false
agent = { command = ["claude-agent-acp"], model = "sonnet" }
brief = "op.md"
stuck_after = "1h30m"

[operator.budget]
max_turn_seconds = 60
max_tokens_per_investigation = 5000
`,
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
		{"agent with neither", "agent = { model = \"opus\" }\n", "operator.agent", "agent-name-or-command"},
		{"agent both", "agent = { name = \"a\", command = [\"x\"] }\n", "operator.agent", "agent-name-or-command"},
		{"no such named agent", "agent = { name = \"watcher\" }\n", "operator.agent.name", "agent-name-missing"},
		{"lifetime on the agent", "agent = { command = [\"x\"], lifetime = \"run\" }\n", "operator.agent.lifetime", "agent-lifetime-on-step"},
		{"unknown provider", "agent = { provider = \"acme\" }\n", "operator.agent.provider", "agent-provider"},
		{"missing brief", "agent = { command = [\"x\"] }\nbrief = \"nope.md\"\n", "operator.brief", "brief-read"},
		{"zero wait", "agent = { command = [\"x\"] }\nstuck_after = \"0s\"\n", "operator.stuck_after", "operator-stuck-after"},
		{"unlimited wait", "agent = { command = [\"x\"] }\nstuck_after = \"unlimited\"\n", "operator.stuck_after", "operator-stuck-after"},
		{"not a duration", "agent = { command = [\"x\"] }\nstuck_after = \"soon\"\n", "operator.stuck_after", "operator-stuck-after"},
		{"turn below 1", "agent = { command = [\"x\"] }\n[operator.budget]\nmax_turn_seconds = 0\n", "operator.budget.max_turn_seconds", "operator-budget-low"},
		{"tokens below 1", "agent = { command = [\"x\"] }\n[operator.budget]\nmax_tokens_per_investigation = -1\n", "operator.budget.max_tokens_per_investigation", "operator-budget-low"},
		{"a fraction", "agent = { command = [\"x\"] }\n[operator.budget]\nmax_turn_seconds = 1.5\n", "operator.budget.max_turn_seconds", "whole-number"},
		{"unknown field", "agent = { command = [\"x\"] }\ntiers = 2\n", "operator.tiers", "unknown-field"},
		{"unknown budget field", "agent = { command = [\"x\"] }\n[operator.budget]\nmax_notes = 2\n", "operator.budget.max_notes", "unknown-field"},
	} {
		_, err := parse(t, opTop+"\n[operator]\n"+tt.table)
		errs, ok := err.(Errors)
		if !ok || !hasError(errs, tt.field, tt.rule) {
			t.Errorf("%s: %v, want %s from %s", tt.name, err, tt.field, tt.rule)
		}
	}
}

func TestOperatorNeedsSpec030(t *testing.T) {
	text := strings.Replace(opTop, "0.1.2", "0.1.1", 1) + "\n[operator]\nagent = { command = [\"x\"] }\n\n[operator.budget]\nmax_turn_seconds = 5\n"
	_, err := parse(t, text)
	errs, _ := err.(Errors)
	for _, field := range []string{"operator", "operator.agent", "operator.budget", "operator.budget.max_turn_seconds"} {
		if !hasError(errs, field, "spec-since") {
			t.Errorf("%s: no spec-since in %v", field, err)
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
		"child.toml":  "[metadata]\nspec_version = \"0.1.2\"\nname = \"child\"\n" + shellStep + watcher + "\n[operator]\nagent = { name = \"watcher\" }\n",
	})
	f, err := loadWithRuns(t, dir, "parent.toml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Operator != nil || f.Step("c").Child.Operator == nil {
		t.Errorf("parent operator %v, child operator %v", f.Operator, f.Step("c").Child.Operator)
	}
}

func TestSetReachesTheOperatorsAgent(t *testing.T) {
	str := func(s string) *string { return &s }
	inline := opTop + "\n[operator]\nagent = { command = [\"claude-agent-acp\"], model = \"sonnet\" }\n"
	f, err := parse(t, inline)
	if err != nil {
		t.Fatal(err)
	}
	set, err := ParseSet(OperatorSet, "model=haiku,command=codex-acp")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.ApplySets(Sets{OperatorSet: set}); err != nil {
		t.Fatal(err)
	}
	if a := f.Operator.Agent; a.Model != "haiku" || len(a.Command) != 1 || a.Command[0] != "codex-acp" || f.Operator.Set == nil {
		t.Errorf("agent %+v, set %v", a, f.Operator.Set)
	}
	if err := f.ApplySets(Sets{AllSteps: {Model: str("opus")}}); err == nil {
		t.Error("'*' on a file with no agent step passes")
	}
	if f.Operator.Agent.Model != "haiku" {
		t.Error("'*' reaches the operator")
	}

	for _, tt := range []struct{ name, text, set, want string }{
		{"no operator", opTop, "model=opus", "the looprail has no [operator] table"},
		{"named agent", opTop + watcher + "\n[operator]\nagent = { name = \"watcher\" }\n", "model=opus", "set them with --set @watcher"},
	} {
		f, err := parse(t, tt.text)
		if err != nil {
			t.Fatal(err)
		}
		set, err := ParseSet(OperatorSet, tt.set)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.ApplySets(Sets{OperatorSet: set}); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
	for _, text := range []string{"idle_limit=10m", "env.TOKEN=x"} {
		if _, err := ParseSet(OperatorSet, text); err == nil || !strings.Contains(err.Error(), "takes model and command") {
			t.Errorf("%s: %v", text, err)
		}
	}
}
