package mcpserver

import (
	"context"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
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

// supervised is a real supervisor as the server reads it, as cli/mcp.go
// wires one in.
type supervised struct {
	owner
	sup *supervisor.Supervisor
}

func (r supervised) Discover()                { r.sup.Discover() }
func (r supervised) RunsDir() string          { return r.sup.RunsDir() }
func (r supervised) Refresh()                 { r.sup.Refresh() }
func (r supervised) Watching() bool           { return r.sup.Watching() }
func (r supervised) PollEvery() time.Duration { return r.sup.PollEvery() }
func (r supervised) Changed() <-chan struct{} { return r.sup.Changed() }

func (r supervised) Start(ctx context.Context, file string, inputs map[string]any, mode Mode, unattended bool) (Facts, error) {
	f, err := r.sup.Start(ctx, file, inputs, supervisor.Mode(mode), unattended)
	return Facts(f), err
}

func (r supervised) Resume(ctx context.Context, id string, unattended bool) (Facts, error) {
	f, err := r.sup.Resume(ctx, id, unattended)
	return Facts(f), err
}

func (r supervised) Cancel(ctx context.Context, id string) (Facts, error) {
	f, err := r.sup.Cancel(ctx, id)
	return Facts(f), err
}

func (r supervised) Runs(id string) ([]Facts, error) {
	all, err := r.sup.Runs(id)
	return factsOf(all), err
}

func (r supervised) Known() []Facts { return factsOf(r.sup.Known()) }

func (r supervised) Capacity() Capacity {
	c := r.sup.Capacity()
	out := Capacity{Active: c.Active, Kinds: map[string]KindCapacity{}}
	for kind, k := range c.Kinds {
		out.Kinds[kind] = KindCapacity(k)
	}
	return out
}

func factsOf(all []supervisor.Run) []Facts {
	out := make([]Facts, len(all))
	for i, f := range all {
		out[i] = Facts(f)
	}
	return out
}
