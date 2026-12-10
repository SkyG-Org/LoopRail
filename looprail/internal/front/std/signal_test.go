package std

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// A signal reply goes to the function SetSignals gave: the signal event
// says it was taken, kept or replaced, naming the reply; a signal that came
// before its step waits is not waiting, and any other refusal is refused,
// each with the reason. Before SetSignals a signal is early, and one that
// names no step is bad input.
func TestASignalReplyIsSentToTheRunAndAnswered(t *testing.T) {
	a := newAttached(t)
	a.send(`{"signal":"deploy-ready","id":"s0"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "not waiting", "reply": "s0",
		"message": "the run takes no signal yet: send it again once its steps have started"})

	type sent struct {
		target, message string
		fail            bool
	}
	var got []sent
	answers := []engine.SignalAnswer{
		{Outcome: engine.SignalTaken},
		{Outcome: engine.SignalKept},
		{Outcome: engine.SignalReplaced},
		engine.EarlySignal("step deploy-ready has not started to wait"),
		engine.RefuseSignal("step deploy-ready is not waiting: it has settled"),
	}
	a.s.SetSignals(func(target string, fail bool, message string) engine.SignalAnswer {
		got = append(got, sent{target, message, fail})
		next := answers[0]
		answers = answers[1:]
		return next
	})
	a.send(`{"signal":" deploy[2] ","fail":true,"message":"The deploy failed.","id":"s1"}`)
	want(t, a.next(), map[string]any{"event": "signal", "signal": "deploy[2]", "outcome": "taken", "reply": "s1"})
	a.send(`{"signal":"deploy-ready","id":"s2"}`)
	want(t, a.next(), map[string]any{"event": "signal", "signal": "deploy-ready", "outcome": "kept", "reply": "s2"})
	a.send(`{"signal":"deploy-ready"}`)
	want(t, a.next(), map[string]any{"event": "signal", "signal": "deploy-ready", "outcome": "replaced", "reply": nil})
	a.send(`{"signal":"deploy-ready","id":"s3"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "not waiting", "reply": "s3",
		"message": "step deploy-ready has not started to wait"})
	a.send(`{"signal":"deploy-ready","id":"s4"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "refused", "reply": "s4",
		"message": "step deploy-ready is not waiting: it has settled"})
	if len(got) != 5 || got[0] != (sent{" deploy[2] ", "The deploy failed.", true}) || got[1] != (sent{"deploy-ready", "", false}) {
		t.Errorf("sent %+v", got)
	}

	for _, line := range []string{`{"signal":3,"id":"s5"}`, `{"signal":"","id":"s5"}`, `{"signal":"deploy-ready","fail":"yes","id":"s5"}`} {
		a.send(line)
		want(t, a.next(), map[string]any{"event": "error", "error": "bad input", "field": "signal", "reply": "s5"})
	}
	a.none()
}
