package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// DefaultFixWait is how long a fix session before a retry may take.
const DefaultFixWait = 30 * time.Minute

// Investigation is what a fix session is told about a failed step that is
// not an agent step, before it runs again.
type Investigation struct {
	// Failed is the step that failed, and Failure what it left.
	Failed  *looprail.Step
	Failure *Failure
	// Text is the feedback of the person's retry.
	Text string
	// From is the folder of the agent step's last session, and StepDir
	// the failed step's folder.
	From    string
	StepDir string
}

// Investigator is a Runner that can fix what made another step fail, in a
// new session of one of its agent steps.
type Investigator interface {
	// Investigate runs a session of t's agent step in t.Cwd, the failed
	// step's working directory, and returns its reply. t.Dir is the
	// session's folder.
	Investigate(ctx context.Context, t *Task, inv Investigation) (string, error)
}

// helper is the agent that fixes a failed step that is not an agent step
// before a retry with feedback: the nearest agent step it needs. It is read
// on the engine's goroutine, so it may be used on any.
type helper struct {
	inv     Investigator
	agent   *looprail.Step
	from    string
	stepDir string
	cwd     string
}

func (r *run) helper(n *node, sc *scope) *helper {
	if isAgent(n.step) {
		return nil
	}
	from := upstreamAgent(n)
	if from == nil {
		return nil
	}
	inv, ok := r.e.Runners[from.step.Kind].(Investigator)
	if !ok {
		return nil
	}
	cwd, err := n.step.CwdT.Plain(sc)
	if err != nil {
		return nil
	}
	return &helper{inv: inv, agent: from.step, from: r.lastDir(from), stepDir: r.lastDir(n), cwd: cwd}
}

// fix runs a session that may change files in n's working directory, so
// that n can pass when it runs again with the person's feedback.
func (r *run) fix(ctx context.Context, n *node, sc *scope, h *helper, f *Failure, feedback string) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.FixWait, DefaultFixWait))
	defer cancel()
	_, err := r.session(ctx, n, sc, h, "fix", Investigation{Failed: n.step, Failure: f, Text: feedback, From: h.from, StepDir: h.stepDir})
	return err
}

func (r *run) session(ctx context.Context, n *node, sc *scope, h *helper, kind string, inv Investigation) (string, error) {
	dir, err := sessionDir(h.stepDir, kind)
	if err != nil {
		return "", err
	}
	t := &Task{Step: h.agent, File: r.e.File, Scope: sc, Dir: dir, RunDir: r.e.RunDir, Cwd: h.cwd, Output: io.Discard}
	t.Spent = func(s Spend) {
		select {
		case r.msgs <- msg{kind: msgSpent, n: n, unit: dir, spend: s}:
		case <-r.ctx.Done():
		}
	}
	absCwd, _ := filepath.Abs(h.cwd)
	t.Changed = func(c Change) {
		select {
		case r.msgs <- msg{kind: msgChanged, n: n, change: c, cwd: absCwd}:
		case <-r.ctx.Done():
		}
	}
	release, err := r.acquire(ctx, h.agent, h.agent.LimitKey())
	if err != nil {
		return "", err
	}
	defer release()
	text, err := h.inv.Investigate(ctx, t, inv)
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("it timed out: %w", err)
	}
	return text, err
}

// sessionDir makes the first free folder <kind>-<i> in dir, so that every
// session on a failure keeps its own.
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
