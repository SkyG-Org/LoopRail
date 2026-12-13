package progress

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// An item is named by its whole value from the list when the list is
// known, and the value its event holds, cut to 300 characters, never shows:
// with no list the item is item i, its value marked cut.
func TestAnItemIsNamedByItsWholeValue(t *testing.T) {
	big := map[string]any{"commit": strings.Repeat("c76f7b70", 5), "task": strings.Repeat("main-checks.yml failed ", 20)}
	whole, _ := json.Marshal(big)
	cut := string([]rune(string(whole))[:events.LineMax]) + "…"
	item := func(i int) *int { return &i }
	for _, known := range []bool{true, false} {
		run := model.New()
		run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{
			{Step: "fixes", Kind: "agent", ForEach: "{{ inputs.items }}"},
		}})
		r := &events.Run{Event: "run", State: events.RunRunning}
		if known {
			r.Inputs = map[string]map[string]any{"": {"items": []any{big, "dns"}}}
		}
		run.Apply(r)
		run.Apply(&events.Step{Event: "step", Step: "fixes", Status: model.Running, Loops: 1, Started: at(0)})
		run.Apply(&events.Step{Event: "step", Step: "fixes", Item: item(0), Status: model.Running, Loops: 1, Label: cut})
		items := New(run, NewWaits(*at(0)), *at(1), Options{}).Root.Nodes[0].Items
		if len(items) == 0 {
			t.Fatalf("known %v: no items", known)
		}
		it := items[0]
		switch {
		case known && (it.Name != "item 1 of 2 · main-checks.yml failed…" || it.Raw != string(whole) || it.Cut):
			t.Errorf("a known list's item: %q %q %v", it.Name, it.Raw, it.Cut)
		case known && (len(items) != 2 || items[1].Name != "item 2 of 2 · dns" || items[1].Label != "dns"):
			t.Errorf("a known list's string item: %+v", items[1:])
		case !known && (it.Name != "item 1" || it.Label != "item 1" || it.Raw != "" || !it.Cut):
			t.Errorf("an item with its value cut: %q %q %q %v", it.Name, it.Label, it.Raw, it.Cut)
		}
	}
}
