package std

import (
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// RunState sends the state event of one run: its whole state as it starts,
// with by nil, and after each change, with by the change. It goes out where
// the run event does. It makes Std a flow.RunStateObserver.
func (s *Std) RunState(prefix, loopPath string, values map[string]any, by *engine.StateEdit) {
	if !s.runEvents {
		return
	}
	ev := events.State{Event: "state", Run: prefix, LoopPath: loopPath, Values: values, At: time.Now().UTC()}
	if by != nil {
		ev.Change = &events.StateChange{Step: by.Step, Loop: by.Loop, Item: by.Item, Op: by.Op, Name: by.Name}
	}
	s.emit(ev)
}
