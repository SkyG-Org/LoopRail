package mcpserver

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// fakeRunner is the first argument that makes the test binary the fake
// runner of startProgress: fake-runner <work> runner <folder>.
const fakeRunner = "fake-runner"

// runFakeRunner holds the folder start as a runner does, and writes there
// step a running and step b pending, then step a passed once the file go
// exists in work, and ends once end exists.
func runFakeRunner(work, start string) {
	claim, err := rundir.ClaimRun(start)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	w, err := rundir.OpenEvents(start)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.NewFile(3, "ready").Close()
	wait := func(name string) {
		for {
			if _, err := os.Stat(filepath.Join(work, name)); err == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	w.Write([]byte(`{"event":"step","step":"a","status":"running","model":"sonnet"}`))
	w.Write([]byte(`{"event":"step","step":"b","status":"pending"}`))
	wait("go")
	w.Write([]byte(`{"event":"step","step":"a","status":"passed"}`))
	wait("end")
	w.Close()
	claim.Release()
	os.Exit(0)
}

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
// Telemetry stays off unless a test turns it on with telemetrytest.
func TestMain(m *testing.M) {
	if len(os.Args) == 5 && os.Args[1] == fakeRunner && os.Args[3] == runner.Command {
		runFakeRunner(os.Args[2], os.Args[4])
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
