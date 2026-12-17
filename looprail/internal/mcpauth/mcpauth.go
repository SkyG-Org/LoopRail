// Package mcpauth signs in to the MCP servers of a looprail file that set
// auth (LRP-0046), and keeps the grants. Before the steps of a file start,
// Open resolves each such server its steps name, asks a person to sign in
// to each with no grant that covers its scopes, through the authorize form
// an Asker shows, and hands the steps the handler that authorizes their
// calls. The OAuth flow is the go-sdk's: this package keeps its grant in a
// file of its own in the auth folder beside the runs folder, readable by
// the owner only, and renews it under a lock two processes share.
//
// It imports nothing under internal/run/ or internal/front/.
package mcpauth

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// DirName is the folder the grants are kept in, beside the runs folder.
const DirName = "auth"

// Dir is the grants folder of the runs folder runs.
func Dir(runs string) string {
	return filepath.Join(filepath.Dir(runs), DirName)
}

// Server is a server with auth of a file, resolved for one run.
type Server struct {
	// Name is the server's name in the file.
	Name    string
	URL     string
	Headers http.Header
	// Scopes are the scopes asked for, nil for those the server asks for.
	Scopes []string
	// Client is the client registered ahead of time, nil when looprail
	// registers itself.
	Client *Client
	// Secrets are the values of the variables the server takes from
	// looprail's environment, by name.
	Secrets map[string]string
}

// Client is a server's auth.client, resolved.
type Client struct {
	ID, Secret, Issuer string
}

// Issuer is the authorization server the server's auth.client.issuer
// names, empty when it names none.
func (s Server) Issuer() string {
	if s.Client == nil {
		return ""
	}
	return s.Client.Issuer
}

// Key is the grant the server's sign-in is kept as: one per url and
// client.
func (s Server) Key() string {
	client := ""
	if s.Client != nil {
		client = s.Client.ID
	}
	sum := sha256.Sum256([]byte(s.URL + "\n" + client))
	return hex.EncodeToString(sum[:16])
}

// Env looks up a variable of looprail's environment.
type Env func(name string) (string, bool)

// Resolve renders each server with auth that a step of f names, with the
// file's inputs, derived ones included, and env. A variable that is not
// set fails, naming each one.
func Resolve(f *spec.File, inputs map[string]any, env Env) ([]Server, error) {
	var out []Server
	var missing []string
	for _, s := range f.AuthServers() {
		values, unset := envValues(s, env)
		if missing = append(missing, unset...); len(missing) > 0 {
			continue
		}
		r, err := resolveServer(s, inputs, values)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if len(missing) > 0 {
		return nil, notSet(missing)
	}
	return out, nil
}

// ResolveServer renders one server with auth, as Resolve does, with
// inputs, which may be nil.
func ResolveServer(s *spec.MCPServer, inputs map[string]any, env Env) (Server, error) {
	values, missing := envValues(s, env)
	if len(missing) > 0 {
		return Server{}, notSet(missing)
	}
	return resolveServer(s, inputs, values)
}

// envValues are the values of the variables s takes from env, and each
// that is not set, named with s.
func envValues(s *spec.MCPServer, env Env) (map[string]string, []string) {
	values := map[string]string{}
	var missing []string
	for _, n := range s.EnvRefs {
		v, ok := env(n)
		if !ok {
			missing = append(missing, "$"+n+" (server "+s.Name+")")
			continue
		}
		values[n] = v
	}
	return values, missing
}

func notSet(missing []string) error {
	return fmt.Errorf("%s not set in looprail's environment", strings.Join(missing, ", "))
}

// resolveServer renders s with inputs and env, the values of the variables
// it takes.
func resolveServer(s *spec.MCPServer, inputs map[string]any, env map[string]string) (Server, error) {
	sc := scope{inputs: inputs, env: env}
	r := Server{Name: s.Name, Headers: http.Header{}, Secrets: env}
	var err error
	if r.URL, err = plain(s.URLT, sc); err != nil {
		return r, fmt.Errorf("mcp-servers.%s.url: %w", tmpl.QuoteName(s.Name), err)
	}
	for name, t := range s.HeadersT {
		v, err := plain(t, sc)
		if err != nil {
			return r, fmt.Errorf("mcp-servers.%s.headers.%s: %w", tmpl.QuoteName(s.Name), tmpl.QuoteName(name), err)
		}
		r.Headers.Set(name, v)
	}
	if len(s.Auth.Scopes) > 0 {
		r.Scopes = slices.Clone(s.Auth.Scopes)
	}
	if c := s.Auth.Client; c != nil {
		r.Client = &Client{Issuer: c.Issuer}
		if r.Client.ID, err = plain(c.IDT, sc); err != nil {
			return r, fmt.Errorf("mcp-servers.%s.auth.client.id: %w", tmpl.QuoteName(s.Name), err)
		}
		if r.Client.Secret, err = plain(c.SecretT, sc); err != nil {
			return r, fmt.Errorf("mcp-servers.%s.auth.client.secret: %w", tmpl.QuoteName(s.Name), err)
		}
	}
	return r, nil
}

func plain(t tmpl.Template, sc scope) (string, error) {
	if t == nil {
		return "", nil
	}
	return t.Plain(sc)
}

// scope resolves the references a server may hold: inputs and env.
type scope struct {
	inputs map[string]any
	env    map[string]string
}

func (s scope) Resolve(r tmpl.Ref) (any, bool, error) {
	switch {
	case len(r.Parts) == 2 && r.Parts[0] == "inputs":
		v, ok := s.inputs[r.Parts[1]]
		return v, ok, nil
	case len(r.Parts) == 2 && r.Parts[0] == spec.EnvNamespace:
		v, ok := s.env[r.Parts[1]]
		return v, ok, nil
	}
	return nil, false, fmt.Errorf("%s is no input and no variable", r)
}

// Static tells whether a server's address and client are known before a
// run's inputs: they reference no input.
func Static(s *spec.MCPServer) bool {
	for _, t := range s.HeadersT {
		if refsInputs(t) {
			return false
		}
	}
	return !refsInputs(s.URLT)
}

func refsInputs(t tmpl.Template) bool {
	return slices.ContainsFunc(t.Refs(), func(r tmpl.Ref) bool { return r.Parts[0] == "inputs" })
}

// Kept says whether store keeps a usable grant that covers s's scopes for
// its address and client. One whose address or client comes from the
// inputs never counts: each address has a grant of its own, and which one
// a run takes only its inputs say. With a variable it takes that is not
// set, none counts, and with auth.client.issuer, only one that issuer
// gave.
func Kept(store Store, s *spec.MCPServer, env Env) bool {
	values, missing := envValues(s, env)
	if len(missing) > 0 || fromInputs(s) {
		return false
	}
	now := time.Now()
	issuer := ""
	if c := s.Auth.Client; c != nil {
		issuer = c.Issuer
	}
	usable := func(g *Grant) bool { return g.From(issuer) && g.Covers(s.Auth.Scopes) && g.Usable(now) }
	sc := scope{env: values}
	srv := Server{}
	var err error
	if srv.URL, err = plain(s.URLT, sc); err != nil {
		return false
	}
	if c := s.Auth.Client; c != nil {
		srv.Client = &Client{}
		if srv.Client.ID, err = plain(c.IDT, sc); err != nil {
			return false
		}
	}
	g, err := store.Load(srv.Key())
	return err == nil && usable(g)
}

// fromInputs says s's url or client id comes from the inputs.
func fromInputs(s *spec.MCPServer) bool {
	return refsInputs(s.URLT) || s.Auth.Client != nil && refsInputs(s.Auth.Client.IDT)
}
