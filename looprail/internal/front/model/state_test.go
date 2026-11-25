package model

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

func TestTheModelHoldsEachRunsState(t *testing.T) {
	m, c := replay(t,
		`{"event":"state","run":"","loop_path":"","values":{"n":0},"at":`+at(1)+`}`,
		`{"event":"state","run":"","loop_path":"","values":{"n":1},"at":`+at(2)+`,"change":{"step":"a","loop":1,"op":"set","name":"n"}}`,
		`{"event":"state","run":"","loop_path":"","values":{"n":2},"at":`+at(3)+`,"change":{"step":"b","loop":1,"item":0,"op":"set","name":"n"}}`,
		`{"event":"state","run":"","loop_path":"","values":{"n":3},"at":`+at(4)+`,"change":{"step":"a","loop":1,"op":"set","name":"n"}}`,
		`{"event":"state","run":"w[0]/","loop_path":"w@1[0]/","values":{"e":[]},"at":`+at(5)+`}`,
	)
	if !reflect.DeepEqual(c.State, []string{"w@1[0]/"}) || c.Empty() {
		t.Errorf("the change %+v, want the child's state", c)
	}
	rs := m.StateOf("")
	if rs == nil || rs.Changes != 3 || fmt.Sprint(rs.Values["n"]) != "3" {
		t.Fatalf("the run's state %+v", rs)
	}
	n := rs.Entries["n"]
	if n.Changes != 3 || !reflect.DeepEqual(n.Writers, []string{"a", "b"}) || n.Last.Step != "a" {
		t.Errorf("entry n %+v", n)
	}
	if len(rs.Units) != 2 || rs.Units[0].Step != "a" || rs.Units[0].Changes != 2 || rs.Units[1].Item == nil || *rs.Units[1].Item != 0 {
		t.Errorf("units %+v", rs.Units)
	}
	if child := m.StateOf("w@1[0]/"); child == nil || child.Run != "w[0]/" || child.Changes != 0 {
		t.Errorf("the child's state %+v", child)
	}

	// A new session starts from the values it kept, and keeps the counts.
	cp := m.Clone()
	m.Apply(mustDecode(t, `{"event":"state","run":"","loop_path":"","values":{"n":3},"at":`+at(9)+`}`))
	m.Apply(mustDecode(t, `{"event":"state","run":"","loop_path":"","values":{"n":4},"at":`+at(10)+`,"change":{"step":"a","loop":2,"op":"set","name":"n"}}`))
	if rs := m.StateOf(""); rs.Changes != 4 || len(rs.Units) != 3 {
		t.Errorf("after the new session %+v", rs)
	}
	if rs := cp.StateOf(""); rs.Changes != 3 || len(rs.Units) != 2 || rs.Units[0].Changes != 2 {
		t.Errorf("the clone changed: %+v", rs)
	}
}

func TestTheModelKeepsABoundedState(t *testing.T) {
	m := New()
	m.Apply(mustDecode(t, `{"event":"state","run":"","loop_path":"","values":{},"at":`+at(0)+`}`))
	for i := range KeptStates + 5 {
		m.Apply(mustDecode(t, fmt.Sprintf(`{"event":"state","run":"w/","loop_path":"w@%d/","values":{},"at":%s}`, i+1, at(1))))
	}
	for i := range KeptStateUnits + 5 {
		m.Apply(mustDecode(t, fmt.Sprintf(`{"event":"state","run":"","loop_path":"","values":{},"at":%s,"change":{"step":"s%d","loop":1,"op":"set","name":"n"}}`, at(2), i)))
	}
	if len(m.States) != KeptStates || m.StateOf("") == nil || m.StateOf("w@1/") != nil {
		t.Errorf("%d states kept, the run's own %v, the oldest child's %v", len(m.States), m.StateOf("") != nil, m.StateOf("w@1/") != nil)
	}
	rs := m.StateOf("")
	if len(rs.Units) != KeptStateUnits || rs.DroppedUnits != 5 || len(rs.Entries["n"].Writers) != KeptWriters {
		t.Errorf("%d units, %d dropped, %d writers", len(rs.Units), rs.DroppedUnits, len(rs.Entries["n"].Writers))
	}
}

func mustDecode(t *testing.T, line string) any {
	t.Helper()
	l, err := events.Decode([]byte(line))
	if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return l
}
