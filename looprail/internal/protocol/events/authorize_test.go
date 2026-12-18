package events

import (
	"slices"
	"testing"
)

// Check refuses an unknown action and a paste with no address, and keeps an
// address only on a paste, so a cancel or retry that carries one stays a
// cancel or retry (LRP-0046).
func TestAuthorizeChoiceCheck(t *testing.T) {
	for _, c := range []struct {
		in    AuthorizeChoice
		field string
		url   string
	}{
		{AuthorizeChoice{Action: "open"}, "authorize.action", ""},
		{AuthorizeChoice{Action: AuthorizePaste, URL: "  "}, "authorize.url", ""},
		{AuthorizeChoice{Action: AuthorizePaste, URL: " http://127.0.0.1:1/callback?code=c "}, "", "http://127.0.0.1:1/callback?code=c"},
		{AuthorizeChoice{Action: AuthorizeCancel, URL: "http://127.0.0.1:1/callback?code=c"}, "", ""},
		{AuthorizeChoice{Action: AuthorizeRetry, URL: "http://127.0.0.1:1/callback?code=c"}, "", ""},
		{AuthorizeChoice{Action: AuthorizeMethodPick, Method: " "}, "authorize.method", ""},
		{AuthorizeChoice{Action: AuthorizeMethodPick, Method: "chat-gpt"}, "", ""},
		{AuthorizeChoice{Action: AuthorizeInput, Text: "\n"}, "authorize.text", ""},
		{AuthorizeChoice{Action: AuthorizeInput, Text: "CODE-1\n"}, "", ""},
		{AuthorizeChoice{Action: AuthorizeSkip, Text: "CODE-1", Method: "m"}, "", ""},
	} {
		got := c.in
		r := got.Check()
		field := ""
		if r != nil {
			field = r.Field
		}
		if field != c.field || (r == nil && got.URL != c.url) {
			t.Errorf("%+v: refused on %q, url %q", c.in, field, got.URL)
		}
	}
}

// Only an input keeps its text, trimmed of its line end, only a method its
// id, and only a paste or an input counts as a secret, so neither reaches
// replies.jsonl.
func TestAuthorizeChoiceKeepsOnlyItsOwnField(t *testing.T) {
	in := AuthorizeChoice{Action: AuthorizeInput, Text: "CODE-1\r\n", Method: "m", URL: "u"}
	if r := in.Check(); r != nil || in.Text != "CODE-1" || in.Method != "" || in.URL != "" || !in.Secret() {
		t.Errorf("input: %+v, refused %v", in, r)
	}
	skip := AuthorizeChoice{Action: AuthorizeSkip, Text: "CODE-1"}
	if r := skip.Check(); r != nil || skip.Secret() {
		t.Errorf("skip: %+v, refused %v", skip, r)
	}
}

// The acting harness is the one whose sign-in runs or waits on a person,
// and the actions offered follow its state and methods.
func TestActingHarness(t *testing.T) {
	methods := []AuthorizeMethod{{ID: "login", Type: MethodTerminal}, {ID: "web", Type: MethodAgent}}
	a := Authorize{Harnesses: []AuthorizeHarness{
		{Name: "claude", State: AuthorizeSignedIn},
		{Name: "codex", State: AuthorizePending},
		{Name: "pi", State: AuthorizeOpen, Methods: methods, Method: "login", Skippable: true},
	}}
	if h, i := a.ActingHarness(); i != 2 || h.Name != "pi" {
		t.Fatalf("acting %d %s", i, h.Name)
	}
	if got := HarnessActions(a.Harnesses[2]); !slices.Equal(got, []string{AuthorizeInput, AuthorizeSkip, AuthorizeRetry, AuthorizeCancel}) {
		t.Errorf("terminal actions %v", got)
	}
	a.Harnesses[2].State = AuthorizeSignedIn
	if h, i := a.ActingHarness(); i != 1 || h.Name != "codex" {
		t.Fatalf("acting %d %s", i, h.Name)
	}
	if _, i := a.Acting(); i != -1 {
		t.Errorf("a form of harnesses has an acting server %d", i)
	}
	open := AuthorizeHarness{State: AuthorizeOpen, Methods: methods, Method: "web", Redirect: "http://127.0.0.1:1455/auth/callback"}
	if got := HarnessActions(open); !slices.Equal(got, []string{AuthorizePaste, AuthorizeRetry, AuthorizeCancel}) {
		t.Errorf("agent actions %v", got)
	}
	if got := HarnessActions(AuthorizeHarness{State: AuthorizeChoose, Methods: methods}); !slices.Equal(got, []string{AuthorizeMethodPick, AuthorizeRetry, AuthorizeCancel}) {
		t.Errorf("choose actions %v", got)
	}
}
