// Command looprail runs one looprail file and exits.
package main

import (
	"context"
	"fmt"
	"github.com/SkyG-Org/LoopRail/looprail/internal/render"
	"io"
	"os"
	"os/signal"
	"syscall"
)

var version = "dev"

func main() {
	render.Version = version
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func cli(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	switch args[0] {
	case "run":
		return runCmd(ctx, args[1:], stdin, stdout, stderr)
	case "doctor":
		return doctorCmd(ctx, args[1:], stdout, stderr)
	case "validate":
		return validateCmd(args[1:], stdout, stderr)
	case "render":
		return renderCmd(ctx, args[1:], stdout, stderr, renderHooks{})
	case "list":
		return listCmd(args[1:], stdout, stderr)
	case "status":
		return statusCmd(ctx, args[1:], stdout, stderr)
	case "runs":
		return runsCmd(ctx, args[1:], stdin, stdout, stderr)
	case "mcp":
		return mcpCmd(ctx, args[1:], stdin, stdout, stderr)
	case "install":
		return installCmd(args[1:], stdout, stderr)
	case "statusline":
		return statuslineCmd(args[1:], stdin, stdout, stderr)
	case "hook":
		return hookCmd(args[1:], stdin, stdout, stderr)
	case "spec":
		return specCmd(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	case "help":
		return helpCmd(ctx, args[1:], stdout, stderr)
	case "-h", "-help", "--help":
		printUsage(stdout)
		return 0
	}
	fmt.Fprintf(stderr, "looprail: %q is not a command\n\n", args[0])
	printUsage(stderr)
	return 2
}
