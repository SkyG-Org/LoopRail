package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/operator"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/operator/optools"
)

// operatorToolsCmd serves the operator's tools, as optools has them, for
// one run folder on stdin and stdout, for the harness of the run's
// operator. It is hidden from help, and quiet, so nothing but MCP reaches
// stdout.
func operatorToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 1 || args[0] == "" || args[0][0] == '-' {
		fmt.Fprintf(stderr, "looprail: usage: looprail %s <run folder>\n", operator.ToolsCommand)
		return 2
	}
	tools, err := optools.New(ctx, args[0])
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", operator.ToolsCommand, err)
		return 2
	}
	server := mcp.NewServer(&mcp.Implementation{Name: operator.ToolsServerName, Version: version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	tools.Register(server)
	err = server.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(stdin), Writer: nopWriteCloser{stdout}})
	if err != nil && ctx.Err() == nil && !errors.Is(err, io.EOF) {
		fmt.Fprintf(stderr, "looprail: %s: %v\n", operator.ToolsCommand, err)
		return 1
	}
	return 0
}
