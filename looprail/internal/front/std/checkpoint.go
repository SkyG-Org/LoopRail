package std

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
)

// checkpointState is where a continue reply goes while Resume or Proceed
// waits for one, nil otherwise.
type checkpointState struct {
	mu sync.Mutex
	ch chan bool
}

// Resume sends the checkpoint event and waits for {"continue": true} or
// {"continue": false}.
func (s *Std) Resume(ctx context.Context, cp flow.CheckpointInfo) (bool, error) {
	finished := cp.Finished
	if finished == nil {
		finished = []string{}
	}
	return s.waitContinue(ctx, events.Checkpoint{Event: "checkpoint", Dir: cp.Dir, Saved: cp.Saved, Finished: finished})
}

// Proceed sends the proceed event, which asks whether to continue from the
// checkpoint in dir although it no longer matches, for the reason why, and
// waits for the continue reply. It makes Std a flow.Cautious.
func (s *Std) Proceed(ctx context.Context, dir, why string) (bool, error) {
	return s.waitContinue(ctx, events.Proceed{Event: "proceed", Dir: dir, Why: why})
}

// waitContinue sends ev and waits for the continue reply that answers it.
func (s *Std) waitContinue(ctx context.Context, ev any) (bool, error) {
	ch := make(chan bool, 1)
	s.checkpoint.mu.Lock()
	s.checkpoint.ch = ch
	s.checkpoint.mu.Unlock()
	defer func() {
		s.checkpoint.mu.Lock()
		s.checkpoint.ch = nil
		s.checkpoint.mu.Unlock()
	}()
	s.emit(ev)
	select {
	case cont := <-ch:
		return cont, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.eof:
		return false, errClosed
	}
}

// continueReply hands a continue reply to Resume or Proceed.
func (s *Std) continueReply(raw json.RawMessage, line []byte) {
	var cont bool
	if err := json.Unmarshal(raw, &cont); err != nil {
		s.refuseReply(line, badInput("continue", "continue is true or false"))
		return
	}
	s.checkpoint.mu.Lock()
	ch := s.checkpoint.ch
	s.checkpoint.mu.Unlock()
	select {
	case ch <- cont:
	default:
		s.refuseReply(line, notWaiting("no checkpoint question is open"))
	}
}
