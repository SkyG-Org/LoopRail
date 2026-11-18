package cli

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

// asCLIEnv makes the test binary the looprail command itself, so a run that
// re-executes os.Executable() reaches the command line again.
const asCLIEnv = "LOOPRAIL_TEST_AS_CLI"

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
func TestMain(m *testing.M) {
	if os.Getenv(asCLIEnv) != "" {
		os.Exit(Run(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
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
