package flow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// OperatorObserver is a Front that hears every thing the run's operator
// does, those it does about the steps of looprail steps' runs included,
// after it is recorded. Operator must not block.
type OperatorObserver interface {
	Operator(engine.OperatorEvent)
}

// Operator is a run's operator as flow wires it: the engine hands it each
// failure question, and it hears every step change of the run and of its
// looprail steps' runs.
type Operator interface {
	engine.Operator
	engine.Observer
}

// OperatorFront is a Front that holds the run's operator, to put a
// person's questions and reflections to it.
type OperatorFront interface {
	SetOperator(operator.Handle)
}

// OperatorSeat is what a run gives the operator it makes: the run folder,
// the looprail, the run's slots, and Emit, which records each OperatorEvent
// in the run record, or in the run folder once the record finished, and
// hands it to the front end. Watch is the front end when it follows the
// operator at work, nil otherwise.
type OperatorSeat struct {
	Dir   string
	File  *spec.File
	Slots *engine.Slots
	Emit  func(engine.OperatorEvent)
	Watch operator.Watcher
}

// ender is an Operator that stops as its run ends, after its final note.
type ender interface {
	End(ctx context.Context, code int)
}

// operatorSink is the Emit of a run's OperatorSeat.
func operatorSink(dir string, rec *rundir.Record, front Front) func(engine.OperatorEvent) {
	oo, _ := front.(OperatorObserver)
	return func(ev engine.OperatorEvent) {
		if !rec.Operator(ev) {
			rundir.AppendOperator(dir, ev)
		}
		if oo != nil {
			oo.Operator(ev)
		}
	}
}

// newOperator makes the operator of a top run whose file enables one. One
// that cannot be made is recorded as failed, and the run goes on without.
func newOperator(s OperatorSeat) Operator {
	op, err := oprun.New(oprun.Config{Dir: s.Dir, File: s.File, Emit: s.Emit, Slots: s.Slots, Watch: s.Watch})
	if err != nil {
		s.Emit(engine.OperatorEvent{Kind: engine.OperatorFailed, Text: err.Error()})
		return nil
	}
	return op
}

// childOperator is the operator of the run whose looprail step runs a
// child run, which shows the child's steps under the looprail step's name,
// as prefixed does for the front end.
type childOperator struct {
	op     Operator
	prefix string
}

func (c childOperator) Investigate(ctx context.Context, q engine.Question) (*engine.OperatorResponse, error) {
	q.Step = c.prefix + q.Step
	return c.op.Investigate(ctx, q)
}

// Record passes on what the child's run did with the operator's proposals,
// named under the looprail step, when the run's operator records it.
func (c childOperator) Record(ev engine.OperatorEvent) {
	if rec, ok := c.op.(engine.OperatorRecorder); ok {
		ev.Step = c.prefix + ev.Step
		rec.Record(ev)
	}
}

// Changed passes the child's step event on with the child's steps, each
// named under the looprail step.
func (c childOperator) Changed(ev engine.Event, steps []engine.StepState) {
	ev.Step = c.prefix + ev.Step
	named := slices.Clone(steps)
	for i := range named {
		named[i].Name = c.prefix + named[i].Name
	}
	c.op.Changed(ev, named)
}

// Live passes what a step of the child does on, named under the looprail
// step, when the operator hears it.
func (c childOperator) Live(step string, item *int, kind engine.LiveKind, text string) {
	if l, ok := c.op.(engine.LiveObserver); ok {
		l.Live(c.prefix+step, item, kind, text)
	}
}

// Answers is a mailbox for answers to a run's open questions that come from
// outside its front end, such as from looprail answer. A question is open in
// it, by the id its record gave it, from being asked until it is answered
// either way. A looprail step's run takes none: its questions are answered
// through the front end. The zero value is ready to use.
type Answers struct {
	mu   sync.Mutex
	open map[string]*mailbox
}

type mailbox struct {
	q      engine.Question
	answer chan engine.Answer
}

// Put answers the open question id with a. It fails when that question is
// not open, when a names no action and has no text, or when it names an
// action the question does not offer.
func (m *Answers) Put(id string, a engine.Answer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	box, ok := m.open[id]
	switch {
	case !ok:
		return fmt.Errorf("question %s is not open", id)
	case a.Action == "" && a.Text == "":
		return errors.New("an answer needs an action or text")
	case a.Action != "" && !slices.Contains(box.q.Choices, a.Action):
		return fmt.Errorf("question %s does not offer %q: choose %v", id, a.Action, box.q.Choices)
	}
	delete(m.open, id)
	box.answer <- a
	return nil
}

// wait opens the question id and returns where its answer arrives.
func (m *Answers) wait(id string, q engine.Question) <-chan engine.Answer {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.open == nil {
		m.open = map[string]*mailbox{}
	}
	box := &mailbox{q: q, answer: make(chan engine.Answer, 1)}
	m.open[id] = box
	return box.answer
}

// revise replaces the open question id with q, so Put checks q's choices.
func (m *Answers) revise(id string, q engine.Question) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if box, ok := m.open[id]; ok {
		box.q = q
	}
}

func (m *Answers) withdraw(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.open, id)
}
