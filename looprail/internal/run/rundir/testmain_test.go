package rundir

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// holdRunEnv makes the test binary a run that holds the record in the
// folder it names until SIGINT, as looprail run does. It takes each control
// request as it is signalled: pause and resume set the state's pause, and
// kill finishes the record with exit 137. It refuses every answer, as it
// asks no question.
const holdRunEnv = "LR_TEST_HOLD_RUN"

func holdRun(dir string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	controls := make(chan os.Signal, 1)
	signal.Notify(controls, ControlSignal)
	rec, err := Open(dir, State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	exit := 130
	for exit == 130 && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-controls:
			reqs, err := TakeControl(dir)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
			for _, r := range reqs {
				switch r.Action {
				case ActionPause:
					rec.Pause(engine.Paused)
				case ActionResume:
					rec.Pause("")
				case ActionKill:
					exit = 137
				case ActionAnswer:
					ReplyAnswer(dir, *r.Answer, fmt.Errorf("question %s is not open", r.Answer.ID))
				case ActionAsk:
					ReplyAsk(dir, *r.Ask, AskOutcome{Path: "operator/answers/1.md: " + r.Ask.Question})
				}
			}
		}
	}
	if err := rec.Finish(exit, EndCancelled); err != nil {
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

// TestMain keeps the runs of tests that do not pick their own folder out of
// the source tree. A test binary that an MCP test starts again inherits the
// folder its parent made, so only the process that made it removes it.
// Telemetry stays off unless a test turns it on with telemetrytest.
func TestMain(m *testing.M) {
	if dir := os.Getenv(holdRunEnv); dir != "" {
		os.Exit(holdRun(dir))
	}
	if dir := os.Getenv(appendRepliesEnv); dir != "" {
		os.Exit(appendReplies(dir))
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
