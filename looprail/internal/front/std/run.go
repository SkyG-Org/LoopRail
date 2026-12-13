package std

import (
	"maps"
	"path/filepath"
	"reflect"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/design"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// logsDir is the run folder's log folder, relative to it.
const logsDir = "logs"

// runState is the run event as it was last sent, and whether one was:
// none goes out before Begin, and none after the one that says done.
type runState struct {
	mu   sync.Mutex
	ev   events.Run
	sent bool
}

// changeRun applies change to the run's state, and sends the run event
// when it changed, once the run began and until it ended. It sends under
// the lock, so the events go out in the order of the changes.
func (s *Std) changeRun(change func(*events.Run)) {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if s.run.ev.State == events.RunDone {
		return
	}
	next := s.run.ev
	next.Inputs = maps.Clone(next.Inputs)
	change(&next)
	same := reflect.DeepEqual(next, s.run.ev)
	s.run.ev = next
	if !s.runEvents || !s.run.sent || same {
		return
	}
	s.emit(next)
}

// Begin sends the design event, before the run asks anything and before
// its first step, and then the run event in state starting: the looprail
// is loaded and the run has asked nothing yet. base is the folder f's path
// is relative to.
func (s *Std) Begin(f *spec.File, base string) error {
	s.emit(design.Of(f, base))
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if s.run.sent || !s.runEvents {
		return nil
	}
	s.run.sent = true
	s.emit(s.run.ev)
	return nil
}

// Located takes the run folder, once the run knows it.
func (s *Std) Located(dir string) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	s.changeRun(func(r *events.Run) {
		r.Dir, r.Logs, r.Checkpoint = dir, logsDir, rundir.CheckpointFile
	})
}

// RunInputs takes a run's input values. The run's own mean its steps
// start. It makes Std a flow.InputsObserver.
func (s *Std) RunInputs(prefix string, inputs map[string]any) {
	s.changeRun(func(r *events.Run) {
		if r.Inputs == nil {
			r.Inputs = map[string]map[string]any{}
		}
		r.Inputs[prefix] = maps.Clone(inputs)
		if prefix == "" {
			r.State = events.RunRunning
		}
	})
}

// Paused takes the run's pause state. It makes Std a flow.PauseObserver.
func (s *Std) Paused(state string) {
	s.changeRun(func(r *events.Run) { r.Pause = state })
}

// Stopped takes the command that continues the run, which stopped with its
// checkpoint kept. The last run event carries it.
func (s *Std) Stopped(resume string) {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if s.run.ev.State != events.RunDone {
		s.run.ev.Resume = resume
	}
}

// endRun sends the last run event, in state done: the run takes no control
// and is not paused. With stopped, the run stopped before its end, and the
// event carries the steps its run folder records as waiting on
// until.signal, which keep a signal sent now.
func (s *Std) endRun(stopped bool) {
	s.changeRun(func(r *events.Run) {
		r.State, r.Pause, r.Controls = events.RunDone, "", false
		if stopped && r.Dir != "" {
			r.Signals = attach.SignalKeepers(rundir.WaitingSignals(r.Dir))
		}
	})
}
