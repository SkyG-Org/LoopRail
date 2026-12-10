package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// DefaultFixWait is how long a fix before a retry may take.
const DefaultFixWait = 30 * time.Minute

// Investigation is what a fix, prompted in an agent's live session, is told
// about a failed step that is not an agent step, before it runs again.
type Investigation struct {
	// Failed is the step that failed, and Failure what it left.
	Failed  *spec.Step
	Failure *Failure
	// Text is the feedback of the person's retry.
	Text string
	// StepDir is the failed step's folder.
	StepDir string
}

// helper is the agent whose live session fixes a failed step that is not an
// agent step before a retry with feedback: the nearest agent step it needs.
// It is read on the engine's goroutine, so it may be used on any.
type helper struct {
	agent   *node
	loop    int
	key     string
	stepDir string
	cwd     string
}

// helper is nil when the agent has no live session to prompt.
func (r *run) helper(n *node, sc *scope) *helper {
	if isAgent(n.step) {
		return nil
	}
	from := upstreamAgent(n)
	if from == nil {
		return nil
	}
	key, ok := r.sessionKey(from)
	if !ok || r.pool.live(key) == nil {
		return nil
	}
	cwd, err := n.step.CwdT.Plain(sc)
	if err != nil {
		return nil
	}
	return &helper{agent: from, loop: from.st.Loops, key: key, stepDir: r.lastDir(n), cwd: cwd}
}

// fix prompts the agent's live session to change what made n fail, so that
// n can pass when it runs again with the person's feedback. The fix holds
// the run's state as it starts, and changes it as a unit of the agent step.
func (r *run) fix(ctx context.Context, n *node, h *helper, f *Failure, feedback string) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.FixWait, DefaultFixWait))
	defer cancel()
	dir, err := sessionDir(h.stepDir, "fix")
	if err != nil {
		return err
	}
	t := r.failureTask(h.agent, h.loop, nil, dir)
	defer t.Log.Close()
	t.Cwd = h.cwd
	absCwd, _ := filepath.Abs(h.cwd)
	t.Changed = func(c Change) {
		select {
		case r.msgs <- msg{kind: msgChanged, n: n, change: c, cwd: absCwd}:
		case <-r.ctx.Done():
		}
	}
	inv := Investigation{Failed: n.step, Failure: f, Text: feedback, StepDir: h.stepDir}
	_, err = r.inPlace(ctx, h.key, func(fs FailureSession) (string, error) {
		var err error
		if t.State, err = r.turnState(ctx, h.agent, h.loop, nil, t.Log, true); err != nil {
			return "", err
		}
		return fs.Fix(ctx, t, inv)
	})
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("it timed out: %w", err)
	}
	return err
}

// sessionDir makes the first free folder <kind>-<i> in dir, so that every
// prompt about a failure keeps its own.
func sessionDir(dir, kind string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for i := 1; ; i++ {
		d := filepath.Join(dir, kind+"-"+strconv.Itoa(i))
		err := os.Mkdir(d, 0o755)
		if err == nil {
			return d, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
}
