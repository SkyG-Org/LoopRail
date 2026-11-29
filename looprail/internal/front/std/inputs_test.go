package std

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestCollectWaitsForInputsItAccepts(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan error, 1)
	inputs := []spec.Input{{Name: "slug", Type: "string", Description: "A name."}}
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

// A reply with cancel true declines the request without trying its values,
// and a reply with cancel false is tried as before.
func TestCollectDeclinedByACancel(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan error, 1)
	var tried []map[string]any
	try := func(v map[string]any) []spec.InputError {
		tried = append(tried, v)
		return []spec.InputError{{Field: "slug", Msg: "empty"}}
	}
	inputs := []spec.Input{{Name: "slug", Type: "string", Description: "A name."}}
	go func() { done <- s.Collect(context.Background(), inputs, nil, nil, try) }()
	out.next()
	io.WriteString(in, `{"id":"r1","inputs":{"slug":""},"cancel":false}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["reply"] != "r1" {
		t.Errorf("a reply with cancel false: %v", ev)
	}
	io.WriteString(in, `{"id":"r2","inputs":{},"cancel":"yes"}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "cancel" || ev["reply"] != "r2" {
		t.Errorf("a cancel that is no boolean: %v", ev)
	}
	io.WriteString(in, `{"id":"r3","inputs":{},"cancel":true}`+"\n")
	if err := <-done; !errors.Is(err, events.ErrInputsDeclined) {
		t.Errorf("a declining reply: %v", err)
	}
	if len(tried) != 1 {
		t.Errorf("try was called %d times, want 1", len(tried))
	}
}
