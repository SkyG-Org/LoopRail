package std

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

func TestConfirmWaitsForAChoiceItAccepts(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan error, 1)
	ev := events.Confirm{Event: "confirm", File: "wf.toml", Inputs: []events.ConfirmInput{{Name: "slug", Type: "string", Source: events.SourceRequired}}}
	var tried []events.ConfirmChoice
	try := func(ch events.ConfirmChoice) []events.Error {
		tried = append(tried, ch)
		if ch.Inputs["slug"] == nil {
			return []events.Error{{Error: events.BadInput, Field: "slug", Message: "is required"}, {Error: events.BadInput, Field: "limits.shell", Message: "no"}}
		}
		return nil
	}
	go func() { done <- s.Confirm(context.Background(), ev, try) }()
	if got := out.next(); got["event"] != "confirm" || got["file"] != "wf.toml" {
		t.Fatalf("event %v", got)
	}
	io.WriteString(in, `{"confirm":1}`+"\n")
	if got := out.next(); got["error"] != "bad input" || got["field"] != "confirm" {
		t.Errorf("a choice that is no object: %v", got)
	}
	io.WriteString(in, `{"id":"r1","confirm":{"start":true}}`+"\n")
	for _, field := range []string{"slug", "limits.shell"} {
		if got := out.next(); got["error"] != "bad input" || got["field"] != field || got["reply"] != "r1" {
			t.Errorf("the error of %s: %v", field, got)
		}
	}
	io.WriteString(in, `{"confirm":{"start":true,"inputs":{"slug":"x"},"models":{"coder":null,"reviewer":1}}}`+"\n")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	last := tried[len(tried)-1]
	if last.Inputs["slug"] != "x" || last.Models["coder"] != nil || last.Models["reviewer"] == nil || *last.Models["reviewer"] != 1 {
		t.Errorf("the choice tried %+v", last)
	}
	io.WriteString(in, `{"confirm":{"start":true}}`+"\n")
	if got := out.next(); got["error"] != "not waiting" {
		t.Errorf("a choice after the confirmation: %v", got)
	}
}

func TestConfirmCancelledAndClosed(t *testing.T) {
	s, in, out := pipe(t)
	done := make(chan error, 1)
	go func() { done <- s.Confirm(context.Background(), events.Confirm{Event: "confirm"}, nil) }()
	out.next()
	io.WriteString(in, `{"confirm":{"start":false}}`+"\n")
	if err := <-done; !errors.Is(err, events.ErrDeclined) {
		t.Errorf("a declined confirmation: %v", err)
	}
	closed := New(strings.NewReader(""), io.Discard)
	if err := closed.Confirm(context.Background(), events.Confirm{Event: "confirm"}, nil); err == nil {
		t.Error("Confirm returned nothing once stdin closed")
	}
}
