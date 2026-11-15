package engine

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// DefaultSummaryWait is how long an agent may take to summarise a failure
// before the person is asked without its summary.
const DefaultSummaryWait = time.Minute

// FailureSummaryFile is the file in a failed step's folder that holds the
// summary an agent wrote of its failure.
const FailureSummaryFile = "failure-summary.md"

// Summariser is a Runner that can explain another step's failure in a new,
// read-only session of one of its agent steps.
type Summariser interface {
	// Summarise asks t's agent step why failed failed: from is the folder
	// of the agent step's last session, and t.Dir the folder of the new one.
	Summarise(ctx context.Context, t *Task, from string, failed *looprail.Step, failure error) (string, error)
}

// summaryWait is how long n's own agent may take to summarise its failure:
// zero when the failure would not reach a person, or n runs no agent.
func (r *run) summaryWait(n *node) time.Duration {
	if !isAgent(n.step) || !r.asks(n) {
		return 0
	}
	return cmp.Or(r.e.SummaryWait, DefaultSummaryWait)
}

// asks reports whether a failure of n would go to a person: on_fail would
// not send the run back, and no agent takes the step over.
func (r *run) asks(n *node) bool {
	s := n.step
	onFail := s.OnFail != "" && !s.Ahead && (s.MaxLoops == nil || n.st.Returns < int(*s.MaxLoops))
	return r.e.Attention != nil && s.Failover != "agent" && !onFail
}

func isAgent(s *looprail.Step) bool {
	return s.Kind == looprail.KindAgent || s.Kind == looprail.KindAgentGate
}

// upstreamAgent is the nearest agent step n needs, directly or through the
// steps it needs, or nil when there is none.
func upstreamAgent(n *node) *node {
	seen := map[*node]bool{n: true}
	for level := n.needs; len(level) > 0; {
		var next []*node
		for _, m := range level {
			if seen[m] {
				continue
			}
			seen[m] = true
			if isAgent(m.step) {
				return m
			}
			next = append(next, m.needs...)
		}
		level = next
	}
	return nil
}

// lastDir is the folder of n's latest run, in this process or the one a
// checkpoint came from.
func (r *run) lastDir(n *node) string {
	if n.dir != "" {
		return n.dir
	}
	dir := r.unitDir(n, n.st.Loops)
	if n.st.Retry > 0 {
		dir = filepath.Join(dir, "retry-"+strconv.Itoa(n.st.Retry))
	}
	return dir
}

// failureSummary returns what gives the summary of n's failure: the one its
// own agent wrote, or one asked of the nearest agent step n needs. It reads
// the nodes on the engine's goroutine, so what it returns may run on any.
func (r *run) failureSummary(n *node, sc *scope, failed Result) func(context.Context, error) string {
	if isAgent(n.step) {
		return func(context.Context, error) string { return failed.Summary }
	}
	from := upstreamAgent(n)
	if from == nil {
		return func(context.Context, error) string { return "" }
	}
	sr, ok := r.e.Runners[from.step.Kind].(Summariser)
	if !ok {
		return func(context.Context, error) string { return "" }
	}
	fromDir, dir := r.lastDir(from), r.lastDir(n)
	wait := cmp.Or(r.e.SummaryWait, DefaultSummaryWait)
	return func(ctx context.Context, failure error) string {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		text, err := r.summarise(ctx, sr, from.step, sc, fromDir, dir, n.step, failure)
		if err != nil {
			fmt.Fprintf(r.output, "looprail: step %s: no summary of its failure from step %s: %v\n", n.step.Name, from.step.Name, err)
			return ""
		}
		return text
	}
}

func (r *run) summarise(ctx context.Context, sr Summariser, agent *looprail.Step, sc *scope, fromDir, dir string, failed *looprail.Step, failure error) (string, error) {
	session := filepath.Join(dir, "summary")
	if err := os.MkdirAll(session, 0o755); err != nil {
		return "", err
	}
	cwd, err := agent.CwdT.Plain(sc)
	if err != nil {
		return "", fmt.Errorf("cwd: %w", err)
	}
	t := &Task{Step: agent, File: r.e.File, Scope: sc, Dir: session, RunDir: r.e.RunDir, Cwd: cwd, Output: io.Discard}
	text, err := sr.Summarise(ctx, t, fromDir, failed, failure)
	if err != nil {
		return "", err
	}
	if text = strings.TrimSpace(text); text == "" {
		return "", fmt.Errorf("the agent wrote nothing")
	}
	if err := WriteFailureSummary(dir, text); err != nil {
		return "", err
	}
	return text, nil
}

// WriteFailureSummary saves a failure's summary in the step's folder.
func WriteFailureSummary(dir, text string) error {
	return os.WriteFile(filepath.Join(dir, FailureSummaryFile), []byte(strings.TrimRight(text, "\n")+"\n"), 0o644)
}
