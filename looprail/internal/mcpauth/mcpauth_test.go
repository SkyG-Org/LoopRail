package mcpauth_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth/mcpauthtest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// redirect is a redirect address on a port no other test uses.
func redirect(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	return "http://" + addr + "/callback"
}

func options(t *testing.T, ask mcpauth.Asker) mcpauth.Options {
	return mcpauth.Options{Store: mcpauth.Store{Dir: filepath.Join(t.TempDir(), "auth")}, Redirect: redirect(t), Ask: ask, File: "triage.toml"}
}

// call calls the server's tool once, through the session's handler.
func call(t *testing.T, s *mcpauth.Session, url string) error {
	t.Helper()
	return callCtx(context.Background(), s, url)
}

// callCtx is call for a step whose context is ctx.
func callCtx(ctx context.Context, s *mcpauth.Session, url string) error {
	client := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, OAuthHandler: s.Handler(ctx, "tracker", "find"), DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		return err
	}
	defer session.Close()
	_, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "search", Arguments: map[string]any{"query": "open"}})
	return err
}

func TestASignInIsKeptForTheNextRun(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{Scopes: []string{"issues:read"}})
	person := &mcpauthtest.Person{}
	opts := options(t, person)
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL, Scopes: []string{"issues:read"}}}
	s, err := mcpauth.Open(context.Background(), servers, opts)
	if err != nil {
		t.Fatalf("open: %v (%v)", err, person.Err())
	}
	forms := person.Forms()
	if len(forms) == 0 || forms[0].Servers[0].State != events.AuthorizeOpen || forms[0].Servers[0].Issuer != srv.Issuer || forms[0].Servers[0].Link == "" {
		t.Fatalf("forms %+v", forms)
	}
	if ended := person.Ended(); len(ended) != 1 || ended[0] != forms[0].ID {
		t.Errorf("ended %v", ended)
	}
	if err := call(t, s, srv.URL); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(opts.Store.Dir)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the grants folder: %v %v", info, err)
	}
	files, _ := filepath.Glob(filepath.Join(opts.Store.Dir, "*.json"))
	for _, f := range files {
		if info, err := os.Stat(f); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, info, err)
		}
	}
	again := &mcpauthtest.Person{}
	opts.Ask = again
	s2, err := mcpauth.Open(context.Background(), servers, opts)
	if err != nil || len(again.Forms()) != 0 {
		t.Fatalf("the second run: %v, forms %v", err, again.Forms())
	}
	if err := call(t, s2, srv.URL); err != nil {
		t.Fatal(err)
	}
	if n := srv.Registrations.Load(); n != 1 {
		t.Errorf("%d clients registered, want 1", n)
	}
	srv.Revoke()
	if _, err := mcpauth.Open(context.Background(), servers, opts); err != nil {
		t.Fatalf("after a revoke: %v", err)
	}
	if n := srv.Registrations.Load(); n != 1 {
		t.Errorf("a sign-in again registered: %d clients", n)
	}
}

func TestAPreRegisteredClientAndItsIssuer(t *testing.T) {
	for _, tt := range []struct {
		name, issuer string
		slash        bool
		// slashLater names the issuer as it is on the first look, and with
		// a trailing slash on the go-sdk's, which it takes as the same.
		slashLater bool
		// kept signs in first with no issuer, so a grant is kept when the
		// file names one.
		kept  bool
		fails bool
		// early fails before the sign-in waits for the redirect address,
		// which another process holds.
		early bool
	}{
		{name: "no issuer"},
		{name: "the issuer", issuer: "same"},
		{name: "a wrong issuer", issuer: "https://login.example.com", fails: true, early: true},
		{name: "a trailing slash", issuer: "same", slash: true, fails: true, early: true},
		{name: "a trailing slash on a later look", issuer: "same", slashLater: true, fails: true},
		{name: "a wrong issuer on a kept grant", issuer: "https://login.example.com", kept: true, fails: true, early: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := mcpauthtest.Start(t, mcpauthtest.Options{ClientID: "looprail-ci", ClientSecret: "s3cret", IssuerSlash: tt.slash, IssuerSlashLater: tt.slashLater})
			if tt.issuer == "same" {
				tt.issuer = srv.Issuer
			}
			person := &cancelOnFailure{}
			opts := options(t, person)
			if tt.kept {
				if _, err := mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: srv.URL, Client: &mcpauth.Client{ID: "looprail-ci", Secret: "s3cret"}}}, opts); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			if tt.early {
				u, err := url.Parse(opts.Redirect)
				if err != nil {
					t.Fatal(err)
				}
				held, err := net.Listen("tcp", u.Host)
				if err != nil {
					t.Fatal(err)
				}
				defer held.Close()
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
				defer cancel()
			}
			s, err := mcpauth.Open(ctx, []mcpauth.Server{{Name: "tracker", URL: srv.URL, Client: &mcpauth.Client{ID: "looprail-ci", Secret: "s3cret", Issuer: tt.issuer}}}, opts)
			if tt.fails {
				failed := person.failed()
				if !errors.Is(err, mcpauth.ErrDeclined) || !strings.Contains(failed, tt.issuer) || !strings.Contains(failed, "authorization server is") {
					t.Fatalf("err %v, failure %q", err, failed)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := call(t, s, srv.URL); err != nil {
				t.Fatal(err)
			}
			if srv.Registrations.Load() != 0 {
				t.Error("a pre-registered client registered")
			}
		})
	}
}

// cancelOnFailure signs in as a Person does, and cancels a form that shows
// a failure, keeping it.
type cancelOnFailure struct {
	mcpauthtest.Person
	mu  sync.Mutex
	why string
}

func (c *cancelOnFailure) Authorize(ctx context.Context, form events.Authorize) (events.AuthorizeChoice, error) {
	for _, s := range form.Servers {
		if s.State == events.AuthorizeFailed {
			c.mu.Lock()
			c.why = s.Error
			c.mu.Unlock()
			return events.AuthorizeChoice{Form: form.ID, Action: events.AuthorizeCancel}, nil
		}
	}
	return c.Person.Authorize(ctx, form)
}

func (c *cancelOnFailure) failed() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.why
}

func TestAPastedAddressSignsIn(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	person := &mcpauthtest.Person{Paste: true}
	s, err := mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: srv.URL}}, options(t, person))
	if err != nil {
		t.Fatalf("%v (%v)", err, person.Err())
	}
	if err := call(t, s, srv.URL); err != nil {
		t.Fatal(err)
	}
	waits := redirect(t)
	if err := mcpauth.Deliver(context.Background(), waits, "https://example.com/callback?code=x"); err == nil {
		t.Error("an address of another machine was delivered")
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a local service was asked %s", r.URL)
	}))
	defer other.Close()
	for _, pasted := range []string{other.URL + "/callback?code=x&state=y", strings.TrimSuffix(waits, "/callback") + "/other?code=x"} {
		if err := mcpauth.Deliver(context.Background(), waits, pasted); err == nil || !strings.Contains(err.Error(), "not the one the browser ended on") {
			t.Errorf("%s: %v", pasted, err)
		}
	}
	if err := mcpauth.Deliver(context.Background(), waits, waits+"?code=x&state=y"); err == nil {
		t.Error("an address nobody waits at was delivered")
	}
}

func TestServersOfOneURLAndClientSignInOnce(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{Scopes: []string{"a", "b"}})
	person := &mcpauthtest.Person{}
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL, Scopes: []string{"a"}}, {Name: "issues", URL: srv.URL, Scopes: []string{"b"}}}
	if _, err := mcpauth.Open(context.Background(), servers, options(t, nil)); err == nil || !strings.Contains(err.Error(), "tracker, issues ("+srv.URL+")") {
		t.Errorf("unattended: %v", err)
	}
	if _, err := mcpauth.Open(context.Background(), servers, options(t, person)); err != nil {
		t.Fatal(err)
	}
	forms := person.Forms()
	if srv.SignIns.Load() != 1 || len(forms[0].Servers) != 1 || forms[0].Servers[0].Name != "tracker, issues" || strings.Join(forms[0].Servers[0].Scopes, " ") != "a b" {
		t.Errorf("sign-ins %d, forms %+v", srv.SignIns.Load(), forms)
	}
}

func TestAnExpiredGrantRenewsWithNoQuestion(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	opts := options(t, &mcpauthtest.Person{})
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
	if _, err := mcpauth.Open(context.Background(), servers, opts); err != nil {
		t.Fatal(err)
	}
	key := servers[0].Key()
	g, _ := opts.Store.Load(key)
	g.Token.Expiry = g.Token.Expiry.Add(-2 * 3600e9)
	if err := opts.Store.Save(key, g); err != nil {
		t.Fatal(err)
	}
	srv.Expire()
	opts.Ask = nil
	s, err := mcpauth.Open(context.Background(), servers, opts)
	if err != nil {
		t.Fatal(err)
	}
	renewed, _ := opts.Store.Load(key)
	if srv.Refreshes.Load() != 1 || renewed.Token.Access == g.Token.Access {
		t.Errorf("refreshes %d, token kept %v", srv.Refreshes.Load(), renewed.Token.Access != g.Token.Access)
	}
	if err := call(t, s, srv.URL); err != nil {
		t.Fatal(err)
	}
	hidden := s.Secrets("tracker")
	if hidden[renewed.Token.Access] != "oauth.tracker.access_token" || hidden[renewed.Token.Refresh] != "oauth.tracker.refresh_token" {
		t.Errorf("the renewed grant's tokens are not among the secrets: %d of them", len(hidden))
	}
}

// Each token a server's grant held in a session stays a secret, those of
// a sign-in mid-step too, and so does the client's secret.
func TestTheSecretsHoldEveryTokenAndTheClientsSecret(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	opts := options(t, &mcpauthtest.Person{})
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
	s, err := mcpauth.Open(context.Background(), servers, opts)
	if err != nil {
		t.Fatal(err)
	}
	first, _ := opts.Store.Load(servers[0].Key())
	srv.Revoke()
	if err := call(t, s, srv.URL); err != nil {
		t.Fatal(err)
	}
	second, _ := opts.Store.Load(servers[0].Key())
	hidden := s.Secrets("tracker")
	for _, tok := range []string{first.Token.Access, second.Token.Access} {
		if hidden[tok] != "oauth.tracker.access_token" {
			t.Errorf("a token the grant held is not a secret: %d secrets", len(hidden))
		}
	}
	if first.Token.Access == second.Token.Access {
		t.Error("the sign-in after the revoke kept the token")
	}
	withClient := mcpauth.New([]mcpauth.Server{{Name: "tracker", URL: srv.URL, Client: &mcpauth.Client{ID: "pre", Secret: "s3cret"}}}, opts)
	if got := withClient.Secrets("tracker")["s3cret"]; got != "oauth.tracker.client_secret" {
		t.Errorf("the client's secret is hidden as %q", got)
	}
}

func TestARevokedGrantAsksAgainOrFails(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	person := &mcpauthtest.Person{}
	opts := options(t, person)
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
	s, err := mcpauth.Open(context.Background(), servers, opts)
	if err != nil {
		t.Fatal(err)
	}
	srv.Revoke()
	if err := call(t, s, srv.URL); err != nil {
		t.Fatalf("attended: %v", err)
	}
	if n := len(person.Ended()); n != 2 {
		t.Errorf("%d forms, want a second", n)
	}
	srv.Revoke()
	opts.Ask = nil
	unattended := mcpauth.New(servers, opts)
	if err := call(t, unattended, srv.URL); err == nil || !strings.Contains(err.Error(), "nobody can be asked") {
		t.Errorf("unattended: %v", err)
	}
}

func TestTwoRunsAtOnceSignInOnce(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	opts := options(t, nil)
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			o := opts
			o.Ask = &mcpauthtest.Person{}
			_, err := mcpauth.Open(context.Background(), servers, o)
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := srv.SignIns.Load(); n != 1 {
		t.Errorf("%d sign-ins, want 1", n)
	}
}

func TestASignInFollowsNoRedirect(t *testing.T) {
	var followed atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Add(1) }))
	defer target.Close()
	moved := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	defer moved.Close()
	person := &cancelOnFailure{}
	_, err := mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: moved.URL}}, options(t, person))
	if !errors.Is(err, mcpauth.ErrDeclined) || followed.Load() != 0 {
		t.Errorf("err %v, failure %q, followed %d", err, person.failed(), followed.Load())
	}
}

// gone is a front end that went away: it answers no form.
type gone struct{}

func (gone) Authorize(context.Context, events.Authorize) (events.AuthorizeChoice, error) {
	return events.AuthorizeChoice{}, errors.New("stdin is closed")
}
func (gone) Authorized(string) {}

func TestASignInNobodyCanAnswerEnds(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	_, err := mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: srv.URL}}, options(t, gone{}))
	if err == nil || !strings.Contains(err.Error(), "nobody can answer the sign-in: stdin is closed") {
		t.Errorf("err %v", err)
	}
}

// An authorization server named after the first look, as the go-sdk's own
// look finds it, is checked against auth.client.issuer before the client's
// secret is sent anywhere.
func TestThePinnedIssuerHoldsForTheServerTheSignInUses(t *testing.T) {
	other := mcpauthtest.Start(t, mcpauthtest.Options{ClientID: "looprail-ci", ClientSecret: "s3cret"})
	srv := mcpauthtest.Start(t, mcpauthtest.Options{ClientID: "looprail-ci", ClientSecret: "s3cret", MovesTo: other.Issuer})
	person := &cancelOnFailure{}
	opts := options(t, person)
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL, Client: &mcpauth.Client{ID: "looprail-ci", Secret: "s3cret", Issuer: srv.Issuer}}}
	_, err := mcpauth.Open(context.Background(), servers, opts)
	failed := person.failed()
	if !errors.Is(err, mcpauth.ErrDeclined) || !strings.Contains(failed, srv.Issuer) || !strings.Contains(failed, other.Issuer) {
		t.Fatalf("err %v, failure %q", err, failed)
	}
	if n := other.Secrets.Load(); n != 0 {
		t.Errorf("the other authorization server got the client's secret %d times", n)
	}
	if g, _ := opts.Store.Load(servers[0].Key()); g != nil {
		t.Errorf("a grant is kept: %+v", g)
	}
}

// What a failed sign-in shows names the token endpoint's status and error
// code, and none of the rest it said, and an address built from a
// variable shows the variable.
func TestAFailedSignInHidesWhatTheServerSaid(t *testing.T) {
	const said = "token=Zq9xV3cR7tP1mW8yL2kD was refused"
	srv := mcpauthtest.Start(t, mcpauthtest.Options{Refuse: said})
	person := &cancelOnFailure{}
	_, err := mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: srv.URL}}, options(t, person))
	failed := person.failed()
	if !errors.Is(err, mcpauth.ErrDeclined) || !strings.Contains(failed, "400 Bad Request invalid_grant") || strings.Contains(failed, "Zq9x") {
		t.Errorf("err %v, failure %q", err, failed)
	}
	key := "k3y-Vb8nQ2wE5rT"
	_, err = mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: srv.URL + "?key=" + key, Secrets: map[string]string{"TRACKER_KEY": key}}}, options(t, nil))
	if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "?key=[env.TRACKER_KEY]") {
		t.Errorf("unattended: %v", err)
	}
	// An address that holds the value query-escaped, which the failure to
	// reach it repeats, shows the variable too.
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	escaped := "k3y/Vb8n+Q2wE5rT"
	person = &cancelOnFailure{}
	_, err = mcpauth.Open(context.Background(), []mcpauth.Server{{Name: "tracker", URL: gone.URL + "/mcp?key=" + url.QueryEscape(escaped), Secrets: map[string]string{"TRACKER_KEY": escaped}}}, options(t, person))
	failed = person.failed()
	if !errors.Is(err, mcpauth.ErrDeclined) || strings.Contains(failed, "Vb8n") || !strings.Contains(failed, "?key=[env.TRACKER_KEY]") {
		t.Errorf("err %v, failure %q", err, failed)
	}
}

// A grant whose token expired with no refresh token raises the form again
// mid-step, and fails the step when nobody can be asked.
func TestAGrantThatCannotBeRenewedAsksAgainOrFails(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{NoRefresh: true})
	person := &mcpauthtest.Person{}
	opts := options(t, person)
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
	if _, err := mcpauth.Open(context.Background(), servers, opts); err != nil {
		t.Fatal(err)
	}
	expire := func() {
		t.Helper()
		g, _ := opts.Store.Load(servers[0].Key())
		g.Token.Expiry = time.Now().Add(-time.Minute)
		if err := opts.Store.Save(servers[0].Key(), g); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if err := call(t, mcpauth.New(servers, opts), srv.URL); err != nil {
		t.Fatalf("attended: %v (%v)", err, person.Err())
	}
	if n := len(person.Ended()); n != 2 {
		t.Errorf("%d forms, want a second", n)
	}
	expire()
	opts.Ask = nil
	if err := call(t, mcpauth.New(servers, opts), srv.URL); err == nil || !strings.Contains(err.Error(), "nobody can be asked") {
		t.Errorf("unattended: %v", err)
	}
}

// A kept registration the authorization server refuses, in the browser
// or at its token endpoint, has the next sign-in register once again.
func TestARegistrationTheServerForgotIsMadeAgain(t *testing.T) {
	for _, tc := range []struct {
		name string
		late bool
	}{{name: "in the browser"}, {name: "at the token endpoint", late: true}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := mcpauthtest.Start(t, mcpauthtest.Options{LateClientCheck: tc.late})
			opts := options(t, &mcpauthtest.Person{Retry: true})
			servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
			if _, err := mcpauth.Open(context.Background(), servers, opts); err != nil {
				t.Fatal(err)
			}
			srv.Forget()
			g, _ := opts.Store.Load(servers[0].Key())
			g.Token = mcpauth.Token{Access: "gone", Expiry: time.Now().Add(-time.Minute)}
			if err := opts.Store.Save(servers[0].Key(), g); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := mcpauth.Open(ctx, servers, opts); err != nil {
				t.Fatal(err)
			}
			if n := srv.Registrations.Load(); n != 2 {
				t.Errorf("%d clients registered, want 2", n)
			}
			if kept, _ := opts.Store.Load(servers[0].Key()); kept == nil || kept.Registered.ClientID == g.Registered.ClientID {
				t.Error("the refused registration is kept")
			}
		})
	}
}

// A step stopped while it waits for another process's renewal of its
// grant stops then.
func TestAStoppedStepStopsWaitingToRenew(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	opts := options(t, &mcpauthtest.Person{})
	servers := []mcpauth.Server{{Name: "tracker", URL: srv.URL}}
	if _, err := mcpauth.Open(context.Background(), servers, opts); err != nil {
		t.Fatal(err)
	}
	key := servers[0].Key()
	g, _ := opts.Store.Load(key)
	g.Token.Expiry = time.Now().Add(-time.Minute)
	if err := opts.Store.Save(key, g); err != nil {
		t.Fatal(err)
	}
	unlock, err := opts.Store.Lock(context.Background(), key, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(context.Background())
	stop := time.AfterFunc(100*time.Millisecond, cancel)
	defer stop.Stop()
	start := time.Now()
	if err := callCtx(ctx, mcpauth.New(servers, opts), srv.URL); err == nil {
		t.Error("the call went on")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the step took %v to stop", took)
	}
}
