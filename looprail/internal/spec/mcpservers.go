package spec

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// AuthOAuth is the one type of a server's auth (LRP-0046): a person signs
// in through OAuth, and looprail keeps the grant.
const AuthOAuth = "oauth"

// The fields of an [mcp-servers.<name>] table, of its auth and of
// auth.client (LRP-0046).
var (
	mcpServerKeys = []string{"url", "headers", "auth"}
	mcpAuthKeys   = []string{"type", "scopes", "client"}
	mcpClientKeys = []string{"id", "secret", "issuer"}
)

// MCPServer is an [mcp-servers.<name>] table (LRP-0046): an MCP server
// reached over streamable HTTP, which mcp steps of the file name with
// server. It decodes itself, so that what is wrong with it breaks the rules
// of LRP-0046 rather than the decoder's; its fields' tags name them in the
// schema.
type MCPServer struct {
	URL     string            `toml:"url"`
	Headers map[string]string `toml:"headers"`
	Auth    *MCPAuth          `toml:"auth"`

	Name string `toml:"-"`
	// URLT and HeadersT are the url and the headers, parsed, once the file
	// is validated.
	URLT     tmpl.Template            `toml:"-"`
	HeadersT map[string]tmpl.Template `toml:"-"`
	// EnvRefs names, sorted, the variables its url, headers and client
	// take from looprail's environment.
	EnvRefs []string `toml:"-"`

	set      []string
	problems []waitProblem
}

// MCPAuth is a server's auth: how looprail is authorized at it.
type MCPAuth struct {
	Type   string     `toml:"type"`
	Scopes []string   `toml:"scopes"`
	Client *MCPClient `toml:"client"`
}

// MCPClient is auth.client: a client registered with the authorization
// server ahead of time.
type MCPClient struct {
	ID     string `toml:"id"`
	Secret string `toml:"secret"`
	Issuer string `toml:"issuer"`

	// IDT and SecretT are id and secret, parsed, once the file is
	// validated.
	IDT     tmpl.Template `toml:"-"`
	SecretT tmpl.Template `toml:"-"`
}

// OAuth tells whether looprail signs in to the server.
func (s *MCPServer) OAuth() bool {
	return s != nil && s.Auth != nil && s.Auth.Type == AuthOAuth
}

// AuthServers are the servers with auth that steps of the file name, by
// name, sorted.
func (f *File) AuthServers() []*MCPServer {
	var out []*MCPServer
	for _, name := range sortedKeys(f.MCPServers) {
		s := f.MCPServers[name]
		if s.OAuth() && slices.ContainsFunc(f.Steps, func(st *Step) bool { return st.Server == name }) {
			out = append(out, s)
		}
	}
	return out
}

func (s *MCPServer) problem(key string, r *rules.Rule, msg string) {
	s.problems = append(s.problems, waitProblem{key: key, rule: r, msg: msg})
}

// UnmarshalTOML decodes the table, keeping what does not fit for
// validation.
func (s *MCPServer) UnmarshalTOML(v any) error {
	m, ok := v.(map[string]any)
	if !ok {
		s.problem("", ruleMCPServersTable, "is "+valueType(v)+", not a table; a server is a table with url, and headers and auth")
		return nil
	}
	for _, k := range sortedKeys(m) {
		x := m[k]
		if slices.Contains(mcpServerKeys, k) {
			s.set = append(s.set, k)
		}
		switch k {
		case "url":
			if str, ok := x.(string); ok {
				s.URL = str
			} else {
				s.problem(k, ruleMCPServersTable, "is "+valueType(x)+", not a string")
			}
		case "headers":
			s.decodeHeaders(x)
		case "auth":
			s.Auth = &MCPAuth{}
			s.decodeAuth(x)
		default:
			s.problem(tmpl.QuoteName(k), ruleMCPServersTable, fmt.Sprintf("%q is not a field of a server; use %s", k, joinOr(mcpServerKeys)))
		}
	}
	return nil
}

func (s *MCPServer) decodeHeaders(x any) {
	m, ok := x.(map[string]any)
	if !ok {
		s.problem("headers", ruleMCPServersTable, "is "+valueType(x)+", not a table of header names to values")
		return
	}
	s.Headers = map[string]string{}
	for _, name := range sortedKeys(m) {
		str, ok := m[name].(string)
		if !ok {
			s.problem("headers."+tmpl.QuoteName(name), ruleMCPServersTable, "is "+valueType(m[name])+", not a string")
			continue
		}
		s.Headers[name] = str
	}
}

func (s *MCPServer) decodeAuth(x any) {
	m, ok := x.(map[string]any)
	if !ok {
		s.problem("auth", ruleMCPServersAuth, "is "+valueType(x)+", not a table; auth is { type = \"oauth\" }, with scopes and client")
		return
	}
	a := s.Auth
	if _, ok := m["type"]; !ok {
		s.problem("auth.type", ruleMCPServersAuth, "is required; set type = \"oauth\"")
	}
	for _, k := range sortedKeys(m) {
		e := m[k]
		at := "auth." + tmpl.QuoteName(k)
		switch k {
		case "type":
			str, _ := e.(string)
			if str != AuthOAuth {
				s.problem(at, ruleMCPServersAuth, fmt.Sprintf("is %s; the only type is \"oauth\"", shownString(e)))
				continue
			}
			a.Type = str
		case "scopes":
			a.Scopes = s.decodeScopes(at, e)
		case "client":
			a.Client = s.decodeClient(at, e)
		default:
			s.problem(at, ruleMCPServersAuth, fmt.Sprintf("%q is not a field of auth; use %s", k, joinOr(mcpAuthKeys)))
		}
	}
}

func (s *MCPServer) decodeScopes(at string, e any) []string {
	list, ok := e.([]any)
	if !ok {
		s.problem(at, ruleMCPServersAuth, "is "+valueType(e)+", not a list of scopes")
		return nil
	}
	out := []string{}
	for i, x := range list {
		str, ok := x.(string)
		switch {
		case !ok:
			s.problem(fmt.Sprintf("%s[%d]", at, i), ruleMCPServersAuth, "is "+valueType(x)+", not a string")
		case strings.TrimSpace(str) == "":
			s.problem(fmt.Sprintf("%s[%d]", at, i), ruleMCPServersAuth, "is blank; a scope is a name such as \"issues:read\"")
		default:
			out = append(out, str)
		}
	}
	return out
}

func (s *MCPServer) decodeClient(at string, e any) *MCPClient {
	m, ok := e.(map[string]any)
	if !ok {
		s.problem(at, ruleMCPServersAuth, "is "+valueType(e)+", not a table; client is { id = \"...\" }, with secret and issuer")
		return &MCPClient{}
	}
	c := &MCPClient{}
	if _, ok := m["id"]; !ok {
		s.problem(at+".id", ruleMCPServersAuth, "is required: the id of the client registered with the authorization server")
	}
	for _, k := range sortedKeys(m) {
		x := m[k]
		field := at + "." + tmpl.QuoteName(k)
		str, isString := x.(string)
		if slices.Contains(mcpClientKeys, k) && !isString {
			s.problem(field, ruleMCPServersAuth, "is "+valueType(x)+", not a string")
			continue
		}
		switch k {
		case "id":
			if strings.TrimSpace(str) == "" {
				s.problem(field, ruleMCPServersAuth, "is blank; it is the id of the client registered with the authorization server")
			}
			c.ID = str
		case "secret":
			c.Secret = str
		case "issuer":
			if msg := issuerProblem(str); msg != "" {
				s.problem(field, ruleMCPServersAuth, msg)
			}
			c.Issuer = str
		default:
			s.problem(field, ruleMCPServersAuth, fmt.Sprintf("%q is not a field of client; use %s", k, joinOr(mcpClientKeys)))
		}
	}
	return c
}

// issuerProblem says what is wrong with an issuer, or "" when it is an
// https URL with a host and neither a query nor a fragment.
func issuerProblem(s string) string {
	u, err := url.Parse(s)
	switch {
	case err != nil || u.Scheme != "https" || u.Host == "":
		return fmt.Sprintf("%q is not an https URL with a host", s)
	case u.RawQuery != "" || u.ForceQuery:
		return fmt.Sprintf("%q has a query; an issuer has none", s)
	case u.Fragment != "" || strings.Contains(s, "#"):
		return fmt.Sprintf("%q has a fragment; an issuer has none", s)
	}
	return ""
}

// shownString shows a decoded value in a message: a string quoted, else
// its type.
func shownString(v any) string {
	if s, ok := v.(string); ok {
		return fmt.Sprintf("%q", s)
	}
	return valueType(v)
}

// mcpServers checks each [mcp-servers.<name>] of the file, and parses
// its templates.
func (v *validator) mcpServers() {
	for _, name := range sortedKeys(v.f.MCPServers) {
		s := v.f.MCPServers[name]
		field := "mcp-servers." + tmpl.QuoteName(name)
		if name == "" || strings.ContainsAny(name, `"{}`) {
			v.add(field, ruleMCPServersName)
		}
		for _, p := range s.problems {
			at := field
			if p.key != "" {
				at += "." + p.key
			}
			v.add(at, p.rule, p.msg)
		}
		if slices.ContainsFunc(s.problems, func(p waitProblem) bool { return p.key == "" }) {
			continue
		}
		switch {
		case !slices.Contains(s.set, "url"):
			v.add(field+".url", ruleMCPServersTable, "is required: the server's address")
		case strings.TrimSpace(s.URL) == "" && !slices.ContainsFunc(s.problems, func(p waitProblem) bool { return p.key == "url" }):
			v.add(field+".url", ruleMCPServersTable, "is blank; it is the server's address")
		}
		if s.Auth != nil {
			for _, h := range sortedKeys(s.Headers) {
				if strings.EqualFold(h, "Authorization") {
					v.add(field+".headers."+tmpl.QuoteName(h), ruleMCPServersAuthHdr)
				}
			}
		}
		v.serverTemplates(field, s)
	}
}

// serverTemplates parses a server's url and headers, which may reference
// env and inputs, and its client's id and secret, which may reference env.
func (v *validator) serverTemplates(field string, s *MCPServer) {
	var all []tmpl.Template
	parse := func(at, text string, inputs bool) tmpl.Template {
		if text == "" {
			return nil
		}
		t, err := tmpl.Parse(text)
		if err != nil {
			v.errs = append(v.errs, atErr(at, "", err))
			return nil
		}
		for _, r := range t.Refs() {
			v.serverRef(at, r, inputs)
		}
		all = append(all, t)
		return t
	}
	s.URLT = parse(field+".url", s.URL, true)
	if s.Headers != nil {
		s.HeadersT = map[string]tmpl.Template{}
		for _, name := range sortedKeys(s.Headers) {
			s.HeadersT[name] = parse(field+".headers."+tmpl.QuoteName(name), s.Headers[name], true)
		}
	}
	if s.Auth != nil && s.Auth.Client != nil {
		c := s.Auth.Client
		c.IDT = parse(field+".auth.client.id", c.ID, false)
		c.SecretT = parse(field+".auth.client.secret", c.Secret, false)
	}
	s.EnvRefs = envRefs(all)
}

// serverRef checks one reference of a server: env always, and inputs where
// inputs is set.
func (v *validator) serverRef(field string, r tmpl.Ref, inputs bool) {
	p := r.Parts
	var err error
	switch {
	case p[0] == EnvNamespace:
		_, err = envRef(scope{env: true}, p)
	case p[0] == "inputs" && inputs:
		_, err = v.input(p)
	case inputs:
		v.add(field, ruleMCPServersRefs, r, "a server's url and headers may only reference env and inputs")
		return
	default:
		v.add(field, ruleMCPServersRefs, r, "a client's id and secret may only reference env")
		return
	}
	if err != nil {
		v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", err))
	}
}

// stepServer checks the server an mcp step names, and gives the step it.
func (v *validator) stepServer(s *Step) {
	if s.Server == "" {
		return
	}
	srv := v.f.MCPServers[s.Server]
	if srv == nil {
		v.add(s.Field+".server", ruleMCPStepServer, fmt.Sprintf("no server is named %q; name an [mcp-servers.<name>] of the file", s.Server))
	}
	if s.Headers != nil {
		v.add(s.Field+".headers", ruleMCPStepServer, "headers go on the server the step names, not on the step")
	}
	if s.Env != nil {
		v.add(s.Field+".env", ruleMCPStepServer, "env goes with command; a server of the file is reached at its url")
	}
	s.MCPServer = srv
}

// unusedServers reports each server no mcp step of the file names.
func (v *validator) unusedServers() {
	for _, name := range sortedKeys(v.f.MCPServers) {
		if !slices.ContainsFunc(v.f.Steps, func(s *Step) bool { return s.Kind == KindMCP && s.Server == name }) {
			v.add("mcp-servers."+tmpl.QuoteName(name), ruleMCPServersUnused, name)
		}
	}
}
