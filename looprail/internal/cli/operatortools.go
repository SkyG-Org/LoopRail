package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
)

func init() {
	register(&node{
		name: operator.ToolsCommand, hidden: true, quiet: true, usage: "<run folder>",
		summary: "Serve the operator's tools to its harness", example: "looprail " + operator.ToolsCommand + " .tmp/agents/looprail/runs/a-028aac4ddb2f",
		details: []string{
			"The harness of a run's operator starts it as an MCP server: it serves the operator's tools for one run folder on stdin and stdout.",
			"A run starts it; a person never does. It writes nothing but MCP to stdout.",
		},
		arguments: []argument{{name: "run folder", required: true, complete: completeFolder, about: "The folder of the run whose operator the tools serve."}},
		exits:     exitsToolServer,
		run:       func(c *call) int { return operatorToolsCmd(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// exitsToolServer are the exit codes of the hidden tool servers.
var exitsToolServer = []exitCode{
	{0, "Stdin ended."},
	{1, "The session failed."},
	{2, "The invocation was wrong, or the tools could not start."},
}

// operatorToolsCmd serves the operator's tools, as optools has them, for
// one run folder on stdin and stdout, for the harness of the run's
// operator. It is hidden from help, and quiet, so nothing but MCP reaches
// stdout.
func operatorToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	dir, ok := toolServerArg(operator.ToolsCommand, args, stderr)
	if !ok {
		return 2
	}
	tools, err := optools.New(ctx, dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", operator.ToolsCommand, err)
		return 2
	}
	return serveTools(ctx, operator.ToolsCommand, operator.ToolsServerName, tools.Register, stdin, stdout, stderr)
}
