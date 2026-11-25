package std

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

func TestAnOperatorEventIsAnOperatorLine(t *testing.T) {
	s, _, out := pipe(t)
	item := 1
	go s.Operator(engine.OperatorEvent{Kind: engine.OperatorInvestigation, Step: "test", Item: &item, Text: strings.Repeat("n", 400),
		Tokens: &engine.Tokens{In: 10, Out: 2}, Seconds: 3.5, Verdict: engine.VerdictGiveUp})
	ev := out.next()
	want := map[string]any{"event": "operator", "kind": "investigation", "step": "test", "item": 1.0, "seconds": 3.5, "verdict": "give_up"}
	for k, v := range want {
		if ev[k] != v {
			t.Errorf("%s is %v, want %v: %v", k, ev[k], v, ev)
		}
	}
	if text := ev["text"].(string); len([]rune(text)) != 301 || !strings.HasSuffix(text, "…") {
		t.Errorf("text not cut to 300 characters: %d", len([]rune(text)))
	}
	if tok := ev["tokens"].(map[string]any); tok["in"] != 10.0 || tok["out"] != 2.0 {
		t.Errorf("tokens %v", tok)
	}
}
