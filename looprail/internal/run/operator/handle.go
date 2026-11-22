package operator

import (
	"context"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
)

// Handle is what a front end holds on a run's operator.
type Handle interface {
	// Ask puts a person's question to the operator, and returns the answer
	// and the path of the answers/<n>.md it was written to.
	Ask(ctx context.Context, question string) (answer, path string, err error)
	// Reflect has the operator look back at the run, and returns the
	// reflection and the path of reflection.md.
	Reflect(ctx context.Context) (reflection, path string, err error)
}

// ToolsCommand is the hidden looprail command that serves the operator's
// tools: looprail operator-tools <run folder>.
const ToolsCommand = "operator-tools"

// ToolsServerName is the name the operator's session knows its tool server
// by.
const ToolsServerName = "looprail-operator"

// ToolServer is the stdio MCP server the operator's harness starts for the
// run folder runDir. self is the command that starts looprail: the binary's
// own path, and any arguments before the command's name.
func ToolServer(self []string, runDir string) harness.MCPServer {
	args := append(append([]string{}, self[1:]...), ToolsCommand, runDir)
	return harness.MCPServer{Name: ToolsServerName, Command: self[0], Args: args}
}
