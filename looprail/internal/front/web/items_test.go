package web

import (
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

func TestItemsAreNamedByTheirValues(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	first, second := 0, 1
	w.ChildChanged(engine.Event{Step: "check", Item: &first, Status: engine.Failed}, nil)
	st := &engine.StepState{Name: "check", Status: engine.Running, Each: []any{map[string]any{"name": "format"}, "lint"}}
	w.ChildChanged(engine.Event{Step: "check", Status: engine.Running}, st)
	w.ChildChanged(engine.Event{Step: "check", Item: &second, Status: engine.Passed}, st)
	items := w.steps["check"].Items
	if len(items) != 2 || items[0].Label != `{"name":"format"}` || items[1].Label != `"lint"` {
		t.Fatalf("items %+v %+v", items[0], items[1])
	}
}
