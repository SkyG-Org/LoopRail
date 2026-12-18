package catalog

import (
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The logins of a looprail and of each of its servers with auth
// (LRP-0046): one a run needs, one a run may need, as when the server's
// address comes from the inputs, and one whose grants are kept. A harness
// is needed or signed-in as its record says, and unknown with none.
const (
	LoginNeeded   = "needed"
	LoginMayNeed  = "may-need"
	LoginSignedIn = "signed-in"
	LoginUnknown  = "unknown"
)

// HarnessLogin is an agent harness the agents of a looprail run on, or
// those of a looprail it runs, and its login as the record of its last
// check says. Listing never starts a harness.
type HarnessLogin struct {
	Name    string   `json:"name"`
	Command []string `json:"command"`
	Agents  []string `json:"agents,omitempty"`
	// Step is the looprail step whose looprail first names the harness,
	// as checks/lint, empty for the looprail's own.
	Step  string `json:"step,omitempty"`
	Login string `json:"login"`
	// Checked is when a check last found where the harness stands.
	Checked time.Time `json:"checked,omitzero"`
}

// FileHarness is a harness of a looprail, or of one it runs under Step.
type FileHarness struct {
	harnessauth.Harness
	Step string
}

// Harnesses are the distinct harnesses the agents of f and of the
// looprails its looprail steps run use, each once: one two files share
// keeps the step of the first, gathers the agents of both, and is
// skippable only when it is in each.
func Harnesses(f *spec.File) []FileHarness {
	var out []FileHarness
	var walk func(f *spec.File, step string)
	walk = func(f *spec.File, step string) {
		for _, h := range harnessauth.Of(f) {
			i := slices.IndexFunc(out, func(o FileHarness) bool { return o.Key() == h.Key() })
			if i < 0 {
				out = append(out, FileHarness{Harness: h, Step: step})
				continue
			}
			for _, a := range h.Agents {
				if !slices.Contains(out[i].Agents, a) {
					out[i].Agents = append(out[i].Agents, a)
				}
			}
			out[i].Skippable = out[i].Skippable && h.Skippable
		}
		for _, s := range f.Steps {
			if s.Kind != spec.KindLooprail || s.Child == nil {
				continue
			}
			under := s.Name
			if step != "" {
				under = step + "/" + s.Name
			}
			walk(s.Child, under)
		}
	}
	walk(f, "")
	return out
}

// HarnessLogins are the harnesses of f, as Harnesses lists them, each with
// the login its record in records says.
func HarnessLogins(f *spec.File, records harnessauth.Store) []HarnessLogin {
	var out []HarnessLogin
	for _, h := range Harnesses(f) {
		l := HarnessLogin{Name: h.Name, Command: h.Command, Agents: h.Agents, Step: h.Step, Login: LoginUnknown}
		if rec, _ := records.Load(h.Key()); rec != nil {
			l.Checked = rec.Checked
			switch rec.State {
			case harnessauth.StateNeeded:
				l.Login = LoginNeeded
			case harnessauth.StateSignedIn:
				l.Login = LoginSignedIn
			}
		}
		out = append(out, l)
	}
	return out
}

// ServerLogin is a server with auth a looprail's steps name, or those of a
// looprail it runs, and its login.
type ServerLogin struct {
	Name string `json:"name"`
	// URL is the server's address, empty when it comes from the inputs.
	URL string `json:"url,omitempty"`
	// Step is the looprail step whose looprail names the server, as
	// checks/lint, empty for the looprail's own.
	Step  string `json:"step,omitempty"`
	Login string `json:"login"`
}

// Logins sets the login of each looprail of the listing that loads and
// names a server with auth, and of each such server, from the grants kept
// in store and the variables env holds; and the login of each harness its
// agents run on, from the records kept in records.
func (res *Listing) Logins(store mcpauth.Store, records harnessauth.Store, env mcpauth.Env) {
	for i := range res.Looprails {
		l := &res.Looprails[i]
		if l.file == nil {
			continue
		}
		l.Servers = ServerLogins(l.file, store, env)
		l.Harnesses = HarnessLogins(l.file, records)
		l.Login = Login(l.Servers, l.Harnesses)
	}
}

// Login is the login of a looprail: needed when a server or a harness
// is, else may-need when a server may be, else signed-in when it has a
// server; empty with none. A harness whose record says nothing of a
// needed login leaves the login to the servers.
func Login(servers []ServerLogin, harnesses []HarnessLogin) string {
	if slices.ContainsFunc(harnesses, func(h HarnessLogin) bool { return h.Login == LoginNeeded }) {
		return LoginNeeded
	}
	login := ""
	for _, s := range servers {
		switch {
		case s.Login == LoginNeeded:
			return LoginNeeded
		case s.Login == LoginMayNeed, login == "":
			login = s.Login
		}
	}
	return login
}

// ServerLogins are the servers with auth f's steps name, and those of the
// looprails its looprail steps run, each with its login.
func ServerLogins(f *spec.File, store mcpauth.Store, env mcpauth.Env) []ServerLogin {
	var out []ServerLogin
	var walk func(f *spec.File, step string)
	walk = func(f *spec.File, step string) {
		for _, s := range f.AuthServers() {
			out = append(out, serverLogin(s, step, store, env))
		}
		for _, s := range f.Steps {
			if s.Kind != spec.KindLooprail || s.Child == nil {
				continue
			}
			under := s.Name
			if step != "" {
				under = step + "/" + s.Name
			}
			walk(s.Child, under)
		}
	}
	walk(f, "")
	return out
}

// serverLogin is the login of s: signed-in once a grant is kept for an
// address and a client it has, else needed when they need no input,
// else may-need. One whose address or client comes from the inputs always
// may need one: each address has a grant of its own, and which one a run
// takes only its inputs say. One that takes a variable that is not set
// may need a login.
func serverLogin(s *spec.MCPServer, step string, store mcpauth.Store, env mcpauth.Env) ServerLogin {
	l := ServerLogin{Name: s.Name, Step: step, Login: LoginMayNeed}
	if mcpauth.Static(s) {
		if srv, err := mcpauth.ResolveServer(s, nil, env); err == nil {
			l.URL, l.Login = srv.URL, LoginNeeded
		}
	}
	if mcpauth.Kept(store, s, env) {
		l.Login = LoginSignedIn
	}
	return l
}
