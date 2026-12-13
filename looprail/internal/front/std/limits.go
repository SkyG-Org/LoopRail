package std

import (
	"maps"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// limitsEvery is the least time between two limits events.
const limitsEvery = 250 * time.Millisecond

// limitsState is the latest usage, what was sent and when, so the limits
// event goes out at most once per every.
type limitsState struct {
	mu     sync.Mutex
	every  time.Duration
	latest map[string]engine.Usage
	sent   map[string]engine.Usage
	sentAt time.Time
	// timer sends the latest usage once every has passed; it is nil when
	// none is due, and Done stops it.
	timer *time.Timer
	done  bool
}

// Limits takes the slots' usage after a change. It makes Std a
// flow.LimitsObserver. The limits event goes out at most once per
// limitsEvery, with the latest numbers, and only when they changed.
func (s *Std) Limits(usage map[string]engine.Usage) {
	s.limits.mu.Lock()
	defer s.limits.mu.Unlock()
	s.limits.latest = usage
	if s.limits.timer != nil || s.limits.done {
		return
	}
	s.limits.timer = time.AfterFunc(time.Until(s.limits.sentAt.Add(s.limits.every)), func() {
		s.limits.mu.Lock()
		defer s.limits.mu.Unlock()
		if s.limits.done {
			return
		}
		s.limits.timer = nil
		s.sendLimits()
	})
}

// endLimits sends the last limits event, if the numbers changed since the
// one before, and stops any more.
func (s *Std) endLimits() {
	s.limits.mu.Lock()
	defer s.limits.mu.Unlock()
	s.limits.done = true
	if s.limits.timer != nil {
		s.limits.timer.Stop()
		s.limits.timer = nil
	}
	s.sendLimits()
}

// sendLimits sends the latest usage when it differs from what was sent.
// Its caller holds limits.mu while it writes, so no limits event follows
// done.
func (s *Std) sendLimits() {
	if s.limits.latest == nil || maps.Equal(s.limits.latest, s.limits.sent) {
		return
	}
	limits := make(map[string]events.Limit, len(s.limits.latest))
	for key, u := range s.limits.latest {
		l := events.Limit{Max: u.Max, InUse: u.InUse}
		if u.Max > 0 {
			l.Waiting = &u.Waiting
		}
		limits[key] = l
	}
	s.emit(events.Limits{Event: "limits", Limits: limits})
	s.limits.sent = s.limits.latest
	s.limits.sentAt = time.Now()
}
