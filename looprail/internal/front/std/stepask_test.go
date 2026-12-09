package std

import (
	"context"
	"io"
	"reflect"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

const typedSteps = `
[metadata]
spec_version = "` + spec.Version + `"
name = "x"

[[step.pick]]
kind = "human"
description = "Picks."
ask = "Which?"
input = { kind = "multi_choice", options = [
  { id = "a", label = "A", group = "Worth doing", number = 1 },
  { id = "b", group = "Not worth doing", selected = true, number = 2 },
] }

[[step.ok]]
kind = "human"
description = "Confirms."
ask = "Ship?"
input = { kind = "confirm" }
`

type noScope struct{}

func (noScope) Resolve(tmpl.Ref) (any, bool, error) { return nil, false, nil }

// stepTask is the task of the step name of typedSteps, asked through s.
func stepTask(t *testing.T, s *Std, name string) *engine.Task {
	t.Helper()
	f, err := spec.Parse([]byte(typedSteps), spec.Source{Path: "x.toml", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range f.Steps {
		if st.Name == name {
			return &engine.Task{Step: st, File: f, Scope: noScope{}, Attention: s, Cwd: t.TempDir(), RunDir: t.TempDir()}
		}
	}
	t.Fatalf("no step %s", name)
	return nil
}

// A human step's typed question goes out with its kind, its options with
// their groups and its selected ids as its default. It takes values, which
// its check checks, and refuses files, decline and text beside the value
// as bad input, while the question waits. The answer is the options
// picked, whole, in the order of the options. The text stop alone ends the
// run.
func TestAStepsTypedQuestionTakesValuesAlone(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan engine.Result, 1)
	go func() { done <- kinds.Human{}.Run(context.Background(), stepTask(t, s, "pick")) }()
	ev := out.next()
	if ev["kind"] != "multi_choice" || ev["source"] != nil || asJSON(t, ev["default"]) != `["b"]` ||
		asJSON(t, ev["options"]) != `[{"group":"Worth doing","id":"a","label":"A"},{"group":"Not worth doing","id":"b","selected":true}]` {
		t.Errorf("question %v", ev)
	}
	for _, tt := range []struct{ line, field string }{
		{`{"answer":"q1","values":["a"],"files":["/w/x"]}`, "files"},
		{`{"answer":"q1","values":["a"],"text":"only if time allows"}`, "text"},
		{`{"answer":"q1","action":"decline"}`, "action"},
		{`{"answer":"q1","values":["c"]}`, "values"},
		{`{"answer":"q1","values":"a"}`, "values"},
	} {
		io.WriteString(in, tt.line+"\n")
		if ev := out.next(); ev["error"] != "bad input" || ev["field"] != tt.field || ev["id"] != "q1" {
			t.Errorf("%s: %v, want bad input on %s", tt.line, ev, tt.field)
		}
	}
	io.WriteString(in, `{"answer":"q1","values":["b","a"]}`+"\n")
	res := <-done
	want := []any{
		map[string]any{"id": "a", "label": "A", "group": "Worth doing", "number": int64(1)},
		map[string]any{"id": "b", "group": "Not worth doing", "selected": true, "number": int64(2)},
	}
	if res.Err != nil || !reflect.DeepEqual(res.Outputs["answer"], want) {
		t.Errorf("result %+v, want answer %v", res, want)
	}

	go func() { done <- kinds.Human{}.Run(context.Background(), stepTask(t, s, "ok")) }()
	if ev := out.next(); ev["kind"] != "confirm" {
		t.Errorf("question %v", ev)
	}
	io.WriteString(in, `{"answer":"q2","text":"STOP"}`+"\n")
	if res := <-done; !res.Stop || res.Err == nil {
		t.Errorf("stop gave %+v, want the run stopped", res)
	}
}
