package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// The sign-in of looprail list (LRP-0046): l on a row whose looprail names
// a server with auth with no grant, or runs on a harness whose record says
// it needs a sign-in, signs in to its servers and then its harnesses in a
// screen of its own, asking first, in the run form, for any input a
// server's address needs, and runs no step. The list then comes back, its
// marks read again.

// loginWords say where a server or a harness stands, as the opened row
// lists it.
var loginWords = map[string]string{
	catalog.LoginNeeded:   "needs login",
	catalog.LoginMayNeed:  "may need login",
	catalog.LoginSignedIn: "signed in",
	catalog.LoginUnknown:  "not checked",
}

// loginLines lead an opened row whose looprail names a server with auth,
// or runs agents: each server and each harness, and where it stands.
func (v listView) loginLines(e listEntry, width int) []string {
	if len(e.Servers) == 0 && len(e.Harnesses) == 0 {
		return nil
	}
	var parts []string
	for _, s := range e.Servers {
		part := s.Name
		if s.Step != "" {
			part = s.Step + "/" + s.Name
		}
		where := s.URL
		if where == "" {
			where = "its address comes from the inputs"
		}
		parts = append(parts, part+" ("+where+") "+loginWords[s.Login])
	}
	for _, h := range e.Harnesses {
		part := "harness " + h.Name
		if h.Step != "" {
			part = h.Step + "/" + part
		}
		if len(h.Agents) > 0 {
			part += " (agent " + strings.Join(h.Agents, ", ") + ")"
		}
		parts = append(parts, part+" "+loginWords[h.Login])
	}
	needs := e.Login == catalog.LoginNeeded || e.Login == catalog.LoginMayNeed
	lead := v.strong(ui.Good, "✓ login ")
	if needs {
		lead = v.strong(ui.Yellow, "! login ")
	}
	var out []string
	for i, l := range wordWrap(strings.Join(parts, " · "), width-8) {
		if i == 0 {
			out = append(out, lead+l)
			continue
		}
		out = append(out, "        "+l)
	}
	if needs {
		out = append(out, v.out.Faint("        l signs in now, and runs no step."))
	}
	return out
}

// loginCounts is what the title says of the logins: how many looprails
// need one, and how many may, each behind the mark its rows carry.
func (v listView) loginCounts() string {
	need, may := 0, 0
	for _, i := range v.shown {
		switch v.all[i].status() {
		case statusLogin:
			need++
		case statusMayLogin:
			may++
		}
	}
	out := ""
	if need > 0 {
		words := fmt.Sprintf(" %d need a login", need)
		if need == 1 {
			words = " 1 needs a login"
		}
		out += v.loginCount(catalog.LoginNeeded, words)
	}
	if may > 0 {
		out += v.loginCount(catalog.LoginMayNeed, fmt.Sprintf(" %d may need one", may))
	}
	return out
}

// loginCount is one count of the title, behind the mark of login.
func (v listView) loginCount(login, words string) string {
	return v.out.Faint(" · ") + v.strong(ui.Yellow, loginMarks[login]) + v.out.Paint(ui.Yellow, words)
}

// startLogin starts the sign-in of the selected looprail: in the run form
// first when a server's address comes from its inputs, else at once.
func (v *listView) startLogin() {
	e := v.current()
	if e == nil {
		return
	}
	if e.Errors != nil || e.Login == "" || e.Login == catalog.LoginSignedIn {
		v.note = e.Name + " needs no login: it names no MCP server with auth that has no grant, and no harness of it was found to need one. looprail login " + e.Name + " checks its harnesses."
		return
	}
	if addressFromInputs(e) {
		f, err := newRunForm(*e, v.project, v.home)
		if err != nil {
			v.note = err.Error()
			return
		}
		f.signIn()
		v.form = f
		return
	}
	v.done, v.next, v.signing = true, listLogin, signing{entry: *e}
}

// addressFromInputs says a server of the looprail, or of one it runs,
// takes its address from the inputs, which the run form asks for before
// the sign-in.
func addressFromInputs(e *listEntry) bool {
	return len(e.Inputs) > 0 && slices.ContainsFunc(e.Servers, func(s catalog.ServerLogin) bool { return s.URL == "" && s.Login != catalog.LoginSignedIn })
}

// signing is the sign-in the list starts: of the looprail, with the
// inputs the run form took.
type signing struct {
	entry  listEntry
	inputs map[string]any
}

// signInListed signs in to the servers of the looprail s names that have
// no grant, then to its harnesses that need a sign-in, on a screen of its
// own, and says what came of it.
func signInListed(ctx context.Context, env environ, project string, s signing, in, out *os.File) string {
	f, errs := catalog.LoadAll(s.entry.File, project)
	if errs != nil {
		return s.entry.Name + " no longer loads: r reads it again"
	}
	servers, unknown, err := listServers(f, s.inputs, env)
	if err != nil {
		return "Not signed in: " + err.Error()
	}
	after := ""
	if len(unknown) > 0 {
		after = " " + strings.Join(unknown, ", ") + " take their address from what the run gives them, so the run signs in to them."
	}
	hs := fileHarnesses(f)
	if len(servers) == 0 && len(hs) == 0 {
		return "Nothing to sign in to from the list:" + after
	}
	what := "the MCP servers and harnesses"
	switch {
	case len(hs) == 0:
		what = "the MCP servers"
	case len(servers) == 0:
		what = "the harnesses"
	}
	err = tui.SignIn(ctx, "Sign in to "+what+" of "+s.entry.Name, in, out, func(ctx context.Context, ask mcpauth.Asker) error {
		if len(servers) > 0 {
			if _, err := mcpauth.Open(ctx, servers, mcpauth.Options{Store: env.grants(), Ask: ask, File: s.entry.File}); err != nil {
				return err
			}
		}
		if len(hs) == 0 {
			return nil
		}
		return signInNeeded(ctx, harnessauth.New(harnessauth.Options{Store: env.harnessRecords(), Ask: ask, File: s.entry.File, Env: env.vars, Cwd: project}), hs)
	})
	switch {
	case err == nil:
		return "Signed in to " + what + " of " + s.entry.Name + "." + after
	case errors.Is(err, mcpauth.ErrDeclined):
		return "The sign-in to " + what + " of " + s.entry.Name + " was cancelled."
	default:
		return "Not signed in: " + err.Error()
	}
}

// signInNeeded checks each of hs, and signs in to those that need it.
func signInNeeded(ctx context.Context, s *harnessauth.Session, hs []harnessauth.Harness) error {
	var need []harnessauth.Harness
	for _, st := range s.Check(ctx, hs) {
		if st.State == harnessauth.StateNeeded {
			need = append(need, st.Harness)
		}
	}
	if len(need) == 0 {
		return nil
	}
	return s.SignIn(ctx, need, "")
}

// listServers are the servers with auth of f, with inputs, and those of
// the looprails it runs, each with the inputs its run gets: the inputs of
// the same names. unknown names each server whose address comes from
// inputs only the run knows, as those of a looprail run once per for_each
// item.
func listServers(f *spec.File, inputs map[string]any, env environ) (servers []mcpauth.Server, unknown []string, err error) {
	var walk func(f *spec.File, given map[string]any, known bool, under string) error
	walk = func(f *spec.File, given map[string]any, known bool, under string) error {
		all, err := allInputs(f, given)
		if err != nil && under == "" && addressesNeedInputs(f) {
			return err
		}
		known = known && err == nil
		for _, s := range f.AuthServers() {
			if !known && !mcpauth.Static(s) {
				unknown = append(unknown, under+s.Name)
				continue
			}
			srv, err := mcpauth.ResolveServer(s, all, env.lookup)
			if err != nil {
				return err
			}
			servers = append(servers, srv)
		}
		for _, st := range f.Steps {
			if st.Kind != spec.KindLooprail || st.Child == nil {
				continue
			}
			child := map[string]any{}
			for _, in := range st.Child.Static {
				if v, ok := all[in.Name]; ok {
					child[in.Name] = v
				}
			}
			if err := walk(st.Child, child, known && st.ForEach == "", under+st.Name+"/"); err != nil {
				return err
			}
		}
		return nil
	}
	err = walk(f, inputs, true, "")
	return servers, unknown, err
}

// allInputs are f's inputs from given, with each derived input whose
// inputs given holds. Only an input a server's address needs must be
// given, as the sign-in's form asks for no other.
func allInputs(f *spec.File, given map[string]any) (map[string]any, error) {
	values, errs := f.CheckInputs(given)
	need := addressInputs(f)
	for _, e := range errs {
		if !e.Missing || need[e.Field] {
			return nil, e
		}
	}
	known := *f
	known.Derived = slices.DeleteFunc(slices.Clone(f.Derived), func(d spec.Derived) bool {
		return slices.ContainsFunc(inputRefs(d.T), func(name string) bool { _, ok := values[name]; return !ok })
	})
	return known.Derive(values)
}

// addressInputs are the static inputs a server's address needs, of f or of
// a looprail it runs once with the inputs of the same names: those its
// url, headers and client read, and those a derived input they read is
// made of.
func addressInputs(f *spec.File) map[string]bool {
	read := map[string]bool{}
	for _, s := range f.AuthServers() {
		for _, name := range serverInputs(s) {
			read[name] = true
		}
	}
	for _, st := range f.Steps {
		if st.Kind != spec.KindLooprail || st.Child == nil || st.ForEach != "" {
			continue
		}
		for name := range addressInputs(st.Child) {
			read[name] = true
		}
	}
	need := map[string]bool{}
	for _, in := range f.Static {
		need[in.Name] = read[in.Name]
	}
	for _, d := range f.Derived {
		if read[d.Name] {
			for _, name := range inputRefs(d.T) {
				need[name] = true
			}
		}
	}
	return need
}

// serverInputs are the inputs the url, the headers and the client of s
// read.
func serverInputs(s *spec.MCPServer) []string {
	names := inputRefs(s.URLT)
	for _, t := range s.HeadersT {
		names = append(names, inputRefs(t)...)
	}
	if c := s.Auth.Client; c != nil {
		names = append(append(names, inputRefs(c.IDT)...), inputRefs(c.SecretT)...)
	}
	return names
}

// inputRefs are the inputs t reads.
func inputRefs(t tmpl.Template) []string {
	var names []string
	for _, r := range t.Refs() {
		if len(r.Parts) == 2 && r.Parts[0] == "inputs" {
			names = append(names, r.Parts[1])
		}
	}
	return names
}

// addressesNeedInputs says a server with auth of f takes its address from
// the inputs.
func addressesNeedInputs(f *spec.File) bool {
	return slices.ContainsFunc(f.AuthServers(), func(s *spec.MCPServer) bool { return !mcpauth.Static(s) })
}
