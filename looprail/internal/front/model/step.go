package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The statuses of a step, as the step event has them.
const (
	Pending = "pending"
	Running = "running"
	Passed  = "passed"
	Failed  = "failed"
	Skipped = "skipped"
)

// The outcomes of a failed step the step list names: it hit a usage limit,
// or its gate rejected it.
const (
	OutcomeLimited  = "limited"
	OutcomeRejected = "rejected"
)

// The kinds of attempt.
const (
	// KindRetry is a run that failed before the step ran again.
	KindRetry = "retry"
	// KindIteration is a run that passed, or was skipped, before a loop
	// ran the step again.
	KindIteration = "iteration"
	// KindInterrupted is a run of an earlier session that never settled.
	KindInterrupted = "interrupted"
)

// Step is one step, as its step events tell it: the run it is on, and the
// attempts it made before.
type Step struct {
	// Name is the step's name in the events, as checks[1]/probe, and Path
	// the step it is drawn as, as checks/probe. Kind is the design's.
	Name string
	Path string
	Kind string
	// LoopPath is Name with the loop of each looprail step above it, as
	// w@3[0]/probe, as the step's events give it; empty for a step of the
	// run itself. Earlier says the step ran in a loop of a looprail step
	// above it that is no longer the latest: it is in the run's Earlier,
	// named by its LoopPath.
	LoopPath string
	Earlier  bool
	// Session is the session of the run the step is on.
	Session  int
	Status   string
	Loops    int
	Accepted *bool
	Error    string
	Outcome  string
	Started  *time.Time
	Finished *time.Time
	Model    string
	Brief    string
	Input    string
	Output   string
	Tokens   *events.Tokens
	Changes  *events.Changes
	// Files is the last list an event carried.
	Files    *events.Files
	Waiting  string
	Retry    int
	Feedback string
	// Failover says how a failure was handled when on_fail did not apply.
	// No event carries it: only a step read from the run's record has it.
	Failover string
	// SessionWhy is why the step's agent got a new session.
	SessionWhy string
	// Log, OutputLog and StartState point to the step run's log folder,
	// output.log and start-state.json, relative to the run folder.
	Log        string
	OutputLog  string
	StartState string
	Outputs    map[string]any
	Tools      int
	// Note is the operator's latest note on the step, cut.
	Note string
	// Decision is what the run last decided about the step's run: a gate's
	// verdict, a skip, a failure, a person's retry or a loop going round.
	Decision string
	// Items are a for_each step's items of the run it is on, by index.
	Items []*Item
	// Attempts are the runs the step made before, the first and the
	// latest; Dropped counts the others.
	Attempts []Attempt
	Dropped  int
	// Cut are the runs, as Loops counts them, that started and that a
	// send-back cut short, which no attempt keeps. A run the engine began
	// that never started, as one that waited for a slot or was skipped, is
	// in neither.
	Cut []int
	// Rounds are a looprail step's loops, oldest first, the one it is on
	// last.
	Rounds []Round
}

// Item is one item of a for_each step.
type Item struct {
	Index int
	// Label is the item's value, as JSON.
	Label      string
	Status     string
	Error      string
	Outcome    string
	Started    *time.Time
	Finished   *time.Time
	Model      string
	Output     string
	Tokens     *events.Tokens
	Outputs    map[string]any
	Log        string
	OutputLog  string
	StartState string
	Tools      int
	// Attempts are the item's tries before, the first and the latest;
	// Dropped counts the others.
	Attempts []Attempt
	Dropped  int
}

// Attempt is one run a step, or an item, made before the one it is on.
type Attempt struct {
	// Kind is KindRetry, KindIteration or KindInterrupted.
	Kind string
	// Loop is the run of the step the attempt was, as Loops counts them,
	// and Session the session it ran in; an item's attempts have neither.
	Loop    int
	Session int
	// Retry and Feedback say which retry of a person's the attempt was,
	// and what they said.
	Retry      int
	Feedback   string
	Status     string
	Started    *time.Time
	Finished   *time.Time
	Output     string
	Error      string
	Outcome    string
	Outputs    map[string]any
	Decision   string
	Log        string
	OutputLog  string
	StartState string
	// Items are a for_each step's items in that run.
	Items []*Item
}

var itemIndex = regexp.MustCompile(`(@\d+)?\[\d+\]|@\d+/`)

// PathOf is the step a name from the events is drawn as: a looprail
// step's item, as checks[1]/probe, is drawn once, as checks/probe, and so
// is each of its loops, as checks@2[1]/probe.
func PathOf(name string) string {
	return itemIndex.ReplaceAllStringFunc(name, func(m string) string {
		if strings.HasSuffix(m, "/") {
			return "/"
		}
		return ""
	})
}

// Settled says a status is passed, failed or skipped.
func Settled(status string) bool {
	return status == Passed || status == Failed || status == Skipped
}

// named is the step name, made on first use.
func (m *Run) named(name string) *Step {
	if s := m.Step(name); s != nil {
		return s
	}
	path := PathOf(name)
	s := &Step{Name: name, Path: path, Kind: m.kind(path), Status: Pending, Session: m.Session}
	m.index[name] = len(m.Steps)
	m.Steps = append(m.Steps, s)
	return s
}

func (m *Run) step(ev *events.Step, c *Change) {
	m.changes(ev.Run, c)
	if m.routed(ev, c) {
		s := m.earlierStep(ev)
		c.earlier(s.Name)
		m.applyTo(s, ev)
		m.heard(ev)
		return
	}
	s := m.named(ev.Step)
	c.step(s.Name)
	if ev.LoopPath != "" {
		s.LoopPath = ev.LoopPath
	}
	m.ownLoop(s, ev, c)
	m.applyTo(s, ev)
	m.heard(ev)
	m.settleQuestions(ev, c)
	m.closeAsked(c)
}

func (m *Run) applyTo(s *Step, ev *events.Step) {
	if ev.Item != nil {
		s.applyItem(ev)
	} else {
		s.apply(ev, m.Session)
	}
	if m.looprail(s) {
		s.round(ev)
	}
}

// apply takes a step's own event, in session.
func (s *Step) apply(ev *events.Step, session int) {
	earlier := s.Session < session
	if !earlier && s.Status == Running && s.Started != nil && ev.Status == Pending && ev.Started == nil {
		s.Cut = append(s.Cut, s.Loops)
		// The cut run's items go with it: no attempt keeps them.
		s.Items = nil
	}
	// A continued run sends once each step its checkpoint marks finished,
	// settled and with no start: it is what the session before left.
	restored := earlier && ev.Started == nil && Settled(ev.Status) && Settled(s.Status) && s.Started != nil
	kind := attemptKind(s.Status, s.Started, ev.Started)
	if kind == "" && earlier && s.Started != nil && !restored && !sameTime(s.Started, ev.Started) {
		kind = KindInterrupted
	}
	ran := s.Session
	s.Session = session
	if restored {
		s.Status, s.Loops, s.Accepted = ev.Status, ev.Loops, ev.Accepted
		if ev.Outputs != nil {
			s.Outputs = ev.Outputs
		}
		s.Note = cmpStr(ev.Note, s.Note)
		return
	}
	if kind != "" {
		s.Attempts = keepAttempt(s.Attempts, &s.Dropped, Attempt{Kind: kind, Loop: s.Loops, Session: ran, Retry: s.Retry, Feedback: s.Feedback,
			Status: s.Status, Started: s.Started, Finished: s.Finished, Output: s.Output, Error: s.Error, Outcome: s.Outcome, Outputs: s.Outputs,
			Decision: s.Decision, Log: s.Log, OutputLog: s.OutputLog, StartState: s.StartState, Items: s.Items})
		s.Output, s.Input, s.Model, s.Decision, s.Log, s.OutputLog, s.StartState, s.SessionWhy = "", "", "", "", "", "", "", ""
		s.Outputs, s.Items, s.Tokens = nil, nil, nil
	}
	was, loops, retry := s.Status, s.Loops, s.Retry
	s.Status, s.Loops, s.Accepted, s.Error, s.Outcome = ev.Status, ev.Loops, ev.Accepted, ev.Error, ev.Outcome
	s.Retry, s.Feedback = ev.Retry, ev.Feedback
	s.Started, s.Finished = ev.Started, ev.Finished
	s.Model, s.Brief, s.Input, s.Output = cmpStr(ev.Model, s.Model), cmpStr(ev.Brief, s.Brief), cmpStr(ev.Input, s.Input), cmpStr(ev.Output, s.Output)
	s.SessionWhy, s.Log, s.OutputLog = cmpStr(ev.Session, s.SessionWhy), cmpStr(ev.Log, s.Log), cmpStr(ev.OutputLog, s.OutputLog)
	s.StartState = cmpStr(ev.StartState, s.StartState)
	if ev.Tokens != nil {
		s.Tokens = ev.Tokens
	}
	if ev.Changes != nil {
		s.Changes = ev.Changes
	}
	if ev.Files != nil {
		s.Files = ev.Files
	}
	if ev.Outputs != nil {
		s.Outputs = ev.Outputs
	}
	s.Waiting = ev.Waiting
	s.Tools = max(s.Tools, ev.Tools)
	s.Note = cmpStr(ev.Note, s.Note)
	if d := decision(s, was, loops, retry); d != "" {
		s.Decision = d
	}
}

// applyItem takes the event of one of the step's items.
func (s *Step) applyItem(ev *events.Step) {
	it := s.item(*ev.Item)
	if kind := attemptKind(it.Status, it.Started, ev.Started); kind != "" {
		it.Attempts = keepAttempt(it.Attempts, &it.Dropped, Attempt{Kind: kind, Status: it.Status, Started: it.Started, Finished: it.Finished,
			Output: it.Output, Error: it.Error, Outcome: it.Outcome, Outputs: it.Outputs, Log: it.Log, OutputLog: it.OutputLog, StartState: it.StartState})
		it.Output, it.Outputs, it.Log, it.OutputLog, it.StartState = "", nil, "", "", ""
	}
	it.Status, it.Error, it.Outcome = ev.Status, ev.Error, ev.Outcome
	it.Started, it.Finished = ev.Started, ev.Finished
	it.Model, it.Output, it.Label = cmpStr(ev.Model, it.Model), cmpStr(ev.Output, it.Output), cmpStr(ev.Label, it.Label)
	it.Log, it.OutputLog, it.StartState = cmpStr(ev.Log, it.Log), cmpStr(ev.OutputLog, it.OutputLog), cmpStr(ev.StartState, it.StartState)
	if ev.Tokens != nil {
		it.Tokens = ev.Tokens
	}
	if ev.Outputs != nil {
		it.Outputs = ev.Outputs
	}
	it.Tools = max(it.Tools, ev.Tools)
}

// Item is the step's item i, nil when no event named it.
func (s *Step) Item(i int) *Item {
	for _, it := range s.Items {
		if it.Index == i {
			return it
		}
	}
	return nil
}

func (s *Step) item(i int) *Item {
	if it := s.Item(i); it != nil {
		return it
	}
	it := &Item{Index: i, Status: Pending}
	s.Items = append(s.Items, it)
	slices.SortFunc(s.Items, func(a, b *Item) int { return a.Index - b.Index })
	return it
}

func keepAttempt(attempts []Attempt, dropped *int, a Attempt) []Attempt {
	attempts = append(attempts, a)
	if len(attempts) > KeptAttempts {
		attempts = slices.Delete(attempts, 1, 2)
		*dropped++
	}
	return attempts
}

// attemptKind says whether an event, starting at next, begins a new run
// after a settled one, in status since old: a retry after a failure, or a
// loop's next iteration after a pass. A running step sent back to pending,
// as a reset does, is cut short: no attempt keeps it, and its step's Cut
// names its run.
func attemptKind(status string, old, next *time.Time) string {
	if old == nil || next != nil && old.Equal(*next) {
		return ""
	}
	switch status {
	case Failed:
		return KindRetry
	case Passed, Skipped:
		return KindIteration
	}
	return ""
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// gate says the step is a gate: the design says so, or its events say
// whether it accepted.
func (s *Step) gate() bool {
	return strings.HasSuffix(s.Kind, "gate") || s.Accepted != nil
}

// decision is what the run decided about s, which went from status was,
// after loops runs and retry retries, to where it is now, or "" when it
// decided nothing.
func decision(s *Step, was string, loops, retry int) string {
	switch {
	case s.Retry > retry:
		if s.Feedback == "" {
			return fmt.Sprintf("retried by a person: retry %d", s.Retry)
		}
		return fmt.Sprintf("retried by a person: retry %d, saying %q", s.Retry, s.Feedback)
	case s.Loops > loops && loops > 0 && s.Status == Running:
		return fmt.Sprintf("runs again: run %d", s.Loops)
	case s.Status == was:
		return ""
	case s.Status == Skipped:
		return strings.TrimSuffix("skipped: "+s.Outcome, ": ")
	case s.Status == Failed:
		first, _, _ := strings.Cut(s.Error, "\n")
		return strings.TrimSuffix("failed: "+first, ": ")
	case s.Status == Passed && s.gate():
		if s.Accepted != nil && *s.Accepted {
			return "accepted"
		}
		return "rejected"
	case s.Status == Passed && s.Kind == spec.KindDecisionModel && s.Output != "":
		return "decided: " + s.Output
	}
	return ""
}

// Again says the step ran before the run it is on: a run it keeps, one it
// no longer keeps, or one a send-back cut short.
func (s *Step) Again() bool {
	return len(s.Attempts) > 0 || s.Dropped > 0 || len(s.Cut) > 0
}

// RunRef is one run of a step a front end can show.
type RunRef struct {
	// Attempt is the run's index in the step's Attempts, -1 for the run it
	// is on.
	Attempt int
	// N is the run of the step, as Loops counts them, and Retry the
	// person's retry within it.
	N      int
	Retry  int
	Status string
}

// Runs are the runs of the step a front end can show, oldest first, the
// one it is on last; none while it kept no attempt. A step sent back and
// not started again waits for its next run, which the engine counts once
// it starts it; a person's retry stays in its run.
func (s *Step) Runs() []RunRef {
	if len(s.Attempts) == 0 {
		return nil
	}
	out := make([]RunRef, 0, len(s.Attempts)+1)
	for i, a := range s.Attempts {
		out = append(out, RunRef{Attempt: i, N: a.Loop, Retry: a.Retry, Status: a.Status})
	}
	last := s.Attempts[len(s.Attempts)-1]
	cur := RunRef{Attempt: -1, N: s.Loops, Retry: s.Retry, Status: s.Status}
	if s.Status == Pending && s.Started == nil && s.Retry <= last.Retry {
		cur.N, cur.Retry = s.Loops+1, 0
	}
	return append(out, cur)
}

// Backs counts the runs of a gate that sent its run back: each kept run
// that failed, or was rejected by a gate whose on_fail goes ahead, and was
// not followed by a person's retry. More says runs are no longer kept, so
// the count is at least n.
func (s *Step) Backs() (n int, more bool) {
	for i, a := range s.Attempts {
		next := s.Retry
		if i+1 < len(s.Attempts) {
			next = s.Attempts[i+1].Retry
		}
		if (a.Status == Failed || a.Outcome == OutcomeRejected) && next <= a.Retry {
			n++
		}
	}
	return n, s.Dropped > 0
}

// Stopped says the item failed because the engine cancelled it when
// another item failed: it was stopped, not wrong.
func (it *Item) Stopped() bool {
	return it.Status == Failed && strings.Contains(it.Error, "context canceled")
}

// Label is the name a front end shows for an item, from its value as JSON:
// a string is itself, an object its short words, as eu-west/b, and an item
// with no value item i.
func Label(raw string, i int) string {
	if raw == "" {
		return fmt.Sprintf("item %d", i)
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	switch v := v.(type) {
	case string:
		return v
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var words, short []string
		for _, k := range keys {
			switch w := v[k].(type) {
			case string:
				words = append(words, w)
			case float64:
				words = append(words, fmt.Sprint(w))
			default:
				continue
			}
			if w := words[len(words)-1]; len([]rune(w)) <= 20 {
				short = append(short, w)
			}
		}
		switch {
		case len(short) > 0:
			return strings.Join(short[:min(3, len(short))], "/")
		case len(words) > 0:
			return words[0]
		}
	}
	return raw
}

func (s *Step) clone() *Step {
	out := *s
	out.Items = cloneItems(s.Items)
	out.Cut = slices.Clone(s.Cut)
	out.Rounds = slices.Clone(s.Rounds)
	out.Attempts = cloneAttempts(s.Attempts)
	return &out
}

func cloneItems(items []*Item) []*Item {
	if items == nil {
		return nil
	}
	out := make([]*Item, len(items))
	for i, it := range items {
		cp := *it
		cp.Attempts = cloneAttempts(it.Attempts)
		out[i] = &cp
	}
	return out
}

func cloneAttempts(attempts []Attempt) []Attempt {
	out := slices.Clone(attempts)
	for i := range out {
		out[i].Items = cloneItems(out[i].Items)
	}
	return out
}
