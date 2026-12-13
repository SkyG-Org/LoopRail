package web

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestTheSnapshotAndAStateMessageHoldEachRunsState(t *testing.T) {
	a := attachTo(t, t.TempDir())
	at := time.Date(2026, 11, 25, 10, 0, 0, 123456789, time.UTC)
	item := 0
	key, prefix := "ticket@1[1]/checks@2/", "ticket[1]/checks/"
	a.feed(t, events.Run{Event: "run", State: events.RunRunning},
		events.State{Event: "state", Values: map[string]any{"phase": "plan"}},
		events.State{Event: "state", Run: prefix, LoopPath: key, Values: map[string]any{"failures": []any{}}})
	page := a.page()
	a.feed(t,
		events.State{Event: "state", Run: prefix, LoopPath: key, Values: map[string]any{"failures": []any{"a"}},
			Change: &events.StateChange{Step: prefix + "lint", Loop: 1, Op: "append", Name: "failures", At: at}},
		events.State{Event: "state", Run: prefix, LoopPath: key, Values: map[string]any{"failures": []any{"a", "b"}},
			Change: &events.StateChange{Step: prefix + "test", Loop: 1, Item: &item, Op: "append", Name: "failures", At: at}})

	var msgs []*stateView
	for _, m := range heard(t, page) {
		if m.Type == "state" {
			msgs = append(msgs, m.State)
		}
	}
	if len(msgs) != 2 || msgs[1].Key != key || msgs[1].Changes != 2 {
		t.Fatalf("state messages %+v, want one per change of %s", msgs, key)
	}

	snap := a.snapshot(t)
	states, _ := snap["states"].([]any)
	if len(states) != 2 {
		t.Fatalf("the snapshot's states %v, want the run's and %s", snap["states"], key)
	}
	want := map[string]any{
		"key": key, "prefix": prefix, "values": map[string]any{"failures": []any{"a", "b"}}, "changes": float64(2),
		"entries": map[string]any{"failures": map[string]any{
			"changes": float64(2), "writers": []any{prefix + "lint", prefix + "test"},
			"last": map[string]any{"step": prefix + "test", "loop": float64(1), "item": float64(0), "op": "append", "at": "2026-11-25T10:00:00.123456789Z"},
		}},
		"units": []any{
			map[string]any{"step": prefix + "lint", "loop": float64(1), "changes": map[string]any{"failures": float64(1)}},
			map[string]any{"step": prefix + "test", "loop": float64(1), "item": float64(0), "changes": map[string]any{"failures": float64(1)}},
		},
	}
	if !reflect.DeepEqual(states[1], want) {
		b, _ := json.Marshal(states[1])
		t.Errorf("the state view\n%s\nwant\n%v", b, want)
	}
	root := states[0].(map[string]any)
	if root["key"] != "" || root["prefix"] != "" || root["changes"] != float64(0) ||
		!reflect.DeepEqual(root["entries"], map[string]any{}) || !reflect.DeepEqual(root["units"], []any{}) {
		t.Errorf("the run's own state view %v", root)
	}
}

func TestAStepViewCarriesTheStateItStartedWith(t *testing.T) {
	a := attachTo(t, t.TempDir())
	t1, t2 := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC), time.Date(2026, 11, 25, 10, 1, 0, 0, time.UTC)
	item := 0
	a.feed(t, events.Run{Event: "run", State: events.RunRunning},
		events.Step{Event: "step", Step: "fix", Status: "failed", Loops: 1, Started: &t1, Finished: &t1, Log: "l1", StartState: "steps/fix/1/start-state.json"},
		events.Step{Event: "step", Step: "fix", Status: "running", Loops: 2, Started: &t2, Log: "l2", StartState: "steps/fix/2/start-state.json"},
		events.Step{Event: "step", Step: "each", Item: &item, Status: "running", Loops: 1, Started: &t1, Log: "l3", StartState: "steps/each/1/items/0/start-state.json"})
	s := steps(a.snapshot(t))
	if s["fix"]["start_state"] != "steps/fix/2/start-state.json" {
		t.Errorf("fix %v", s["fix"])
	}
	if att := s["fix"]["attempts"].([]any)[0].(map[string]any); att["start_state"] != "steps/fix/1/start-state.json" {
		t.Errorf("fix's attempt %v", att)
	}
	if it := s["each"]["items"].([]any)[0].(map[string]any); it["start_state"] != "steps/each/1/items/0/start-state.json" {
		t.Errorf("each's item %v", it)
	}
}

func TestContentReadsTheStateAStepRunStartedWith(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("steps/fix/1/start-state.json", `{"errors":[{"file":"a.go"}],"passes":1}`)
	write("steps/code/1/start-state.json", `{"passes":0}`)
	write("steps/other/1/start-state.json", `{"passes":9}`)
	a := attachTo(t, dir)
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir},
		events.Step{Event: "step", Step: "fix", Status: "running", Loops: 1, Log: "l", StartState: "steps/fix/1/start-state.json"},
		events.Step{Event: "step", Step: "gone", Status: "running", Loops: 1, Log: "l", StartState: "steps/gone/1/start-state.json"})
	rec := get(a.w, "content?of=state&path=steps/fix/1/start-state.json", "127.0.0.1:1")
	var r stateReply
	json.Unmarshal(rec.Body.Bytes(), &r)
	if want := map[string]any{"errors": []any{map[string]any{"file": "a.go"}}, "passes": float64(1)}; rec.Code != http.StatusOK || !reflect.DeepEqual(r.State, want) {
		t.Errorf("the start state: %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"steps/other/1/start-state.json", "steps/gone/1/start-state.json", "../steps/fix/1/start-state.json", ""} {
		rec := get(a.w, "content?of=state&path="+path, "127.0.0.1:1")
		var r stateReply
		json.Unmarshal(rec.Body.Bytes(), &r)
		if rec.Code != http.StatusNotFound || r.Error == "" || r.State != nil {
			t.Errorf("%q: %d %s, want a 404 with an error", path, rec.Code, rec.Body)
		}
	}
}
