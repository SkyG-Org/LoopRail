package telemetry_test

import (
	"os"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

// TestMain keeps telemetry off for every test that does not turn it on with
// telemetrytest.
func TestMain(m *testing.M) {
	os.Setenv(telemetry.EnvTelemetry, "off")
	os.Exit(m.Run())
}
