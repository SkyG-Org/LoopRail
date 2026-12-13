// Command looprail runs one looprail file and exits. It holds only main,
// which calls internal/cli.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
)

var version = "dev"

func main() {
	cli.SetVersion(version)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
