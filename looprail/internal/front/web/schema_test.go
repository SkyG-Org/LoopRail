package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

var (
	objectSchema = map[string]any{"type": "object", "required": []any{"a"}}
	arraySchema  = map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}
)

// The inputs form takes an array or an object as JSON: its field carries the
// schema and its one-line description, the text is read as LRP-0031 reads it,
// and a wrong entry is answered with the LRP's message.
func TestTheInputsFormTakesJSONForAnArrayAndAnObject(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Inputs{Event: "inputs", Fields: []events.Field{
		{Name: "meta", Schema: objectSchema},
		{Name: "ids", Schema: arraySchema, Default: []any{1, 2}},
	}})
	form := a.snapshot(t)["requests"].([]any)[0].(map[string]any)
	fields := form["fields"].([]any)
	meta, ids := fields[0].(map[string]any), fields[1].(map[string]any)
	if meta["describe"] != "object, required a" || fmt.Sprint(meta["schema"]) != "map[required:[a] type:object]" || meta["type"] != nil {
		t.Errorf("the meta field %v", meta)
	}
	if ids["describe"] != "array of integer" || ids["default"] != "[1,2]" || ids["required"] != false {
		t.Errorf("the ids field %v", ids)
	}
	for text, want := range map[string]string{
		`not json`:  "is not an object",
		`[1]`:       "is not an object",
		`{"b":1}`:   "a",
		`{"a":1}`:   "",
		`{"a": 1 }`: "",
	} {
		p := answer(t, a.post("answer", fmt.Sprintf(`{"id":"inputs","values":{"meta":%q,"ids":"[1, \"x\"]"}}`, text), nil))
		msg := fmt.Sprint(p.body["errors"])
		if p.code != http.StatusUnprocessableEntity || !strings.Contains(msg, "ids") || (want != "" && !strings.Contains(msg, want)) || (want == "" && strings.Contains(msg, "meta")) {
			t.Errorf("meta %s: %d %v", text, p.code, p.body)
		}
	}
	if a.replied() != 0 {
		t.Fatalf("a wrong entry reached the run")
	}
	got := a.post("answer", `{"id":"inputs","values":{"meta":"{\"a\": 1}","ids":"[3,4]"}}`, nil)
	r := a.reply(t, 1)
	in := r["inputs"].(map[string]any)
	if fmt.Sprint(in["meta"]) != "map[a:1]" || fmt.Sprint(in["ids"]) != "[3 4]" {
		t.Errorf("the inputs reply %v", r)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the answer: %d %v", p.code, p.body)
	}
}

// The confirmation shows an array or an object input as JSON, reads the text a
// page posts for it by its schema, and keeps what an input with a default
// takes when its text is empty.
func TestTheConfirmationTakesJSONForAnArrayAndAnObject(t *testing.T) {
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, events.Confirm{Event: "confirm", File: "x.toml", Inputs: []events.ConfirmInput{
		{Name: "meta", Schema: objectSchema, Value: map[string]any{"a": 1}, Source: events.SourceGiven},
		{Name: "ids", Schema: arraySchema, Default: []any{1}, Value: []any{1}, Source: events.SourceDefault},
		{Name: "name", Schema: map[string]any{"type": "string"}, Value: "x", Source: events.SourceGiven},
	}})
	form := a.snapshot(t)["requests"].([]any)[0].(map[string]any)
	in := form["confirm"].(map[string]any)["inputs"].([]any)
	meta, ids := in[0].(map[string]any), in[1].(map[string]any)
	if meta["value"] != `{"a":1}` || meta["describe"] != "object, required a" || ids["value"] != "[1]" || ids["default"] != "[1]" {
		t.Errorf("the inputs %v", in)
	}
	p := answer(t, a.post("answer", `{"id":"confirm","confirm":{"start":true,"inputs":{"meta":"{}","ids":"[\"x\"]","name":"  "}}}`, nil))
	if msg := fmt.Sprint(p.body["errors"]); p.code != http.StatusUnprocessableEntity || !strings.Contains(msg, "meta") || !strings.Contains(msg, "ids") || !strings.Contains(msg, "name") {
		t.Errorf("wrong entries: %d %v", p.code, p.body)
	}
	if a.replied() != 0 {
		t.Fatalf("a wrong entry reached the run")
	}
	got := a.post("answer", `{"id":"confirm","confirm":{"start":true,"inputs":{"meta":"{\"a\": 2}","ids":"","name":" y "}}}`, nil)
	r := a.reply(t, 1)
	choice := r["confirm"].(map[string]any)["inputs"].(map[string]any)
	if fmt.Sprint(choice["meta"]) != "map[a:2]" || fmt.Sprint(choice["ids"]) != "[1]" || choice["name"] != " y " {
		t.Errorf("the choice %v", r)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the answer: %d %v", p.code, p.body)
	}
}

// The web page and the terminal UI read the same text of the confirmation
// alike: the page's post is read by the draft the terminal edits. A value
// past the schema's maximum is answered beside its field, and the run does
// not start.
func TestTheConfirmationReadsTheTextAsTheTerminalDoes(t *testing.T) {
	ev := events.Confirm{Event: "confirm", File: "x.toml", Inputs: []events.ConfirmInput{
		{Name: "count", Schema: map[string]any{"type": "integer", "maximum": 5}, Default: 2, Value: 2, Source: events.SourceDefault},
		{Name: "level", Schema: map[string]any{"type": "integer"}, Default: 1, Value: 1, Source: events.SourceDefault},
		{Name: "task", Schema: map[string]any{"type": "string"}, Value: "fix", Source: events.SourceGiven},
		{Name: "word", Schema: map[string]any{"type": "string"}, Value: "x", Source: events.SourceGiven},
		{Name: "ids", Schema: arraySchema, Value: []any{9}, Source: events.SourceGiven},
		{Name: "kept", Schema: arraySchema, Value: []any{7}, Source: events.SourceGiven},
	}}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	line, err := events.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	terminal := func(texts map[string]string) *confirm.Draft {
		d := confirm.New(line.Value.(*events.Confirm))
		for name, text := range texts {
			d.Set(confirm.InputField(name), text)
		}
		return d
	}
	body := func(texts map[string]string) string {
		b, err := json.Marshal(map[string]any{"id": "confirm", "confirm": map[string]any{"start": true, "inputs": texts}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	a := attachTo(t, t.TempDir())
	a.feed(t, events.Run{Event: "run", State: events.RunStarting}, ev)

	bad := map[string]string{"count": "9", "task": "  ", "word": "  a ", "ids": "[1,2]"}
	p := answer(t, a.post("answer", body(bad), nil))
	if p.code != http.StatusUnprocessableEntity {
		t.Fatalf("a wrong entry: %d %v", p.code, p.body)
	}
	web := map[string]string{}
	for _, e := range p.body["errors"].([]any) {
		e := e.(map[string]any)
		web[e["field"].(string)] = e["msg"].(string)
	}
	tui := map[string]string{}
	for _, e := range terminal(bad).Check() {
		tui[e.Field] = e.Msg
	}
	if fmt.Sprint(web) != fmt.Sprint(tui) || web["count"] != "9 is above maximum 5" || web["task"] != "is required" {
		t.Errorf("the page's errors %v, the terminal's %v", web, tui)
	}
	if a.replied() != 0 {
		t.Fatalf("a wrong entry reached the run")
	}

	good := map[string]string{"count": "3", "level": "", "task": "fix it", "word": "  a ", "ids": "[1,2]"}
	got := a.post("answer", body(good), nil)
	r := a.reply(t, 1)
	ch, errs := terminal(good).Choice()
	if len(errs) > 0 {
		t.Fatalf("the terminal's errors %v", errs)
	}
	webInputs, _ := json.Marshal(r["confirm"].(map[string]any)["inputs"])
	tuiInputs, _ := json.Marshal(ch.Inputs)
	if string(webInputs) != string(tuiInputs) || string(webInputs) != `{"count":3,"ids":[1,2],"kept":[7],"level":1,"task":"fix it","word":"  a "}` {
		t.Errorf("the page's inputs %s, the terminal's %s", webInputs, tuiInputs)
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning})
	if p := answer(t, got); p.code != http.StatusOK {
		t.Errorf("the answer: %d %v", p.code, p.body)
	}
}
