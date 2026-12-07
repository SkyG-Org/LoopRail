package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

func init() {
	register(&node{
		name: kinds.StateToolsCommand, hidden: true, quiet: true, usage: "<socket>",
		summary: "Serve an agent step's state tools to its harness", example: "looprail " + kinds.StateToolsCommand + " /tmp/looprail-state.sock",
		details: []string{
			"An agent step's harness starts it as an MCP server: it serves the state tools on stdin and stdout, and passes each call on to the run over the socket it names.",
			"A run starts it; a person never does. It writes nothing but MCP to stdout.",
		},
		arguments: []argument{{name: "socket", required: true, complete: completeFile, about: "The run's socket for the step's state."}},
		exits:     exitsToolServer,
		run:       func(c *call) int { return stateToolsCmd(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// stateToolsCmd serves an agent step's state tools on stdin and stdout, for
// its harness, passing each call on to the run over the socket it names.
// It is hidden from help, and quiet, so nothing but MCP reaches stdout.
func stateToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	socket, ok := toolServerArg(kinds.StateToolsCommand, args, stderr)
	if !ok {
		return 2
	}
	tools, err := kinds.DialStateTools(socket)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", kinds.StateToolsCommand, err)
		return 2
	}
	defer tools.Close()
	return serveTools(ctx, kinds.StateToolsCommand, kinds.StateToolsServerName, tools.Register, stdin, stdout, stderr)
}
