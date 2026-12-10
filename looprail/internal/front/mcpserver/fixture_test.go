package mcpserver

import (
	"fmt"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// fixture is a run in state, with the server facts f and the model m,
// which it changes so the run is in state: a live run for one a process
// runs, and a done event's exit and end for one that ended.
func fixture(state string, f supervisor.Run, m *model.Run) runView {
	if m == nil {
		m = model.New()
	}
	if f.ID == "" {
		f.ID = "r-1"
	}
	exit := func(n int, end string) {
		m.Exit, m.End, m.State = &n, end, events.RunDone
		f.Live = false
	}
	switch state {
	case runRunning, runNeedsInput, runAwaitingInputs, runWaiting:
		f.Live = true
		if m.State == "" {
			m.State = events.RunRunning
		}
	case runPassed:
		exit(0, runPassed)
	case runFailed:
		exit(1, runFailed)
	case runCancelled:
		exit(1, runCancelled)
	case runInterrupted:
		exit(1, runInterrupted)
	}
	rv := runView{facts: f, m: m, state: runState(m, f, false)}
	if rv.state != state {
		panic(fmt.Sprintf("the fixture is %s, not %s", rv.state, state))
	}
	return rv
}

func ptr[T any](v T) *T { return &v }
