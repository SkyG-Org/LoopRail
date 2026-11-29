package confirm

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

func event(t *testing.T) *events.Confirm {
	t.Helper()
	line, err := events.Decode([]byte(`{"event":"confirm","file":"wf.toml","inputs":[` +
		`{"name":"task","type":"string","value":"fix","source":"given"},` +
		`{"name":"count","type":"int","min":1,"default":2,"value":2,"source":"default"},` +
		`{"name":"mode","type":"enum","values":["fast","slow"],"source":"required"}],` +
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
