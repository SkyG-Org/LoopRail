package confirm

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func event(t *testing.T) *events.Confirm {
	t.Helper()
	line, err := events.Decode([]byte(`{"event":"confirm","file":"wf.toml","inputs":[` +
		`{"name":"task","schema":{"type":"string"},"value":"fix","source":"given"},` +
		`{"name":"count","default":2,"schema":{"type":"integer","minimum":1},"value":2,"source":"default"},` +
		`{"name":"mode","schema":{"enum":["fast","slow"]},"source":"required"}],` +
		`"agents":[{"name":"coder","models":["claude opus","codex gpt-5"]},{"name":"reviewer","models":["claude sonnet"]}],` +
		`"limits":[{"key":"shell","max":4,"source":"file"},{"key":"agent.x","source":"none"}],` +
		`"kinds":[{"key":"agent","max":30,"source":"default"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return line.Value.(*events.Confirm)
}

func TestADraftStartsAsTheEventShowsIt(t *testing.T) {
	d := New(event(t))
	if got := d.Text.Inputs; got["task"] != "fix" || got["count"] != "2" || got["mode"] != "" {
		t.Errorf("inputs %v", got)
	}
	if d.Text.Models["coder"] != Failover || d.Text.Limits["shell"] != "4" || d.Text.Limits["agent.x"] != "" || d.Text.Kinds["agent"] != "30" {
		t.Errorf("text %+v", d.Text)
	}
	if got := d.Fields(); !slices.Equal(got, []string{"task", "count", "mode", "models.coder", "models.reviewer", "limits.shell", "limits.agent.x", "kinds.agent"}) {
		t.Errorf("fields %v", got)
	}
	for _, f := range d.Fields() {
		if d.Edited(f) {
			t.Errorf("%s is edited at the start", f)
		}
	}
}

func TestACompleteDraftMakesTheReplyThatStartsTheRunAsShown(t *testing.T) {
	d := New(event(t))
	d.Set("mode", "slow")
	ch, errs := d.Choice()
	if len(errs) > 0 {
		t.Fatalf("errors %v", errs)
	}
	b, _ := json.Marshal(events.ConfirmReply{Confirm: &ch})
	want := `{"confirm":{"start":true,"inputs":{"count":2,"mode":"slow","task":"fix"},"models":{"coder":null},"limits":{"shell":4},"kinds":{"agent":30}}}`
	if string(b) != want {
		t.Errorf("reply %s\n want %s", b, want)
	}
}

func TestEditsAreMarkedCountedAndReset(t *testing.T) {
	d := New(event(t))
	d.Set("count", "5")
	d.Set("limits.shell", "2")
	d.SetModel("coder", 1)
	for _, f := range []string{"count", "limits.shell", "models.coder"} {
		if !d.Edited(f) {
			t.Errorf("%s is not marked edited", f)
		}
	}
	if d.EditedIn(Inputs) != 1 || d.EditedIn(Models) != 1 || d.EditedIn(Limits) != 1 {
		t.Errorf("counts %d %d %d", d.EditedIn(Inputs), d.EditedIn(Models), d.EditedIn(Limits))
	}
	ch, _ := d.Choice()
	if fmt.Sprint(ch.Inputs["count"]) != "5" || *ch.Models["coder"] != 1 || ch.Limits["shell"] != 2 {
		t.Errorf("choice %+v", ch)
	}
	d.Reset("count")
	d.ResetSection(Models)
	if d.Edited("count") || d.Edited("models.coder") || !d.Edited("limits.shell") {
		t.Errorf("after the resets %+v", d.Text)
	}
	d.ResetSection(Limits)
	if d.EditedIn(Limits) != 0 {
		t.Error("the limits are still edited")
	}
}

func TestWhatIsWrongIsNamedByFieldAndBlocksTheReply(t *testing.T) {
	d := New(event(t))
	d.Set("task", "x")
	d.Set("count", "many")
	d.Set("limits.shell", "0")
	d.Set("limits.agent.x", "  ")
	d.Set("kinds.agent", "-3")
	d.SetModel("coder", 9)
	errs := d.Check()
	got := map[string]string{}
	for _, e := range errs {
		got[e.Field] = e.Msg
	}
	for _, field := range []string{"count", "mode", "limits.shell", "kinds.agent", "models.coder"} {
		if got[field] == "" {
			t.Errorf("no error for %s: %v", field, got)
		}
	}
	if got["limits.agent.x"] != "" || got["task"] != "" {
		t.Errorf("errors for good fields: %v", got)
	}
	if got["mode"] != "is required" || d.First() != "count" {
		t.Errorf("mode %q, the first is %q", got["mode"], d.First())
	}
	d.Set("count", "3")
	if d.Errors["count"] != "" {
		t.Error("editing a field keeps its error")
	}
}

func TestTheRunsErrorsReplaceThoseBefore(t *testing.T) {
	d := New(event(t))
	d.Apply([]events.Error{{Field: "task", Message: "too short"}, {Field: "task", Message: "and odd"}, {Field: "", Message: "general"}})
	if d.Errors["task"] != "too short and odd" || len(d.Errors) != 1 {
		t.Errorf("errors %v", d.Errors)
	}
	d.Apply([]events.Error{{Field: "limits.shell", Message: "no"}})
	if _, ok := d.Errors["task"]; ok || d.First() != "limits.shell" {
		t.Errorf("errors %v", d.Errors)
	}
}

func TestTheSummaryLinesSayModelsByNameAndLimitsByScope(t *testing.T) {
	d := New(event(t))
	d.SetModel("coder", 1)
	var all []string
	for _, s := range []Section{Inputs, Models, Limits} {
		for _, l := range d.Lines(s) {
			all = append(all, l.Label+"="+l.Value+"|"+l.Note)
		}
	}
	text := strings.Join(all, "\n")
	for _, want := range []string{"coder=Pin codex gpt-5|", "reviewer=claude sonnet|one model", "count=2|default", "mode=—|required",
		"shell=4|this run, from the looprail", "agent.x=no cap|this run, not capped", "agent (all runs)=30|your home, built in"} {
		if !strings.Contains(text, want) {
			t.Errorf("no line %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "coder=Pin 1") {
		t.Error("a model is shown by its row")
	}
	if d.ModelName(d.Ev.Agents[0]) != "codex gpt-5" {
		t.Errorf("the model is %q", d.ModelName(d.Ev.Agents[0]))
	}
}

func schemaEvent(t *testing.T) *events.Confirm {
	t.Helper()
	line, err := events.Decode([]byte(`{"event":"confirm","file":"wf.toml","inputs":[` +
		`{"name":"tags","schema":{"type":"array","items":{"type":"string"}},"value":["a","b"],"source":"given"},` +
		`{"name":"opts","schema":{"type":"object"},"value":{"deep":true},"source":"given"},` +
		`{"name":"flag","schema":{"type":"boolean"},"value":false,"source":"given"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	return line.Value.(*events.Confirm)
}

func TestAnArrayAndAnObjectAreShownAndEnteredAsJSON(t *testing.T) {
	d := New(schemaEvent(t))
	if got := d.Text.Inputs; got["tags"] != `["a","b"]` || got["opts"] != `{"deep":true}` || got["flag"] != "false" {
		t.Fatalf("inputs %v", got)
	}
	d.Set("tags", `["x","y","z"]`)
	ch, errs := d.Choice()
	if len(errs) > 0 {
		t.Fatalf("errors %v", errs)
	}
	if got := fmt.Sprint(ch.Inputs["tags"]); got != "[x y z]" {
		t.Errorf("tags %v", ch.Inputs["tags"])
	}
	d.Set("tags", `["x", 2]`)
	d.Set("flag", "1")
	d.Check()
	if got := d.Errors["tags"]; got != `[1]: 2 is not a string` {
		t.Errorf("tags error %q", got)
	}
	if got := d.Errors["flag"]; got != "1 is not true or false" {
		t.Errorf("flag error %q", got)
	}
}

// limitCase is a case of testdata/limits.json, which the page's
// live-confirm.test.js runs through limitProblem too.
type limitCase struct {
	Text   string `json:"text"`
	Capped bool   `json:"capped"`
	Error  string `json:"error"`
}

func TestALimitsTextIsCheckedByTheSharedCases(t *testing.T) {
	b, err := os.ReadFile("testdata/limits.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []limitCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		max := 0
		if c.Capped {
			max = 4
		}
		ev := &events.Confirm{Limits: []events.ConfirmLimit{{Key: "shell", Max: max}}, Kinds: []events.ConfirmLimit{{Key: "agent", Max: max}}}
		d := New(ev)
		d.Set(LimitField("shell"), c.Text)
		d.Set(KindField("agent"), c.Text)
		d.Check()
		for _, f := range []string{LimitField("shell"), KindField("agent")} {
			if got := d.Errors[f]; got != c.Error {
				t.Errorf("%q, capped %v: %s says %q, want %q", c.Text, c.Capped, f, got, c.Error)
			}
		}
	}
}

func TestASchemaNumberWrittenAsAFractionOrAnExponentIsRead(t *testing.T) {
	line, err := events.Decode([]byte(`{"event":"confirm","inputs":[` +
		`{"name":"n","schema":{"type":"number","minimum":3.0,"maximum":1e2},"value":5,"source":"given"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	d := New(line.Value.(*events.Confirm))
	for text, want := range map[string]string{"5": "", "100": "", "2": "2 is below minimum 3", "150": "150 is above maximum 100"} {
		d.Set("n", text)
		d.Check()
		if got := d.Errors["n"]; got != want {
			t.Errorf("%s: error %q, want %q", text, got, want)
		}
	}
}

// schemaCase is a case of ts/common/schema.cases.json, which kit.test.js
// runs through the page's kit.schema too: what an input's text is read as,
// the JSON the page writes of its value, or the run's error. A case the page leaves
// "unchecked" has a pattern only Go reads, so the page lets the text by
// where the run refuses it.
type schemaCase struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Text   string          `json:"text"`
	JSON   *string         `json:"json"`
	Error  string          `json:"error"`
	Page   string          `json:"page"`
}

func TestAnInputsTextIsReadByTheSharedSchemaCases(t *testing.T) {
	b, err := os.ReadFile("../ts/common/schema.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []schemaCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no schema case")
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if (c.JSON == nil) == (c.Error == "") {
				t.Fatal("a case holds one of json and error")
			}
			line, err := events.Decode([]byte(`{"event":"confirm","inputs":[{"name":"v","schema":` + string(c.Schema) + `,"source":"required"}]}`))
			if err != nil {
				t.Fatal(err)
			}
			d := New(line.Value.(*events.Confirm))
			d.Set("v", c.Text)
			ch, errs := d.Choice()
			if c.Error != "" {
				if got := d.Errors["v"]; got != c.Error {
					t.Fatalf("%q: error %q, want %q", c.Text, got, c.Error)
				}
				return
			}
			if len(errs) > 0 {
				t.Fatalf("%q: %v", c.Text, errs)
			}
			// The page writes a number as typed and the run reads it as a
			// float, so the two are held to the same value, not the same text.
			raw, err := json.Marshal(ch.Inputs["v"])
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(*c.JSON), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%q: read as %s, want %s", c.Text, raw, *c.JSON)
			}
		})
	}
}
