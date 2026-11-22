package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry/telemetrytest"
)

// asCLIEnv makes the test binary the looprail command itself, as main is,
// so a run that re-executes os.Executable() reaches the command line again.
const asCLIEnv = "LR_TEST_AS_CLI"

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
// Telemetry stays off unless a test turns it on with telemetrytest.
func TestMain(m *testing.M) {
	if os.Getenv(asCLIEnv) != "" {
		telemetrytest.ApplyVersion()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
		stop()
		os.Exit(code)
	}
	os.Setenv(telemetry.EnvTelemetry, "off")
	if _, ok := os.LookupEnv(rundir.RunDirEnv); ok {
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "looprail-runs-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(rundir.RunDirEnv, dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
