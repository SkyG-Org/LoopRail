package std

import (
	"context"
	"io"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestAuthorizeWaitsForItsReply(t *testing.T) {
	s, in, out := pipe(t)
	form := events.Authorize{ID: "authorize-7", File: "triage.toml", Redirect: "http://127.0.0.1:33418/callback",
		Servers: []events.AuthorizeServer{{Name: "tracker", URL: "https://mcp.example.com/mcp", State: events.AuthorizeFailed, Error: "denied"}}}
	got := make(chan events.AuthorizeChoice, 1)
	go func() {
		c, _ := s.Authorize(context.Background(), form)
		got <- c
	}()
	ev := out.next()
	if ev["event"] != "authorize" || ev["id"] != "authorize-7" || ev["redirect"] != form.Redirect {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-7","action":"jump"}}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "authorize.action" {
		t.Errorf("an unknown action: %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-9","action":"retry"}}`+"\n")
	if ev := out.next(); ev["error"] != "not waiting" {
		t.Errorf("another form: %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-7","action":"paste"}}`+"\n")
	if ev := out.next(); ev["error"] != "bad input" || ev["field"] != "authorize.url" {
		t.Errorf("a paste with no address: %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-7","action":"retry"}}`+"\n")
	if c := <-got; c.Action != events.AuthorizeRetry {
		t.Errorf("Authorize took %+v", c)
	}
	go s.Authorized("authorize-7")
	if ev := out.next(); ev["event"] != "closed" || ev["id"] != "authorize-7" {
		t.Errorf("the end of the form: %v", ev)
	}
}
