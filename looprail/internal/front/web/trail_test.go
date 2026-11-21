package web

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/render"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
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

func TestTheSnapshotCarriesTheLastRecordsAndEachIsSent(t *testing.T) {
	w := New(render.Classic, "127.0.0.1:1", "test", nil)
	page := &client{ch: make(chan []byte, 100)}
	w.clients[page] = true
	for i := range 25 {
		w.Record(logs.Record{V: logs.Version, Seq: uint64(i + 1), Source: logs.SourceLooprail, Kind: logs.KindStep, Text: fmt.Sprintf("record %d", i)})
	}
	b, err := json.Marshal(w.snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Records []record `json:"records"`
	}
	if err := json.Unmarshal(b, &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.Records) != keptRecords {
		t.Fatalf("the snapshot holds %d records", len(snap.Records))
	}
	for i, r := range snap.Records {
		if want := fmt.Sprintf("record %d", 15+i); r.Text != want || r.ID == "" {
			t.Errorf("record %d is %q, want %q", i, r.Text, want)
		}
	}
	if len(page.ch) != 25 {
		t.Fatalf("the page got %d events", len(page.ch))
	}
	for i := range 25 {
		var m struct {
			Type   string         `json:"type"`
			Record map[string]any `json:"record"`
		}
		if err := json.Unmarshal(<-page.ch, &m); err != nil {
			t.Fatal(err)
		}
		if m.Type != "record" || len(m.Record) != 13 || m.Record["id"] == "" || m.Record["text"] != fmt.Sprintf("record %d", i) {
			t.Errorf("event %d: %+v", i, m)
		}
	}
}
