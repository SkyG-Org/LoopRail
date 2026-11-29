package spec

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// deprecate replaces the table with entries for the test.
func deprecate(t *testing.T, entries map[string]Deprecated) {
	t.Helper()
	table := DeprecatedTable
	t.Cleanup(func() { DeprecatedTable = table })
	DeprecatedTable = entries
}

func TestDeprecationsListWhatAFileSets(t *testing.T) {
	deprecate(t, map[string]Deprecated{
		"step.when":          {Version: "0.1.0", LRP: 7, Use: "needs"},
		"agent.model":        {Version: "0.1.0", LRP: 8},
		KindPlace(KindShell): {Version: "0.1.0", LRP: 9, Use: "the kind agent"},
		"step.cwd":           {Version: "0.1.0", LRP: 7},
	})
	f, err := parse(t, versioned("0.1.0", metaStep+"when = \"{{ true }}\"\n"+
		"\n[[step.b]]\nkind = \"agent\"\ndescription = \"Runs b.\"\nbrief = \"briefs/intake.md\"\nagent = { command = [\"x\"], model = \"m\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range f.Deprecations() {
		got = append(got, d.String())
	}
	want := []string{
		"step.a.when is deprecated since 0.1.0 (LRP-0007); use needs",
		"step.b.agent.model is deprecated since 0.1.0 (LRP-0008)",
		"step.a.kind is deprecated since 0.1.0 (LRP-0009); use the kind agent",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEveryDeprecationIsAPlace(t *testing.T) {
	places := map[string]bool{}
	for _, p := range Places() {
		places[p] = true
	}
	for _, k := range Kinds {
		places[KindPlace(k)] = true
	}
	for p := range DeprecatedTable {
		if !places[p] {
			t.Errorf("DeprecatedTable names %s, which is no place of the format", p)
		}
	}
}

const inlineStep = "\n[[step.b]]\nkind = \"agent\"\ndescription = \"Runs b.\"\nbrief = \"briefs/intake.md\"\n"

func deprecationLines(t *testing.T, text string) []string {
	t.Helper()
	f, err := parse(t, text)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Deprecations() {
		out = append(out, d.String())
	}
	return out
}

func TestInlineAgentFieldsAreDeprecatedInEachPlace(t *testing.T) {
	const use = "a row of the named agent's llm"
	const useModel = "`model` on a row of the named agent's llm"
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"step", versioned("0.3.0", metaStep+inlineStep+"agent = { provider = \"claude\", model = \"opus\" }\n"), []string{
			"step.b.agent.provider is deprecated since 0.9.0 (LRP-0030); use " + use,
			"step.b.agent.model is deprecated since 0.9.0 (LRP-0030); use " + useModel,
		}},
		{"step command", versioned("0.3.0", metaStep+inlineStep+"agent = { command = [\"x\"] }\n"), []string{
			"step.b.agent.command is deprecated since 0.9.0 (LRP-0030); use " + use,
		}},
		{"override", versioned("0.3.0", metaStep+"\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs c.\"\nlooprail = \"w.toml\"\n\n[[step.c.override]]\nmatch = { a = \"b\" }\nagent = { provider = \"claude\" }\n"), []string{
			"step.c.override.agent.provider is deprecated since 0.9.0 (LRP-0030); use " + use,
		}},
		{"operator", versioned("0.3.0", metaStep+"\n[operator]\nagent = { command = [\"x\"], model = \"m\" }\n"), []string{
			"operator.agent.command is deprecated since 0.9.0 (LRP-0030); use " + use,
			"operator.agent.model is deprecated since 0.9.0 (LRP-0030); use " + useModel,
		}},
		{"named agent", versioned("0.3.0", metaStep+"\n[agents.x]\nlifetime = \"step\"\n\n[[agents.x.llm]]\nprovider = \"claude\"\nmodel = \"opus\"\n"+inlineStep+"agent = { name = \"x\" }\n"), nil},
	} {
		if got := deprecationLines(t, tt.body); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestNonACPLLMRowsAreDeprecated(t *testing.T) {
	const acp = "an ACP harness: pi or goose, or a [harnesses.<name>] table"
	row := func(rows ...string) string {
		return versioned("0.3.0", metaStep+inlineStep+"agent = { name = \"local\" }\n\n[agents.local]\nlifetime = \"step\"\n"+strings.Join(rows, ""))
	}
	llm := func(lines ...string) string { return "\n[[agents.local.llm]]\n" + strings.Join(lines, "\n") + "\n" }
	provider := func(i int, p string) string {
		return fmt.Sprintf("agents.local.llm[%d].provider %q is deprecated since 0.10.0 (LRP-0035); use %s", i, p, acp)
	}
	for _, p := range []string{"ollama", "openai", "openrouter", "openai-compatible", "commandcode", "goinfer"} {
		lines := []string{"provider = \"" + p + "\"", "model = \"m\""}
		if p == "openai-compatible" {
			lines = append(lines, "endpoint = \"http://127.0.0.1:1/v1\"")
		}
		want := []string{provider(0, p)}
		if p == "openai-compatible" {
			want = append(want, "agents.local.llm[0].endpoint is deprecated since 0.10.0 (LRP-0035); use an ACP harness, which takes no endpoint")
		}
		if got := deprecationLines(t, row(llm(lines...))); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", p, got, want)
		}
	}
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"endpoint and auth_env", row(llm("provider = \"ollama\"", "endpoint = \"http://127.0.0.1:1/v1\"", "auth_env = \"KEY\"")), []string{
			provider(0, "ollama"),
			"agents.local.llm[0].endpoint is deprecated since 0.10.0 (LRP-0035); use an ACP harness, which takes no endpoint",
			"agents.local.llm[0].auth_env is deprecated since 0.10.0 (LRP-0035); use an ACP harness, which takes no auth_env",
		}},
		{"gguf", row(llm("provider = \"goinfer\"", "model = \"models/q.GGUF\"")), []string{
			provider(0, "goinfer"),
			"agents.local.llm[0].model is deprecated since 0.10.0 (LRP-0035); use the model as the ACP harness names it",
		}},
		{"each row on its own", row(llm("provider = \"claude\""), llm("provider = \"ollama\"")), []string{provider(1, "ollama")}},
		{"acp harnesses", row(llm("provider = \"claude\"", "model = \"opus\""), llm("provider = \"pi\"", "model = \"ollama/gemma4\""), llm("provider = \"goose\"")), nil},
		{"a command row", row(llm("provider = \"ollama\"", "command = [\"x\"]", "model = \"m.gguf\"")), nil},
		{"a harness of the file", versioned("0.3.0", metaStep+inlineStep+"agent = { name = \"local\" }\n\n[harnesses.ollama]\ncommand = [\"x\"]\n\n[agents.local]\nlifetime = \"step\"\n"+llm("provider = \"ollama\"")), nil},
	} {
		if got := deprecationLines(t, tt.body); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
