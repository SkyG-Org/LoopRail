package std

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
)

// checkpointState is where a continue reply goes while Resume waits for
// one, nil otherwise.
type checkpointState struct {
	mu sync.Mutex
	ch chan bool
}

// Resume sends the checkpoint event and waits for {"continue": true} or
// {"continue": false}.
func (s *Std) Resume(ctx context.Context, cp flow.CheckpointInfo) (bool, error) {
	ch := make(chan bool, 1)
	s.checkpoint.mu.Lock()
	s.checkpoint.ch = ch
	s.checkpoint.mu.Unlock()
	defer func() {
		s.checkpoint.mu.Lock()
		s.checkpoint.ch = nil
		s.checkpoint.mu.Unlock()
	}()
	finished := cp.Finished
	if finished == nil {
		finished = []string{}
	}
	s.emit(events.Checkpoint{Event: "checkpoint", Dir: cp.Dir, Saved: cp.Saved, Finished: finished})
	select {
	case cont := <-ch:
		return cont, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-s.eof:
		return false, errClosed
	}
}

// continueReply hands a continue reply to Resume.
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
