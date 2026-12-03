package harness

import (
	"path/filepath"
	"time"
)

// grokToolCap is grok's cap on one MCP tool call, the default of its
// tool_timeout_sec, which looprail cannot set for a session's servers.
const grokToolCap = 6000 * time.Second

// ToolCallCap is how long one MCP tool call of a session of command may run
// before its harness fails it, when looprail cannot lift that cap, and 0
// when it can or the harness has none. Only grok has one: claude-agent-acp's
// idle cap is turned off by Start, and codex-acp's servers go to Codex with
// a cap of a week, as "A tool call that waits for a person" in
// docs/guide/agent-setup.md says.
func ToolCallCap(command []string) time.Duration {
	if len(command) > 0 && filepath.Base(command[0]) == "grok" {
		return grokToolCap
	}
	return 0
}
