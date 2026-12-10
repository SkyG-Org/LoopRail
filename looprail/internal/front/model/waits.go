package model

import (
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// Waiting is the status a step, or an item, shows while it is a wait step
// waiting on its condition: running, as its events have it, but neither
// at work nor asking (LRP-0041).
const Waiting = "waiting"

// Wait is a wait step, or its item, waiting on its condition (LRP-0041):
// a question event with waiting_on wait. Nobody answers it, and a front
// end shows it as waiting for: Description, never as a request.
type Wait struct {
	// ID is the event's id, which its closed event names.
	ID string
	// Step, Path and Item are those of the waiting step.
	Step string
	Path string
	Item *int
	// Description is the step's, Until the condition it waits on, as
	// file, and Since when it began to wait.
	Description string
	Until       string
	Since       *time.Time

	// at is the status the step, or item, had when it began to wait.
	at string
}

// wait opens the wait ev, or replaces the open one of its id, and replaces
// one of another id its step, or item, left open.
func (m *Run) wait(ev *events.Question, c *Change) {
	m.dropWaits(c, func(w *Wait) bool { return w.ID == ev.ID || w.Step == ev.Step && sameItem(w.Item, ev.Item) })
	m.Waits = append(m.Waits, &Wait{ID: ev.ID, Step: ev.Step, Path: PathOf(ev.Step), Item: ev.Item, Description: ev.Description,
		Until: ev.Until, Since: ev.Since, at: m.statusOf(ev.Step, ev.Item)})
	c.Waits = true
	if m.Step(ev.Step) != nil {
		c.step(ev.Step)
	}
}

// statusOf is the status of the step name, or its item, pending when the
// events named neither.
func (m *Run) statusOf(name string, item *int) string {
	s := m.Step(name)
	if s == nil {
		return Pending
	}
	if item == nil {
		return s.Status
	}
	if it := s.Item(*item); it != nil {
		return it.Status
	}
	return Pending
}

func (m *Run) dropWaits(c *Change, gone func(*Wait) bool) {
	n := len(m.Waits)
	var steps []string
	m.Waits = slices.DeleteFunc(m.Waits, func(w *Wait) bool {
		if gone(w) {
			steps = append(steps, w.Step)
			return true
		}
		return false
	})
	if len(m.Waits) == n {
		return
	}
	c.Waits = true
	for _, s := range steps {
		if m.Step(s) != nil {
			c.step(s)
		}
	}
}

// settleWaits closes the wait of ev's step, or item, once the step left
// the status it began to wait in.
func (m *Run) settleWaits(ev *events.Step, c *Change) {
	m.dropWaits(c, func(w *Wait) bool { return w.Step == ev.Step && sameItem(w.Item, ev.Item) && w.at != ev.Status })
}

// WaitOf is the open wait of the step name, or of its item when item is
// not nil, nil when it waits on nothing.
func (m *Run) WaitOf(name string, item *int) *Wait {
	for _, w := range m.Waits {
		if w.Step == name && sameItem(w.Item, item) {
			return w
		}
	}
	return nil
}

// Idle says the run waits only on wait steps: it is running, no request
// waits for a person, a step waits, and each step running is a wait step
// waiting, a for_each step whose running items all wait, or a looprail
// step. A front end shows it as waiting, not as running or asking.
func (m *Run) Idle() bool {
	if m.State != events.RunRunning || len(m.Waits) == 0 || len(m.Requests) > 0 {
		return false
	}
	return !slices.ContainsFunc(m.Steps, m.working)
}

// Holds says the step s runs but is not at work: it is a wait step
// waiting on its condition, or a for_each step whose running items all
// are. A looprail step holds no wait of its own.
func (m *Run) Holds(s *Step) bool {
	if s.Status != Running || m.looprail(s) {
		return false
	}
	if m.WaitOf(s.Name, nil) != nil {
		return true
	}
	held := false
	for _, it := range s.Items {
		if it.Status != Running {
			continue
		}
		if m.WaitOf(s.Name, &it.Index) == nil {
			return false
		}
		held = true
	}
	return held
}

// working says s is at work: it runs, is no looprail step, and holds no
// wait.
func (m *Run) working(s *Step) bool {
	return s.Status == Running && !m.looprail(s) && !m.Holds(s)
}
