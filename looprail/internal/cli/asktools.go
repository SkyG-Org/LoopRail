package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

func init() {
	register(&node{
		name: kinds.AskToolsCommand, hidden: true, quiet: true, usage: "<socket>",
		summary: "Serve an agent step's ask_human tool to its harness", example: "looprail " + kinds.AskToolsCommand + " /tmp/looprail-ask.sock",
		details: []string{
			"An agent step's harness starts it as an MCP server: it serves the ask_human tool on stdin and stdout, and passes each call on to the run over the socket it names.",
			"A run starts it; a person never does. It writes nothing but MCP to stdout.",
		},
		arguments: []argument{{name: "socket", required: true, complete: completeFile, about: "The run's socket for the step's questions."}},
		exits:     exitsToolServer,
		run:       func(c *call) int { return askToolsCmd(c.ctx, c.args, c.stdin, c.stdout, c.stderr) },
	})
}

// askToolsCmd serves an agent step's ask_human tool on stdin and stdout,
// for its harness, passing each call on to the run over the socket it names.
// It is hidden from help, and quiet, so nothing but MCP reaches stdout.
func askToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	socket, ok := toolServerArg(kinds.AskToolsCommand, args, stderr)
	if !ok {
		return 2
	}
	tools, err := kinds.NewAskTools(socket)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", kinds.AskToolsCommand, err)
		return 2
	}
	return serveTools(ctx, kinds.AskToolsCommand, kinds.AskToolsServerName, tools.Register, stdin, stdout, stderr)
}
