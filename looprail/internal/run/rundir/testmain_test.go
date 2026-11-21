package rundir

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

// holdRunEnv makes the test binary a run that holds the record in the
// folder it names until SIGINT, as looprail run does.
const holdRunEnv = "LR_TEST_HOLD_RUN"

func holdRun(dir string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	rec, err := Open(dir, State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	<-ctx.Done()
	if err := rec.Finish(130); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
// Telemetry stays off unless a test turns it on with telemetrytest.
func TestMain(m *testing.M) {
	if dir := os.Getenv(holdRunEnv); dir != "" {
		os.Exit(holdRun(dir))
	}
	os.Setenv(telemetry.EnvTelemetry, "off")
	if _, ok := os.LookupEnv(RunDirEnv); ok {
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "looprail-runs-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(RunDirEnv, dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
