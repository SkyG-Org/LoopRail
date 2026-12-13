package std

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

var _ operator.Watcher = (*Std)(nil)

// opState is the run's operator, nil while the run has none, and the ids
// of the replies whose turns an operator_turn event named.
type opState struct {
	mu     sync.Mutex
	handle operator.Handle
	turned map[string]bool
}

// SetOperator takes the run's operator, to which operator replies go. It
// makes Std a flow.OperatorFront.
func (s *Std) SetOperator(h operator.Handle) {
	s.op.mu.Lock()
	s.op.handle = h
	s.op.mu.Unlock()
	s.changeRun(func(r *events.Run) { r.Operator = h != nil })
}

// OperatorWork sends the operator's running turns and its queue, with the
// oldest running turn as current too. It makes Std an operator.Watcher.
func (s *Std) OperatorWork(w operator.Work) {
	if !s.runEvents {
		return
	}
	ev := events.OperatorWork{Event: "operator_work"}
	for _, r := range w.Running {
		ev.Running = append(ev.Running, turn(r))
	}
	if len(ev.Running) > 0 {
		t := ev.Running[0]
		ev.Current = &t
	}
	for _, r := range w.Queue {
		ev.Queue = append(ev.Queue, turn(r))
	}
	s.emit(ev)
}

// OperatorLine sends nothing: the operator appends each line of its turn
// to the turn's folder, where a reader follows it.
func (s *Std) OperatorLine(string, int, string, string) {}

// OperatorTurn sends a turn that ended, or left the queue.
func (s *Std) OperatorTurn(r operator.TurnRecord) {
	if r.Reply != "" {
		s.op.mu.Lock()
		if s.op.turned == nil {
			s.op.turned = map[string]bool{}
		}
		s.op.turned[r.Reply] = true
		s.op.mu.Unlock()
	}
	if s.runEvents {
		s.emit(events.OperatorTurn{Event: "operator_turn", Turn: turn(r)})
	}
}

func turn(r operator.TurnRecord) events.Turn {
	t := events.Turn{ID: r.ID, Kind: string(r.Kind), Step: r.Step, Item: r.Item, Steps: r.Steps, Ask: r.Ask, Queued: r.Queued, Started: r.Started,
		Ended: r.Ended, Outcome: r.Outcome, Verdict: r.Verdict, Error: r.Error, Reply: r.Reply}
	if r.N > 0 {
		t.Dir = operator.TurnRel(r.N)
	}
	return t
}

// operatorReply puts an operator reply to the run's operator. An ask or a
// reflect runs in the background, and its outcome is the operator_turn of
// its turn; it is refused only when it failed before a turn named it.
func (s *Std) operatorReply(_ json.RawMessage, line []byte) {
	var r events.OperatorReply
	if err := json.Unmarshal(line, &r); err != nil {
		s.refuseReply(line, badInput("operator", `an operator reply is {"operator":"ask","question":"..."}, {"operator":"reflect"} or {"operator":"stop","turn":"<turn id>"}`))
		return
	}
	switch {
	case r.Operator == events.OperatorAsk && strings.TrimSpace(r.Question) == "":
		s.refuseReply(line, badInput("operator", "an ask needs a question"))
		return
	case r.Operator == events.OperatorStop && r.Turn == "":
		s.refuseReply(line, badInput("operator", "a stop needs the turn's id"))
		return
	case r.Operator != events.OperatorAsk && r.Operator != events.OperatorReflect && r.Operator != events.OperatorStop:
		s.refuseReply(line, badInput("operator", "operator is ask, reflect or stop"))
		return
	}
	s.op.mu.Lock()
	h := s.op.handle
	s.op.mu.Unlock()
	if h == nil {
		s.refuseReply(line, notWaiting("the run has no operator"))
		return
	}
	if r.Operator == events.OperatorStop {
		st, ok := h.(operator.Stopper)
		if !ok {
			s.refuseReply(line, refused("this run's operator cannot stop a turn"))
			return
		}
		if err := st.Stop(r.Turn); err != nil {
			s.refuseReply(line, refused(err.Error()))
		}
		return
	}
	go func() {
		ctx := operator.WithReply(s.ctx, r.ID)
		var err error
		if r.Operator == events.OperatorAsk {
			_, _, err = h.Ask(ctx, r.Question)
		} else {
			_, _, err = h.Reflect(ctx)
		}
		if err != nil && !s.turnNamed(r.ID) {
			s.refuseReply(line, refused(err.Error()))
		}
	}()
}

// turnNamed says an operator_turn named the reply id.
func (s *Std) turnNamed(id string) bool {
	s.op.mu.Lock()
	defer s.op.mu.Unlock()
	return id != "" && s.op.turned[id]
}
