package spec

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
)

const (
	agentsTop  = "[metadata]\nspec_version = \"0.1.0\"\nname = \"x\"\n\n[[step.code]]\nkind = \"agent\"\ndescription = \"Codes.\"\nbrief = \"b.md\"\n"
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
		{name: "inline", text: agentsTop + "agent = { command = [\"claude-agent-acp\"] }\n"},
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
		{name: "model with name", text: agentsTop + "agent = { name = \"coder\", model = \"opus\" }\n" + agentsBox(`"step"`, claudeRow), rule: "agent-model-with-name"},
		{name: "lifetime on step", text: agentsTop + "agent = { name = \"coder\", lifetime = \"step\" }\n" + agentsBox(`"step"`, claudeRow), rule: "agent-lifetime-on-step"},
		{name: "unknown name", text: agentsUses, rule: "agent-name-missing"},
		{name: "unused", text: agentsTop + "agent = { command = [\"a\"] }\n" + agentsBox(`"step"`, claudeRow), rule: "agents-unused"},
		{name: "endpoint on openai-compatible", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"openai-compatible\"\nendpoint = \"http://127.0.0.1:8000/v1\"\nauth_env = \"VLLM_KEY\"\n")},
		{name: "endpoint on an extra harness", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"ollama\"\nendpoint = \"http://h/v1\"\n") + "\n[harnesses.ollama]\ncommand = [\"ollama-acp\"]\n", rule: "llm-endpoint"},
		{name: "unknown provider with command", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"acme\"\ncommand = [\"acme-acp\"]\n")},
		{name: "extra harness provider", text: agentsUses + agentsBox(`"step"`, "\n[[agents.coder.llm]]\nprovider = \"amp\"\n") + "\n[harnesses.amp]\ncommand = [\"amp-acp\"]\n"},
		{name: "child names the parent's agent", text: "[metadata]\nspec_version = \"0.1.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n" + agentsBox(`"item"`, claudeRow), files: map[string]string{"c.toml": strings.Replace(agentsUses, `name = "x"`, `name = "c"`, 1)}},
		{name: "child defines it the same", text: "[metadata]\nspec_version = \"0.1.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n" + agentsBox(`"item"`, claudeRow), files: map[string]string{"c.toml": strings.Replace(agentsUses, `name = "x"`, `name = "c"`, 1) + agentsBox(`"item"`, claudeRow)}},
		{name: "override with a name", text: "[metadata]\nspec_version = \"0.1.0\"\nname = \"x\"\n\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"c.toml\"\n\n[[step.c.override]]\nmatch = { hard = true }\nagent = { name = \"coder\" }\n" + agentsBox(`"item"`, claudeRow), files: map[string]string{"c.toml": strings.Replace(agentsTop, `name = "x"`, `name = "c"`, 1) + "agent = { command = [\"a\"] }\n"}},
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
