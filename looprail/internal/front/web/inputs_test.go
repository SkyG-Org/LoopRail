package web

import (
	"encoding/json"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
)

func TestRunInputsReachThePage(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	c := &client{ch: make(chan []byte, 8)}
	w.clients[c] = true
	given := map[string]any{"issue": float64(12)}
	w.RunInputs("", given)
	w.RunInputs("w[1]/", map[string]any{"slug": "live-trace"})
	w.RunInputs("", map[string]any{"issue": float64(12)})
	given["issue"] = float64(99)
	if len(c.ch) != 2 {
		t.Fatalf("sent %d run messages, want 2: the same values again send nothing", len(c.ch))
	}
	b, err := json.Marshal(w.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Run struct {
			Inputs map[string]map[string]any `json:"inputs"`
		} `json:"run"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m.Run.Inputs[""]["issue"] != float64(12) || m.Run.Inputs["w[1]/"]["slug"] != "live-trace" {
		t.Fatalf("snapshot inputs: %v", m.Run.Inputs)
	}
}
