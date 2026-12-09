package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stepOutputs are the outputs of the last event of step name that has
// them, with no item.
func (s *session) stepOutputs(name string) map[string]any {
	var out map[string]any
	for _, ev := range s.seen {
		if o, ok := ev["outputs"].(map[string]any); ok && ev["event"] == "step" && ev["step"] == name && ev["item"] == nil {
			out = o
		}
	}
	return out
}

// The tickets example of LRP-0040: a step's list is the options of a
// multi_choice, whose question carries them with their groups and their
// selected ids as its default. Answered with two ids, answer is the two
// options whole, in the order of the list, and the looprail step runs once
// per pick with the fields its looprail takes.
func TestAStepPicksFromAListAndRunsALooprailPerPick(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "ticket.toml")
	os.WriteFile(child, []byte(`
[metadata]
spec_version = "`+spec.Version+`"
name = "ticket"

[inputs.static]
number = { description = "The ticket's number.", schema = { type = "integer" } }
title = { description = "The ticket's title.", schema = { type = "string" } }

[[step.work]]
kind = "shell"
description = "Works on the ticket."
run = ["echo working on {{ inputs.number }}: {{ inputs.title }}"]
`), 0o644)
	options := `[{"id": "1412", "label": "#1412 Retry on 503", "group": "Worth doing", "selected": true, "number": 1412, "title": "Retry on 503"},` +
		` {"id": "1398", "label": "#1398 Rewrite the parser", "group": "Not worth doing", "selected": false, "number": 1398, "title": "Rewrite the parser"}]`
	wf := writeLooprail(t, `
[metadata]
spec_version = "`+spec.Version+`"
name = "tickets"

[[step.curate]]
kind = "shell"
description = "Sorts the tickets into worth doing and not."
run = ["printf '%s' '{\"options\": `+strings.ReplaceAll(options, `"`, `\"`)+`}' > \"$LOOPRAIL_OUTPUTS\""]

[step.curate.outputs]
options = {
  description = "One option per ticket, selected when it is worth doing.",
  schema = {
    type = "array",
    items = {
      type = "object",
      required = ["id", "label", "group", "selected", "number", "title"],
      properties = {
        id = { type = "string" }, label = { type = "string" }, selected = { type = "boolean" },
        group = { type = "string", enum = ["Worth doing", "Not worth doing"] },
        number = { type = "integer" }, title = { type = "string" }
      }
    }
  }
}

[[step.pick]]
kind = "human"
description = "A person picks the tickets to work on."
needs = ["curate"]
ask = "Which tickets should we work on?"
input = { kind = "multi_choice", options = "{{ steps.curate.outputs.options }}" }

[[step.work]]
kind = "looprail"
description = "Works on one picked ticket."
needs = ["pick"]
for_each = "{{ steps.pick.outputs.answer }}"
looprail = "`+child+`"
`)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(dir, "run"), wf)
	q := s.until()
	s.want(q, map[string]any{"event": "question", "step": "pick", "kind": "multi_choice", "default": []any{"1412"}})
	wantOptions := []any{
		map[string]any{"id": "1412", "label": "#1412 Retry on 503", "group": "Worth doing", "selected": true},
		map[string]any{"id": "1398", "label": "#1398 Rewrite the parser", "group": "Not worth doing"},
	}
	if !reflect.DeepEqual(q["options"], wantOptions) {
		t.Fatalf("options %v", q["options"])
	}
	s.send(`{"answer":"` + q["id"].(string) + `","values":["1398","1412"]}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	answer := s.stepOutputs("pick")["answer"].([]any)
	if len(answer) != 2 || answer[0].(map[string]any)["id"] != "1412" || answer[1].(map[string]any)["title"] != "Rewrite the parser" ||
		answer[0].(map[string]any)["number"] != 1412.0 || answer[1].(map[string]any)["selected"] != false {
		t.Errorf("answer %v, want both options whole, 1412 first", answer)
	}
	for _, line := range []string{"working on 1412: Retry on 503", "working on 1398: Rewrite the parser"} {
		if !strings.Contains(s.stderr.String(), line) {
			t.Errorf("stderr has no %q:\n%s", line, s.stderr)
		}
	}
}

// A multi_choice over an empty list asks nobody and passes with answer [],
// so a for_each over it is skipped; a choice over one fails, and its
// failover applies. A confirm answer drives a when with no comparison.
func TestAnEmptyListAndAConfirm(t *testing.T) {
	dir := t.TempDir()
	wf := writeLooprail(t, `
[metadata]
spec_version = "`+spec.Version+`"
name = "empty"

[[step.list]]
kind = "shell"
description = "Lists nothing."
run = ["echo 'items=[]' > \"$LOOPRAIL_OUTPUTS\""]

[step.list.outputs]
items = { description = "The items.", schema = { type = "array", items = { type = "string" } } }

[[step.many]]
kind = "human"
description = "Picks some."
needs = ["list"]
ask = "Which?"
input = { kind = "multi_choice", options = "{{ steps.list.outputs.items }}" }

[[step.each]]
kind = "shell"
description = "Runs per pick."
needs = ["many"]
for_each = "{{ steps.many.outputs.answer }}"
run = ["echo picked {{ each.item }}"]

[[step.one]]
kind = "human"
description = "Picks one."
needs = ["each"]
ask = "Which one?"
input = { kind = "choice", options = "{{ steps.list.outputs.items }}" }

[[step.ok]]
kind = "human"
description = "Confirms."
needs = ["one"]
ask = "Ship?"
input = { kind = "confirm" }

[[step.ship]]
kind = "shell"
description = "Ships."
needs = ["ok"]
when = "{{ steps.ok.outputs.answer }}"
run = ["echo shipped"]
`)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(dir, "run"), wf)
	q := s.until()
	s.want(q, map[string]any{"event": "question", "step": "one"})
	if f, _ := q["failure"].(map[string]any); f == nil || !strings.Contains(f["error"].(string), "is empty; a choice needs at least one option") {
		t.Fatalf("question %v, want the choice's failure", q)
	}
	s.send(`{"answer":"` + q["id"].(string) + `","action":"skip"}`)
	q = s.until()
	s.want(q, map[string]any{"event": "question", "step": "ok", "kind": "confirm"})
	s.send(`{"answer":"` + q["id"].(string) + `","values":true}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := s.stepOutputs("many")["answer"]; !reflect.DeepEqual(got, []any{}) {
		t.Errorf("many's answer %#v, want []", got)
	}
	if got := s.stepOutputs("ok")["answer"]; got != true {
		t.Errorf("ok's answer %#v, want true", got)
	}
	steps := s.steps()
	if steps["many"] != "passed" || steps["each"] != "skipped" || steps["ship"] != "passed" {
		t.Errorf("steps %v", steps)
	}
	if !strings.Contains(s.stderr.String(), "shipped") {
		t.Errorf("stderr %s", s.stderr)
	}
}

// looprail runs answer --value answers a human step's typed question of a
// run another process runs; status shows its kind, its options and the
// command, and text beside the value is refused.
func TestAnswerAStepsTypedQuestionWithAValue(t *testing.T) {
	work := t.TempDir()
	dir, stdout, wait := runInAnother(t, `
[metadata]
spec_version = "`+spec.Version+`"
name = "pick"

[[step.pick]]
kind = "human"
description = "Picks."
ask = "Which?"
input = { kind = "multi_choice", options = [{ id = "a", group = "Now" }, { id = "b", group = "Later", selected = true }] }

[[step.show]]
kind = "shell"
description = "Writes one pick."
needs = ["pick"]
for_each = "{{ steps.pick.outputs.answer }}"
run = ["echo {{ each.id }} {{ each.group }} > `+work+`/{{ each.id }}"]
`)
	q := waitOpen(t, dir, 1)[0]
	code, out, errOut := cli("status", dir)
	for _, want := range []string{"kind: multi_choice (answer with a JSON list of option ids, or stop to end the run)", "  - b [Later] (selected)", "looprail runs answer " + dir + " --id " + q.ID + ` --value '["<option id>", ...]'`} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("no %q in status (exit %d, %s):\n%s", want, code, errOut, out)
		}
	}
	if code, _, errOut := cli("answer", "--value", `["a"]`, "--text", "now", dir); code != 1 || !strings.Contains(errOut, "takes its answer alone") {
		t.Errorf("text beside the value: exit %d, %s", code, errOut)
	}
	if code, out, errOut := cli("answer", "--value", `["b", "a"]`, dir); code != 0 {
		t.Fatalf("answer --value: exit %d, %s %s", code, out, errOut)
	}
	if err := wait(); err != nil {
		t.Fatalf("the run: %v\nstdout: %s", err, stdout.String())
	}
	for id, want := range map[string]string{"a": "a Now", "b": "b Later"} {
		if got, _ := os.ReadFile(filepath.Join(work, id)); strings.TrimSpace(string(got)) != want {
			t.Errorf("pick %s wrote %q, want %q", id, got, want)
		}
	}
}
