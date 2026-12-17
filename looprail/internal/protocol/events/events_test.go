package events

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestProtocolCoversEveryWireField(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) == 0 {
		t.Fatal("no messages")
	}
	seen := map[string]int{}
	for _, m := range msgs {
		seen[m.Direction+" "+m.Name]++
		if m.Example == "" || m.Summary == "" || len(m.Fields) == 0 {
			t.Errorf("%s %s is incomplete", m.Direction, m.Name)
		}
	}
	for _, name := range []string{"event run", "event migrate", "event migrated", "event confirm", "event inputs", "event error", "event checkpoint", "event step", "event state", "event question", "event signal", "event operator", "event operator_work", "event operator_turn", "event limits", "event done", "reply migrate", "reply confirm", "reply inputs", "reply continue", "reply authorize", "reply answer", "reply control", "reply operator", "reply title", "reply signal"} {
		if seen[name] != 1 {
			t.Errorf("%s appears %d times", name, seen[name])
		}
	}
}

func TestTheProtocolKeepsItsOrder(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range msgs {
		got = append(got, m.Direction+" "+m.Name)
	}
	want := []string{"event design", "event run", "event migrate", "event migrated", "event confirm", "event inputs", "event error", "event checkpoint", "event proceed", "event authorize", "event step", "event state", "event question", "event closed", "event signal", "event operator", "event operator_work", "event operator_turn", "event limits", "event done", "reply migrate", "reply confirm", "reply inputs", "reply continue", "reply authorize", "reply answer", "reply control", "reply operator", "reply title", "reply signal"}
	if !slices.Equal(got, want) {
		t.Errorf("order %q, want %q", got, want)
	}
}

func TestCountTokens(t *testing.T) {
	for n, want := range map[int]string{0: "0", 850: "850", 12345: "12.3k", 1_240_000: "1.24M"} {
		if got := CountTokens(n); got != want {
			t.Errorf("CountTokens(%d) = %q, want %q", n, got, want)
		}
	}
	if (*Tokens)(nil).String() != "-" || (&Tokens{}).String() != "-" {
		t.Error("no tokens is not -")
	}
}

// Every example decodes back to its line's type and name.
func TestDecodeReadsEveryExample(t *testing.T) {
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		line, err := Decode([]byte(m.Example))
		if err != nil {
			t.Errorf("%s %s: %v", m.Direction, m.Name, err)
			continue
		}
		if line.Direction != m.Direction || line.Name != m.Name {
			t.Errorf("%s %s decoded as %s %s", m.Direction, m.Name, line.Direction, line.Name)
		}
	}
	line, err := Decode([]byte(`{"event":"step","step":"ci","status":"running","loops":1,"tokens":{"in":3,"out":4}}`))
	if err != nil {
		t.Fatal(err)
	}
	if st, ok := line.Value.(*Step); !ok || st.Step != "ci" || st.Tokens == nil || st.Tokens.Out != 4 {
		t.Errorf("step %#v", line.Value)
	}
	line, err = Decode([]byte(`{"answer":"q1","action":"retry"}`))
	if err != nil {
		t.Fatal(err)
	}
	if a, ok := line.Value.(*AnswerReply); !ok || !reflect.DeepEqual(*a, AnswerReply{Answer: "q1", Action: "retry"}) {
		t.Errorf("answer %#v", line.Value)
	}
}

// A title reply decodes with an empty title too, which clears a person's
// title.
func TestDecodeReadsAnEmptyTitle(t *testing.T) {
	line, err := Decode([]byte(`{"title":"","id":"r9"}`))
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := line.Value.(*TitleReply); !ok || r.Title != "" || r.ID != "r9" {
		t.Errorf("title %#v", line.Value)
	}
}

func TestDecodeRefusesWhatIsNoLine(t *testing.T) {
	for _, in := range []string{`[1]`, `null`, `{"event":"nope"}`, `{"event":3}`, `{"nope":1}`, `{"event":"step","loops":"x"}`} {
		if _, err := Decode([]byte(in)); err == nil {
			t.Errorf("%s decoded", in)
		}
	}
	if _, err := Decode([]byte(`{"nope":1}`)); err != ErrUnknown {
		t.Errorf("an unknown line: %v", err)
	}
}

func TestReplyKeysAreTheReplies(t *testing.T) {
	if got := ReplyKeys(); !slices.Equal(got, []string{"migrate", "confirm", "inputs", "continue", "authorize", "answer", "control", "operator", "title", "signal"}) {
		t.Errorf("reply keys %q", got)
	}
}

// throwaway is an event a test adds the way an event's file does: its type,
// and one register call with its fields, its example and its summary.
type throwaway struct {
	Event string `json:"event"`
	Note  string `json:"note,omitempty"`
}

func registerThrowaway() {
	register(entry{
		order: 85, name: "throwaway", direction: DirEvent,
		summary: "Never: a test adds it.",
		example: throwaway{Event: "throwaway", Note: "hi"},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always throwaway."},
			"note":  {Type: "string", What: "A note."},
		},
	})
}

// An event is added by one file alone: no shared list names it, and the
// table, the protocol and the decoder all take it.
func TestAnEventIsAddedByItsOwnFile(t *testing.T) {
	saved := slices.Clone(table)
	t.Cleanup(func() { table = saved })
	registerThrowaway()
	msgs, err := Protocol()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(msgs, func(m Message) bool { return m.Name == "throwaway" })
	if i < 0 || msgs[i-1].Name != "limits" || msgs[i+1].Name != "done" {
		t.Fatalf("throwaway is not between limits and done: %v", i)
	}
	if got := msgs[i].Fields; len(got) != 2 || got[1].Name != "note" || got[1].Type != "string" {
		t.Errorf("fields %+v", got)
	}
	line, err := Decode([]byte(`{"event":"throwaway","note":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := line.Value.(*throwaway); !ok || v.Note != "x" {
		t.Errorf("decoded %#v", line.Value)
	}
	defer func() {
		if recover() == nil {
			t.Error("a second throwaway was registered")
		}
	}()
	registerThrowaway()
}

func TestAFieldWithNoDescriptionFails(t *testing.T) {
	saved := slices.Clone(table)
	t.Cleanup(func() { table = saved })
	register(entry{order: 1, name: "bare", direction: DirEvent, summary: "Never.", example: throwaway{Event: "bare"},
		fields: map[string]Doc{"event": {Type: "string", What: "Always bare."}}})
	if _, err := Protocol(); err == nil || !strings.Contains(err.Error(), "event bare has no description for note") {
		t.Errorf("error %v", err)
	}
}

// walk follows pointers, slices and maps to the structs they hold, and
// stops at a time.
func TestWalkFindsNestedFields(t *testing.T) {
	keys := map[string]bool{}
	walk("", reflect.TypeFor[Question](), keys)
	for _, k := range []string{"failure.operator.access_missing.why", "failure.operator.fix.commands", "item"} {
		if !keys[k] {
			t.Errorf("no %s in %v", k, keys)
		}
	}
	keys = map[string]bool{}
	walk("", reflect.TypeFor[Limits](), keys)
	if !keys["limits.in_use"] {
		t.Errorf("no limits.in_use in %v", keys)
	}
	keys = map[string]bool{}
	walk("", reflect.TypeFor[Checkpoint](), keys)
	if len(keys) != 4 {
		t.Errorf("checkpoint keys %v", keys)
	}
}
