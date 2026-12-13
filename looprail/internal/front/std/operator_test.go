package std

import (
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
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

// A status event carries its update, each text cut to its bound, and no
// eta when the estimate is unknown.
func TestAStatusEventCarriesItsUpdate(t *testing.T) {
	s, _, out := pipe(t)
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.FixedZone("x", 3600))
	go s.Operator(engine.OperatorEvent{Kind: engine.OperatorStatus, Status: &engine.StatusUpdate{Posted: at,
		Headline: "Tests pass; the review is next.", Detail: strings.Repeat("d", events.DetailMax+5),
		Worries: []string{"one", " ", "two", "three", "four", "five", "six"}, Confidence: "medium",
		ETA: &engine.ETA{From: at.Add(12 * time.Minute), To: at.Add(20 * time.Minute), Basis: "two review rounds"}}})
	ev := out.next()
	if ev["kind"] != "status" || ev["headline"] != "Tests pass; the review is next." || ev["confidence"] != "medium" {
		t.Errorf("status event %v", ev)
	}
	if d := ev["detail"].(string); len([]rune(d)) != events.DetailMax+1 || !strings.HasSuffix(d, "…") {
		t.Errorf("detail not cut: %d", len([]rune(d)))
	}
	if w := ev["worries"].([]any); len(w) != events.WorriesMax || w[0] != "one" || w[1] != "two" {
		t.Errorf("worries %v", w)
	}
	if eta := ev["eta"].(map[string]any); eta["from"] != "2026-12-06T09:12:00Z" || eta["to"] != "2026-12-06T09:20:00Z" || eta["basis"] != "two review rounds" {
		t.Errorf("eta %v", eta)
	}
	go s.Operator(engine.OperatorEvent{Kind: engine.OperatorStatus, Status: &engine.StatusUpdate{Headline: "Unsure.", Confidence: "low"}})
	if ev := out.next(); ev["eta"] != nil || ev["worries"] != nil || ev["detail"] != nil {
		t.Errorf("an unknown estimate %v", ev)
	}
}
