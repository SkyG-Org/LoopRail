package supervisor

import (
	"maps"
	"runtime"
	"slices"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// KindLimits are the kind limits this server's runs cap their steps with:
// the defaults, with shell at 10 per CPU, under the configured overrides.
func (s *Supervisor) KindLimits() map[string]int {
	limits := looprail.DefaultKindLimits(runtime.NumCPU())
	maps.Copy(limits, s.cfg.KindLimits)
	return limits
}

// Capacity is what get_looprail_capacity reports: this server's active
// runs; per kind limit the steps running in the home, of every run there,
// against the limit; and per limit key the slots this server's active runs
// hold and wait for. A key's max_parallel caps each run on its own, so the
// sum may pass any one run's max.
type Capacity struct {
	Active int                     `json:"active_runs"`
	Kinds  map[string]KindCapacity `json:"kind_limits"`
	Limits map[string]KeyUsage     `json:"limits"`
	Runs   []RunCapacity           `json:"runs"`
}

// KindCapacity is one kind limit: the steps of that kind running in the
// home, and the most that may.
type KindCapacity struct {
	Running int `json:"running"`
	Max     int `json:"max"`
}

type KeyUsage struct {
	InUse   int        `json:"in_use"`
	Waiting int        `json:"waiting"`
	Runs    []RunShare `json:"runs"`
}

// RunShare is one run's part of a limit key, with that run's own cap.
type RunShare struct {
	ID      string `json:"run_id"`
	InUse   int    `json:"in_use"`
	Waiting int    `json:"waiting"`
	Max     int    `json:"max,omitempty"`
}

type RunCapacity struct {
	ID        string     `json:"run_id"`
	Looprail  string     `json:"workflow,omitempty"`
	State     State      `json:"state"`
	LastEvent *time.Time `json:"last_event,omitempty"`
	Limited   []string   `json:"limited,omitempty"`
}

func (s *Supervisor) Capacity() Capacity {
	s.Discover()
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Capacity{Active: s.active(), Kinds: map[string]KindCapacity{}, Limits: map[string]KeyUsage{}, Runs: []RunCapacity{}}
	slots := engine.KindSlots{Dir: s.cfg.SlotsDir}
	for kind, n := range s.KindLimits() {
		kc := KindCapacity{Max: n}
		if s.cfg.SlotsDir != "" {
			kc.Running = slots.Running(kind, n)
		}
		c.Kinds[kind] = kc
	}
	for _, id := range s.order {
		r := s.runs[id]
		if r.proc == nil && len(r.limited) == 0 {
			continue
		}
		c.Runs = append(c.Runs, RunCapacity{ID: r.id, Looprail: r.looprail, State: r.state, LastEvent: r.lastEvent, Limited: slices.Clone(r.limited)})
		if r.proc == nil {
			continue
		}
		for key, l := range r.limits {
			u := c.Limits[key]
			u.InUse += l.InUse
			u.Waiting += l.Waiting
			u.Runs = append(u.Runs, RunShare{ID: r.id, InUse: l.InUse, Waiting: l.Waiting, Max: l.Max})
			c.Limits[key] = u
		}
	}
	return c
}
