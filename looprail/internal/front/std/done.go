package std

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// Done sends the last limits event, if the numbers changed since the one
// before, the last run event, and then the done event, with the exit code,
// how the run ended, the run's changes and its outputs, which are nil when
// the looprail declares none or none has a value. The last run event of a
// run that was cancelled or interrupted carries the steps on until.signal
// that were waiting as it stopped, which keep a signal sent now, as its
// run folder records them. s sends nothing after it, and nothing at all
// when a done event already went.
func (s *Std) Done(exit int, end string, outputs map[string]any) {
	s.endLimits()
	s.endRun(end == rundir.EndCancelled || end == rundir.EndInterrupted)
	s.write(events.Done{Event: "done", Exit: exit, End: end, Changes: changes(s.runChanges()), Outputs: outputs, WaitMs: s.waitMs.Load()}, true)
}
