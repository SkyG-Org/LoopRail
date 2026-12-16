package mcpauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/oauth2"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

// Grant is what a sign-in to a server leaves: its tokens, the scopes they
// were granted for, the authorization server that granted them, and, for a
// client looprail registered itself, that registration.
type Grant struct {
	// URL is the server's address, and Client the id of the client the
	// file names, empty when looprail registered itself.
	URL    string `json:"url"`
	Client string `json:"client,omitempty"`
	Issuer string `json:"issuer"`
	// TokenURL and AuthStyle are how a token is renewed.
	TokenURL  string           `json:"token_url"`
	AuthStyle oauth2.AuthStyle `json:"auth_style,omitempty"`
	Scopes    []string         `json:"scopes,omitempty"`
	Token     Token            `json:"token"`
	// Registered is the client looprail registered itself, kept for the
	// next sign-in.
	Registered *Registration `json:"registered,omitempty"`
	// Written are the urls and client ids, as the files write them, of the
	// servers whose address or client comes from the inputs that were
	// signed in to with this grant, or used it, which looprail list reads.
	Written []string `json:"written,omitempty"`
}

// Token is a grant's tokens.
type Token struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh,omitempty"`
	Type    string    `json:"type,omitempty"`
	Expiry  time.Time `json:"expiry,omitzero"`
}

// Registration is a client looprail registered itself.
type Registration struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	RedirectURL  string `json:"redirect_url"`
}

// expiryDelta is how long before its expiry a token counts as expired, as
// oauth2 has it.
const expiryDelta = 10 * time.Second

// OAuth2 is the token as oauth2 has it.
func (t Token) OAuth2() *oauth2.Token {
	return &oauth2.Token{AccessToken: t.Access, RefreshToken: t.Refresh, TokenType: t.Type, Expiry: t.Expiry}
}

// Valid tells whether the access token is there and not about to expire.
func (t Token) Valid(now time.Time) bool {
	return t.Access != "" && (t.Expiry.IsZero() || now.Add(expiryDelta).Before(t.Expiry))
}

// Covers tells whether the grant was given for every scope of scopes. No
// scopes, those the server asks for, are covered by any grant.
func (g *Grant) Covers(scopes []string) bool {
	if g == nil {
		return false
	}
	for _, s := range scopes {
		if !slices.Contains(g.Scopes, s) {
			return false
		}
	}
	return true
}

// From tells whether the grant was given by the authorization server
// issuer, compared exactly, as auth.client.issuer is: with no issuer, any
// grant was.
func (g *Grant) From(issuer string) bool {
	return g != nil && (issuer == "" || g.Issuer == issuer)
}

// Usable tells whether the grant can be sent: its token is valid, or it can
// be renewed.
func (g *Grant) Usable(now time.Time) bool {
	return g != nil && (g.Token.Valid(now) || g.Token.Refresh != "")
}

// config is how the grant's token is renewed.
func (g *Grant) config() *oauth2.Config {
	c := &oauth2.Config{Endpoint: oauth2.Endpoint{TokenURL: g.TokenURL, AuthStyle: g.AuthStyle}, Scopes: g.Scopes}
	if r := g.Registered; r != nil {
		c.ClientID, c.ClientSecret = r.ClientID, r.ClientSecret
	}
	return c
}

// Store is the grants folder: one file per grant, readable by the owner
// only.
type Store struct {
	Dir string
}

func (s Store) path(key string) string { return filepath.Join(s.Dir, key+".json") }

// Load reads the grant key, nil when there is none.
func (s Store) Load(key string) (*Grant, error) {
	b, err := os.ReadFile(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var g Grant
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, fmt.Errorf("the grant in %s: %w", s.path(key), err)
	}
	return &g, nil
}

// all are the grants the folder keeps, those it cannot read left out.
func (s Store) all() []*Grant {
	names, _ := filepath.Glob(filepath.Join(s.Dir, "*.json"))
	var out []*Grant
	for _, n := range names {
		if g, err := s.Load(strings.TrimSuffix(filepath.Base(n), ".json")); err == nil && g != nil {
			out = append(out, g)
		}
	}
	return out
}

// Save keeps g as the grant key.
func (s Store) Save(key string, g *Grant) error {
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	if err := s.mkdir(); err != nil {
		return err
	}
	return fsx.Replace(s.path(key), append(b, '\n'), fsx.Options{Mode: 0o600, Sync: true})
}

// mkdir makes the folder, readable by the owner only, and makes one that
// is there so.
func (s Store) mkdir() error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(s.Dir, 0o700)
}

// lockPoll is how often a lock another process holds is tried again.
const lockPoll = 100 * time.Millisecond

// Lock takes the lock of the grant key, waiting while another process
// holds it, until ctx ends. busy, when not nil, is called once when it
// must wait. Call the function it returns to let it go.
func (s Store) Lock(ctx context.Context, key string, busy func()) (func(), error) {
	if err := s.mkdir(); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, key+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		if busy != nil {
			busy()
			busy = nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(lockPoll):
		}
	}
}
