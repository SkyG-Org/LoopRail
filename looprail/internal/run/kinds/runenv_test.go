package kinds

import (
	"strings"
	"testing"
)

func TestAllowedModel(t *testing.T) {
	if got, err := AllowedModel("any"); err != nil || got != "any" {
		t.Fatalf("unset: %q, %v", got, err)
	}
	t.Setenv(ModelsEnv, "opus, sonnet")
	for _, c := range []struct{ in, want, err string }{
		{"", "opus", ""},
		{"sonnet", "sonnet", ""},
		{"gpt", "", `may not use the model "gpt", only opus, sonnet`},
	} {
		got, err := AllowedModel(c.in)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: error %v, want %q", c.in, err, c.err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q: %q, %v, want %q", c.in, got, err, c.want)
		}
	}
	t.Setenv(ModelsEnv, " , ")
	if _, err := AllowedModel(""); err == nil {
		t.Fatal("an empty list allowed a model")
	}
}

func TestMCPServersFromEnv(t *testing.T) {
	t.Setenv(MCPServersEnv, "")
	if got, err := MCPServersFromEnv(); err != nil || got != nil {
		t.Fatalf("unset: %v, %v", got, err)
	}
	t.Setenv("WF_TEST_TOKEN", "secret")
	t.Setenv(MCPServersEnv, `[{"name":"tools","command":"/bin/mcp-tools","args":["tools"],"env":["WF_TEST_TOKEN","WF_TEST_MISSING"]}]`)
	got, err := MCPServersFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "tools" || got[0].Command != "/bin/mcp-tools" || len(got[0].Env) != 1 || got[0].Env["WF_TEST_TOKEN"] != "secret" {
		t.Fatalf("got %+v", got)
	}
	t.Setenv(MCPServersEnv, `[{"name":"tools"}]`)
	if _, err := MCPServersFromEnv(); err == nil {
		t.Fatal("a server without a command was taken")
	}
	t.Setenv(MCPServersEnv, `{`)
	if _, err := MCPServersFromEnv(); err == nil {
		t.Fatal("bad JSON was taken")
	}
}
