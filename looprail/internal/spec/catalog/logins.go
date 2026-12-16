package catalog

import (
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The logins of a looprail and of each of its servers with auth
// (LRP-0046): one a run needs, one a run may need, as when the server's
// address comes from the inputs, and one whose grants are kept.
const (
	LoginNeeded   = "needed"
	LoginMayNeed  = "may-need"
	LoginSignedIn = "signed-in"
)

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
// in store and the variables env holds.
func (res *Listing) Logins(store mcpauth.Store, env mcpauth.Env) {
	for i := range res.Looprails {
		l := &res.Looprails[i]
		if l.file == nil {
			continue
		}
		l.Servers = ServerLogins(l.file, store, env)
		l.Login = Login(l.Servers)
	}
}

// Login is the login of a looprail with servers: needed when one is,
// else may-need when one may be, else signed-in; empty with none.
func Login(servers []ServerLogin) string {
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
// address and a client it can have, else needed when they need no input,
// else may-need. One whose address or client comes from the inputs counts
// as signed in once a grant is kept for an address they gave it, as after
// a sign-in from looprail list with those inputs. One that takes a
// variable that is not set may need a login.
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
