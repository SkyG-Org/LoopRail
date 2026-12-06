package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
)

// operatorToolsCmd serves the operator's tools, as optools has them, for
// one run folder on stdin and stdout, for the harness of the run's
// operator. It is hidden from help, and quiet, so nothing but MCP reaches
// stdout.
func operatorToolsCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	dir, ok := toolServerArg(operator.ToolsCommand, "run folder", args, stderr)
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
