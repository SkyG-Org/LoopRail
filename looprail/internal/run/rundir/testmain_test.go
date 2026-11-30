package rundir

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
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
	if err := rec.Finish(130, EndCancelled); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// appendRepliesEnv makes the test binary append appendedReplies replies to
// the run in the folder it names, each long enough that a line written in
// two parts would be seen.
const appendRepliesEnv = "LR_TEST_APPEND_REPLIES"

const appendedReplies = 200

func appendReplies(dir string) int {
	pad := strings.Repeat("x", 16<<10)
	for i := range appendedReplies {
		if err := AppendReply(dir, "test", fmt.Appendf(nil, `{"n":%d,"pad":%q}`, i, pad)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return 0
}

// runDirOwnedEnv holds the runs folder the top-level test process made. A test
// binary that a test starts again reuses the folder in LOOPRAIL_RUN_DIR only
// when this marker holds the same path, so a folder set from outside is never
// shared between packages.
const runDirOwnedEnv = "LR_TEST_RUN_DIR_OWNED"

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. The top-level test process always makes its own runs
// folder and marks it with runDirOwnedEnv, even when LOOPRAIL_RUN_DIR is set
// from outside. A test binary that a test starts again finds the marker equal
// to the folder it inherited and reuses it, so only the process that made the
// folder removes it.
// Telemetry stays off unless a test turns it on with telemetrytest.
func TestMain(m *testing.M) {
	if dir := os.Getenv(holdRunEnv); dir != "" {
		os.Exit(holdRun(dir))
	}
	if dir := os.Getenv(appendRepliesEnv); dir != "" {
		os.Exit(appendReplies(dir))
	}
	os.Setenv(telemetry.EnvTelemetry, "off")
	if dir := os.Getenv(RunDirEnv); dir != "" && os.Getenv(runDirOwnedEnv) == dir {
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "looprail-runs-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv(RunDirEnv, dir)
	os.Setenv(runDirOwnedEnv, dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
