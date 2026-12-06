package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

// stateToolsCmd serves an agent step's state tools on stdin and stdout, for
// its harness, passing each call on to the run over the socket it names.
// It is hidden from help, and quiet, so nothing but MCP reaches stdout.
func stateToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	socket, ok := toolServerArg(kinds.StateToolsCommand, "socket", args, stderr)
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
