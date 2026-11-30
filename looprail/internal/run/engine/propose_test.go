package engine

import (
	"context"
	"io"
	"testing"
	"time"
)

// fakeProposer proposes p once release is closed, when it is set, and hands
// each question it is asked to propose on to asked and each cancelled
// proposal to cancelled.
type fakeProposer struct {
	fakeOperator
	p         *Proposal
	release   chan struct{}
	proposing chan Question
	cancelled chan struct{}
}

func newFakeProposer(p *Proposal, release chan struct{}) *fakeProposer {
	return &fakeProposer{p: p, release: release, proposing: make(chan Question, 1), cancelled: make(chan struct{}, 1)}
}

func (o *fakeProposer) Propose(ctx context.Context, q Question) (*Proposal, error) {
	o.proposing <- q
	if o.release != nil {
		select {
		case <-o.release:
		case <-ctx.Done():
			o.cancelled <- struct{}{}
			return nil, ctx.Err()
		}
	}
	return o.p, nil
}

// posting is a revising Attention that posts each question under q1, as
// a front end does.
type posting struct{ *revising }

func (a posting) Ask(ctx context.Context, q Question) (Answer, error) {
	a.asked <- q
	if q.Sent != nil {
		q.Sent("q1")
	}
	select {
	case ans := <-a.answers:
		return ans, nil
	case <-ctx.Done():
		return Answer{}, ctx.Err()
	}
}

func agentQuestion() Question {
	return Question{Step: "code", Ask: "Which?", Source: SourceAgent, Kind: QuestionChoice, Options: []Option{{ID: "a"}, {ID: "b"}},
		Check: func(a Answer) error {
			if a.Values != "a" && a.Values != "b" {
				return &BadAnswer{Field: "values", Msg: "not an option"}
			}
			return nil
		}}
}

// ask asks q through a's Ask on a goroutine of its own, and returns where
// its answer arrives.
func ask(a Attention, q Question) chan Answer {
	got := make(chan Answer, 1)
	go func() {
		ans, _ := a.Ask(context.Background(), q)
		got <- ans
	}()
	return got
}

func TestTheOperatorsProposalRevisesAnAgentsQuestion(t *testing.T) {
	att := posting{newRevising()}
	op := newFakeProposer(&Proposal{Value: "b", Text: "b fits", Evidence: "the plan"}, nil)
	a := &proposing{Attention: att, p: op, reviser: att, output: io.Discard}
	got := ask(a, agentQuestion())
	next(t, att.asked, "question")
	if q := next(t, op.proposing, "proposal"); q.Step != "code" || q.Source != SourceAgent {
		t.Fatalf("proposing on %+v", q)
	}
	rev := next(t, att.revised, "revision")
	if rev.Step != "code" || rev.Proposal == nil || rev.Proposal.Value != "b" || rev.Proposal.Text != "b fits" || rev.Kind != QuestionChoice {
		t.Fatalf("revised %+v", rev)
	}
	select {
	case ans := <-got:
		t.Fatalf("Ask returned %+v before a person answered", ans)
	default:
	}
	att.answers <- Answer{Values: "a"}
	if ans := <-got; ans.Values != "a" {
		t.Fatalf("answer %+v", ans)
	}
}

func TestAnAnswerCancelsTheOperatorsProposal(t *testing.T) {
	att := posting{newRevising()}
	release := make(chan struct{})
	op := newFakeProposer(&Proposal{Value: "b"}, release)
	a := &proposing{Attention: att, p: op, reviser: att, output: io.Discard}
	got := ask(a, agentQuestion())
	next(t, att.asked, "question")
	next(t, op.proposing, "proposal")
	att.answers <- Answer{Values: "a"}
	<-got
	select {
	case <-op.cancelled:
	case <-time.After(10 * time.Second):
		t.Fatal("the proposal was not cancelled")
	}
	select {
	case q := <-att.revised:
		t.Fatalf("revised after the answer: %+v", q)
	default:
	}
}

func TestAProposalOfTheWrongShapeNeverReachesTheQuestion(t *testing.T) {
	att := newRevising()
	open := &openQuestion{q: agentQuestion(), reviser: att}
	open.land(&Proposal{Value: "c", Text: "c"})
	open.land(&Proposal{})
	open.close()
	open.land(&Proposal{Value: "a"})
	select {
	case q := <-att.revised:
		t.Fatalf("revised with %+v", q.Proposal)
	default:
	}
}

func TestOnlyAnAgentsQuestionGetsAProposal(t *testing.T) {
	att := posting{newRevising()}
	op := newFakeProposer(&Proposal{Value: "b"}, nil)
	a := &proposing{Attention: att, p: op, reviser: att, output: io.Discard}
	got := ask(a, Question{Step: "review", Ask: "Ship it?", Choices: []string{"yes", "no"}})
	next(t, att.asked, "question")
	att.answers <- Answer{Action: "yes"}
	<-got
	select {
	case q := <-op.proposing:
		t.Fatalf("proposed on %+v", q)
	default:
	}
}

func TestAUnitAsksTheRunsAttentionWithNoProposer(t *testing.T) {
	att := newRevising()
	for _, op := range []Operator{nil, &fakeOperator{}} {
		r := &run{e: &Engine{Attention: att, Operator: op}}
		if got := r.unitAttention(); got != Attention(att) {
			t.Errorf("operator %T: a unit asks through %T", op, got)
		}
	}
	r := &run{e: &Engine{Attention: att, Operator: newFakeProposer(nil, nil)}}
	if _, ok := r.unitAttention().(*proposing); !ok {
		t.Error("a unit of a run whose operator proposes does not ask through proposing")
	}
}

// fakeWaiter hands each question a unit waits on to waiting, and closes
// done once the unit no longer waits.
type fakeWaiter struct {
	fakeOperator
	waiting chan Question
	done    chan struct{}
}

func (o *fakeWaiter) Waits(ctx context.Context, q Question) {
	o.waiting <- q
	context.AfterFunc(ctx, func() { close(o.done) })
}

// TestAUnitWaitsForAPersonWhileAnyQuestionOfItsWaits finds a question no
// agent asked, such as a human step's, takes its unit as waiting for a
// person until it is answered, with no proposal.
func TestAUnitWaitsForAPersonWhileAnyQuestionOfItsWaits(t *testing.T) {
	att := posting{newRevising()}
	op := &fakeWaiter{waiting: make(chan Question, 1), done: make(chan struct{})}
	r := &run{e: &Engine{Attention: att, Operator: op}, output: io.Discard}
	a := r.unitAttention()
	got := ask(a, Question{Step: "approve", Ask: "Ship it?", Choices: []string{"yes", "no"}})
	if q := next(t, op.waiting, "wait"); q.Step != "approve" {
		t.Fatalf("waiting on %+v", q)
	}
	next(t, att.asked, "question")
	select {
	case <-op.done:
		t.Fatal("the unit stopped waiting before a person answered")
	default:
	}
	att.answers <- Answer{Action: "yes"}
	<-got
	select {
	case <-op.done:
	case <-time.After(10 * time.Second):
		t.Fatal("the unit still waits once a person answered")
	}
}
