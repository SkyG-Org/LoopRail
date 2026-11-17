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
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// DefaultInvestigateWait is how long an investigation of a failure may
// take, and DefaultFixWait how long a fix session before a retry may take.
const (
	DefaultInvestigateWait = 10 * time.Minute
	DefaultFixWait         = 30 * time.Minute
)

// InvestigationFile is the file in a failed step's folder that holds the
// report of the last investigation of its failure.
const InvestigationFile = "investigation.md"

// Investigation is what an investigate or fix session is told about a
// failed step.
type Investigation struct {
	// Failed is the step that failed, and Failure what it left.
	Failed  *looprail.Step
	Failure *Failure
	// Text is what the person asked to look at, or the feedback of their
	// retry.
	Text string
	// From is the folder of the agent step's last session, and StepDir
	// the failed step's folder.
	From    string
	StepDir string
	// Fix allows the session to change files, so that the failed step can
	// pass when it runs again. Without it the session is read-only.
	Fix bool
}

// Investigator is a Runner that can look into another step's failure, or
// fix what made it fail, in a new session of one of its agent steps.
type Investigator interface {
	// Investigate runs a session of t's agent step in t.Cwd, the failed
	// step's working directory, and returns its report. t.Dir is the
	// session's folder.
	Investigate(ctx context.Context, t *Task, inv Investigation) (string, error)
}

// helper is the agent a failed step's person may ask to investigate the
// failure, or to fix it before a retry: the step's own agent, or the
// nearest agent step it needs. It is read on the engine's goroutine, so it
// may be used on any.
type helper struct {
	inv     Investigator
	agent   *looprail.Step
	from    string
	stepDir string
	cwd     string
	// fixes is set when a retry with feedback first gets a fix session:
	// the failed step is not an agent step.
	fixes bool
}

func (r *run) helper(n *node, sc *scope) *helper {
	from := n
	if !isAgent(n.step) {
		from = upstreamAgent(n)
	}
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
	return &helper{inv: inv, agent: from.step, from: r.lastDir(from), stepDir: r.lastDir(n), cwd: cwd, fixes: !isAgent(n.step)}
}

// investigate runs a read-only session on n's failure f, saves its report
// in the step's folder and returns it.
func (r *run) investigate(ctx context.Context, n *node, sc *scope, h *helper, f *Failure, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.InvestigateWait, DefaultInvestigateWait))
	defer cancel()
	report, err := r.session(ctx, n, sc, h, "investigate", Investigation{Failed: n.step, Failure: f, Text: text, From: h.from, StepDir: h.stepDir})
	if err != nil {
		return "", err
	}
	if report = strings.TrimSpace(report); report == "" {
		return "", errors.New("the agent wrote no report")
	}
	if err := os.WriteFile(filepath.Join(h.stepDir, InvestigationFile), []byte(report+"\n"), 0o644); err != nil {
		return "", err
	}
	return report, nil
}

// fix runs a session that may change files in n's working directory, so
// that n can pass when it runs again with the person's feedback.
func (r *run) fix(ctx context.Context, n *node, sc *scope, h *helper, f *Failure, feedback string) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.FixWait, DefaultFixWait))
	defer cancel()
	_, err := r.session(ctx, n, sc, h, "fix", Investigation{Failed: n.step, Failure: f, Text: feedback, From: h.from, StepDir: h.stepDir, Fix: true})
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
	if inv.Fix {
		absCwd, _ := filepath.Abs(h.cwd)
		t.Changed = func(c Change) {
			select {
			case r.msgs <- msg{kind: msgChanged, n: n, change: c, cwd: absCwd}:
			case <-r.ctx.Done():
			}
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
