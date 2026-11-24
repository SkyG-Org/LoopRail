package std

import "github.com/SkyG-Org/Looprail/looprail/internal/front/events"

// Done sends the unfinished lines of thinking, the last limits event, if
// the numbers changed since the one before, the last run event, and then
// the done event, with the exit code, how the run ended and the run's
// changes.
func (s *Std) Done(exit int, end string) {
	s.flushLive()
	s.endLimits()
	s.endRun()
	s.emit(events.Done{Event: "done", Exit: exit, End: end, Changes: changes(s.runChanges())})
}
