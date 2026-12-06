package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

// askToolsCmd serves an agent step's ask_human tool on stdin and stdout,
// for its harness, passing each call on to the run over the socket it names.
// It is hidden from help, and quiet, so nothing but MCP reaches stdout.
func askToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	socket, ok := toolServerArg(kinds.AskToolsCommand, "socket", args, stderr)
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
