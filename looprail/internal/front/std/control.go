package std

import (
	"encoding/json"
	"slices"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// controlState is the function that does a control reply's action, nil
// while the run takes none.
type controlState struct {
	mu sync.Mutex
	do func(action string) error
}

// SetControl takes the function that pauses, resumes or kills the run, or
// nil once the run takes no control, and the run event says which.
func (s *Std) SetControl(do func(action string) error) {
	s.control.mu.Lock()
	s.control.do = do
	s.control.mu.Unlock()
	s.changeRun(func(r *events.Run) { r.Controls = do != nil })
}

// controlReply does a control reply's action.
func (s *Std) controlReply(raw json.RawMessage, line []byte) {
	var action string
	if err := json.Unmarshal(raw, &action); err != nil || !slices.Contains(rundir.Actions, action) {
		s.refuseReply(line, badInput("control", "control is pause, resume or kill"))
		return
	}
	s.control.mu.Lock()
	do := s.control.do
	s.control.mu.Unlock()
	if do == nil {
		s.refuseReply(line, notWaiting("the run takes no control now"))
		return
	}
	if err := do(action); err != nil {
		s.refuseReply(line, refused(err.Error()))
	}
}
