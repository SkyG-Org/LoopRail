package std

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
)

// checkpointState is where a continue reply goes while Resume or Proceed
// waits for one, nil otherwise, and asks the event that asked it:
// checkpoint or proceed.
type checkpointState struct {
	mu   sync.Mutex
	ch   chan bool
	asks string
}

// Resume sends the checkpoint event and waits for {"continue": true} or
// {"continue": false}.
func (s *Std) Resume(ctx context.Context, cp flow.CheckpointInfo) (bool, error) {
	finished := cp.Finished
	if finished == nil {
		finished = []string{}
	}
	return s.waitContinue(ctx, events.QuestionCheckpoint, events.Checkpoint{Event: "checkpoint", Dir: cp.Dir, Saved: cp.Saved, Finished: finished})
}

// Proceed sends the proceed event, which asks whether to continue from the
// checkpoint in dir although it no longer matches, for the reason why, and
// waits for the continue reply. It makes Std a flow.Cautious.
func (s *Std) Proceed(ctx context.Context, dir, why string) (bool, error) {
	return s.waitContinue(ctx, events.QuestionProceed, events.Proceed{Event: "proceed", Dir: dir, Why: why})
}

// waitContinue sends ev, the event asks names, and waits for the continue
// reply that answers it. The event goes out while the reply's place is
// held, so no reply read before it answers it.
func (s *Std) waitContinue(ctx context.Context, asks string, ev any) (bool, error) {
	ch := make(chan bool, 1)
	s.checkpoint.mu.Lock()
	s.checkpoint.ch, s.checkpoint.asks = ch, asks
	s.emit(ev)
	s.checkpoint.mu.Unlock()
	defer func() {
		s.checkpoint.mu.Lock()
		if s.checkpoint.ch == ch {
			s.checkpoint.ch, s.checkpoint.asks = nil, ""
		}
		s.checkpoint.mu.Unlock()
	}()
	select {
	case cont := <-ch:
		return cont, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.eof:
		return false, errClosed
	}
}

// continueReply hands a continue reply to Resume or Proceed. The first
// reply answers the open question, and closes it: a later one, or one
// whose question names another event, is not waited for. A reply with no
// question, as older producers send, answers whichever question is open,
// so only a reply that names its question is kept from answering the
// proceed event that follows a checkpoint event.
func (s *Std) continueReply(raw json.RawMessage, line []byte) {
	var cont bool
	if err := json.Unmarshal(raw, &cont); err != nil {
		s.refuseReply(line, badInput("continue", "continue is true or false"))
		return
	}
	var r struct {
		Question *string `json:"question"`
	}
	if json.Unmarshal(line, &r) != nil || r.Question != nil && *r.Question != events.QuestionCheckpoint && *r.Question != events.QuestionProceed {
		s.refuseReply(line, badInput("question", "question is checkpoint or proceed"))
		return
	}
	s.checkpoint.mu.Lock()
	ch, asks := s.checkpoint.ch, s.checkpoint.asks
	question := asks
	if r.Question != nil {
		question = *r.Question
	}
	took := ch != nil && question == asks
	if took {
		ch <- cont
		s.checkpoint.ch, s.checkpoint.asks = nil, ""
	}
	s.checkpoint.mu.Unlock()
	switch {
	case took:
	case ch == nil:
		s.refuseReply(line, notWaiting("no checkpoint question is open"))
	default:
		s.refuseReply(line, notWaiting("the "+question+" question is not open: the "+asks+" question waits, and takes a reply whose question is "+asks))
	}
}
