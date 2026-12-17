package events

import "testing"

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
