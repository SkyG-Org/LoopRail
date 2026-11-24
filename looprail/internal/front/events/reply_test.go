package events

import (
	"slices"
	"testing"
)

// Every reply lists id and from beside its own fields, and a reply decodes
// with its id and from.
func TestEveryReplyDocumentsItsIDAndFrom(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		var names []string
		for _, f := range m.Fields {
			names = append(names, f.Name)
		}
		has := slices.Contains(names, "id") && slices.Contains(names, "from") && slices.Contains(names, "from.pid") && slices.Contains(names, "from.mode")
		if m.Direction == DirReply && !has {
			t.Errorf("reply %s lists %q", m.Name, names)
		}
		if m.Direction == DirEvent && slices.Contains(names, "from") {
			t.Errorf("event %s lists from", m.Name)
		}
	}
	line, err := Decode([]byte(`{"control":"kill","id":"r7","from":{"pid":42,"mode":"web"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := line.Value.(*ControlReply); !ok || c.Control != ControlKill || c.ID != "r7" || c.From == nil || *c.From != (From{PID: 42, Mode: "web"}) {
		t.Errorf("control %#v", line.Value)
	}
	line, err = Decode([]byte(`{"answer":"q1","text":"go","id":"r8"}`))
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := line.Value.(*AnswerReply); !ok || a.ID != "r8" {
		t.Errorf("answer %#v", line.Value)
	}
}

// operator_work lists a turn's fields but those of how it ended, which
// only operator_turn carries.
func TestOperatorWorkListsNoEnd(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string][]string{}
	for _, m := range msgs {
		for _, f := range m.Fields {
			fields[m.Name] = append(fields[m.Name], f.Name)
		}
	}
	for _, k := range []string{"current.dir", "current.reply", "current.started", "queue"} {
		if !slices.Contains(fields["operator_work"], k) {
			t.Errorf("operator_work has no %s: %q", k, fields["operator_work"])
		}
	}
	if slices.Contains(fields["operator_work"], "current.outcome") {
		t.Errorf("operator_work lists current.outcome")
	}
	for _, k := range []string{"turn.dir", "turn.reply", "turn.outcome", "turn.ended"} {
		if !slices.Contains(fields["operator_turn"], k) {
			t.Errorf("operator_turn has no %s", k)
		}
	}
}
