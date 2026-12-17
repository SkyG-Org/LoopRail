// Package mcpauthtest is an MCP server that demands OAuth, with the
// authorization server it trusts, and a person who signs in to it, for the
// tests of the packages that sign in to MCP servers (LRP-0046). It imports
// mcpauth and protocol/events, and nothing else of looprail.
package mcpauthtest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// Options shape the server.
type Options struct {
	// ClientID and ClientSecret, when set, are the one client the
	// authorization server knows, registered ahead of time; unset, clients
	// register themselves.
	ClientID, ClientSecret string
	// IssuerSlash ends the issuer the authorization server's metadata names
	// with a slash, which the address it is found at lacks.
	IssuerSlash bool
	// IssuerSlashLater does so from the second fetch of the metadata on;
	// the first names Issuer as it is.
	IssuerSlashLater bool
	// Scopes are the scopes the server asks for and needs.
	Scopes []string
	// TokenLife is how long an access token lasts; 0 is an hour.
	TokenLife time.Duration
	// NoRefresh gives no refresh token.
	NoRefresh bool
	// MovesTo, when set, is the authorization server the server names from
	// the second fetch of its metadata on; the first names Issuer.
	MovesTo string
	// Refuse, when set, is what the token endpoint says as it refuses every
	// code, as its error_description.
	Refuse string
	// LateClientCheck has the authorize endpoint sign in any client, so
	// only the token endpoint refuses one the server does not know.
	LateClientCheck bool
}

// Server is the MCP server, at URL, and its authorization server, at
// Issuer.
type Server struct {
	URL    string
	Issuer string
	// Registrations counts the clients that registered themselves,
	// Refreshes the tokens renewed, SignIns the codes given, Calls the tool
	// calls the server answered and Secrets the requests that carried the
	// client's secret.
	Registrations, Refreshes, SignIns, Calls, Secrets atomic.Int64

	// fetches counts the fetches of the protected resource metadata, and
	// metaFetches those of the authorization server metadata.
	fetches, metaFetches atomic.Int64

	opts Options
	mu   sync.Mutex
	// clients are the redirect addresses of each client, by id.
	clients map[string][]string
	codes   map[string]grant
	access  map[string]time.Time
	refresh map[string]bool
	// headers are the headers of the tool calls the server answered.
	headers []http.Header
}

type grant struct {
	client, redirect, challenge, scope string
}

// Start starts the server for the test.
func Start(t testing.TB, opts Options) *Server {
	s := &Server{opts: opts, clients: map[string][]string{}, codes: map[string]grant{}, access: map[string]time.Time{}, refresh: map[string]bool{}}
	if opts.ClientID != "" {
		s.clients[opts.ClientID] = nil
	}
	mux := http.NewServeMux()
	hs := httptest.NewServer(s.counting(mux))
	t.Cleanup(hs.Close)
	s.Issuer, s.URL = hs.URL, hs.URL+"/mcp"
	mux.HandleFunc("/.well-known/oauth-protected-resource/mcp", s.resource)
	mux.HandleFunc("/.well-known/oauth-authorization-server", s.metadata)
	mux.HandleFunc("/authorize", s.authorize)
	mux.HandleFunc("/token", s.token)
	mux.HandleFunc("/register", s.register)
	server := mcp.NewServer(&mcp.Implementation{Name: "tracker", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "search", Description: "Finds issues."}, func(_ context.Context, req *mcp.CallToolRequest, in struct {
		Query string `json:"query"`
	}) (*mcp.CallToolResult, any, error) {
		s.Calls.Add(1)
		s.mu.Lock()
		s.headers = append(s.headers, req.Extra.Header.Clone())
		s.mu.Unlock()
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found " + in.Query}}}, nil, nil
	})
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	mux.Handle("/mcp", auth.RequireBearerToken(s.verify, &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: s.Issuer + "/.well-known/oauth-protected-resource/mcp", Scopes: opts.Scopes,
	})(mcpHandler))
	return s
}

// counting counts the requests that carry the client's secret, then
// serves them with next.
func (s *Server) counting(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret := s.opts.ClientSecret; secret != "" {
			_, basic, _ := r.BasicAuth()
			if r.ParseForm() == nil && (basic == secret || r.PostForm.Get("client_secret") == secret) {
				s.Secrets.Add(1)
			}
		}
		next.ServeHTTP(w, r)
	})
}

// resource is the server's protected resource metadata.
func (s *Server) resource(w http.ResponseWriter, r *http.Request) {
	issuer := s.Issuer
	if s.fetches.Add(1) > 1 && s.opts.MovesTo != "" {
		issuer = s.opts.MovesTo
	}
	auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource: s.URL, AuthorizationServers: []string{issuer}, ScopesSupported: s.opts.Scopes,
	}).ServeHTTP(w, r)
}

// Forget forgets every client that registered itself.
func (s *Server) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, redirects := range s.clients {
		if redirects != nil {
			delete(s.clients, id)
		}
	}
}

// Headers are the headers of the tool calls the server answered.
func (s *Server) Headers() []http.Header {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.headers)
}

// Revoke forgets every token the server gave.
func (s *Server) Revoke() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.access)
	clear(s.refresh)
}

// Expire has every access token expire; the refresh tokens still renew.
func (s *Server) Expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for tok := range s.access {
		s.access[tok] = time.Now().Add(-time.Minute)
	}
}

func (s *Server) verify(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.access[token]
	if !ok || time.Now().After(exp) {
		return nil, auth.ErrInvalidToken
	}
	return &auth.TokenInfo{Scopes: s.opts.Scopes, Expiration: exp}, nil
}

func (s *Server) metadata(w http.ResponseWriter, _ *http.Request) {
	issuer := s.Issuer
	if n := s.metaFetches.Add(1); s.opts.IssuerSlash || s.opts.IssuerSlashLater && n > 1 {
		issuer += "/"
	}
	meta := oauthex.AuthServerMeta{
		Issuer: issuer, AuthorizationEndpoint: s.Issuer + "/authorize", TokenEndpoint: s.Issuer + "/token",
		ResponseTypesSupported: []string{"code"}, CodeChallengeMethodsSupported: []string{"S256"},
		GrantTypesSupported: []string{"authorization_code", "refresh_token"}, ScopesSupported: s.opts.Scopes,
		TokenEndpointAuthMethodsSupported: []string{"client_secret_post", "none"},
	}
	if s.opts.ClientID == "" {
		meta.RegistrationEndpoint = s.Issuer + "/register"
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var meta oauthex.ClientRegistrationMetadata
	if err := json.NewDecoder(r.Body).Decode(&meta); err != nil || len(meta.RedirectURIs) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_client_metadata"})
		return
	}
	id := "client-" + rand.Text()[:8]
	s.mu.Lock()
	s.clients[id] = meta.RedirectURIs
	s.mu.Unlock()
	s.Registrations.Add(1)
	writeJSON(w, http.StatusCreated, map[string]any{"client_id": id, "redirect_uris": meta.RedirectURIs, "token_endpoint_auth_method": "none"})
}

// authorize signs the person in at once: it sends the browser back to the
// redirect address with a code.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	client, redirect := q.Get("client_id"), q.Get("redirect_uri")
	s.mu.Lock()
	redirects, known := s.clients[client]
	s.mu.Unlock()
	if !known && s.opts.LateClientCheck {
		known, redirects = true, []string{redirect}
	}
	if !known || (redirects != nil && !slices.Contains(redirects, redirect)) || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "unknown client or redirect", http.StatusBadRequest)
		return
	}
	code := "code-" + rand.Text()
	s.mu.Lock()
	s.codes[code] = grant{client: client, redirect: redirect, challenge: q.Get("code_challenge"), scope: q.Get("scope")}
	s.mu.Unlock()
	s.SignIns.Add(1)
	back, _ := url.Parse(redirect)
	v := back.Query()
	v.Set("code", code)
	v.Set("state", q.Get("state"))
	back.RawQuery = v.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	client, secret, ok := r.BasicAuth()
	if !ok {
		client, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if s.opts.ClientID != "" && (client != s.opts.ClientID || secret != s.opts.ClientSecret) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.clients[client]; !known {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	scope := strings.Join(s.opts.Scopes, " ")
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		if s.opts.Refuse != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant", "error_description": s.opts.Refuse})
			return
		}
		g, ok := s.codes[r.PostForm.Get("code")]
		delete(s.codes, r.PostForm.Get("code"))
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || g.client != client || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		if g.scope != "" {
			scope = g.scope
		}
	case "refresh_token":
		if !s.refresh[r.PostForm.Get("refresh_token")] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		delete(s.refresh, r.PostForm.Get("refresh_token"))
		s.Refreshes.Add(1)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	life := s.opts.TokenLife
	if life == 0 {
		life = time.Hour
	}
	access := "access-" + rand.Text()
	s.access[access] = time.Now().Add(life)
	answer := map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": int(life.Seconds()), "scope": scope}
	if !s.opts.NoRefresh {
		refresh := "refresh-" + rand.Text()
		s.refresh[refresh] = true
		answer["refresh_token"] = refresh
	}
	writeJSON(w, http.StatusOK, answer)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Browse is a browser: it opens link, where the authorization server signs
// the person in at once, and returns the address it sends the browser back
// to, without going there.
func Browse(link string) (string, error) {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(link)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return "", fmt.Errorf("the sign-in answered %s", resp.Status)
	}
	return resp.Header.Get("Location"), nil
}

// Person answers authorize forms: on each server whose link is out, they
// open it and come back, as a browser on this machine does, or paste the
// address the browser ended on, with Paste. Cancel cancels every form.
// With Retry, a person whose browser showed an error asks for a new link.
type Person struct {
	Paste, Cancel, Retry bool

	mu    sync.Mutex
	forms []events.Authorize
	done  []string
	err   error
}

// Forms are the forms the person was shown, in order.
func (p *Person) Forms() []events.Authorize {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.forms)
}

// Ended are the ids of the forms that ended.
func (p *Person) Ended() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.done)
}

// Err is the first thing that went wrong signing in.
func (p *Person) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

func (p *Person) Authorize(ctx context.Context, form events.Authorize) (events.AuthorizeChoice, error) {
	p.mu.Lock()
	p.forms = append(p.forms, form)
	p.mu.Unlock()
	if p.Cancel {
		return events.AuthorizeChoice{Form: form.ID, Action: events.AuthorizeCancel}, nil
	}
	failed := make(chan struct{}, len(form.Servers))
	for _, srv := range form.Servers {
		if srv.State == events.AuthorizeOpen {
			go func() {
				if !p.signIn(ctx, form.Redirect, srv.Link) {
					failed <- struct{}{}
				}
			}()
		}
	}
	select {
	case <-failed:
		if p.Retry {
			return events.AuthorizeChoice{Form: form.ID, Action: events.AuthorizeRetry}, nil
		}
	case <-ctx.Done():
		return events.AuthorizeChoice{}, ctx.Err()
	}
	<-ctx.Done()
	return events.AuthorizeChoice{}, ctx.Err()
}

// signIn opens link and comes back, and says whether that went well.
func (p *Person) signIn(ctx context.Context, redirect, link string) bool {
	back, err := Browse(link)
	if err == nil && p.Paste {
		err = mcpauth.Deliver(ctx, redirect, back)
	} else if err == nil {
		var resp *http.Response
		if resp, err = http.Get(back); err == nil {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				err = errors.New("the redirect address answered " + resp.Status)
			}
		}
	}
	if err != nil {
		p.mu.Lock()
		if p.err == nil {
			p.err = err
		}
		p.mu.Unlock()
	}
	return err == nil
}

func (p *Person) Authorized(id string) {
	p.mu.Lock()
	p.done = append(p.done, id)
	p.mu.Unlock()
}
