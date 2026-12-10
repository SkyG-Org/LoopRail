package kinds

import (
	"context"
	"fmt"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// commandWait is until.command (LRP-0043): each attempt runs the commands
// once, in order, as a shell step runs its run, and the step passes once
// every one exited 0. The first that exits with another code, is killed or
// cannot start fails the attempt at once, and the ones after it do not run.
// The commands get the outputs and state files of a shell step, and no
// StateUpdatesEnv, as a shell-gate's do.
//
// A resume skips the commands the checkpoint says exited 0 in the attempt
// under way, and runs the one that was under way again from its start; a
// later attempt runs them all from the first, with an empty outputs file.
// As on a shell step, only a retry has the checkpoint forget them.
type commandWait struct {
	r *shellRun
	// resumed is set while the attempt a resume carries on runs.
	resumed bool
	// failed is the last attempt's failure, which names the command a
	// timeout stopped, and outputs what the commands of an attempt that
	// passed set.
	failed  error
	outputs map[string]any
}

func (c *commandWait) until() string { return spec.UntilCommand }

func (c *commandWait) begin(_ *engine.Task, _, resumed bool) error {
	c.resumed = resumed
	return nil
}

func (c *commandWait) hold(ctx context.Context, t *engine.Task, a attempt) error {
	res, retry := c.r.runAll(ctx, a, a.n == 1 || c.resumed)
	c.failed, c.outputs = res.Err, res.Outputs
	if res.Err == nil {
		return nil
	}
	select {
	case <-a.stopped:
		// The checkpoint keeps the commands that passed, for the resume.
		return res.Err
	default:
	}
	if !retry {
		return &finalError{err: res.Err}
	}
	// A failed attempt's commands do not count for the next attempt, even
	// when the run stops before it starts, so a resume in the pause runs
	// them all again. The last attempt's failure keeps the commands that
	// passed, as a shell step's does, and a continued run skips them.
	if a.n < a.of && t.CommandsReset != nil {
		t.CommandsReset()
	}
	return res.Err
}

func (c *commandWait) passed(*engine.Task) (map[string]any, error) {
	return c.outputs, nil
}

// timedOut is the failure of the command the timeout stopped, which names
// it, or, when none was under way, the timeout alone.
func (c *commandWait) timedOut(timeout string) error {
	if c.failed != nil {
		return c.failed
	}
	return fmt.Errorf("until.command: timed out after %s", timeout)
}

func (c *commandWait) close() { c.r.close() }
