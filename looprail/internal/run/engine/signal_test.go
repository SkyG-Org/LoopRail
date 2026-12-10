package engine

import (
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const signalFile = `[metadata]
spec_version = "` + spec.Version + `"
name = "t"

[[step.sh]]
kind = "shell"
description = "Builds."
run = ["true"]

[step.sh.outputs]
devices = { description = "The devices.", schema = { type = "array", items = { type = "string" } } }

[[step.fw]]
kind = "wait"
description = "The result file"
until = { file = "done" }

[[step.q]]
kind = "wait"
description = "The device test"
needs = ["sh"]
until = { signal = true }

[[step.items]]
kind = "wait"
description = "Each device"
needs = ["sh"]
for_each = "{{ steps.sh.outputs.devices }}"
until = { signal = true }
`

// Every signal the table of LRP-0044 refuses is refused with its reason,
// and changes nothing: the waiting step still takes the first signal sent
// to it, and only that one.
func TestSignalsRefuseWhatNoWaitingSignalStepTakes(t *testing.T) {
	f, err := spec.Parse([]byte(signalFile), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s := NewSignals()
	refused := func(target string, fail bool, message, reason string) {
		t.Helper()
		if a := s.Send(target, fail, message); a.Outcome != SignalRefused || a.Early || !strings.Contains(a.Reason, reason) {
			t.Errorf("%s: %+v, want refused with %q", target, a, reason)
		}
	}
	// A signal that came before the step waits is refused as early, so its
	// sender can tell it from the rest and send it again.
	early := func(target, reason string) {
		t.Helper()
		if a := s.Send(target, false, ""); a.Outcome != SignalRefused || !a.Early || !strings.Contains(a.Reason, reason) {
			t.Errorf("%s: %+v, want refused as early with %q", target, a, reason)
		}
	}
	early("q", "has not started its steps")
	var kept []Signal
	s.Open(f, func(sig Signal) SignalAnswer {
		kept = append(kept, sig)
		return SignalAnswer{Outcome: SignalKept}
	})
	early("q", "step q has not started to wait: a signal sent early is not kept")
	refused("nope", false, "", "the run has no step nope")
	refused("sh", false, "", "step sh is a shell step")
	refused("fw", true, "", "step fw waits on until.file, not until.signal")
	refused("items", false, "", "step items has for_each: name one item, as items[<index>]")
	refused("q[1]", false, "", "step q has no for_each, so it has no item 1")
	refused("q[x]", false, "", `"q[x]" names no step`)
	refused("q", true, "two\nlines", "one line")

	w := s.Await("q", nil)
	item := 1
	wi := s.Await("items", &item)
	early("items[0]", "step items[0] has not started to wait")
	if a := s.Send("items[1]", true, "device b failed"); a.Outcome != SignalTaken {
		t.Fatalf("the waiting item refused its signal: %+v", a)
	}
	if got := <-wi.C; !got.Fail || got.Message != "device b failed" || got.Place() != "items[1]" {
		t.Errorf("the item took %+v", got)
	}
	if a := s.Send(" q ", false, "tested"); a.Outcome != SignalTaken {
		t.Fatalf("the waiting step refused its signal: %+v", a)
	}
	refused("q", true, "", "step q is not waiting: it has settled")
	if got := w.Close(); got == nil || got.Fail || got.Message != "tested" {
		t.Errorf("the wait took %+v, want the first signal alone", got)
	}

	s.Mark("q", nil, SignalRetrying)
	early("q", "step q is in its retry_delay")
	s.Mark("q", nil, SignalStopped)
	early("q", "step q is not waiting: the run is ending its steps")
	if len(kept) != 0 {
		t.Errorf("a signal sent while the run winds down was kept: %+v", kept)
	}
	s.End(true)
	if a := s.Send("q", false, "after the stop"); a.Outcome != SignalKept || len(kept) != 1 || kept[0].Message != "after the stop" {
		t.Errorf("a stopped run did not keep a signal to a step that was waiting: %+v, kept %+v", a, kept)
	}
	s.End(false)
	refused("q", false, "", "the run has ended")
}

// A wait closed as its attempt ends hands on the signal taken just before,
// and refuses any after it.
func TestASignalWaitClosedKeepsTheSignalItTook(t *testing.T) {
	f, err := spec.Parse([]byte(signalFile), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s := NewSignals()
	s.Open(f, nil)
	w := s.Await("q", nil)
	if got := w.Close(); got != nil {
		t.Fatalf("a wait with no signal handed on %+v", got)
	}
	if a := s.Send("q", false, ""); a.Outcome != SignalRefused {
		t.Errorf("a closed wait took a signal: %+v", a)
	}
	var none *Signals
	if a := none.Send("q", false, ""); a.Outcome != SignalRefused {
		t.Errorf("a run with no Signals took one: %+v", a)
	}
	if nw := none.Await("q", nil); nw.C != nil || nw.Close() != nil {
		t.Error("a wait with no Signals can be reached")
	}
}
