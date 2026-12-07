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

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// DefaultSummaryWait is how long an agent's last session may take to
// summarise a failure before the summary is NoSummary.
const DefaultSummaryWait = 10 * time.Second

// FailureSummaryFile is the file in a failed step's folder that holds the
// summary an agent wrote of its failure.
const FailureSummaryFile = "failure-summary.md"

// NoSummary is the summary of a failure whose agent's last session was
// asked for one and gave none in time.
const NoSummary = "could not generate summary"

// LimitedSummary is the summary of a limited failure, a usage limit or a
// 4xx or 5xx API error. No
// session is asked for it.
const LimitedSummary = "The agent's provider refused the work: a usage, rate or billing limit was reached, the account is on hold, or its API returned a 4xx or 5xx error. Retry once the limit resets, the account is sorted out or the provider recovers."

// FailureSession is a live pooled session of a named agent, which a
// failure's summary or fix prompts in place. t.Step is the agent's step and
// t.Dir the folder for the prompt and the reply.
type FailureSession interface {
	Session
	Summarise(ctx context.Context, t *Task, failed *spec.Step, failure error) (string, error)
	Fix(ctx context.Context, t *Task, inv Investigation) (string, error)
}

var errNoSession = errors.New("the agent's session is no longer live")

// summaryWait is how long n's own agent may take to summarise its failure:
// zero when the failure would not reach a person, or n runs no agent.
func (r *run) summaryWait(n *node) time.Duration {
	if !isAgent(n.step) || n.fixOf != nil || !r.asks(n) {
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

func isAgent(s *spec.Step) bool {
	return s.Kind == spec.KindAgent || s.Kind == spec.KindAgentGate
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

// failureSummary returns what gives the summary of n's failure: a fixed
// sentence for a usage limit, the one n's own agent wrote, or one asked in
// place of the live session of the nearest agent step n needs. With no such
// session there is none. It reads the nodes on the engine's goroutine, so
// what it returns may run on any.
func (r *run) failureSummary(n *node, failed Result) func(context.Context, error) string {
	none := func(context.Context, error) string { return "" }
	switch {
	case failed.Limited:
		return func(context.Context, error) string { return LimitedSummary }
	case isAgent(n.step):
		return func(context.Context, error) string { return failed.Summary }
	}
	from := upstreamAgent(n)
	if from == nil {
		return none
	}
	key, ok := r.sessionKey(from)
	if !ok || r.pool.live(key) == nil {
		return none
	}
	dir, loop := r.lastDir(n), from.st.Loops
	wait := cmp.Or(r.e.SummaryWait, DefaultSummaryWait)
	return func(ctx context.Context, failure error) string {
		ctx, cancel := context.WithTimeout(ctx, wait)
		defer cancel()
		text, err := r.summarise(ctx, n, from, loop, key, dir, failure)
		switch {
		case errors.Is(err, errNoSession):
			return ""
		case err != nil:
			fmt.Fprintf(r.output, "looprail: step %s: no summary of its failure from step %s: %v\n", n.step.Name, from.step.Name, err)
			return NoSummary
		}
		return text
	}
}

func (r *run) summarise(ctx context.Context, n, from *node, loop int, key, dir string, failure error) (string, error) {
	session, err := sessionDir(dir, "summary")
	if err != nil {
		return "", err
	}
	t := r.failureTask(from, loop, nil, session)
	defer t.Log.Close()
	text, err := r.inPlace(ctx, key, func(fs FailureSession) (string, error) {
		return fs.Summarise(ctx, t, n.step, failure)
	})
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

// failureTask is the task of a prompt about n's failure in the session of
// agent step from, whose tokens count on from. Its Log writes to from's
// loop, which the caller closes. loop is read on the engine's goroutine,
// as from's may change meanwhile.
func (r *run) failureTask(from *node, loop int, item *int, dir string) *Task {
	t := &Task{Step: from.step, File: r.e.File, Dir: dir, RunDir: r.e.RunDir, Output: io.Discard,
		Log: r.log.Step(from.step.Name, loop, item, nil)}
	t.Spent = func(s Spend) {
		select {
		case r.msgs <- msg{kind: msgSpent, n: from, unit: dir, spend: s}:
		case <-r.ctx.Done():
		}
	}
	return t
}

// inPlace runs ask on the live session of key, holding the key so that no
// unit uses the session meanwhile.
func (r *run) inPlace(ctx context.Context, key string, ask func(FailureSession) (string, error)) (string, error) {
	unlock, err := r.pool.lock(ctx, key)
	if err != nil {
		return "", err
	}
	defer unlock()
	fs, ok := r.pool.live(key).(FailureSession)
	if !ok {
		return "", errNoSession
	}
	return ask(fs)
}

// WriteFailureSummary saves a failure's summary in the step's folder.
func WriteFailureSummary(dir, text string) error {
	return os.WriteFile(filepath.Join(dir, FailureSummaryFile), []byte(strings.TrimRight(text, "\n")+"\n"), 0o644)
}
