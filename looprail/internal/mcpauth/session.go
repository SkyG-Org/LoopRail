package mcpauth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"golang.org/x/oauth2"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Asker shows the authorize form to a person and takes their answers.
type Asker interface {
	// Authorize shows form, anew under its id on each call, and waits for
	// the person's retry or cancel, or for ctx to end. A paste goes to the
	// redirect address, and never reaches Authorize.
	Authorize(ctx context.Context, form events.Authorize) (events.AuthorizeChoice, error)
	// Authorized ends the form id.
	Authorized(id string)
}

// Options are what a Session signs in with.
type Options struct {
	Store Store
	// Redirect is the address the browser comes back to, DefaultRedirect
	// when empty.
	Redirect string
	// Ask shows the authorize form. Nil, nobody can be asked: a sign-in
	// fails with a NeedError.
	Ask Asker
	// File and Step say, on the form, whose servers these are.
	File, Step string
	// Transport sends the requests of a sign-in and of a renewal. Nil is
	// http.DefaultTransport.
	Transport http.RoundTripper
}

// NeedError is a sign-in nobody can be asked for.
type NeedError struct {
	// Servers names each server, with its address.
	Servers []string
}

func (e *NeedError) Error() string {
	return "the run is unattended, so nobody can sign in to " + strings.Join(e.Servers, ", ") + ": sign in from looprail list, or run it attended"
}

// ErrDeclined is a sign-in a person cancelled.
var ErrDeclined = errors.New("a person cancelled the sign-in")

// errRetry is a new link a person asked for while one was out.
var errRetry = errors.New("a new link was asked for")

// askError is an Asker that could not ask: nobody answers the form, as
// when the front end went away.
type askError struct{ err error }

func (e *askError) Error() string { return "nobody can answer the sign-in: " + e.err.Error() }
func (e *askError) Unwrap() error { return e.err }

// Session is the sign-ins of one run of a file: the grant of each server
// with auth its steps name, which the steps' calls are authorized with.
type Session struct {
	opts    Options
	client  *http.Client
	entries []*entry
	byName  map[string]*entry
}

// formIDs numbers the authorize forms of the process, so the forms of a
// run and of the looprails it runs never share an id.
var formIDs atomic.Int64

// entry is one grant of the session: the servers that share a url and
// client.
type entry struct {
	key    string
	server Server
	names  []string
	// scopes are the scopes the servers ask for together, and serverScopes
	// is set when one of them asks for those the server asks for.
	scopes       []string
	serverScopes bool
	// written are the Written of its servers that have one.
	written []string

	mu     sync.Mutex
	grant  *Grant
	issuer string
	// refused is the access token the server refused, which a grant kept
	// with it does not count as signed in.
	refused string
	// held are the secrets of each grant e held in this session, each to
	// what it is, which stay hidden from what a step writes when the grant
	// is renewed or signed in to again.
	held map[string]string
}

// hold makes g e's grant, and keeps its secrets among those e held. The
// caller holds e.mu, unless no step has e yet.
func (e *entry) hold(g *Grant) {
	e.grant = g
	if e.held == nil {
		e.held = map[string]string{}
	}
	keep := func(v, what string) {
		if v != "" {
			e.held[v] = what
		}
	}
	keep(g.Token.Access, "access_token")
	keep(g.Token.Refresh, "refresh_token")
	if r := g.Registered; r != nil {
		keep(r.ClientSecret, "client_secret")
	}
}

func (e *entry) refusedToken() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.refused
}

func (e *entry) label() string {
	return strings.Join(e.names, ", ") + " (" + e.server.URL + ")"
}

// Open resolves the sign-ins of servers: each server with no grant that
// covers its scopes is signed in to, through opts.Ask, before Open
// returns. An expired grant that can be renewed is renewed, with no
// question.
func Open(ctx context.Context, servers []Server, opts Options) (*Session, error) {
	s := New(servers, opts)
	var need []*entry
	for _, e := range s.entries {
		if !s.check(ctx, e) {
			need = append(need, e)
		}
	}
	if len(need) == 0 {
		return s, s.remember(ctx)
	}
	if opts.Ask == nil {
		names := make([]string, len(need))
		for i, e := range need {
			names[i] = e.label()
		}
		return s, &NeedError{Servers: names}
	}
	if err := s.signIn(ctx, need, opts.Step); err != nil {
		return s, err
	}
	return s, s.remember(ctx)
}

// remember adds to the grant of each entry the Written of its servers it
// does not hold yet, as when a server whose address comes from the inputs
// takes a grant kept for another, so looprail list knows it is signed in.
func (s *Session) remember(ctx context.Context) error {
	for _, e := range s.entries {
		e.mu.Lock()
		g := e.grant
		e.mu.Unlock()
		if g == nil || len(union(g.Written, e.written)) == len(g.Written) {
			continue
		}
		if err := s.addWritten(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// addWritten adds e.written to its grant, under the grant's lock.
func (s *Session) addWritten(ctx context.Context, e *entry) error {
	unlock, err := s.opts.Store.Lock(ctx, e.key, nil)
	if err != nil {
		return err
	}
	defer unlock()
	g, err := s.opts.Store.Load(e.key)
	if err != nil || g == nil {
		return err
	}
	g.Written = union(g.Written, e.written)
	if err := s.opts.Store.Save(e.key, g); err != nil {
		return fmt.Errorf("keeping the grant: %w", err)
	}
	e.mu.Lock()
	e.hold(g)
	e.mu.Unlock()
	return nil
}

// New is a Session of servers that signs in to nothing until a call needs
// it.
func New(servers []Server, opts Options) *Session {
	if opts.Redirect == "" {
		opts.Redirect = DefaultRedirect
	}
	transport := opts.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	s := &Session{opts: opts, client: &http.Client{Transport: transport, CheckRedirect: noRedirects, Timeout: time.Minute}, byName: map[string]*entry{}}
	for _, srv := range servers {
		key := srv.Key()
		i := slices.IndexFunc(s.entries, func(e *entry) bool { return e.key == key })
		if i < 0 {
			s.entries = append(s.entries, &entry{key: key, server: srv})
			i = len(s.entries) - 1
		}
		e := s.entries[i]
		e.names = append(e.names, srv.Name)
		if srv.Scopes == nil {
			e.serverScopes = true
		}
		e.scopes = union(e.scopes, srv.Scopes)
		if srv.Written != "" {
			e.written = union(e.written, []string{srv.Written})
		}
		s.byName[srv.Name] = e
	}
	return s
}

// check loads the grant of e, and renews it when it expired: it reports
// whether e needs no sign-in. A grant another authorization server gave
// than the one auth.client.issuer names needs one, which compares them.
func (s *Session) check(ctx context.Context, e *entry) bool {
	g, err := s.opts.Store.Load(e.key)
	if err != nil || !g.From(e.server.Issuer()) || !g.Covers(e.scopes) || !g.Usable(time.Now()) {
		return false
	}
	e.hold(g)
	if g.Token.Valid(time.Now()) {
		return true
	}
	_, err = s.renew(ctx, e, "")
	return err == nil
}

func (s *Session) newForm(need []*entry, step string) events.Authorize {
	f := events.Authorize{Event: "authorize", ID: fmt.Sprintf("authorize-%d", formIDs.Add(1)), File: s.opts.File, Step: step, Redirect: s.opts.Redirect}
	for _, e := range need {
		f.Servers = append(f.Servers, events.AuthorizeServer{Name: strings.Join(e.names, ", "), URL: e.server.URL, Issuer: e.issuer, Scopes: e.scopes, State: events.AuthorizePending})
	}
	return f
}

// signIn asks a person to sign in to each of need, one at a time, on one
// form, which a failed sign-in stays on until the person tries again or
// cancels.
func (s *Session) signIn(ctx context.Context, need []*entry, step string) error {
	form := s.newForm(need, step)
	defer s.opts.Ask.Authorized(form.ID)
	for i, e := range need {
		for {
			err := s.signInOne(ctx, &form, i, e)
			if err == nil {
				form.Servers[i] = settled(form.Servers[i], events.AuthorizeSignedIn, "")
				break
			}
			var cannot *askError
			if errors.Is(err, ErrDeclined) || ctx.Err() != nil || errors.As(err, &cannot) {
				return err
			}
			if errors.Is(err, errRetry) {
				continue
			}
			form.Servers[i] = settled(form.Servers[i], events.AuthorizeFailed, err.Error())
			c, err := s.opts.Ask.Authorize(ctx, clone(form))
			if err != nil && ctx.Err() == nil {
				return &askError{err}
			}
			if err != nil {
				return err
			}
			if c.Action == events.AuthorizeCancel {
				return ErrDeclined
			}
		}
	}
	return nil
}

func settled(srv events.AuthorizeServer, state, msg string) events.AuthorizeServer {
	srv.State, srv.Error, srv.Link = state, msg, ""
	return srv
}

func clone(f events.Authorize) events.Authorize {
	f.Servers = slices.Clone(f.Servers)
	return f
}

// signInOne signs in to e, under its grant's lock: a grant another process
// kept meanwhile ends it with no sign-in.
func (s *Session) signInOne(ctx context.Context, form *events.Authorize, i int, e *entry) error {
	unlock, err := s.waitFor(ctx, form, i, "another looprail process signs in to this server; this run goes on with what it keeps", func(ctx context.Context, busy func()) (func(), error) {
		return s.opts.Store.Lock(ctx, e.key, busy)
	})
	if err != nil {
		return err
	}
	defer unlock()
	g, err := s.opts.Store.Load(e.key)
	if err != nil {
		return err
	}
	if g.From(e.server.Issuer()) && g.Covers(e.scopes) && g.Token.Valid(time.Now()) && g.Token.Access != e.refusedToken() {
		e.mu.Lock()
		e.hold(g)
		e.mu.Unlock()
		return nil
	}
	if e.issuer == "" {
		if err := s.discover(ctx, e); err != nil {
			return err
		}
		form.Servers[i].Issuer = e.issuer
	}
	if c := e.server.Client; c != nil && c.Issuer != "" && c.Issuer != e.issuer {
		return fmt.Errorf("the server's authorization server is %q, and auth.client.issuer is %q; they must be the same, exactly", e.issuer, c.Issuer)
	}
	var ln *listener
	release, err := s.waitFor(ctx, form, i, "another looprail process waits at "+s.opts.Redirect+" for its sign-in; this run waits its turn", func(ctx context.Context, busy func()) (func(), error) {
		for {
			l, err := listen(s.opts.Redirect)
			if err == nil {
				ln = l
				return l.close, nil
			}
			if !errors.Is(err, errBusy) {
				return nil, err
			}
			busy()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(lockPoll):
			}
		}
	})
	if err != nil {
		return err
	}
	defer release()
	return s.authorize(ctx, form, i, e, ln, g)
}

// waitFor takes what take takes. While take waits for another process, the
// form shows the server as waiting, for why, and a person may cancel.
func (s *Session) waitFor(ctx context.Context, form *events.Authorize, i int, why string, take func(ctx context.Context, busy func()) (func(), error)) (func(), error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var declined atomic.Bool
	var cannot atomic.Pointer[askError]
	var once sync.Once
	busy := func() {
		once.Do(func() {
			f := clone(*form)
			f.Servers[i] = settled(f.Servers[i], events.AuthorizeWaiting, why)
			go func() {
				for {
					c, err := s.opts.Ask.Authorize(ctx, f)
					if err != nil {
						if ctx.Err() == nil {
							cannot.Store(&askError{err})
							cancel()
						}
						return
					}
					if c.Action == events.AuthorizeCancel {
						declined.Store(true)
						cancel()
						return
					}
				}
			}()
		})
	}
	release, err := take(ctx, busy)
	if declined.Load() || cannot.Load() != nil {
		if release != nil {
			release()
		}
		if e := cannot.Load(); e != nil {
			return nil, e
		}
		return nil, ErrDeclined
	}
	return release, err
}

// authorize runs the go-sdk's authorization code flow for e, with the
// link on the form, and keeps the grant it ends with. kept is the grant e
// had, whose scopes and registration it reuses.
func (s *Session) authorize(ctx context.Context, form *events.Authorize, i int, e *entry, ln *listener, kept *Grant) error {
	var got *Grant
	cfg := &auth.AuthorizationCodeHandlerConfig{
		RedirectURL:              s.opts.Redirect,
		Client:                   s.client,
		RequestRefreshToken:      true,
		AuthorizationCodeFetcher: s.fetcher(form, i, ln),
		ScopeFilter: func(discovered []string) []string {
			asked := e.scopes
			if e.serverScopes || len(asked) == 0 {
				asked = union(asked, discovered)
			}
			if kept != nil {
				asked = union(asked, kept.Scopes)
			}
			return asked
		},
		NewTokenSource: func(_ context.Context, c *oauth2.Config, tok *oauth2.Token) (oauth2.TokenSource, error) {
			got = s.grantOf(e, c, tok)
			return oauth2.StaticTokenSource(tok), nil
		},
	}
	switch c := e.server.Client; {
	case c != nil:
		cfg.PreregisteredClient = credentials(c.ID, c.Secret)
	case kept != nil && kept.Registered != nil && kept.Registered.RedirectURL == s.opts.Redirect:
		cfg.PreregisteredClient = credentials(kept.Registered.ClientID, kept.Registered.ClientSecret)
	default:
		cfg.DynamicClientRegistrationConfig = &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			RedirectURIs:            []string{s.opts.Redirect},
			ClientName:              "looprail",
			GrantTypes:              []string{"authorization_code", "refresh_token"},
			ResponseTypes:           []string{"code"},
			TokenEndpointAuthMethod: "none",
		}}
	}
	h, err := auth.NewAuthorizationCodeHandler(cfg)
	if err != nil {
		return err
	}
	req, resp, err := s.probe(ctx, e)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		return fmt.Errorf("%s answered %s, and asked for no sign-in", e.server.URL, resp.Status)
	}
	if err := h.Authorize(ctx, req, resp); err != nil {
		return err
	}
	if got == nil {
		return errors.New("the sign-in ended with no token")
	}
	if kept != nil {
		got.Written = kept.Written
	}
	got.Written = union(got.Written, e.written)
	if err := s.opts.Store.Save(e.key, got); err != nil {
		return fmt.Errorf("keeping the grant: %w", err)
	}
	e.mu.Lock()
	e.hold(got)
	e.mu.Unlock()
	return nil
}

func credentials(id, secret string) *oauthex.ClientCredentials {
	c := &oauthex.ClientCredentials{ClientID: id}
	if secret != "" {
		c.ClientSecretAuth = &oauthex.ClientSecretAuth{ClientSecret: secret}
	}
	return c
}

// fetcher shows the link on the form, and waits for the browser's return
// at the redirect address, a paste that goes there, or the person's retry
// or cancel.
func (s *Session) fetcher(form *events.Authorize, i int, ln *listener) auth.AuthorizationCodeFetcher {
	return func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
		link, err := url.Parse(args.URL)
		if err != nil {
			return nil, err
		}
		ln.expect(link.Query().Get("state"))
		form.Servers[i] = settled(form.Servers[i], events.AuthorizeOpen, "")
		form.Servers[i].Link = args.URL
		f := clone(*form)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		answers := make(chan string, 1)
		cannot := make(chan error, 1)
		go func() {
			for {
				c, err := s.opts.Ask.Authorize(ctx, f)
				if err != nil {
					if ctx.Err() == nil {
						cannot <- &askError{err}
					}
					return
				}
				if c.Action == events.AuthorizeCancel || c.Action == events.AuthorizeRetry {
					answers <- c.Action
					return
				}
			}
		}()
		select {
		case cb := <-ln.got:
			if cb.err != "" {
				return nil, fmt.Errorf("the authorization server answered %s", cb.err)
			}
			return &auth.AuthorizationResult{Code: cb.code, State: cb.state, Iss: cb.iss}, nil
		case err := <-cannot:
			return nil, err
		case a := <-answers:
			if a == events.AuthorizeCancel {
				return nil, ErrDeclined
			}
			return nil, errRetry
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// grantOf is the grant a sign-in to e ended with: the token, and the
// client and endpoints the flow used.
func (s *Session) grantOf(e *entry, c *oauth2.Config, tok *oauth2.Token) *Grant {
	g := &Grant{
		URL: e.server.URL, Issuer: e.issuer, TokenURL: c.Endpoint.TokenURL, AuthStyle: c.Endpoint.AuthStyle,
		Scopes: c.Scopes,
		Token:  Token{Access: tok.AccessToken, Refresh: tok.RefreshToken, Type: tok.TokenType, Expiry: tok.Expiry},
	}
	if granted, ok := tok.Extra("scope").(string); ok && granted != "" {
		g.Scopes = strings.Fields(granted)
	}
	if e.server.Client != nil {
		g.Client = e.server.Client.ID
	} else {
		g.Registered = &Registration{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: s.opts.Redirect}
	}
	return g
}

// probe sends the server the request an MCP client opens with, with no
// token and none of the server's headers: a server that needs a sign-in
// answers it 401, with where to sign in.
func (s *Session) probe(ctx context.Context, e *entry) (*http.Request, *http.Response, error) {
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"looprail","version":"1"}}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.server.URL, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("reaching %s: %w", e.server.URL, err)
	}
	return req, resp, nil
}

// discover finds e's authorization server, as the go-sdk's handler will,
// so the form shows it before the link.
func (s *Session) discover(ctx context.Context, e *entry) error {
	_, resp, err := s.probe(ctx, e)
	if err != nil {
		return err
	}
	resp.Body.Close()
	challenges, _ := oauthex.ParseWWWAuthenticate(resp.Header.Values("WWW-Authenticate"))
	var prm *oauthex.ProtectedResourceMetadata
	for _, u := range resourceMetadataURLs(challenges, e.server.URL) {
		if prm, err = oauthex.GetProtectedResourceMetadata(ctx, u.url, u.resource, s.client); err == nil && prm != nil {
			break
		}
	}
	server := ""
	switch {
	case prm != nil && len(prm.AuthorizationServers) > 0:
		server = prm.AuthorizationServers[0]
	default:
		u, err := url.Parse(e.server.URL)
		if err != nil {
			return err
		}
		u.Path, u.RawQuery = "", ""
		server = u.String()
	}
	asm, err := auth.GetAuthServerMetadata(ctx, server, s.client)
	if err != nil {
		return fmt.Errorf("the authorization server %s: %w", server, err)
	}
	e.issuer = server
	if asm != nil {
		e.issuer = asm.Issuer
	}
	return nil
}

type metadataURL struct{ url, resource string }

// resourceMetadataURLs are where a server's protected resource metadata
// may be, in the order the MCP specification tries them.
func resourceMetadataURLs(challenges []oauthex.Challenge, server string) []metadataURL {
	var out []metadataURL
	for _, c := range challenges {
		if u := c.Params["resource_metadata"]; u != "" {
			out = append(out, metadataURL{u, server})
			break
		}
	}
	u, err := url.Parse(server)
	if err != nil {
		return out
	}
	at := *u
	at.RawQuery = ""
	at.Path = "/.well-known/oauth-protected-resource/" + strings.TrimLeft(u.Path, "/")
	out = append(out, metadataURL{at.String(), server})
	at.Path = "/.well-known/oauth-protected-resource"
	root := *u
	root.Path, root.RawQuery = "", ""
	return append(out, metadataURL{at.String(), root.String()})
}

// union is a and the names of b it lacks.
func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, n := range b {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}
