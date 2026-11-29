package spec

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLLMLabelNamesTheModelAndNothingSecret(t *testing.T) {
	for _, c := range []struct {
		row  LLM
		want string
	}{
		{LLM{Provider: "claude", Model: "opus-5-5"}, "claude opus-5-5"},
		{LLM{Provider: "claude"}, "claude (default model)"},
		{LLM{Command: []string{"my-agent", "--key=secret"}, Model: "m"}, "my-agent m"},
		{LLM{Provider: "openai-compatible", Model: "llama", Endpoint: "http://x", AuthEnv: "KEY"}, "openai-compatible llama"},
		{LLM{Model: "bare"}, "bare"},
	} {
		if got := c.row.Label(); got != c.want {
			t.Errorf("%+v is %q, want %q", c.row, got, c.want)
		}
	}
}

func pinnable(t *testing.T) *File {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Do it.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Parse([]byte(`
[metadata]
spec_version = "0.1.0"
name = "pin"

[agents.coder]
lifetime = "run"

[[agents.coder.llm]]
provider = "claude"
model = "opus"

[[agents.coder.llm]]
provider = "codex"
model = "gpt-5"

[[step.code]]
kind = "agent"
description = "Codes."
brief = "brief.md"
agent = { name = "coder" }
`), Source{Path: "pin.toml", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPinAgentPinsAndUnpinsAndKeepsTheRestOfASet(t *testing.T) {
	f := pinnable(t)
	if got := f.AgentChoices(); len(got) != 1 || got[0].Name != "coder" || got[0].Pinned != nil || !slices.Equal(got[0].Models, []string{"claude opus", "codex gpt-5"}) {
		t.Fatalf("choices %+v", got)
	}
	one := 1
	if err := f.PinAgent("coder", &one); err != nil {
		t.Fatal(err)
	}
	if got := f.AgentChoices()[0].Pinned; got == nil || *got != 1 {
		t.Errorf("pinned %v", got)
	}
	if rows := f.NamedAgent("coder").Rows(); !slices.Equal(rows, []int{1}) {
		t.Errorf("rows %v", rows)
	}
	cfg := map[string]string{"effort": "high"}
	f.NamedAgent("coder").Set.Config = cfg
	if err := f.PinAgent("coder", nil); err != nil {
		t.Fatal(err)
	}
	if set := f.NamedAgent("coder").Set; set == nil || set.Config["effort"] != "high" || set.LLM != nil {
		t.Errorf("Failover dropped what --set kept: %+v", set)
	}
	if err := f.PinAgent("coder", &one); err != nil {
		t.Fatal(err)
	}
	if err := f.PinAgent("nobody", &one); err == nil {
		t.Error("an agent that is none was pinned")
	}
	two := 2
	if err := f.PinAgent("coder", &two); err == nil {
		t.Error("a row the agent does not have was pinned")
	}
}
