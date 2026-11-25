package harness

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCodexEnvPutsTheServersInCodexConfig(t *testing.T) {
	servers := []MCPServer{{Name: "ask", Command: "/bin/ask", Args: []string{"-v"}, Env: map[string]string{"K": "v"}}, {Name: "ops", Command: "/bin/ops"}}
	week := codexToolTimeout.Seconds()
	for _, tt := range []struct {
		name string
		env  []string
		want map[string]any
	}{
		{name: "no CODEX_CONFIG", env: []string{"A=1"}, want: map[string]any{}},
		{name: "an empty CODEX_CONFIG", env: []string{"A=1", codexConfig + "="}, want: map[string]any{}},
		{name: "a CODEX_CONFIG of the step's", env: []string{"A=1", codexConfig + `={"model":"gpt","mcp_servers":{"docs":{"command":"/bin/docs"},"ask":{"command":"/bin/old"}}}`},
			want: map[string]any{"model": "gpt", "docs": map[string]any{"command": "/bin/docs"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env, err := codexEnv(tt.env, servers)
			if err != nil {
				t.Fatal(err)
			}
			if env[0] != "A=1" || len(env) != 2 || !strings.HasPrefix(env[1], codexConfig+"=") {
				t.Fatalf("env %q", env)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(env[1], codexConfig+"=")), &got); err != nil {
				t.Fatal(err)
			}
			tables := map[string]any{
				"ask": map[string]any{"command": "/bin/ask", "args": []any{"-v"}, "env": map[string]any{"K": "v"}, "tool_timeout_sec": week},
				"ops": map[string]any{"command": "/bin/ops", "args": []any{}, "tool_timeout_sec": week},
			}
			want := map[string]any{"mcp_servers": tables}
			for k, v := range tt.want {
				if k == "model" {
					want[k] = v
				} else {
					tables[k] = v
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("CODEX_CONFIG %v, want %v", got, want)
			}
		})
	}
	t.Run("no servers", func(t *testing.T) {
		env := []string{"A=1", codexConfig + "=not json"}
		if got, err := codexEnv(env, nil); err != nil || !reflect.DeepEqual(got, env) {
			t.Errorf("codexEnv with no servers = %q, %v", got, err)
		}
	})
	t.Run("a CODEX_CONFIG that is not JSON", func(t *testing.T) {
		if _, err := codexEnv([]string{codexConfig + "=not json"}, servers); err == nil || !strings.Contains(err.Error(), codexConfig) {
			t.Errorf("err %v", err)
		}
	})
}

func TestSessionNewGivesCodexNoServers(t *testing.T) {
	servers := []MCPServer{{Name: "ask", Command: "/bin/ask"}}
	if got := (&Session{spec: Spec{Command: []string{"/usr/bin/codex-acp"}, MCPServers: servers}}).mcpServers(); len(got) != 0 {
		t.Errorf("codex-acp got %d servers in session/new", len(got))
	}
	if got := (&Session{spec: Spec{Command: []string{"grok", "agent", "stdio"}, MCPServers: servers}}).mcpServers(); len(got) != 1 {
		t.Errorf("grok got %d servers in session/new, want 1", len(got))
	}
}
