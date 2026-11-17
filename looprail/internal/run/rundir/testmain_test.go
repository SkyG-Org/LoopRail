package rundir

import (
	"fmt"
	"os"
	"testing"
)

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
func TestMain(m *testing.M) {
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
