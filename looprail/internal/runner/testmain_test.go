package runner

import (
	"fmt"
	"os"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// TestMain keeps telemetry off, and the runs of tests that do not pick
// their own folder out of the source tree.
func TestMain(m *testing.M) {
	os.Setenv(telemetry.EnvTelemetry, "off")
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
