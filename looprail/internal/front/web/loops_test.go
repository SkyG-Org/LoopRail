package web

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// When a looprail step runs again, the page drops its steps of the loop
// before, and gets them again under their loop paths with what their logs
// said; the new loop's steps start afresh, and a record goes to the step of
// its own loop.
func TestALoopBeforeMovesUnderItsLoopPath(t *testing.T) {
	dir := t.TempDir()
	a := attachTo(t, dir)
	c := a.page()
	at := func(s int) *time.Time { v := time.Date(2026, 11, 25, 10, 0, s, 0, time.UTC); return &v }
	write := func(loop, n int, text string) {
		l, err := logs.Open(filepath.Join(dir, "steps", "w", fmt.Sprint(loop), "items", "0", "run"), nil)
		if err != nil {
			t.Fatal(err)
		}
		s := l.Step("x", n, nil, nil)
		s.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindCall, Text: text})
		s.Close()
		l.Close()
		a.w.Sync()
	}
	a.feed(t, events.Run{Event: "run", State: events.RunRunning, Dir: dir, Logs: "logs"},
		events.Design{Event: "design", Looprail: "top", Steps: []events.DesignStep{{Step: "w", Kind: "looprail"}, {Step: "w/x", Kind: "shell"}}},
		events.Step{Event: "step", Step: "w", Status: "running", Loops: 1, Started: at(0)},
		events.Step{Event: "step", Step: "w[0]/x", LoopPath: "w@1[0]/x", Status: "passed", Loops: 1, Started: at(1), Finished: at(2)})
	write(1, 1, "echo one")
	a.feed(t, events.Step{Event: "step", Step: "w", Status: "passed", Loops: 1, Started: at(0), Finished: at(3)},
		events.Step{Event: "step", Step: "w", Status: "pending", Loops: 1},
		events.Step{Event: "step", Step: "w", Status: "running", Loops: 2, Started: at(4)})

	s := steps(a.snapshot(t))
	if _, ok := s["w[0]/x"]; ok {
		t.Errorf("loop 2 starts with loop 1's x: %v", s["w[0]/x"])
	}
	old := s["w@1[0]/x"]
	if old["earlier"] != true || old["path"] != "w/x" || old["status"] != "passed" || !strings.Contains(fmt.Sprint(old["recent"]), "echo one") {
		t.Errorf("loop 1's x is %v", old)
	}
	rounds, _ := s["w"]["rounds"].([]any)
	if len(rounds) != 2 || rounds[0].(map[string]any)["status"] != "passed" || rounds[1].(map[string]any)["status"] != "running" {
		t.Errorf("w's rounds are %v", s["w"]["rounds"])
	}
	moved := false
	for _, m := range heard(t, c) {
		moved = moved || m.Type == "moved" && m.Name == "w[0]/x" && m.To == "w@1[0]/x"
	}
	if !moved {
		t.Error("the page was not told x moved")
	}

	a.feed(t, events.Step{Event: "step", Step: "w[0]/x", LoopPath: "w@2[0]/x", Status: "running", Loops: 1, Started: at(5)})
	write(2, 1, "echo two")
	s = steps(a.snapshot(t))
	if now := fmt.Sprint(s["w[0]/x"]["recent"]); !strings.Contains(now, "echo two") || strings.Contains(now, "echo one") {
		t.Errorf("loop 2's x says %s", now)
	}
	if was := fmt.Sprint(s["w@1[0]/x"]["recent"]); strings.Contains(was, "echo two") {
		t.Errorf("loop 1's x says %s", was)
	}
}

// A record of a looprail step's own run of a loop before goes under that
// loop's path, and one of the loop it is on under the step's name.
func TestARunLevelRecordOfALoopBeforeGoesToItsLoop(t *testing.T) {
	w := &Web{loops: map[string]int{"w": 2}}
	for _, c := range []struct{ step, loopPath, want string }{
		{"w[0]", "w@1[0]", "w@1[0]"},
		{"w", "w@1", "w@1"},
		{"w[0]", "w@2[0]", "w[0]"},
		{"w[0]/x", "w@1[0]/x", "w@1[0]/x"},
	} {
		if got := w.recordStep(logs.Record{Step: c.step, LoopPath: c.loopPath}); got != c.want {
			t.Errorf("the record of %s at %s goes to %s, not %s", c.step, c.loopPath, got, c.want)
		}
	}
}
