package web

import (
	"fmt"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

func TestTrailKeepsTheLastLinesOfEveryStep(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	for i := range 12 {
		w.Live(fmt.Sprintf("step%d", i%3), nil, engine.LiveLog, fmt.Sprintf("line %d", i))
	}
	w.Live("agent", nil, engine.LiveMessage, "hello ")
	w.Live("agent", nil, engine.LiveMessage, "world")
	trail := w.snapshot().Trail
	if len(trail) != trailLines {
		t.Fatalf("trail has %d lines: %+v", len(trail), trail)
	}
	if first := trail[0]; first.Step != "step0" || first.Text != "line 3" {
		t.Fatalf("first line %+v", first)
	}
	if last := trail[len(trail)-1]; last.Step != "agent" || last.Kind != "message" || last.Text != "hello world" {
		t.Fatalf("last line %+v", last)
	}
}
