package std

import (
	"errors"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// A control reply pauses, resumes and kills the run through the function
// SetControl gave, the run event says the pause state, and a refusal is an
// error that names the reply's id.
func TestAControlReplyPausesResumesAndKills(t *testing.T) {
	a := newAttached(t)
	s := a.s
	s.Begin(designFile(), ".")
	a.until("run")
	a.send(`{"control":"pause","id":"r0"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "not waiting", "reply": "r0"})

	gate := &engine.Gate{}
	gate.Observe(s.Paused)
	killed := make(chan struct{})
	s.SetControl(func(action string) error {
		switch action {
		case "pause":
			if !gate.Pause() {
				return errors.New("the run is already paused")
			}
		case "resume":
			if !gate.Resume() {
				return errors.New("the run is not paused")
			}
		case "kill":
			close(killed)
		}
		return nil
	})
	want(t, a.next(), map[string]any{"event": "run", "controls": true})

	a.send(`{"control":"pause","id":"r1"}`)
	want(t, a.next(), map[string]any{"event": "run", "pause": "paused"})
	a.send(`{"control":"pause","id":"r2"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "refused", "message": "the run is already paused", "reply": "r2"})
	a.send(`{"control":"resume","id":"r3"}`)
	if ev := a.next(); ev["event"] != "run" || ev["pause"] != nil {
		t.Fatalf("after resume %v", ev)
	}
	a.send(`{"control":"resume"}`)
	if ev := a.next(); ev["error"] != "refused" || ev["reply"] != nil {
		t.Fatalf("a second resume with no id %v", ev)
	}
	a.send(`{"control":"stop","id":"r4"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "bad input", "field": "control", "reply": "r4"})
	a.send(`{"control":"kill","id":"r5"}`)
	<-killed
}

// Every refusal of a reply names the reply's id: an answer nothing waits
// for, a continue with no checkpoint question, inputs already in, and a
// line that is no reply.
func TestARefusedReplyNamesItsID(t *testing.T) {
	a := newAttached(t)
	a.send(`{"answer":"q9","text":"go","id":"a1"}`)
	want(t, a.next(), map[string]any{"error": "not waiting", "step": "q9", "reply": "a1"})
	a.send(`{"continue":true,"id":"a2"}`)
	want(t, a.next(), map[string]any{"error": "not waiting", "reply": "a2"})
	a.send(`{"inputs":{},"id":"a3"}`)
	want(t, a.next(), map[string]any{"error": "not waiting", "reply": "a3"})
	a.send(`{"nope":1,"id":"a4"}`)
	want(t, a.next(), map[string]any{"error": "bad input", "reply": "a4"})
	a.send(`{"nope":1,"id":5}`)
	if ev := a.next(); ev["reply"] != nil {
		t.Errorf("an id that is no string is named: %v", ev)
	}
}
