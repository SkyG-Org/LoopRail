package harness

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"time"
)

// codexCommand is the argv[0] of the Codex harness.
const codexCommand = "codex-acp"

// codexConfig is the variable codex-acp reads a JSON object from and merges
// into each session's Codex config.
const codexConfig = "CODEX_CONFIG"

// codexToolTimeout is the tool_timeout_sec looprail gives each MCP server of
// a codex-acp session. Codex fails a tool call after 300 seconds by default,
// and a tool that waits for a person blocks for hours.
const codexToolTimeout = 7 * 24 * time.Hour

// isCodex reports whether command starts codex-acp.
func isCodex(command []string) bool {
	return len(command) > 0 && filepath.Base(command[0]) == codexCommand
}

// codexEnv is env with servers added to CODEX_CONFIG's mcp_servers, each with
// tool_timeout_sec set to codexToolTimeout. codex-acp 2.8.0 gives Codex a
// server from session/new with only its command, arguments and environment,
// and a server of the same name in CODEX_CONFIG gives way to it, so a
// codex-acp session gets its servers here instead, and none in session/new.
// A server here replaces one of its name that CODEX_CONFIG already holds.
func codexEnv(env []string, servers []MCPServer) ([]string, error) {
	if len(servers) == 0 {
		return env, nil
	}
	config := map[string]any{}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if name != codexConfig {
			out = append(out, kv)
			continue
		}
		if value == "" {
			continue
		}
		config = map[string]any{}
		if err := json.Unmarshal([]byte(value), &config); err != nil {
			return nil, fmt.Errorf("%s is not a JSON object: %w", codexConfig, err)
		}
	}
	tables, _ := config["mcp_servers"].(map[string]any)
	tables = maps.Clone(tables)
	if tables == nil {
		tables = map[string]any{}
	}
	for _, s := range servers {
		table := map[string]any{"command": s.Command, "args": append([]string{}, s.Args...), "tool_timeout_sec": codexToolTimeout.Seconds()}
		if len(s.Env) > 0 {
			table["env"] = s.Env
		}
		tables[s.Name] = table
	}
	config["mcp_servers"] = tables
	b, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return append(out, codexConfig+"="+string(b)), nil
}
