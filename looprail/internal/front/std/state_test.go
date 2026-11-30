package std

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestRunStateIsTheStateEvent(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	at := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	item := 1
	s.RunState("", "", map[string]any{"passes": 0}, nil)
	s.RunState("ticket[1]/checks/", "ticket@1[1]/checks@2/", map[string]any{"failures": []any{"a"}},
		&engine.StateChange{Step: "ticket[1]/checks/lint", Loop: 2, Item: &item, Op: spec.StateAppend, Name: "failures", At: at})

	out.mu.Lock()
	defer out.mu.Unlock()
	want := []string{
		`{"event":"state","run":"","values":{"passes":0}}`,
		`{"event":"state","run":"ticket[1]/checks/","loop_path":"ticket@1[1]/checks@2/","values":{"failures":["a"]},"change":{"step":"ticket[1]/checks/lint","loop":2,"item":1,"op":"append","name":"failures","at":"2026-11-25T10:00:00Z"}}`,
	}
	if !reflect.DeepEqual(out.lines, want) {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(out.lines, "\n"), strings.Join(want, "\n"))
	}
}

const seenParent = `[metadata]
spec_version = "1.0.0"
name = "parent"

[state.done]
description = "How many items are done."
schema = { type = "integer" }

[state.items]
description = "The items to run the child on."
schema = {
  type = "array",
  items = { type = "object", required = ["n"], properties = { n = { type = "integer" } } }
}
default = [{ n = 1 }, { n = 2 }, { n = 3 }]

[[step.plan]]
kind = "shell"
description = "Counts."
run = ["echo done=1 >> $LOOPRAIL_STATE_UPDATES"]

[[step.child]]
kind = "looprail"
description = "Runs the child on each item."
looprail = "child.toml"
needs = ["plan"]
for_each = "{{ state.items }}"
`

const seenChild = `[metadata]
spec_version = "1.0.0"
name = "child"

[state.seen]
description = "What the child saw."
schema = {
  type = "array",
  items = { type = "object", required = ["n"], properties = { n = { type = "integer" } } }
}

[[step.see]]
kind = "shell"
description = "Sees twice."
run = [
  "echo 'seen+={\"n\": 1}' >> $LOOPRAIL_STATE_UPDATES",
  "echo 'seen+={\"n\": 2}' >> $LOOPRAIL_STATE_UPDATES",
]
`

// runStd runs the looprail name of files under a Std, and gives the lines
// it sent.
func runStd(t *testing.T, name string, files map[string]string) []map[string]any {
	t.Helper()
	dir := t.TempDir()
	for n, text := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	f, err := spec.Load(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	code, err := flow.Run(context.Background(), flow.Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: flow.Fresh, Front: s, Output: io.Discard})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	var lines []map[string]any
	for _, l := range out.lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, m)
	}
	return lines
}

func TestARunWithStateSendsEachRunsStateEvents(t *testing.T) {
	lines := runStd(t, "parent.toml", map[string]string{"parent.toml": seenParent, "child.toml": seenChild})
	runs := map[string][]map[string]any{}
	for _, l := range lines {
		if l["event"] == "state" {
			key, _ := l["loop_path"].(string)
			runs[key] = append(runs[key], l)
		}
	}
	root := runs[""]
	if len(root) != 2 || root[0]["change"] != nil || root[0]["run"] != "" {
		t.Fatalf("the run's state events %v, want its start and one change", root)
	}
	if c := root[1]["change"].(map[string]any); c["step"] != "plan" || c["loop"] != float64(1) || c["op"] != "set" || c["name"] != "done" || c["item"] != nil {
		t.Errorf("the run's change %v", c)
	}
	for i, key := range []string{"child@1[0]/", "child@1[1]/", "child@1[2]/"} {
		evs := runs[key]
		if len(evs) != 3 {
			t.Fatalf("%s sent %d state events, want 3: %v", key, len(evs), evs)
		}
		prefix := fmt.Sprintf("child[%d]/", i)
		if evs[0]["run"] != prefix || evs[0]["change"] != nil || !reflect.DeepEqual(evs[0]["values"], map[string]any{"seen": []any{}}) {
			t.Errorf("%s starts with %v, want the defaults under %s", key, evs[0], prefix)
		}
		if c := evs[2]["change"].(map[string]any); c["step"] != prefix+"see" || c["op"] != "append" || c["name"] != "seen" {
			t.Errorf("%s's last change %v", key, c)
		}
	}
	if len(runs) != 4 {
		t.Errorf("state events of %d runs, want 4", len(runs))
	}
	for _, l := range lines {
		if l["event"] == "step" && l["log"] != nil && l["start_state"] == nil {
			t.Errorf("a step event with a log and no start_state: %v", l)
		}
	}
}

func TestARunWithNoStateSendsNoStateEvent(t *testing.T) {
	plain := `[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.plan]]
kind = "shell"
description = "Plans."
run = ["true"]

[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
needs = ["plan"]
`
	child := `[metadata]
spec_version = "1.0.0"
name = "child"

[[step.see]]
kind = "shell"
description = "Sees."
run = ["true"]
`
	lines := runStd(t, "parent.toml", map[string]string{"parent.toml": plain, "child.toml": child})
	steps := 0
	for _, l := range lines {
		if l["event"] == "state" {
			t.Errorf("a state event: %v", l)
		}
		if _, ok := l["start_state"]; ok {
			t.Errorf("a line with start_state: %v", l)
		}
		if l["event"] == "step" {
			steps++
		}
	}
	if steps == 0 {
		t.Error("no step event")
	}
}
