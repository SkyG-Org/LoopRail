package engine

import (
	"context"
	"fmt"
	"io"
	"sync"
)

// proposing is the Attention a unit asks through in a run whose operator
// proposes answers or watches for stuck units. Every question a unit asks
// takes the unit as waiting for a person until it is answered, so the
// operator never finds it stuck. An agent's question also goes to the
// operator once it is posted, and the run never waits for it: the proposal,
// when it lands while the question is open, revises the question under its
// id. The answer cancels a proposal still being made.
type proposing struct {
	Attention
	p       Proposer
	w       Waiter
	reviser Reviser
	output  io.Writer
}

// unitAttention is the Attention a unit asks through: the run's, wrapped in
// proposing when its operator proposes answers or waits with a unit.
func (r *run) unitAttention() Attention {
	p, pok := r.e.Operator.(Proposer)
	w, wok := r.e.Operator.(Waiter)
	if r.e.Attention == nil || (!pok && !wok) {
		return r.e.Attention
	}
	rv, _ := r.e.Attention.(Reviser)
	return &proposing{Attention: r.e.Attention, p: p, w: w, reviser: rv, output: r.output}
}

func (a *proposing) Ask(ctx context.Context, q Question) (Answer, error) {
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if a.w != nil {
		a.w.Waits(pctx, q)
	}
	if q.Source != SourceAgent || a.p == nil {
		return a.Attention.Ask(ctx, q)
	}
	open := &openQuestion{q: q, reviser: a.reviser}
	open.q.Sent = nil
	sent := q.Sent
	var once sync.Once
	q.Sent = func(id string) {
		if sent != nil {
			sent(id)
		}
		once.Do(func() { go a.propose(pctx, open) })
	}
	answer, err := a.Attention.Ask(ctx, q)
	open.close()
	return answer, err
}

// Revise passes a revision of a question on, so a unit's Attention revises
// as the run's does.
func (a *proposing) Revise(q Question) {
	if a.reviser != nil {
		a.reviser.Revise(q)
	}
}

// propose has the operator propose an answer to open's question and lands
// it.
func (a *proposing) propose(ctx context.Context, open *openQuestion) {
	p, err := a.p.Propose(ctx, open.question())
	switch {
	case err != nil && ctx.Err() == nil:
		fmt.Fprintf(a.output, "looprail: step %s: the operator's proposal failed: %v\n", open.q.Step, err)
	case err == nil && p != nil:
		open.land(p)
	}
}

// openQuestion is an agent's question while it waits for its answer.
type openQuestion struct {
	reviser Reviser

	mu     sync.Mutex
	q      Question
	closed bool
}

func (o *openQuestion) question() Question {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.q
}

// land revises the question with p while it is open. A proposal whose
// value the question's check refuses is dropped: the question carries
// none.
func (o *openQuestion) land(p *Proposal) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed || o.reviser == nil {
		return
	}
	if p.Value == nil && p.Text == "" {
		return
	}
	if p.Value != nil && o.q.Check != nil && o.q.Check(Answer{Values: p.Value}) != nil {
		return
	}
	o.q.Proposal = p
	o.reviser.Revise(o.q)
}

// close marks the question answered, or no longer asked.
func (o *openQuestion) close() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
}
