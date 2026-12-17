// Package model is the view of a run every front end shows: a reducer of
// the --std events. Run takes the events in order, through Apply, and holds
// the run, its design, its steps with their items and attempts, the open
// requests and waits, the limits, the operator and each run's [state].
// Apply says what changed, so a front end redraws only that.
//
// The model keeps pointers to logs, never their content: a step's log folder
// and output log, a turn's dir. What it keeps of each list is bounded. It
// imports protocol/events and nothing under run/: a front end that follows a
// runner through attach drives it with attach.Adapter.
package model

import (
	"maps"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Bounds of what the model keeps.
const (
	// KeptAttempts is how many past attempts a step or an item keeps: the
	// first and the latest, so a long loop does not grow the model without
	// bound. Dropped counts the others.
	KeptAttempts = 5
	// KeptErrors is how many error events the model keeps, the latest.
	KeptErrors = 20
	// KeptOperatorEvents is how many operator events the model keeps, and
	// KeptTurns how many of the operator's ended turns.
	KeptOperatorEvents = 100
	KeptTurns          = 500
	// KeptStatuses is how many of the operator's earlier status updates
	// the model keeps beside its latest.
	KeptStatuses = 100
)

// Run is the view of one run, as its events tell it. Its fields are plain
// data: a front end reads them under the lock it applies events under, or
// reads a Clone. Apply never changes in place a value it got from an event,
// such as a step's Tokens or a question's Failure: it replaces it, so a
// Clone may share them.
type Run struct {
	// State is starting, running or done, as the run event says; empty
	// before any.
	State string
	// Session counts the run's sessions from 1: the first, and each
	// --continue, which begins with a run event in state starting.
	// Sessions are the ones that ended before the current one, oldest
	// first.
	Session  int
	Sessions []Session
	// Title is the run's title, and TitleBy who set it: operator or
	// person, whose title an operator event's never replaces.
	Title   string
	TitleBy string
	// Dir is the run folder; Logs and Checkpoint are relative to it.
	Dir        string
	Logs       string
	Checkpoint string
	// Inputs holds each run's input values, by the prefix its steps show
	// under: empty for the run itself, as checks[1]/ for a looprail step's.
	Inputs map[string]map[string]any
	// Pause is pausing or paused while a person has the run paused.
	Pause string
	// Controls says the run takes control replies, and Ask that it takes
	// operator replies.
	Controls bool
	Ask      bool
	// Resume is how to continue the run, when it stopped with its
	// checkpoint kept.
	Resume string
	// Signals are, on a run that stopped, the steps on until.signal that
	// keep a signal sent now, as its last run event has them.
	Signals []events.SignalKeeper
	// Exit and End are the done event's, nil and empty until it came.
	Exit *int
	End  string
	// Outputs are the looprail's outputs, by name, as the done event has them:
	// those of its [outputs] with a value. Nil until it came, and when there
	// are none.
	Outputs map[string]any
	// WaitMs is how long the session's wait steps waited on their
	// condition, in milliseconds, as the done event has it: zero until it
	// came. A live front end counts it as it goes with progress.Waits.Held.
	WaitMs int64
	// Changes is what the run's agents changed and read so far: the
	// largest count any event carried.
	Changes *events.Changes

	// Design is the looprail the run runs, nil until its event.
	Design *events.Design
	// Steps are the steps in the order the events first named them, the
	// file's steps first: of each looprail step, the steps of its latest
	// loop. Earlier are the steps of its loops before, named by their loop
	// paths, in the order they left Steps or were first named.
	Steps   []*Step
	Earlier []*Step
	// Requests are what the run waits for a person to answer, in the order
	// they were asked.
	Requests []*Request
	// Waits are the wait steps, and items, waiting on their condition, in
	// the order they began to wait. No person answers them.
	Waits []*Wait
	// Offered is the offer to update the files of an older spec major,
	// nil until its event. It stays once the offer closes, so a page that
	// opens after the run ended at it can say why.
	Offered *events.Migrate
	// Confirmed is the confirmation, and Asked the fields the inputs form
	// asked for, nil until their events. They stay once each closes, so a
	// page that opens after they were answered can say which input took
	// its default.
	Confirmed *events.Confirm
	Asked     []events.Field
	// Migrated is what the update of the files of an older spec major
	// wrote, nil until its event.
	Migrated *events.Migrated
	// Limits are the slots of each limit key, as the latest limits event
	// has them.
	Limits map[string]events.Limit
	// Operator is the run's operator, nil while the events named none.
	Operator *Operator
	// Errors are the latest error events, oldest first, but those about
	// the inputs form or the confirmation, which its request holds.
	Errors []events.Error
	// States are the runs' states, the run's own and each of its looprail
	// steps' runs', in the order their first state event came;
	// DroppedStates counts those no longer kept.
	States        []*State
	DroppedStates int

	index map[string]int
	// stateIndex indexes States by key.
	stateIndex map[string]int
	// earlier indexes Earlier by name, and loops holds the loop of each
	// looprail step whose run's steps Steps holds, by its name.
	earlier map[string]int
	loops   map[string]int
}

// Move is a step that left Steps for Earlier: its name before, and its
// name now, its loop path.
type Move struct {
	From, To string
}

// Session is how one session of the run ended.
type Session struct {
	N       int
	Exit    *int
	End     string
	Changes *events.Changes
}

// Change is what one event changed in the model.
type Change struct {
	// Run is set when the run's own fields changed, Session when the event
	// began a new session.
	Run     bool
	Session bool
	Design  bool
	// Steps names the steps that changed, each once. Earlier names the
	// steps of Earlier that changed or came, and Moved the steps that left
	// Steps for Earlier as their looprail step ran again.
	Steps    []string
	Earlier  []string
	Moved    []Move
	Requests bool
	Waits    bool
	Limits   bool
	Operator bool
	Errors   bool
	// States names the keys of the states that started or changed.
	States []string
}

// Empty says the event changed nothing.
func (c Change) Empty() bool {
	return !c.Run && !c.Session && !c.Design && len(c.Steps) == 0 && len(c.Earlier) == 0 && len(c.Moved) == 0 &&
		!c.Requests && !c.Waits && !c.Limits && !c.Operator && !c.Errors && len(c.States) == 0
}

func (c *Change) step(name string) {
	if !slices.Contains(c.Steps, name) {
		c.Steps = append(c.Steps, name)
	}
}

func (c *Change) earlier(name string) {
	if !slices.Contains(c.Earlier, name) {
		c.Earlier = append(c.Earlier, name)
	}
}

// New is the model of a run no event has reached yet.
func New() *Run {
	return &Run{index: map[string]int{}}
}

// Apply takes one event, a value or a pointer of a protocol/events type as
// events.Decode gives it, and says what it changed. A reply, or a value of
// no event's type, changes nothing.
func (m *Run) Apply(event any) Change {
	if m.index == nil {
		m.reindex()
	}
	var c Change
	switch ev := event.(type) {
	case events.Line:
		return m.Apply(ev.Value)
	case *events.Run:
		m.run(ev, &c)
	case *events.Design:
		m.Design = ev
		for _, s := range m.Steps {
			if k := m.kind(s.Path); k != "" && k != s.Kind {
				s.Kind = k
				c.step(s.Name)
			}
		}
		c.Design = true
	case *events.Step:
		m.step(ev, &c)
	case *events.Migrate:
		m.migrate(ev, &c)
	case *events.Migrated:
		m.migrated(ev, &c)
	case *events.Confirm:
		m.confirm(ev, &c)
	case *events.Inputs:
		m.inputs(ev, &c)
	case *events.Checkpoint:
		m.checkpoint(ev, &c)
	case *events.Proceed:
		m.proceed(ev, &c)
	case *events.Authorize:
		m.authorize(ev, &c)
	case *events.Question:
		m.question(ev, &c)
	case *events.Closed:
		m.closed(ev, &c)
	case *events.Error:
		m.error(ev, &c)
	case *events.Limits:
		m.Limits = ev.Limits
		c.Limits = true
	case *events.Operator:
		m.operatorEvent(ev, &c)
	case *events.OperatorWork:
		m.operatorWork(ev, &c)
	case *events.OperatorTurn:
		m.operatorTurn(ev, &c)
	case *events.State:
		m.state(ev, &c)
	case *events.Done:
		m.done(ev, &c)
	default:
		return m.applyValue(event)
	}
	return c
}

// applyValue applies an event given as a value, not a pointer.
func (m *Run) applyValue(event any) Change {
	switch ev := event.(type) {
	case events.Run:
		return m.Apply(&ev)
	case events.Design:
		return m.Apply(&ev)
	case events.Step:
		return m.Apply(&ev)
	case events.Migrate:
		return m.Apply(&ev)
	case events.Migrated:
		return m.Apply(&ev)
	case events.Confirm:
		return m.Apply(&ev)
	case events.Inputs:
		return m.Apply(&ev)
	case events.Checkpoint:
		return m.Apply(&ev)
	case events.Proceed:
		return m.Apply(&ev)
	case events.Question:
		return m.Apply(&ev)
	case events.Closed:
		return m.Apply(&ev)
	case events.Error:
		return m.Apply(&ev)
	case events.Limits:
		return m.Apply(&ev)
	case events.Operator:
		return m.Apply(&ev)
	case events.OperatorWork:
		return m.Apply(&ev)
	case events.OperatorTurn:
		return m.Apply(&ev)
	case events.State:
		return m.Apply(&ev)
	case events.Done:
		return m.Apply(&ev)
	}
	return Change{}
}

// run takes the run event. One in state starting after the run went on
// begins a new session: the steps stay, each keeping what it did in the
// sessions before, and what the run waited for closes, since a new
// session numbers its questions afresh.
func (m *Run) run(ev *events.Run, c *Change) {
	if ev.State == events.RunStarting && m.State != events.RunStarting {
		if m.Session > 0 {
			m.Sessions = append(m.Sessions, Session{N: m.Session, Exit: m.Exit, End: m.End, Changes: m.Changes})
			c.Session = true
		}
		m.Session++
		m.Exit, m.End, m.Changes, m.Outputs = nil, "", nil, nil
		if len(m.Requests) > 0 {
			m.Requests = nil
			c.Requests = true
		}
		m.dropWaits(c, func(*Wait) bool { return true })
		if m.Limits != nil {
			m.Limits = nil
			c.Limits = true
		}
		if m.Operator != nil && (len(m.Operator.Running) > 0 || len(m.Operator.Queue) > 0) {
			m.Operator.Running, m.Operator.Queue = nil, nil
			c.Operator = true
		}
	}
	m.State, m.Title, m.TitleBy, m.Dir, m.Logs, m.Checkpoint = ev.State, ev.Title, ev.TitleBy, ev.Dir, ev.Logs, ev.Checkpoint
	m.Inputs, m.Pause, m.Controls, m.Resume, m.Signals = ev.Inputs, ev.Pause, ev.Controls, ev.Resume, ev.Signals
	if m.Ask != ev.Operator {
		m.Ask = ev.Operator
		c.Operator = true
	}
	if ev.Operator && m.Operator == nil {
		m.operator()
		c.Operator = true
	}
	// Once the run's steps start, the inputs form and the checkpoint
	// question are answered.
	if ev.State != events.RunStarting {
		m.closeAsked(c)
	}
	c.Run = true
}

func (m *Run) done(ev *events.Done, c *Change) {
	exit := ev.Exit
	m.State, m.Exit, m.End = events.RunDone, &exit, ev.End
	m.Outputs = ev.Outputs
	m.WaitMs = ev.WaitMs
	m.changes(ev.Changes, c)
	m.Pause, m.Controls = "", false
	if len(m.Requests) > 0 {
		m.Requests = nil
		c.Requests = true
	}
	m.dropWaits(c, func(*Wait) bool { return true })
	c.Run = true
}

// changes keeps the run's largest changes and says when they moved.
func (m *Run) changes(next *events.Changes, c *Change) {
	if next == nil {
		return
	}
	latest := *next
	if old := m.Changes; old != nil {
		latest = events.Changes{Added: max(old.Added, next.Added), Removed: max(old.Removed, next.Removed),
			FilesEdited: max(old.FilesEdited, next.FilesEdited), FilesRead: max(old.FilesRead, next.FilesRead)}
		if latest == *old {
			return
		}
	}
	m.Changes = &latest
	c.Run = true
}

// Step is the step an event named, nil when none did: of a looprail
// step's run, the step of its latest loop, or by its loop path, as
// w@1[0]/probe, the step of an earlier one.
func (m *Run) Step(name string) *Step {
	if m.index == nil {
		m.reindex()
	}
	if i, ok := m.index[name]; ok {
		return m.Steps[i]
	}
	if i, ok := m.earlier[name]; ok {
		return m.Earlier[i]
	}
	return nil
}

func (m *Run) reindex() {
	m.index = make(map[string]int, len(m.Steps))
	for i, s := range m.Steps {
		m.index[s.Name] = i
	}
	m.earlier = make(map[string]int, len(m.Earlier))
	for i, s := range m.Earlier {
		m.earlier[s.Name] = i
	}
}

// kind is the kind the design gives the step at path, empty when it names
// none.
func (m *Run) kind(path string) string {
	if m.Design == nil {
		return ""
	}
	for _, d := range m.Design.Steps {
		if d.Step == path {
			return d.Kind
		}
	}
	return ""
}

// Clone is a copy of m that Apply on m leaves alone.
func (m *Run) Clone() *Run {
	out := *m
	out.Sessions = slices.Clone(m.Sessions)
	out.Errors = slices.Clone(m.Errors)
	out.Outputs = maps.Clone(m.Outputs)
	out.Steps = make([]*Step, len(m.Steps))
	for i, s := range m.Steps {
		out.Steps[i] = s.clone()
	}
	out.Earlier = make([]*Step, len(m.Earlier))
	for i, s := range m.Earlier {
		out.Earlier[i] = s.clone()
	}
	out.loops = maps.Clone(m.loops)
	out.States = make([]*State, len(m.States))
	for i, st := range m.States {
		out.States[i] = st.clone()
	}
	out.reindexStates()
	out.Requests = make([]*Request, len(m.Requests))
	for i, r := range m.Requests {
		cp := *r
		cp.Errors = slices.Clone(r.Errors)
		cp.Options = slices.Clone(r.Options)
		cp.Attachments = slices.Clone(r.Attachments)
		out.Requests[i] = &cp
	}
	out.Waits = make([]*Wait, len(m.Waits))
	for i, w := range m.Waits {
		cp := *w
		out.Waits[i] = &cp
	}
	if m.Operator != nil {
		op := *m.Operator
		op.Events = slices.Clone(op.Events)
		op.Running = slices.Clone(op.Running)
		op.Queue = slices.Clone(op.Queue)
		op.Turns = slices.Clone(op.Turns)
		op.Statuses = slices.Clone(op.Statuses)
		out.Operator = &op
	}
	out.reindex()
	return &out
}

// Executions are the steps drawn at a path, as checks/probe for every
// item's checks[1]/probe, in the order they were first named.
func (m *Run) Executions(path string) []*Step {
	var out []*Step
	for _, s := range m.Steps {
		if s.Path == path {
			out = append(out, s)
		}
	}
	return out
}

// statusOrder is the order a path's status takes its executions' in.
var statusOrder = []string{"running", "failed", "pending", "passed", "skipped"}

// Asking is the status of a step a request names.
const Asking = "asking"

// Status is the status a path shows: Asking when a request names a step
// at it, Waiting when a wait names a step at it and none of its executions
// is at work, else the first of running, failed, pending, passed and
// skipped any of its executions is in, else empty.
func (m *Run) Status(path string) string {
	for _, r := range m.Requests {
		if r.Path == path && r.Step != "" {
			return Asking
		}
	}
	execs := m.Executions(path)
	if slices.ContainsFunc(m.Waits, func(w *Wait) bool { return w.Path == path }) &&
		!slices.ContainsFunc(execs, m.working) {
		return Waiting
	}
	for _, st := range statusOrder {
		if slices.ContainsFunc(execs, func(s *Step) bool { return s.Status == st }) {
			return st
		}
	}
	return ""
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}
