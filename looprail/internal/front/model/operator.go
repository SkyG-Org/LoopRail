package model

import (
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// The states of the run's operator.
const (
	OperatorRunning   = "running"
	OperatorFailed    = "failed"
	OperatorReflected = "reflected"
)

// The kinds of operator event the model reads beyond keeping them.
const (
	operatorStarted = "started"
	operatorNote    = "note"
	operatorTitle   = "title"
	operatorReflect = "reflect"
	operatorFailed  = "failed"
)

// Operator is the run's operator, as its events tell it.
type Operator struct {
	// State is running, failed or reflected, and Error why it failed.
	State string
	Error string
	// Note is its latest note on the run itself, cut as the event cut it;
	// a step's latest is on the step.
	Note string
	// Events are its latest operator events, notes included, oldest
	// first, each with its text cut.
	Events []events.Operator
	// Running are the turns it takes now, oldest first, and Queue the
	// turns that wait for it. A turn's lines are in its Dir.
	Running []events.Turn
	Queue   []events.Turn
	// Turns are the turns that ended or left the queue, oldest first, one
	// per turn folder.
	Turns []events.Turn
}

// operator is the run's operator, made on first use.
func (m *Run) operator() *Operator {
	if m.Operator == nil {
		m.Operator = &Operator{State: OperatorRunning}
	}
	return m.Operator
}

func (m *Run) operatorEvent(ev *events.Operator, c *Change) {
	op := m.operator()
	op.Events = append(op.Events, *ev)
	if len(op.Events) > KeptOperatorEvents {
		op.Events = slices.Delete(op.Events, 0, len(op.Events)-KeptOperatorEvents)
	}
	c.Operator = true
	switch ev.Kind {
	case operatorStarted:
		op.State, op.Error = OperatorRunning, ""
	case operatorFailed:
		op.State, op.Error = OperatorFailed, ev.Text
	case operatorReflect:
		op.State = OperatorReflected
	case operatorTitle:
		// A run that sends run events sends the title on one first, and
		// a person's title stands over the operator's.
		if m.Title != ev.Text && m.TitleBy != events.TitleByPerson {
			m.Title, m.TitleBy = ev.Text, events.TitleByOperator
			c.Run = true
		}
	case operatorNote:
		if ev.Step == "" {
			op.Note = ev.Text
			return
		}
		s := m.named(ev.Step)
		s.Note = ev.Text
		c.step(s.Name)
	}
}

func (m *Run) operatorWork(ev *events.OperatorWork, c *Change) {
	op := m.operator()
	op.Running, op.Queue = ev.Running, ev.Queue
	// An older runner, or a replay, names one running turn as current.
	if len(op.Running) == 0 && ev.Current != nil {
		op.Running = []events.Turn{*ev.Current}
	}
	c.Operator = true
}

// operatorTurn keeps a turn that ended in place of an earlier one of its
// folder, as a continued run sends again the turns its folder holds.
func (m *Run) operatorTurn(ev *events.OperatorTurn, c *Change) {
	op := m.operator()
	t := ev.Turn
	if t.Dir != "" {
		op.Turns = slices.DeleteFunc(op.Turns, func(x events.Turn) bool { return x.Dir == t.Dir })
	}
	op.Turns = append(op.Turns, t)
	if len(op.Turns) > KeptTurns {
		op.Turns = slices.Delete(op.Turns, 0, len(op.Turns)-KeptTurns)
	}
	c.Operator = true
}
