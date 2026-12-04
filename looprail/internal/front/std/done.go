package std

import "github.com/SkyG-Org/Looprail/looprail/internal/front/events"

// Done sends the last limits event, if the numbers changed since the one
// before, the last run event, and then the done event, with the exit code,
// how the run ended, the run's changes and its outputs, which are nil when
// the looprail declares none or none has a value. s sends nothing after it,
// and nothing at all when a done event already went.
func (s *Std) Done(exit int, end string, outputs map[string]any) {
	s.endLimits()
	s.endRun()
	s.write(events.Done{Event: "done", Exit: exit, End: end, Changes: changes(s.runChanges()), Outputs: outputs}, true)
}
