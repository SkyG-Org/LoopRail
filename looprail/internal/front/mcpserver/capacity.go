package mcpserver

import "time"

// CapacityOutput is what get_looprail_capacity reports: this server's
// active runs; per kind limit the steps running in the home, of every run
// there, against the limit; and per limit key the slots this server's
// active runs hold and wait for, as their limits events say. A key's
// max_parallel caps each run on its own, so the sum may pass any one run's
// max.
type CapacityOutput struct {
	Active int                     `json:"active_runs"`
	Kinds  map[string]KindCapacity `json:"kind_limits"`
	Limits map[string]KeyUsage     `json:"limits" std:"limits.limits"`
	Runs   []RunCapacity           `json:"runs" std:"run"`
}

// KindCapacity is one kind limit: the steps of that kind running in the
// home, and the most that may.
type KindCapacity struct {
	Running int `json:"running"`
	Max     int `json:"max"`
}

// KeyUsage is one limit key across the runs.
type KeyUsage struct {
	InUse   int        `json:"in_use" std:"limits.limits.in_use"`
	Waiting int        `json:"waiting" std:"limits.limits.waiting"`
	Runs    []RunShare `json:"runs" std:"limits.limits"`
}

// RunShare is one run's part of a limit key, with that run's own cap.
type RunShare struct {
	ID      string `json:"run_id"`
	InUse   int    `json:"in_use" std:"limits.limits.in_use"`
	Waiting int    `json:"waiting" std:"limits.limits.waiting"`
	Max     int    `json:"max,omitempty" std:"limits.limits.max"`
}

// RunCapacity is one run that is active, or stopped at a limit.
type RunCapacity struct {
	ID        string     `json:"run_id"`
	Looprail  string     `json:"loop,omitempty" std:"design.looprail"`
	State     string     `json:"state"`
	LastEvent *time.Time `json:"last_event,omitempty"`
	Limited   []string   `json:"limited,omitempty" std:"step.outcome"`
}

// capacityOf is the capacity now: the kind limits from the server, and
// the runs and their limit slots from their models.
func (h *handlers) capacityOf() CapacityOutput {
	c := h.o.Runs.Capacity()
	out := CapacityOutput{Active: c.Active, Kinds: map[string]KindCapacity{}, Limits: map[string]KeyUsage{}, Runs: []RunCapacity{}}
	for kind, k := range c.Kinds {
		out.Kinds[kind] = KindCapacity(k)
	}
	h.t.watch()
	h.t.sync(h.o.Runs.Known())
	for _, rv := range h.t.views(h.o.Runs.Known()) {
		own := rv.facts.Live && !rv.facts.Foreign
		lim := limited(rv.m)
		if !own && len(lim) == 0 {
			continue
		}
		rc := RunCapacity{ID: rv.facts.ID, State: rv.state, LastEvent: rv.lastEvent, Limited: lim}
		if rv.m.Design != nil {
			rc.Looprail = rv.m.Design.Looprail
		}
		out.Runs = append(out.Runs, rc)
		if !own {
			continue
		}
		for key, l := range rv.m.Limits {
			waiting := 0
			if l.Waiting != nil {
				waiting = *l.Waiting
			}
			u := out.Limits[key]
			u.InUse += l.InUse
			u.Waiting += waiting
			u.Runs = append(u.Runs, RunShare{ID: rv.facts.ID, InUse: l.InUse, Waiting: waiting, Max: l.Max})
			out.Limits[key] = u
		}
	}
	return out
}
