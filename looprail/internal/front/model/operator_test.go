package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The latest status update is kept apart from the earlier ones, which stay
// within their bound, oldest first.
func TestTheOperatorsStatusUpdates(t *testing.T) {
	m, c := replay(t,
		`{"event":"operator","kind":"status","headline":"Coding.","confidence":"low"}`,
		`{"event":"operator","kind":"status","headline":"Review next.","worries":["slow CI"],"eta":{"from":`+at(12)+`,"to":`+at(20)+`},"confidence":"medium"}`,
	)
	op := m.Operator
	if !c.Operator || op.Status == nil || op.Status.Headline != "Review next." || op.Status.ETA == nil ||
		len(op.Statuses) != 1 || op.Statuses[0].Headline != "Coding." || len(op.Events) != 2 {
		t.Errorf("the operator's updates %+v %+v", op.Status, op.Statuses)
	}
	for i := range KeptStatuses + 5 {
		line, err := events.Decode(fmt.Appendf(nil, `{"event":"operator","kind":"status","headline":"u%d","confidence":"high"}`, i))
		if err != nil {
			t.Fatal(err)
		}
		m.Apply(line)
	}
	if len(op.Statuses) != KeptStatuses || op.Statuses[0].Headline != "u4" || op.Status.Headline != fmt.Sprintf("u%d", KeptStatuses+4) {
		t.Errorf("kept %d earlier updates from %q, latest %q", len(op.Statuses), op.Statuses[0].Headline, op.Status.Headline)
	}
}

func TestETAWords(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	eta := func(from, to time.Duration) events.Operator {
		return events.Operator{ETA: &events.ETA{From: now.Add(from), To: now.Add(to)}}
	}
	for _, c := range []struct {
		status events.Operator
		want   string
	}{
		{events.Operator{}, "unknown"},
		{eta(12*time.Minute, 20*time.Minute), "about 12 to 20 min more"},
		{eta(15*time.Minute, 15*time.Minute), "about 15 min more"},
		{eta(-time.Minute, 20*time.Minute), "up to 20 min more"},
		{eta(-time.Hour, -time.Minute), "unknown"},
		{eta(-time.Hour, 0), "unknown"},
		{eta(90*time.Minute, 3*time.Hour+20*time.Minute), "about 90 min to 3.5 h more"},
		{eta(2*time.Hour, 3*time.Hour), "about 2 to 3 h more"},
	} {
		if got := ETAWords(c.status, false, now); got != c.want {
			t.Errorf("%+v: %q, want %q", c.status.ETA, got, c.want)
		}
	}
	// A run that ended has no estimate, however far its latest end lies.
	ahead := eta(12*time.Minute, 20*time.Minute)
	if got := ETAWords(ahead, true, now); got != EstimateEnded {
		t.Errorf("an ended run's estimate is %q, want %q", got, EstimateEnded)
	}
	if LiveETA(ahead.ETA, true, now) != nil {
		t.Error("an ended run keeps a live estimate")
	}
}
