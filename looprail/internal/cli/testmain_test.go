package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
)

// asCLIEnv makes the test binary the looprail command itself, as main is,
// so a run that re-executes os.Executable() reaches the command line again.
const asCLIEnv = "LR_TEST_AS_CLI"

// waitExitEnv makes the test binary run as the CLI wait for telemetry's
// sender before it exits, which looprail never does: a test sets it to prove
// it would catch an exit that waits.
const waitExitEnv = "LR_TEST_TELEMETRY_WAIT_EXIT"

// TestMain is the runner when a run --std starts the test binary as it, as
// it starts looprail. It keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
// Telemetry stays off unless a test turns it on with telemetrytest, and so
// does it in a test binary that test starts again.
func TestMain(m *testing.M) {
	if os.Getenv(asCLIEnv) != "" || len(os.Args) > 1 && os.Args[1] == runner.Command {
		telemetrytest.ApplyEnv()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
		stop()
		if os.Getenv(waitExitEnv) != "" {
			telemetry.WaitForTest()
		}
		os.Exit(code)
	}
	if os.Getenv(telemetrytest.VersionEnv) == "" {
		os.Setenv(telemetry.EnvTelemetry, "off")
	} else {
		telemetrytest.ApplyEnv()
	}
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
