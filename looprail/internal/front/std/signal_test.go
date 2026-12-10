package std

import "testing"

// The protocol delivers no signal yet, so a signal reply, a release or a failure,
// is refused as not waiting with the reason and its id, and one that names
// no step is bad input.
func TestASignalReplyIsRefusedUntilTheProtocolDeliversIt(t *testing.T) {
	a := newAttached(t)
	for _, line := range []string{`{"signal":"deploy-ready","id":"s1"}`, `{"signal":"deploy[2]","fail":true,"message":"The deploy failed.","id":"s1"}`} {
		a.send(line)
		want(t, a.next(), map[string]any{"event": "error", "error": "not waiting", "reply": "s1",
			"message": noSignal})
	}
	for _, line := range []string{`{"signal":3,"id":"s2"}`, `{"signal":"","id":"s2"}`, `{"signal":"deploy-ready","fail":"yes","id":"s2"}`} {
		a.send(line)
		want(t, a.next(), map[string]any{"event": "error", "error": "bad input", "field": "signal", "reply": "s2"})
	}
}
