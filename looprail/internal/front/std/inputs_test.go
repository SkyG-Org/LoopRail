package std

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

func TestCollectWaitsForInputsItAccepts(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan error, 1)
	str, _ := schema.Parse(map[string]any{"type": "string"})
	inputs := []spec.Input{{Name: "slug", Declaration: spec.Declaration{Description: "A name.", Schema: str}}}
	try := func(v map[string]any) []spec.InputError {
		if v["slug"] == "" {
			return []spec.InputError{{Field: "slug", Msg: "empty"}}
		}
		return nil
	}
	go func() {
		done <- s.Collect(context.Background(), inputs, nil, []spec.InputError{{Field: "slug", Msg: "missing"}}, try)
	}()
	ev := out.next()
	if fields := ev["fields"].([]any); ev["event"] != "inputs" || len(fields) != 1 || fields[0].(map[string]any)["name"] != "slug" {
		t.Fatalf("event %v", ev)
	}
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "slug" || ev["message"] != "missing" {
		t.Errorf("initial error %v", ev)
	}
	io.WriteString(in, `{"inputs":[1]}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["message"] != "inputs must be a JSON object" {
		t.Errorf("not an object: %v", ev)
	}
	io.WriteString(in, `{"inputs":{"slug":""}}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["message"] != "empty" {
		t.Errorf("a refused value: %v", ev)
	}
	io.WriteString(in, `{"inputs":{"slug":"x"}}`+"\n")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	io.WriteString(in, `{"inputs":{"slug":"y"}}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" || ev["message"] != "the inputs are already in" {
		t.Errorf("inputs after the inputs: %v", ev)
	}
	closed := New(strings.NewReader(""), io.Discard)
	if err := closed.Collect(context.Background(), inputs, nil, nil, try); err == nil {
		t.Error("Collect returned nothing once stdin closed")
	}
}

// A reply that declines ends Collect with events.ErrInputsDeclined and is
// never tried; one with no cancel, or cancel false, is tried; and a cancel
// that is no boolean is a bad input on cancel.
func TestCollectEndsOnAReplyThatDeclines(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan error, 1)
	str, _ := schema.Parse(map[string]any{"type": "string"})
	inputs := []spec.Input{{Name: "slug", Declaration: spec.Declaration{Description: "A name.", Schema: str}}}
	var tried []map[string]any
	try := func(v map[string]any) []spec.InputError {
		tried = append(tried, v)
		return []spec.InputError{{Field: "slug", Msg: "empty"}}
	}
	go func() {
		done <- s.Collect(context.Background(), inputs, nil, nil, try)
	}()
	if ev := out.next(); ev["event"] != "inputs" {
		t.Fatalf("event %v", ev)
	}
	for _, bad := range []string{`"yes"`, `1`, `null`} {
		io.WriteString(in, `{"id":"r0","inputs":{},"cancel":`+bad+`}`+"\n")
		if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "cancel" || ev["reply"] != "r0" {
			t.Errorf("a cancel of %s: %v", bad, ev)
		}
	}
	for _, reply := range []string{`{"inputs":{"slug":""}}`, `{"inputs":{"slug":""},"cancel":false}`} {
		io.WriteString(in, reply+"\n")
		if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "slug" {
			t.Errorf("%s: %v", reply, ev)
		}
	}
	io.WriteString(in, `{"id":"r1","inputs":{"slug":"x"},"cancel":true}`+"\n")
	if err := <-done; !errors.Is(err, events.ErrInputsDeclined) {
		t.Errorf("a reply that declines: %v", err)
	}
	if len(tried) != 2 {
		t.Errorf("tried %v, want only the two replies that do not decline", tried)
	}
}
