package model

import (
	"fmt"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// stateLine is a state event of the run key, under prefix, with values and,
// when step is set, the change of name it made.
func stateLine(key, prefix, values, step string, loop int, item *int, op, name string, s int) string {
	l := fmt.Sprintf(`{"event":"state","run":%q`, prefix)
	if key != "" {
		l += fmt.Sprintf(`,"loop_path":%q`, key)
	}
	l += `,"values":` + values
	if step != "" {
		l += fmt.Sprintf(`,"change":{"step":%q,"loop":%d`, step, loop)
		if item != nil {
			l += fmt.Sprintf(`,"item":%d`, *item)
		}
		l += fmt.Sprintf(`,"op":%q,"name":%q,"at":%s}`, op, name, at(s))
	}
	return l + "}"
}

func TestAStateCountsItsChanges(t *testing.T) {
	zero, one := 0, 1
	key, prefix := "ticket@1[1]/checks@2/", "ticket[1]/checks/"
	m, c := replay(t,
		`{"event":"run","state":"starting"}`,
		stateLine("", "", `{"passes":0}`, "", 0, nil, "", "", 0),
		stateLine(key, prefix, `{"failures":[]}`, "", 0, nil, "", "", 1),
		stateLine(key, prefix, `{"failures":["a"]}`, prefix+"lint", 1, nil, "append", "failures", 2),
		stateLine(key, prefix, `{"failures":["a","b"]}`, prefix+"lint", 1, nil, "append", "failures", 3),
		stateLine(key, prefix, `{"failures":["a","b","c"]}`, prefix+"test", 1, &zero, "append", "failures", 4),
		stateLine(key, prefix, `{"failures":["a","b","c","d"]}`, prefix+"test", 1, &one, "append", "failures", 5),
	)
	if !slices.Equal(c.States, []string{key}) || c.Empty() {
		t.Errorf("the change names %v, want %s", c.States, key)
	}
	if len(m.States) != 2 || m.States[0].Key != "" || m.States[1].Key != key {
		t.Fatalf("states %v, want the run's and %s", m.States, key)
	}
	st := m.RunState(key)
	if st.Prefix != prefix || st.Changes != 4 || len(st.Values["failures"].([]any)) != 4 {
		t.Errorf("state %+v", st)
	}
	e := st.Entries["failures"]
	if e == nil || e.Changes != 4 || !slices.Equal(e.Writers, []string{prefix + "lint", prefix + "test"}) {
		t.Fatalf("entry %+v", e)
	}
	if e.Last.Step != prefix+"test" || e.Last.Item == nil || *e.Last.Item != 1 || e.Last.Op != "append" {
		t.Errorf("last change %+v", e.Last)
	}
	var units []string
	for _, u := range st.Units {
		item := "-"
		if u.Item != nil {
			item = fmt.Sprint(*u.Item)
		}
		units = append(units, fmt.Sprintf("%s:%d:%s:%d", u.Step, u.Loop, item, u.Changes["failures"]))
	}
	want := []string{prefix + "lint:1:-:2", prefix + "test:1:0:1", prefix + "test:1:1:1"}
	if !slices.Equal(units, want) {
		t.Errorf("units %v, want %v", units, want)
	}
	if root := m.RunState(""); root.Changes != 0 || root.Entries != nil {
		t.Errorf("the run's own state %+v, want no change", root)
	}
}

func TestARunThatStartsAgainCountsAfresh(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"starting"}`,
		stateLine("", "", `{"n":0}`, "", 0, nil, "", "", 0),
		stateLine("", "", `{"n":1}`, "a", 1, nil, "set", "n", 1),
		stateLine("", "", `{"n":0}`, "", 0, nil, "", "", 2),
	)
	if st := m.RunState(""); st.Changes != 0 || len(st.Entries) != 0 || len(st.Units) != 0 || fmt.Sprint(st.Values["n"]) != "0" {
		t.Errorf("a run that started again within its session %+v, want no change", st)
	}
}

func TestAContinuedRunKeepsItsStatesCounts(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"starting"}`,
		`{"event":"run","state":"running"}`,
		stateLine("", "", `{"n":0}`, "", 0, nil, "", "", 0),
		stateLine("", "", `{"n":1}`, "a", 1, nil, "set", "n", 1),
		`{"event":"done","exit":1,"end":"interrupted"}`,
		`{"event":"run","state":"starting"}`,
		`{"event":"run","state":"running"}`,
		stateLine("", "", `{"n":1}`, "", 0, nil, "", "", 2),
		stateLine("", "", `{"n":2}`, "b", 1, nil, "set", "n", 3),
	)
	st := m.RunState("")
	if st.Session != 2 || st.Changes != 2 || st.Entries["n"].Changes != 2 || !slices.Equal(st.Entries["n"].Writers, []string{"a", "b"}) {
		t.Errorf("the continued run's state %+v, want both sessions' changes", st)
	}
}

func TestAStateCloneIsLeftAlone(t *testing.T) {
	m, _ := replay(t,
		stateLine("", "", `{"n":0}`, "", 0, nil, "", "", 0),
		stateLine("", "", `{"n":1}`, "a", 1, nil, "set", "n", 1),
	)
	cp := m.Clone()
	m.Apply(&events.State{Event: "state", Values: map[string]any{"n": 2}, Change: &events.StateChange{Step: "b", Loop: 1, Op: "set", Name: "n"}})
	st := cp.RunState("")
	if st.Changes != 1 || st.Entries["n"].Changes != 1 || len(st.Entries["n"].Writers) != 1 || len(st.Units) != 1 || st.Units[0].Changes["n"] != 1 {
		t.Errorf("the clone's state %+v moved with the model", st)
	}
	if m.RunState("").Changes != 2 {
		t.Errorf("the model's state %+v", m.RunState(""))
	}
}

func TestTheStatesKeptAreBounded(t *testing.T) {
	m := New()
	m.Apply(events.State{Event: "state", Values: map[string]any{}})
	for i := range KeptStates + 2 {
		key := fmt.Sprintf("c@%d/", i)
		m.Apply(events.State{Event: "state", Run: "c/", LoopPath: key, Values: map[string]any{}})
	}
	if len(m.States) != KeptStates || m.DroppedStates != 3 || m.States[0].Key != "" || m.RunState("c@0/") != nil || m.RunState(fmt.Sprintf("c@%d/", KeptStates+1)) == nil {
		t.Errorf("kept %d states, dropped %d, first %q", len(m.States), m.DroppedStates, m.States[0].Key)
	}
	for i := range KeptUnits + 1 {
		m.Apply(events.State{Event: "state", Values: map[string]any{}, Change: &events.StateChange{Step: "s", Loop: i + 1, Op: "set", Name: "n"}})
	}
	if st := m.RunState(""); len(st.Units) != KeptUnits || st.DroppedUnits != 1 || st.Units[0].Loop != 2 || st.Changes != KeptUnits+1 {
		t.Errorf("kept %d units, dropped %d, the first of loop %d", len(st.Units), st.DroppedUnits, st.Units[0].Loop)
	}
}

func TestAStepKeepsTheStateItStartedWith(t *testing.T) {
	m, _ := replay(t,
		`{"event":"run","state":"running"}`,
		`{"event":"step","step":"fix","status":"running","loops":1,"started_at":`+at(1)+`,"log":"logs/fix~1","start_state":"steps/fix/1/start-state.json"}`,
		`{"event":"step","step":"fix","status":"passed","loops":1,"started_at":`+at(1)+`,"finished_at":`+at(2)+`}`,
		`{"event":"step","step":"fix","status":"running","loops":2,"started_at":`+at(3)+`,"log":"logs/fix~2","start_state":"steps/fix/2/start-state.json"}`,
		`{"event":"step","step":"each","item":0,"status":"running","loops":1,"started_at":`+at(4)+`,"log":"logs/each~1~0","start_state":"steps/each/1/items/0/start-state.json"}`,
		`{"event":"step","step":"each","item":0,"status":"failed","loops":1,"started_at":`+at(4)+`,"finished_at":`+at(5)+`}`,
		`{"event":"step","step":"each","item":0,"status":"running","loops":1,"started_at":`+at(6)+`,"log":"logs/each~1~0b","start_state":"steps/each/1/items/0b/start-state.json"}`,
	)
	fix := m.Step("fix")
	if fix.StartState != "steps/fix/2/start-state.json" || len(fix.Attempts) != 1 || fix.Attempts[0].StartState != "steps/fix/1/start-state.json" {
		t.Errorf("fix starts from %q, its attempts %+v", fix.StartState, fix.Attempts)
	}
	it := m.Step("each").Item(0)
	if it.StartState != "steps/each/1/items/0b/start-state.json" || len(it.Attempts) != 1 || it.Attempts[0].StartState != "steps/each/1/items/0/start-state.json" {
		t.Errorf("the item starts from %q, its attempts %+v", it.StartState, it.Attempts)
	}
}
