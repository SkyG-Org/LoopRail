package std

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// RunState sends the state event of a run's state: the run's own, with
// prefix and loopPath empty, or a looprail step's run's, as it starts, with
// by nil, and after the change by. It makes Std a flow.StateObserver.
func (s *Std) RunState(prefix, loopPath string, state map[string]any, by *engine.StateChange) {
	ev := events.State{Event: "state", Run: prefix, LoopPath: loopPath, Values: state}
	if ev.Values == nil {
		ev.Values = map[string]any{}
	}
	if by != nil {
		ev.Change = &events.StateChange{Step: by.Step, Loop: by.Loop, Item: by.Item, Op: by.Op, Name: by.Name, At: by.At}
	}
	s.emit(ev)
}
