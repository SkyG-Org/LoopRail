package mcpserver

import (
	"context"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// owner is the operator and the answer commands of Runs as cli/mcp.go
// wires them in, with this test binary as the command that starts
// looprail.
type owner struct{}

func (owner) AskLive(ctx context.Context, dir, question string, send Sender) (string, string, bool, error) {
	return oprun.AskLive(ctx, dir, question, send)
}

func (owner) AskRun(ctx context.Context, dir, question string) (string, string, error) {
	return oprun.AskRun(ctx, dir, question, nil)
}

func (owner) Reflect(ctx context.Context, dir string) (string, string, string, error) {
	reflection, path, err := oprun.ReflectRun(ctx, dir, nil)
	return reflection, path, oprun.ReflectNote, err
}

func (owner) CleanTitle(title string) string { return operator.CleanTitle(title) }

func (owner) AnswerCommand(dir, id, kind string, choices []string) string {
	return rundir.AnswerCommand(dir, id, kind, choices)
}

func (owner) StepAnswerCommand(dir, id, kind string, choices []string) string {
	return rundir.StepAnswerCommand(dir, id, kind, choices)
}

func (owner) CommandAnswers(dir, id string) (string, string, string) {
	return rundir.CommandAnswers(dir, id)
}

func (owner) DeclineCommand(dir, id string) string { return rundir.DeclineCommand(dir, id) }

// SupervisorRuns is what a real supervisor does of Runs, and Shutdown.
type SupervisorRuns interface {
	Discover()
	RunsDir() string
	Start(ctx context.Context, file string, inputs map[string]any, mode Mode, unattended bool) (Facts, error)
	Resume(ctx context.Context, id string, unattended bool) (Facts, error)
	Cancel(ctx context.Context, id string) (Facts, error)
	Runs(id string) ([]Facts, error)
	Known() []Facts
	Refresh()
	Watching() bool
	PollEvery() time.Duration
	Changed() <-chan struct{}
	Capacity() Capacity
	Shutdown()
}

// Supervise starts a real supervisor of the runs of scope, which starts
// command in cwd. run/supervisor imports this package, so
// supervise_test.go, outside it, sets it.
var Supervise func(scope, cwd string, command []string) SupervisorRuns

// supervised is a real supervisor as the server reads it, as cli/mcp.go
// wires one in.
type supervised struct {
	owner
	SupervisorRuns
}
