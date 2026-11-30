package spec

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
)

const (
	agentsTop  = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.code]]\nkind = \"agent\"\ndescription = \"Codes.\"\nbrief = \"b.md\"\n"
	agentsUses = agentsTop + "agent = { name = \"coder\" }\n"
)

func agentsBox(lifetime, llm string) string {
	box := "\n[agents.coder]\n"
	if lifetime != "" {
		box += "lifetime = " + lifetime + "\n"
	}
	return box + llm
}

const claudeRow = "\n[[agents.coder.llm]]\nprovider = \"claude\"\n"

func loadAgents(t *testing.T, text string, files map[string]string) error {
	t.Helper()
	dir := t.TempDir()
	files["b.md"] = "Do it.\n"
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := Parse([]byte(text), Source{Path: filepath.Join(dir, "x.toml"), Dir: dir})
	if err == nil {
		err = f.LoadRuns(dir)
	}
	return err
}

func TestNamedAgentRules(t *testing.T) {
	for _, tt := range []struct {
		name, text string
		files      map[string]string
		rule       string
	}{
		{name: "named", text: agentsUses + agentsBox(`"step"`, claudeRow)},
		{name: "inline", text: agentsTop + "agent = { command = [\"claude-agent-acp\"] }\n", rule: "agent-field-removed"},
		{name: "inline provider", text: agentsTop + "agent = { provider = \"claude\", model = \"opus\" }\n", rule: "agent-field-removed"},
		{name: "no name", text: agentsTop + "agent = {}\n", rule: "agent-name-required"},
		{name: "config", text: agentsUses + agentsBox(`"run"`, "\n[[agents.coder.llm]]\nprovider = \"codex\"\nconfig = { effort = \"high\", ultrafast = true, budget = 3 }\n")},
		{name: "claude version", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"claude\"\nmodel = \"claude-opus-5-5\"\n")},
		{name: "claude short version", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"claude\"\nmodel = \"opus-5-5\"\n")},
		{name: "claude command version", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\ncommand = [\"claude-agent-acp\"]\nmodel = \"claude-sonnet-5-5\"\n")},
		{name: "claude unknown family", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"claude\"\nmodel = \"claude-foo-1-0\"\n"), rule: "llm-claude-family"},
		{name: "claude unknown family by command", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\ncommand = [\"/usr/bin/claude-agent-acp\"]\nmodel = \"foo-1-0\"\n"), rule: "llm-claude-family"},
		{name: "versioned id on another harness", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"codex\"\nmodel = \"claude-foo-1-0\"\n")},
		{name: "config with a table", text: agentsUses + agentsBox(`"run"`, "\n[[agents.coder.llm]]\nprovider = \"codex\"\nconfig = { effort = { level = \"high\" } }\n"), rule: "llm-config-value"},
		{name: "lifetime missing", text: agentsUses + agentsBox("", claudeRow), rule: "agents-lifetime-required"},
		{name: "lifetime empty", text: agentsUses + agentsBox(`""`, claudeRow), rule: "agents-lifetime-required"},
		{name: "lifetime other", text: agentsUses + agentsBox(`"forever"`, claudeRow), rule: "agents-lifetime-required"},
		{name: "llm missing", text: agentsUses + agentsBox(`"step"`, ""), rule: "agents-llm-empty"},
		{name: "llm empty", text: agentsUses + agentsBox(`"step"`, "llm = []\n"), rule: "agents-llm-empty"},
		{name: "model with name", text: agentsTop + "agent = { name = \"coder\", model = \"opus\" }\n" + agentsBox(`"step"`, claudeRow), rule: "agent-field-removed"},
		{name: "lifetime on step", text: agentsTop + "agent = { name = \"coder\", lifetime = \"step\" }\n" + agentsBox(`"step"`, claudeRow), rule: "agent-lifetime-on-step"},
		{name: "unknown name", text: agentsUses, rule: "agent-name-missing"},
		{name: "unused", text: agentsTop + "agent = { name = \"other\" }\n" + agentsBox(`"step"`, claudeRow) + "\n[agents.other]\nlifetime = \"step\"\n\n[[agents.other.llm]]\nprovider = \"claude\"\n", rule: "agents-unused"},
		{name: "removed provider", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"ollama\"\nmodel = \"gemma4\"\n"), rule: "llm-provider-removed"},
		{name: "every removed provider", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"ollama\"\n\n[[agents.coder.llm]]\nprovider = \"openai\"\n\n[[agents.coder.llm]]\nprovider = \"openrouter\"\n\n[[agents.coder.llm]]\nprovider = \"openai-compatible\"\n\n[[agents.coder.llm]]\nprovider = \"commandcode\"\n\n[[agents.coder.llm]]\nprovider = \"goinfer\"\nmodel = \"models/q.gguf\"\n"), rule: "llm-provider-removed"},
		{name: "removed provider with a harness of its name", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"ollama\"\n") + "\n[harnesses.ollama]\ncommand = [\"ollama-acp\"]\n"},
		{name: "removed provider as a label", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"openai\"\ncommand = [\"my-acp\"]\n")},
		{name: "gguf model", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"pi\"\nmodel = \"models/q.gguf\"\n")},
		{name: "endpoint", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"claude\"\nendpoint = \"https://api.anthropic.com\"\n"), rule: "llm-field-removed"},
		{name: "auth_env", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"pi\"\nauth_env = \"KEY\"\n"), rule: "llm-field-removed"},
		{name: "endpoint on an extra harness", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"ollama\"\nendpoint = \"http://h/v1\"\n") + "\n[harnesses.ollama]\ncommand = [\"ollama-acp\"]\n", rule: "llm-field-removed"},
		{name: "unknown provider", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"acme\"\n"), rule: "llm-provider"},
		{name: "unknown provider with command", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"acme\"\ncommand = [\"acme-acp\"]\n")},
		{name: "extra harness provider", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"amp\"\n") + "\n[harnesses.amp]\ncommand = [\"amp-acp\"]\n"},
		{name: "child names the parent's agent", text: "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n" + agentsBox(`"item"`, claudeRow), files: map[string]string{"c.toml": strings.Replace(agentsUses, `name = "x"`, `name = "c"`, 1)}},
		{name: "child defines it the same", text: "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n" + agentsBox(`"item"`, claudeRow), files: map[string]string{"c.toml": strings.Replace(agentsUses, `name = "x"`, `name = "c"`, 1) + agentsBox(`"item"`, claudeRow)}},
		{name: "override with a name", text: "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n\n[[step.c.override]]\nmatch = { hard = true }\nagent = { name = \"coder\" }\n" + agentsBox(`"item"`, claudeRow), files: map[string]string{"c.toml": strings.Replace(agentsUses, `name = "x"`, `name = "c"`, 1)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.files == nil {
				tt.files = map[string]string{}
			}
			err := loadAgents(t, tt.text, tt.files)
			if tt.rule == "" {
				if err != nil {
					t.Fatalf("should load, but: %v", err)
				}
				return
			}
			errs, ok := err.(Errors)
			if !ok {
				t.Fatalf("should fail with %s, but: %v", tt.rule, err)
			}
			for _, e := range errs {
				if e.Rule != tt.rule {
					t.Errorf("breaks %s, want only %s: %v", e.Rule, tt.rule, errs)
				}
			}
		})
	}
}

func TestParseAgentSet(t *testing.T) {
	a, err := ParseSet("@coder", "model=opus,provider=claude,config.effort=high,llm=1,command=claude-agent-acp")
	if err != nil || *a.Model != "opus" || *a.Provider != "claude" || a.Config["effort"] != "high" || *a.LLM != 1 || a.Command[0] != "claude-agent-acp" {
		t.Fatalf("got %+v, %v", a, err)
	}
	for text, want := range map[string]string{
		"llm=x":           "give the index of an llm row",
		"idle_limit=10m":  `"idle_limit" is not a key of a named agent`,
		"config.=x":       "name the option",
		"model=a,model=b": "model is given twice",
	} {
		if _, err := ParseSet("@coder", text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
	if _, err := ParseSet("code", "llm=1"); err == nil {
		t.Error("a step's --set took llm")
	}
}

func TestACPProvidersAreTheRecipes(t *testing.T) {
	var want []string
	for _, r := range harness.Recipes() {
		want = append(want, r.Provider)
	}
	if len(want) == 0 || !slices.Equal(ACPProviders, want) {
		t.Errorf("ACPProviders %v, recipes %v", ACPProviders, want)
	}
}

// The words of a removal are contract: LRP-0031 gives each.
func TestRemovedAgentsAndProvidersFailInTheLRPsWords(t *testing.T) {
	const (
		agentGone = "%s is no longer a field; spec 1.0.0 removed inline agents (LRP-0031); name a named agent, as the migration guide to 1.0.0 says"
		llmGone   = "%s is no longer a field; spec 1.0.0 runs ACP harnesses only (LRP-0031), and a harness takes none"
	)
	override := "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\nfor_each = \"{{ steps.p.outputs.items }}\"\nneeds = [\"p\"]\n\n[[step.c.override]]\nmatch = { hard = true }\nagent = { model = \"opus\" }\n\n[[step.p]]\nkind = \"shell\"\ndescription = \"Plans.\"\nrun = [\"true\"]\n\n[step.p.outputs]\nitems = { description = \"Items.\", schema = { type = \"array\" } }\n"
	for _, tt := range []struct {
		name, text string
		files      map[string]string
		want       string
	}{
		{"step provider", agentsTop + "agent = { provider = \"claude\" }\n", nil, "step.code.agent.provider: " + fmt.Sprintf(agentGone, "provider")},
		{"step command", agentsTop + "agent = { command = [\"claude-agent-acp\"] }\n", nil, "step.code.agent.command: " + fmt.Sprintf(agentGone, "command")},
		{"step model", agentsTop + "agent = { model = \"opus\" }\n", nil, "step.code.agent.model: " + fmt.Sprintf(agentGone, "model")},
		{"override model", override, map[string]string{"c.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"c\"\n" + metaStep}, "step.c.override[0].agent.model: " + fmt.Sprintf(agentGone, "model")},
		{"operator command", "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n" + metaStep + "\n[operator]\nagent = { command = [\"x\"] }\n", nil, "operator.agent.command: " + fmt.Sprintf(agentGone, "command")},
		{"no name", agentsTop + "agent = {}\n", nil, `step.code.agent.name: is required; an agent is { name = "<agent>" }`},
		{"no operator agent", "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n" + metaStep + "\n[operator]\n", nil, `operator.agent: is required; the operator runs on a named agent, { name = "<agent>" }`},
		{"removed provider", agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"ollama\"\n"), nil, `agents.coder.llm[0].provider: "ollama" is no longer a provider; spec 1.0.0 runs ACP harnesses only (LRP-0031); use pi or goose, a [harnesses.<name>] of the file, or set command`},
		{"endpoint", agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"pi\"\nendpoint = \"http://h/v1\"\n"), nil, "agents.coder.llm[0].endpoint: " + fmt.Sprintf(llmGone, "endpoint")},
		{"auth_env", agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"pi\"\nauth_env = \"KEY\"\n"), nil, "agents.coder.llm[0].auth_env: " + fmt.Sprintf(llmGone, "auth_env")},
		{"unknown provider", agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"acme\"\n"), nil, `agents.coder.llm[0].provider: "acme" is not a provider; use one of claude, codex, grok, goose, pi, a [harnesses.<name>] of the file, or set command`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.files == nil {
				tt.files = map[string]string{}
			}
			err := loadAgents(t, tt.text, tt.files)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got %v, want it to hold %q", err, tt.want)
			}
		})
	}
}
