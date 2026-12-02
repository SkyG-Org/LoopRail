package supervisor

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// WaitFor is what a status wait waits for, besides the time running out.
type WaitFor string

const (
	// WaitAny ends the wait at any change of the run.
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
	Version uint64    `json:"version"`
	At      time.Time `json:"at"`
	// What is step, request or state.
	What string `json:"what"`
	// Name is the step's name or the request's id.
	Name string `json:"name,omitempty"`
	// Kind and Step are a request's kind and the step it is about.
	Kind string `json:"kind,omitempty"`
	Step string `json:"step,omitempty"`
	// From and To are the status or state before and after; a request
	// goes from nothing to open, and from open to closed.
	From string `json:"from,omitempty"`
	To   string `json:"to"`
}

// The kinds of Delta.
const (
	DeltaStep    = "step"
	DeltaRequest = "request"
	DeltaState   = "state"

	RequestOpen   = "open"
	RequestClosed = "closed"
)

// keepDeltas is how many changes a run keeps for a cursor.
const keepDeltas = 500

// mark is what a run's changes are told against: its version, state,
// step statuses and open requests.
type mark struct {
	version uint64
	state   State
	steps   []stepMark
	pending []Request
}

type stepMark struct{ name, status string }

// mark is r as it is now. It must be called with s.mu held.
func (r *run) mark() mark {
	m := mark{version: r.version, state: r.state}
	for _, s := range r.steps {
		m.steps = append(m.steps, stepMark{s.Name, s.Status})
	}
	for _, q := range r.pending {
		m.pending = append(m.pending, Request{ID: q.ID, Kind: q.Kind, Step: q.Step})
	}
	return m
}

// bump counts a change worth waking a long poll for, and logs what it
// changed since the last one. It must be called with s.mu held.
func (r *run) bump() {
	r.version++
	now := time.Now().UTC()
	cur := r.mark()
	r.log = append(r.log, deltas(r.seen, cur, now)...)
	r.seen = cur
	if over := len(r.log) - keepDeltas; over > 0 {
		r.logFrom = r.log[over-1].Version
		r.log = slices.Delete(r.log, 0, over)
	}
}

// deltas is what changed from a to b, numbered b's version.
func deltas(a, b mark, at time.Time) []Delta {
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
	open := func(m mark, q Request) bool {
		return slices.ContainsFunc(m.pending, func(p Request) bool { return p.Kind == q.Kind && p.ID == q.ID })
	}
	for _, q := range a.pending {
		if !open(b, q) {
			c := d(DeltaRequest, q.ID, RequestOpen, RequestClosed)
			c.Kind, c.Step = q.Kind, q.Step
			out = append(out, c)
		}
	}
	for _, q := range b.pending {
		if !open(a, q) {
			c := d(DeltaRequest, q.ID, "", RequestOpen)
			c.Kind, c.Step = q.Kind, q.Step
			out = append(out, c)
		}
	}
	if a.state != b.state && b.state != "" {
		out = append(out, d(DeltaState, "", string(a.state), string(b.state)))
	}
	return out
}

// woken says whether the runs in the scope of a wait on id, every run
// when id is empty, changed since the marks from as until asks. It must
// be called with s.mu held.
func (s *Supervisor) woken(id string, from map[string]mark, until WaitFor) bool {
	for _, rid := range s.order {
		if id != "" && rid != id {
			continue
		}
		r := s.runs[rid]
		m, known := from[rid]
		if !known {
			return true
		}
		if r.version == m.version {
			continue
		}
		cur := r.mark()
		switch until {
		case WaitState:
			if cur.state != m.state {
				return true
			}
		case WaitInput:
			for _, c := range deltas(m, cur, time.Time{}) {
				if c.What == DeltaRequest && c.To == RequestOpen || c.What == DeltaState && !cur.state.Live() {
					return true
				}
			}
		case WaitStep:
			for _, c := range deltas(m, cur, time.Time{}) {
				if c.What == DeltaStep || c.What == DeltaState {
					return true
				}
			}
		default:
			return true
		}
	}
	return false
}

// marks are the runs in the scope of a wait on id as they are now. It
// must be called with s.mu held.
func (s *Supervisor) marks(id string) map[string]mark {
	out := map[string]mark{}
	for _, rid := range s.order {
		if id == "" || rid == id {
			out[rid] = s.runs[rid].mark()
		}
	}
	return out
}

// Since reports the run id with its changes after the cursor since, a
// version an earlier status of it gave. ok is false when the run no longer
// keeps the changes since then, or since is not one of its versions.
func (s *Supervisor) Since(id string, since uint64) (st Status, changes []Delta, ok bool, err error) {
	id, err = s.sync(id)
	if err != nil {
		return Status{}, nil, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[id]
	if r == nil {
		return Status{}, nil, false, fmt.Errorf("no run has the id %q", id)
	}
	st = r.status()
	if since < r.logFrom || since > r.version {
		return st, nil, false, nil
	}
	i := slices.IndexFunc(r.log, func(d Delta) bool { return d.Version > since })
	if i < 0 {
		return st, []Delta{}, true, nil
	}
	return st, slices.Clone(r.log[i:]), true, nil
}

// Events reports the run id with its static inputs and its events: with
// after, the first n numbered after it, else the last n. Events are
// numbered from 1 as the server saw them, across resumes.
func (s *Supervisor) Events(id string, after *int, n int) (Detail, error) {
	id, err := s.sync(id)
	if err != nil {
		return Detail{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[id]
	if r == nil {
		return Detail{}, fmt.Errorf("no run has the id %q", id)
	}
	d := r.detail()
	// first is the number of the oldest event kept.
	first := r.eventSeq - len(r.events) + 1
	from := max(len(r.events)-n, 0)
	to := len(r.events)
	if after != nil {
		next := max(*after+1, 1)
		d.Dropped = max(first-next, 0)
		from = min(max(next-first, 0), len(r.events))
		to = min(from+n, len(r.events))
		d.Cursor = min(max(*after, 0), r.eventSeq)
	}
	d.Events = slices.Clone(r.events[from:to])
	if d.Events == nil {
		d.Events = []json.RawMessage{}
	}
	if to > from || after == nil {
		d.Cursor = first + to - 1
	}
	return d, nil
}
