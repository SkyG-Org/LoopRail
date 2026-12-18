package std

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

// On a form of harnesses an input goes to the form's intake and leaves the
// form open, an empty one or a method with no id is refused naming its
// field, and skip answers the form; a form of servers refuses the actions
// of harnesses.
func TestAHarnessFormTakesItsActions(t *testing.T) {
	took := make(chan events.AuthorizeChoice, 1)
	intake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c events.AuthorizeChoice
		json.NewDecoder(r.Body).Decode(&c)
		took <- c
	}))
	t.Cleanup(intake.Close)
	s, in, out := pipe(t)
	form := events.Authorize{ID: "authorize-harness-1", Servers: []events.AuthorizeServer{}, Intake: intake.URL,
		Harnesses: []events.AuthorizeHarness{{Name: "pi", Command: []string{"pi-acp"}, State: events.AuthorizeOpen, Skippable: true}}}
	got := make(chan events.AuthorizeChoice, 1)
	go func() {
		c, _ := s.Authorize(context.Background(), form)
		got <- c
	}()
	if ev := out.next(); ev["event"] != "authorize" || ev["intake"] != intake.URL {
		t.Fatalf("event %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-harness-1","action":"input","text":"CODE-1"}}`+"\n")
	if c := <-took; c.Action != events.AuthorizeInput || c.Text != "CODE-1" {
		t.Errorf("the intake took %+v", c)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-harness-1","action":"input"}}`+"\n")
	if ev := out.next(); ev["field"] != "authorize.text" {
		t.Errorf("an input with no text: %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-harness-1","action":"method"}}`+"\n")
	if ev := out.next(); ev["field"] != "authorize.method" {
		t.Errorf("a method with no id: %v", ev)
	}
	io.WriteString(in, `{"authorize":{"form":"authorize-harness-1","action":"skip"}}`+"\n")
	if c := <-got; c.Action != events.AuthorizeSkip {
		t.Errorf("Authorize took %+v", c)
	}

	servers := events.Authorize{ID: "authorize-8", Redirect: "http://127.0.0.1:33418/callback", Servers: []events.AuthorizeServer{{Name: "tracker", State: events.AuthorizeOpen}}}
	go s.Authorize(context.Background(), servers)
	out.next()
	io.WriteString(in, `{"authorize":{"form":"authorize-8","action":"skip"}}`+"\n")
	if ev := out.next(); ev["field"] != "authorize.action" {
		t.Errorf("skip on a form of servers: %v", ev)
	}
}
