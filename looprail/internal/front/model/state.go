package model

import (
	"maps"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// Bounds of what the model keeps of the runs' state.
const (
	// KeptStates is how many runs' state the model keeps: the run's own
	// and the latest of its looprail steps' runs.
	KeptStates = 100
	// KeptStateUnits is how many step runs a run's state counts the
	// changes of, the latest; DroppedUnits counts the others.
	KeptStateUnits = 200
	// KeptWriters is how many steps an entry names as its writers, the
	// first seen.
	KeptWriters = 20
)

// RunState is one run's [state], as its state events tell it.
type RunState struct {
	// Run is the prefix the run's steps show under, empty for the run
	// itself, and LoopPath that prefix with the loop of each looprail step
	// in it.
	Run      string
	LoopPath string
	// Values are the entries' values as the latest event has them, and At
	// when it came.
	Values map[string]any
	At     time.Time
	// Changes counts the changes the events told, over every session.
	Changes int
	// Entries are what changed each entry, by its name.
	Entries map[string]StateEntry
	// Units are the step runs that changed the state, in the order they
	// first did, the latest KeptStateUnits; DroppedUnits counts the others.
	Units        []StateUnit
	DroppedUnits int
}

// StateEntry is what changed one entry of a run's state.
type StateEntry struct {
	// Changes counts its changes, and Last is the latest, at LastAt.
	Changes int
	Last    *events.StateChange
	LastAt  time.Time
	// Writers are the steps seen changing it, named as the step events
	// name them, in the order first seen, the first KeptWriters.
	Writers []string
}

// StateUnit is one step run that changed a run's state: its step, its
// run as Loops counts them and its item, how many changes it made, and to
// which entries, each once.
type StateUnit struct {
	Step    string
	Loop    int
	Item    *int
	Changes int
	Entries []string
}

// StateOf is the state of the run at loopPath, nil when no event told it.
func (m *Run) StateOf(loopPath string) *RunState {
	return m.States[loopPath]
}

// state takes a state event. One with no change starts the run at its
// loop path, or a new session of it, from its values, and keeps what the
// sessions before counted.
func (m *Run) state(ev *events.State, c *Change) {
	rs := m.States[ev.LoopPath]
	if rs == nil {
		rs = &RunState{Run: ev.Run, LoopPath: ev.LoopPath, Entries: map[string]StateEntry{}}
		if m.States == nil {
			m.States = map[string]*RunState{}
		}
		m.States[ev.LoopPath] = rs
		m.stateOrder = append(m.stateOrder, ev.LoopPath)
		m.dropStates()
	}
	rs.Values, rs.At = ev.Values, ev.At
	if ch := ev.Change; ch != nil {
		rs.Changes++
		rs.changed(ch, ev.At)
	}
	if !slices.Contains(c.State, ev.LoopPath) {
		c.State = append(c.State, ev.LoopPath)
	}
}

// dropStates forgets the oldest runs' state past KeptStates, never the
// run's own.
func (m *Run) dropStates() {
	for len(m.stateOrder) > KeptStates {
		i := slices.IndexFunc(m.stateOrder, func(p string) bool { return p != "" })
		delete(m.States, m.stateOrder[i])
		m.stateOrder = slices.Delete(m.stateOrder, i, i+1)
	}
}

func (rs *RunState) changed(ch *events.StateChange, at time.Time) {
	e := rs.Entries[ch.Name]
	e.Changes++
	e.Last, e.LastAt = ch, at
	if !slices.Contains(e.Writers, ch.Step) && len(e.Writers) < KeptWriters {
		e.Writers = append(slices.Clone(e.Writers), ch.Step)
	}
	rs.Entries[ch.Name] = e
	i := slices.IndexFunc(rs.Units, func(u StateUnit) bool { return u.Step == ch.Step && u.Loop == ch.Loop && sameItem(u.Item, ch.Item) })
	if i < 0 {
		rs.Units = append(rs.Units, StateUnit{Step: ch.Step, Loop: ch.Loop, Item: ch.Item})
		if len(rs.Units) > KeptStateUnits {
			rs.Units = slices.Delete(rs.Units, 0, 1)
			rs.DroppedUnits++
		}
		i = len(rs.Units) - 1
	}
	u := &rs.Units[i]
	u.Changes++
	if !slices.Contains(u.Entries, ch.Name) {
		u.Entries = append(slices.Clone(u.Entries), ch.Name)
	}
}

func (rs *RunState) clone() *RunState {
	out := *rs
	out.Entries = maps.Clone(rs.Entries)
	out.Units = slices.Clone(rs.Units)
	return &out
}
