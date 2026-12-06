package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// TestMain keeps telemetry off, and the runs of tests that do not pick
// their own folder, and their temp folders, out of the source tree and the
// developer's cache.
func TestMain(m *testing.M) {
	os.Setenv(telemetry.EnvTelemetry, "off")
	dir, err := os.MkdirTemp("", "looprail-runs-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(rundir.RunDirEnv, dir)
	os.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
