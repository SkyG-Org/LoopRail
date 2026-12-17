package mcpauth

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"golang.org/x/oauth2"
)

// Handler is the OAuth handler of the calls a step makes to the server
// name, which step names on a form; nil when no server of the session has
// that name. Its token is the grant's, renewed and kept as it expires, and
// a grant the server stops taking, or that cannot be renewed, is renewed,
// or signed in to again where a person can be asked. A renewal it waits
// for, while another process holds the grant, ends with ctx, the step's.
func (s *Session) Handler(ctx context.Context, name, step string) auth.OAuthHandler {
	e := s.byName[name]
	if e == nil {
		return nil
	}
	return &stepHandler{s: s, e: e, step: step, ctx: ctx}
}

// Secrets are the secrets of the server name, each to the label that hides
// it from what a step writes: its client's secret, and the tokens and the
// registered client's secret of every grant it held in this session, so
// one renewed or signed in to again mid-step is hidden too. They only
// grow, so a count that has not changed says none is new.
func (s *Session) Secrets(name string) map[string]string {
	e := s.byName[name]
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]string, len(e.held)+1)
	for v, what := range e.held {
		out[v] = "oauth." + name + "." + what
	}
	if c := e.server.Client; c != nil && c.Secret != "" {
		out[c.Secret] = "oauth." + name + ".client_secret"
	}
	return out
}

type stepHandler struct {
	s    *Session
	e    *entry
	step string
	ctx  context.Context
}

func (h *stepHandler) TokenSource(context.Context) (oauth2.TokenSource, error) { return h, nil }

// Token is the grant's token, renewed when it expired. One that cannot
// be renewed is no token: the go-sdk sends the call with none, and the
// server's refusal has Authorize ask for the sign-in again.
func (h *stepHandler) Token() (*oauth2.Token, error) {
	h.e.mu.Lock()
	g := h.e.grant
	h.e.mu.Unlock()
	if g != nil && g.Token.Valid(time.Now()) {
		return g.Token.OAuth2(), nil
	}
	tok, err := h.s.renew(h.ctx, h.e, "")
	if h.ctx.Err() != nil {
		return nil, h.ctx.Err()
	}
	if err != nil {
		return nil, nil
	}
	return tok, nil
}

// Authorize is called when the server refused the token the request sent:
// it renews the grant, or has a person sign in again.
func (h *stepHandler) Authorize(ctx context.Context, req *http.Request, resp *http.Response) error {
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	sent := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	if _, err := h.s.renew(ctx, h.e, sent); err == nil {
		return nil
	}
	if h.s.opts.Ask == nil {
		return fmt.Errorf("the grant of %s stopped working and cannot be renewed, and nobody can be asked to sign in again", h.e.label())
	}
	h.e.mu.Lock()
	h.e.grant, h.e.refused = nil, sent
	h.e.mu.Unlock()
	return h.s.signIn(ctx, []*entry{h.e}, h.step)
}

// errStale is a grant whose token is the one the server refused, with no
// way to renew it.
var errStale = errors.New("the grant cannot be renewed")

// renew renews e's grant under its lock, and keeps the new token. A grant
// another process renewed meanwhile, or whose token is not refused, the
// one sent, is taken as it is.
func (s *Session) renew(ctx context.Context, e *entry, refused string) (*oauth2.Token, error) {
	unlock, err := s.opts.Store.Lock(ctx, e.key, nil)
	if err != nil {
		return nil, err
	}
	defer unlock()
	g, err := s.opts.Store.Load(e.key)
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, errStale
	}
	if g.Token.Valid(time.Now()) && g.Token.Access != refused {
		e.mu.Lock()
		e.hold(g)
		e.mu.Unlock()
		return g.Token.OAuth2(), nil
	}
	if g.Token.Refresh == "" {
		return nil, errStale
	}
	c := g.config()
	if cl := e.server.Client; cl != nil {
		c.ClientID, c.ClientSecret = cl.ID, cl.Secret
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.client)
	tok, err := c.TokenSource(ctx, &oauth2.Token{RefreshToken: g.Token.Refresh}).Token()
	if err != nil {
		return nil, s.hidden(e, fmt.Errorf("renewing the grant of %s: %w", e.label(), err))
	}
	g.Token = Token{Access: tok.AccessToken, Refresh: cmp.Or(tok.RefreshToken, g.Token.Refresh), Type: tok.TokenType, Expiry: tok.Expiry}
	if err := s.opts.Store.Save(e.key, g); err != nil {
		return nil, fmt.Errorf("keeping the renewed grant: %w", err)
	}
	e.mu.Lock()
	e.hold(g)
	e.mu.Unlock()
	return tok, nil
}
