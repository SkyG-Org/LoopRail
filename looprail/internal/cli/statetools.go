package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

// stateToolsCmd serves an agent step's state tools on stdin and stdout, for
// its harness, passing each call on to the run over the socket it names.
// It is hidden from help, and quiet, so nothing but MCP reaches stdout.
func stateToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintf(stderr, "looprail: usage: looprail %s <socket>\n", kinds.StateToolsCommand)
		return 2
	}
	tools, err := kinds.DialStateTools(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", kinds.StateToolsCommand, err)
		return 2
	}
	defer tools.Close()
	server := mcp.NewServer(&mcp.Implementation{Name: kinds.StateToolsServerName, Version: version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	tools.Register(server)
	err = server.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	if err != nil && ctx.Err() == nil && !errors.Is(err, io.EOF) {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", kinds.StateToolsCommand, err)
		return 1
	}
	return 0
}
