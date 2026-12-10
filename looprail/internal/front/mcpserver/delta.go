package mcpserver

import (
	"fmt"
	"slices"
	"time"
)

// WaitFor is what a status wait waits for, besides the time running out.
type WaitFor string

const (
	// WaitAny ends the wait at any change of the run's model.
	WaitAny WaitFor = "any"
	// WaitStep ends it when a step starts or finishes, or the run's state
	// changes.
	WaitStep WaitFor = "step"
	// WaitState ends it when the run's state changes.
	WaitState WaitFor = "state"
	// WaitInput ends it when a request opens or the run ends.
	WaitInput WaitFor = "input"
)

// WaitFors are the values of WaitFor, WaitAny first.
func WaitFors() []WaitFor { return []WaitFor{WaitAny, WaitStep, WaitState, WaitInput} }

// ParseWaitFor is the WaitFor s names, WaitAny when s is empty.
func ParseWaitFor(s string) (WaitFor, error) {
	if s == "" {
		return WaitAny, nil
	}
	if w := WaitFor(s); slices.Contains(WaitFors(), w) {
		return w, nil
	}
	return "", fmt.Errorf("wait_for is any, step, state or input, not %q", s)
}

// Delta is one change of a run, numbered by the run's version it made:
// a step's status, a request opening or closing, or the run's state.
type Delta struct {
	Version uint64
	At      time.Time
	// What is step, request or state.
	What string
	// Name is the step's name or the request's id.
	Name string
	// Kind and Step are a request's kind and the step it is about.
	Kind string
	Step string
	// From and To are the status or state before and after; a request
	// goes from nothing to open, and from open to closed.
	From string
	To   string
}

// The kinds of Delta.
const (
	DeltaStep    = "step"
	DeltaRequest = "request"
	DeltaState   = "state"

	RequestOpen   = "open"
	RequestClosed = "closed"
)

// runMark is what a run's changes are told against: its version, state,
// step statuses and open requests.
type runMark struct {
	version uint64
	state   string
	steps   []stepMark
	pending []requestMark
}

type stepMark struct{ name, status string }

type requestMark struct{ id, kind, step string }

// mark is fr as it is now. It must be called with t.mu held.
func (t *tracker) mark(fr *followed) runMark {
	m := runMark{version: fr.version, state: t.stateOf(fr)}
	for _, s := range fr.m.Steps {
		m.steps = append(m.steps, stepMark{s.Name, s.Status})
	}
	for _, r := range fr.m.Requests {
		m.pending = append(m.pending, requestMark{r.ID, requestKind(r), r.Step})
	}
	return m
}

// sameMark says a and b show the same run, whatever their versions.
func sameMark(a, b runMark) bool {
	return a.state == b.state && slices.Equal(a.steps, b.steps) && slices.Equal(a.pending, b.pending)
}

// deltas is what changed from a to b, numbered b's version.
func deltas(a, b runMark, at time.Time) []Delta {
	var out []Delta
	d := func(what, name, from, to string) Delta {
		return Delta{Version: b.version, At: at, What: what, Name: name, From: from, To: to}
	}
	was := map[string]string{}
	for _, s := range a.steps {
		was[s.name] = s.status
	}
	for _, s := range b.steps {
		if from, ok := was[s.name]; (!ok && s.status != "" && s.status != "pending") || ok && from != s.status {
			out = append(out, d(DeltaStep, s.name, from, s.status))
		}
	}
	open := func(m runMark, q requestMark) bool {
		return slices.ContainsFunc(m.pending, func(p requestMark) bool { return p.kind == q.kind && p.id == q.id })
	}
	for _, q := range a.pending {
		if !open(b, q) {
			c := d(DeltaRequest, q.id, RequestOpen, RequestClosed)
			c.Kind, c.Step = q.kind, q.step
			out = append(out, c)
		}
	}
	for _, q := range b.pending {
		if !open(a, q) {
			c := d(DeltaRequest, q.id, "", RequestOpen)
			c.Kind, c.Step = q.kind, q.step
			out = append(out, c)
		}
	}
	if a.state != b.state && b.state != "" {
		out = append(out, d(DeltaState, "", a.state, b.state))
	}
	return out
}
