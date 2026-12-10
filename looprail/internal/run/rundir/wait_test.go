package rundir

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// A wait step's wait is open, apart from the questions, until it ended: it
// waits on its condition, with its description and when it began, and the
// status lists it under Waiting for, with no answer command.
func TestAWaitIsOpenUntilItEnds(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	w := engine.Wait{Step: "devqueue", Description: "Waiting for the device test", Until: "file", Since: since}
	id := rec.Wait(w)
	q := engine.Question{Step: "approve", Ask: "Go on?"}
	qid := rec.Question(q)
	act, err := ReadActivity(dir)
	if err != nil || len(act.Open) != 2 {
		t.Fatalf("activity %+v %v", act, err)
	}
	got := act.Open[0]
	if got.ID != id || got.Step != "devqueue" || !got.Waits() || got.Description != w.Description || got.Until != "file" || got.Since == nil || !got.Since.Equal(since) || got.Ask != "" {
		t.Errorf("open wait %+v", got)
	}
	if act.Open[1].ID != qid || act.Open[1].Waits() {
		t.Errorf("open question %+v", act.Open[1])
	}
	var b bytes.Buffer
	Waiting(&b, "r1", act.Open)
	out := b.String()
	waiting, onYou := strings.Index(out, "Waiting for:"), strings.Index(out, "Waiting on you:")
	if waiting < 0 || onYou < waiting || !strings.Contains(out[:onYou], "step devqueue, waiting for: Waiting for the device test") || strings.Contains(out[:onYou], "answer") {
		t.Errorf("status:\n%s", out)
	}
	w.Attempt, w.Attempts, w.API = 2, 3, &engine.WaitAPI{Requests: 7, Status: 503, Unanswered: 3, MaxUnanswered: 5}
	rec.WaitUpdated(id, w)
	if act, err := ReadActivity(dir); err != nil || len(act.Open) != 2 || act.Open[0].Attempt != 2 || act.Open[0].Attempts != 3 || act.Open[0].API == nil || *act.Open[0].API != *w.API {
		t.Errorf("activity once the wait was updated %+v %v", act, err)
	}
	rec.WaitEnded(id, w, 90*time.Second)
	if st, err := Read(dir); err != nil || st.WaitMs != 90000 {
		t.Errorf("wait_ms %d %v, want 90000", st.WaitMs, err)
	}
	if act, err := ReadActivity(dir); err != nil || len(act.Open) != 1 || act.Open[0].ID != qid {
		t.Errorf("activity once the wait ended %+v %v", act, err)
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
}
