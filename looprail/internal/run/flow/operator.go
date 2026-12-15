package flow

import (
	"context"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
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
// operator at work, nil otherwise. Ask is the front end, which the operator
// asks once the run's result is recorded whether to finish the turns it
// still has queued. Reports has it take the report turns of the Gen view,
// as Config.Reports says, with the settings gen.* of GenSettings.
type OperatorSeat struct {
	Dir         string
	File        *spec.File
	Slots       *engine.Slots
	Emit        func(engine.OperatorEvent)
	Watch       operator.Watcher
	Ask         engine.Attention
	Reports     bool
	GenSettings *userconfig.Gen
}

// ender is an Operator that stops as its run ends, after its final note:
// End returns once it stopped, and runs after the run's result is recorded.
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
	op, err := oprun.New(oprun.Config{Dir: s.Dir, File: s.File, Emit: s.Emit, Slots: s.Slots, Watch: s.Watch, Ask: s.Ask, Reports: s.Reports, GenSettings: s.GenSettings})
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

// Propose passes the question a child's agent asks on, named under the
// looprail step, when the run's operator proposes answers.
func (c childOperator) Propose(ctx context.Context, q engine.Question) (*engine.Proposal, error) {
	p, ok := c.op.(engine.Proposer)
	if !ok {
		return nil, nil
	}
	q.Step = c.prefix + q.Step
	return p.Propose(ctx, q)
}

// Waits passes on that a unit of the child waits for a person, named under
// the looprail step, when the run's operator watches for stuck units.
func (c childOperator) Waits(ctx context.Context, q engine.Question) {
	if w, ok := c.op.(engine.Waiter); ok {
		q.Step = c.prefix + q.Step
		w.Waits(ctx, q)
	}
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
