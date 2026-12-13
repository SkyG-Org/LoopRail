package model

import (
	"maps"
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Bounds of what the model keeps of the runs' states.
const (
	// KeptStates is how many runs' states the model keeps: the run's own
	// and the latest of its looprail steps' runs. DroppedStates counts the
	// others.
	KeptStates = 1000
	// KeptUnits is how many runs of a step or an item a state keeps the
	// changes of, the latest; DroppedUnits counts the others.
	KeptUnits = 500
	// KeptWriters is how many steps an entry keeps as its writers, the
	// first seen.
	KeptWriters = 50
)

// State is one run's [state], as its state events tell it: the run's own,
// or that of one run of a looprail step.
type State struct {
	// Key is the loop_path of the state events, empty for the run itself,
	// and Prefix the prefix the run's steps show under, as the keys of
	// Inputs.
	Key    string
	Prefix string
	// Session is the session of the run that last started it.
	Session int
	// Values is the whole state now, and Changes counts the changes since
	// the run started.
	Values  map[string]any
	Changes int
	// Entries are the entries a step changed, by name.
	Entries map[string]*StateEntry
	// Units are the runs of a step, or of an item, that changed the state,
	// in the order of their first change; DroppedUnits counts those no
	// longer kept.
	Units        []*StateUnit
	DroppedUnits int
}

// StateEntry is what changed one entry of a state.
type StateEntry struct {
	// Changes counts its changes, and Writers are the steps seen making
	// them, in the order first seen.
	Changes int
	Writers []string
	// Last is its latest change.
	Last events.StateChange
}

// StateUnit is one run of a step, or of an item, that changed a state.
type StateUnit struct {
	Step string
	Loop int
	// Item is nil for a step with no items.
	Item *int
	// Changes counts the changes it made to each entry, by name.
	Changes map[string]int
}

// RunState is the state of the run key names, the loop_path of its state
// events, nil when none came.
func (m *Run) RunState(key string) *State {
	if i, ok := m.stateIndex[key]; ok {
		return m.States[i]
	}
	return nil
}

// state takes a state event. One with no change starts the run's state:
// of a run held from a session before, the run continued and keeps its
// counts; of one held from this session, it started again, with none.
func (m *Run) state(ev *events.State, c *Change) {
	st := m.RunState(ev.LoopPath)
	switch {
	case st == nil:
		st = m.newState(ev.LoopPath)
	case ev.Change == nil && st.Session == m.Session:
		*st = State{Key: st.Key}
	}
	if ev.Change == nil {
		st.Session = m.Session
	}
	st.Prefix, st.Values = ev.Run, ev.Values
	if ch := ev.Change; ch != nil {
		st.change(*ch)
	}
	if !slices.Contains(c.States, st.Key) {
		c.States = append(c.States, st.Key)
	}
}

func (m *Run) newState(key string) *State {
	if m.stateIndex == nil {
		m.stateIndex = map[string]int{}
	}
	if len(m.States) >= KeptStates {
		i := slices.IndexFunc(m.States, func(s *State) bool { return s.Key != "" })
		m.States = slices.Delete(m.States, i, i+1)
		m.DroppedStates++
		m.reindexStates()
	}
	st := &State{Key: key, Session: m.Session}
	m.stateIndex[key] = len(m.States)
	m.States = append(m.States, st)
	return st
}

func (m *Run) reindexStates() {
	m.stateIndex = make(map[string]int, len(m.States))
	for i, s := range m.States {
		m.stateIndex[s.Key] = i
	}
}

// change counts the change ch.
func (st *State) change(ch events.StateChange) {
	st.Changes++
	if st.Entries == nil {
		st.Entries = map[string]*StateEntry{}
	}
	e := st.Entries[ch.Name]
	if e == nil {
		e = &StateEntry{}
		st.Entries[ch.Name] = e
	}
	e.Changes++
	e.Last = ch
	if !slices.Contains(e.Writers, ch.Step) && len(e.Writers) < KeptWriters {
		e.Writers = append(e.Writers, ch.Step)
	}
	u := st.unit(ch)
	u.Changes[ch.Name]++
}

// unit is the run of a step, or of an item, that made ch, made on its
// first change.
func (st *State) unit(ch events.StateChange) *StateUnit {
	for _, u := range st.Units {
		if u.Step == ch.Step && u.Loop == ch.Loop && sameItem(u.Item, ch.Item) {
			return u
		}
	}
	if len(st.Units) >= KeptUnits {
		st.Units = slices.Delete(st.Units, 0, 1)
		st.DroppedUnits++
	}
	u := &StateUnit{Step: ch.Step, Loop: ch.Loop, Changes: map[string]int{}}
	if ch.Item != nil {
		i := *ch.Item
		u.Item = &i
	}
	st.Units = append(st.Units, u)
	return u
}

func (st *State) clone() *State {
	out := *st
	out.Entries = make(map[string]*StateEntry, len(st.Entries))
	for k, e := range st.Entries {
		cp := *e
		cp.Writers = slices.Clone(e.Writers)
		out.Entries[k] = &cp
	}
	if st.Entries == nil {
		out.Entries = nil
	}
	out.Units = make([]*StateUnit, len(st.Units))
	for i, u := range st.Units {
		cp := *u
		cp.Changes = maps.Clone(u.Changes)
		out.Units[i] = &cp
	}
	return &out
}
