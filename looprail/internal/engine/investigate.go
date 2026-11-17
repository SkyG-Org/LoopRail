package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// DefaultInvestigateWait is how long an investigation of a failure may
// take, and DefaultFixWait how long a fix before a retry may take.
const (
	DefaultInvestigateWait = 10 * time.Minute
	DefaultFixWait         = 30 * time.Minute
)

// InvestigationFile is the file in a failed step's folder that holds the
// report of the last investigation of its failure.
const InvestigationFile = "investigation.md"

// Investigation is what an investigation or fix, prompted in an agent's
// live session, is told about a failed step.
type Investigation struct {
	// Failed is the step that failed, and Failure what it left.
	Failed  *looprail.Step
	Failure *Failure
	// Text is what the person asked to look at, or the feedback of their
	// retry.
	Text string
	// StepDir is the failed step's folder.
	StepDir string
	// Fix asks the agent to change files, so that the failed step can pass
	// when it runs again. Without it the agent is asked to change nothing.
	Fix bool
}

// helper is the agent whose live session a failed step's person may ask to
// investigate the failure, or to fix it before a retry: the step's own
// agent, or the nearest agent step it needs. It is read on the engine's
// goroutine, so it may be used on any.
type helper struct {
	agent   *node
	key     string
	stepDir string
	cwd     string
	// fixes is set when a retry with feedback is first prompted for a fix:
	// the failed step is not an agent step.
	fixes bool
}

// helper is nil when the agent has no live session to prompt.
func (r *run) helper(n *node, sc *scope) *helper {
	from := n
	if !isAgent(n.step) {
		from = upstreamAgent(n)
	}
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
	return &helper{agent: from, key: key, stepDir: r.lastDir(n), cwd: cwd, fixes: !isAgent(n.step)}
}

// investigate prompts the agent's live session about n's failure f, asking
// it to change nothing, saves its report in the step's folder and returns
// it.
func (r *run) investigate(ctx context.Context, n *node, h *helper, f *Failure, text string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.InvestigateWait, DefaultInvestigateWait))
	defer cancel()
	report, err := r.session(ctx, n, h, "investigate", Investigation{Failed: n.step, Failure: f, Text: text, StepDir: h.stepDir})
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

// fix prompts the agent's live session to change what made n fail, so that
// n can pass when it runs again with the person's feedback.
func (r *run) fix(ctx context.Context, n *node, h *helper, f *Failure, feedback string) error {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(r.e.FixWait, DefaultFixWait))
	defer cancel()
	_, err := r.session(ctx, n, h, "fix", Investigation{Failed: n.step, Failure: f, Text: feedback, StepDir: h.stepDir, Fix: true})
	return err
}

func (r *run) session(ctx context.Context, n *node, h *helper, kind string, inv Investigation) (string, error) {
	dir, err := sessionDir(h.stepDir, kind)
	if err != nil {
		return "", err
	}
	t := r.failureTask(h.agent, dir)
	t.Cwd = h.cwd
	if inv.Fix {
		absCwd, _ := filepath.Abs(h.cwd)
		t.Changed = func(c Change) {
			select {
			case r.msgs <- msg{kind: msgChanged, n: n, change: c, cwd: absCwd}:
			case <-r.ctx.Done():
			}
		}
	}
	text, err := r.inPlace(ctx, h.key, func(fs FailureSession) (string, error) {
		return fs.Investigate(ctx, t, inv)
	})
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("it timed out: %w", err)
	}
	return text, err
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
