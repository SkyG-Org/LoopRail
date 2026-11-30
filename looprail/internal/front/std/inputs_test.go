package std

import (
	"context"
	"io"
	"strings"
	"testing"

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
