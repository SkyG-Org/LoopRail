package telemetry_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
)

// TestCleanKeepsAnglesAndRejectsTheRest checks the strings of an event keep
// "<" and ">", which the key of every looprail's own MCP tool holds, and
// still turn every other character outside the names into invalid, with
// the rejected keys of a count folded into one.
func TestCleanKeepsAnglesAndRejectsTheRest(t *testing.T) {
	long := strings.Repeat("<", 70)
	kept := map[string]string{
		"looprail_<file>": "looprail_<file>",
		"<>":              "<>",
		"a.b/c-d_e":       "a.b/c-d_e",
		long:              long[:64],
	}
	rejected := []string{"a b", "A", "x:y", "{x}", "a|b", "é", "looprail_<file>\n"}

	telemetrytest.On(t)
	for in := range kept {
		telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassMCPToolError, Where: in})
	}
	for _, in := range rejected {
		telemetry.Record(telemetry.ErrorEvent{Class: telemetry.ClassMCPToolError, Where: in})
	}
	calls := map[string]int{}
	want := map[string]any{}
	for in, out := range kept {
		calls[in] = 1
		want[out] = 1.0
	}
	for i, in := range rejected {
		calls[in] = i + 1
	}
	want["invalid"] = float64(len(rejected) * (len(rejected) + 1) / 2)
	telemetry.Record(telemetry.MCPEvent{Client: "test", Calls: calls})

	events := telemetrytest.Queued(t)
	if n := len(kept) + len(rejected) + 1; len(events) != n {
		t.Fatalf("queued %d events, want %d", len(events), n)
	}
	where := map[string]int{}
	for _, ev := range events[:len(events)-1] {
		s, _ := ev["where"].(string)
		where[s]++
	}
	wantWhere := map[string]int{"invalid": len(rejected)}
	for _, out := range kept {
		wantWhere[out] = 1
	}
	if !reflect.DeepEqual(where, wantWhere) {
		t.Errorf("where of the error events = %v, want %v", where, wantWhere)
	}
	if got := events[len(events)-1]["calls"]; !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %v, want %v", got, want)
	}
}

// The outcomes a run's end gives are the end words the run records.
func TestOutcomesAreTheEndWords(t *testing.T) {
	for outcome, end := range map[telemetry.Outcome]string{
		telemetry.OutcomePassed:      events.EndPassed,
		telemetry.OutcomeFailed:      events.EndFailed,
		telemetry.OutcomeCancelled:   events.EndCancelled,
		telemetry.OutcomeInterrupted: events.EndInterrupted,
	} {
		if string(outcome) != end {
			t.Errorf("outcome %q, end %q", outcome, end)
		}
	}
}
