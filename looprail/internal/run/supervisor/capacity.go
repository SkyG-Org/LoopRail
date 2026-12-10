package supervisor

import (
	"maps"
	"runtime"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// KindLimits are the kind limits this server's runs cap their steps with:
// the defaults, with shell at 10 per CPU, under the configured overrides.
func (s *Supervisor) KindLimits() map[string]int {
	limits := spec.DefaultKindLimits(runtime.NumCPU())
	maps.Copy(limits, s.cfg.KindLimits)
	return limits
}

// Capacity is what only the server knows of get_looprail_capacity: how
// many of its runs are active, and per kind limit the steps running in the
// home, of every run there, against the limit.
type Capacity struct {
	Active int
	Kinds  map[string]KindCapacity
}

// KindCapacity is one kind limit: the steps of that kind running in the
// home, and the most that may.
type KindCapacity struct {
	Running int `json:"running"`
	Max     int `json:"max"`
}

func (s *Supervisor) Capacity() Capacity {
	s.Discover()
	s.mu.Lock()
	defer s.mu.Unlock()
	c := Capacity{Active: s.active(), Kinds: map[string]KindCapacity{}}
	slots := engine.KindSlots{Dir: s.cfg.SlotsDir}
	for kind, n := range s.KindLimits() {
		kc := KindCapacity{Max: n}
		if s.cfg.SlotsDir != "" {
			kc.Running = slots.Running(kind, n)
		}
		c.Kinds[kind] = kc
	}
	return c
}
