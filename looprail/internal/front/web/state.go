package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// stateView is one run's [state] as the page shows it: the run's own, with
// an empty key, or that of one run of a looprail step.
type stateView struct {
	// Key is the loop_path of the run's state events, and Prefix the
	// prefix its steps show under, as the keys of the run's inputs.
	Key    string `json:"key"`
	Prefix string `json:"prefix"`
	// Values is the whole state now, and Changes counts the changes since
	// the run started.
	Values  map[string]any `json:"values"`
	Changes int            `json:"changes"`
	// Entries are the entries a step changed, by name.
	Entries map[string]stateEntryView `json:"entries"`
	// Units are the runs of a step, or of an item, that changed the state.
	Units []stateUnitView `json:"units"`
}

type stateEntryView struct {
	Changes int `json:"changes"`
	// Writers are the steps seen changing the entry, named as step views
	// are.
	Writers []string        `json:"writers"`
	Last    stateChangeView `json:"last"`
}

// stateChangeView is the last change of an entry, which the entry names.
type stateChangeView struct {
	Step string    `json:"step"`
	Loop int       `json:"loop"`
	Item *int      `json:"item,omitempty"`
	Op   string    `json:"op"`
	At   time.Time `json:"at"`
}

type stateUnitView struct {
	Step string `json:"step"`
	Loop int    `json:"loop"`
	Item *int   `json:"item,omitempty"`
	// Changes counts the changes the run made to each entry, by name.
	Changes map[string]int `json:"changes"`
}

// stateOf is the page's view of the model's state st.
func stateOf(st *model.State) *stateView {
	v := &stateView{Key: st.Key, Prefix: st.Prefix, Values: st.Values, Changes: st.Changes,
		Entries: make(map[string]stateEntryView, len(st.Entries)), Units: make([]stateUnitView, 0, len(st.Units))}
	if v.Values == nil {
		v.Values = map[string]any{}
	}
	for name, e := range st.Entries {
		l := e.Last
		v.Entries[name] = stateEntryView{Changes: e.Changes, Writers: slices.Clone(e.Writers),
			Last: stateChangeView{Step: l.Step, Loop: l.Loop, Item: l.Item, Op: l.Op, At: l.At}}
	}
	for _, u := range st.Units {
		v.Units = append(v.Units, stateUnitView{Step: u.Step, Loop: u.Loop, Item: u.Item, Changes: maps.Clone(u.Changes)})
	}
	return v
}

// changedState builds the view of the state st and sends it when it
// changed. w.mu must be held.
func (w *Web) changedState(st *model.State) {
	v := stateOf(st)
	if _, ok := w.states[st.Key]; !ok {
		w.stateOrder = append(w.stateOrder, st.Key)
	}
	w.states[st.Key] = v
	w.sendOnce("state "+st.Key, message{Type: "state", State: v})
}

// keepStates forgets the views of the states the model no longer keeps.
// w.mu must be held.
func (w *Web) keepStates(run *model.Run) {
	if len(w.stateOrder) <= len(run.States) {
		return
	}
	w.stateOrder = slices.DeleteFunc(w.stateOrder, func(key string) bool {
		if run.RunState(key) != nil {
			return false
		}
		delete(w.states, key)
		delete(w.sent, "state "+key)
		return true
	})
}

// namedStartStates keeps the start-state.json of each run of the step s
// and of its items that the events named, which content?of=state answers
// for. w.mu must be held.
func (w *Web) namedStartStates(s *model.Step) {
	name := func(rel string) {
		if rel != "" {
			w.startStates[rel] = true
		}
	}
	name(s.StartState)
	for _, it := range s.Items {
		name(it.StartState)
	}
}

// stateReply is what content?of=state answers with.
type stateReply struct {
	State map[string]any `json:"state,omitempty"`
	Error string         `json:"error,omitempty"`
}

// serveState answers content?of=state&path=<start_state> with the state a
// run of a step, or of an item, saw at its start, for a path a step event
// named.
func (w *Web) serveState(rw http.ResponseWriter, q url.Values) {
	rel := q.Get("path")
	w.mu.Lock()
	named, reader := w.startStates[rel], w.reader
	w.mu.Unlock()
	if !named || reader == nil {
		respond(rw, http.StatusNotFound, stateReply{Error: "no step of the run named the start state " + rel})
		return
	}
	st, err := reader.StartState(rel)
	if err != nil {
		respond(rw, http.StatusNotFound, stateReply{Error: err.Error()})
		return
	}
	respond(rw, http.StatusOK, stateReply{State: st})
}
