package harness

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
)

// authWait caps how long authenticate may take before the contract takes
// it to wait for the person: a harness that signs in itself blocks until
// the browser comes back.
const authWait = 10 * time.Second

// authContract is what a harness's sign-in does, as looprail's sign-in
// through the authorize form relies on it: the types of the methods it
// advertises to a client that runs terminal sign-ins, whether session/new
// refuses it with ACP's auth_required when it is not signed in, and, for
// its first agent method, whether a browser stand-in first on PATH catches
// the link it opens and whether that link comes back to a loopback
// address. A harness whose first agent method opens nothing leaves link
// unset. docs/contributing/checks.md holds the same table.
type authContract struct {
	methods []string
	// agent is the agent method authenticate is called with, "" for none.
	agent         string
	refusesNew    bool
	link          bool
	loopback      bool
	returnsAtOnce bool
}

var authContracts = map[string]authContract{
	"claude": {methods: []string{AuthTerminal, AuthTerminal}},
	"codex":  {methods: []string{AuthAgent, AuthAgent}, agent: "chat-gpt", refusesNew: true, link: true, loopback: true},
	"grok":   {methods: []string{AuthAgent}, agent: "grok.com", refusesNew: true, link: true},
	"goose":  {methods: []string{AuthAgent}, agent: "goose-provider", returnsAtOnce: true},
	"pi":     {methods: []string{AuthTerminal}, refusesNew: true},
}

// browserStandIn is a folder of commands that stand in for a browser, as
// the sign-in's shim does, and the file each appends its arguments to.
func browserStandIn(t *testing.T) (dir, log string) {
	dir = t.TempDir()
	log = filepath.Join(dir, "links")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\n"
	for _, name := range []string{"xdg-open", "open", "gio", "sensible-browser", "x-www-browser", "www-browser"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir, log
}

var anyLink = regexp.MustCompile(`https?://\S+`)

// TestACPContractAuth starts each built-in harness to sign in, with an
// empty home, and checks what its sign-in does against authContracts. Its
// log is the row of the table in docs/contributing/checks.md.
func TestACPContractAuth(t *testing.T) {
	for _, provider := range Providers() {
		t.Run(provider, func(t *testing.T) {
			want := authContracts[provider]
			command := recipeCommand(t, provider)
			wait := contractWait
			if provider == "pi" {
				wait = piWait
			}
			shim, log := browserStandIn(t)
			env := acptest.IsolatedEnv(t.TempDir())
			env = MergeEnv(env, map[string]string{"PATH": shim + string(os.PathListSeparator) + os.Getenv("PATH"), "BROWSER": filepath.Join(shim, "xdg-open")})
			ctx, cancel := context.WithTimeout(context.Background(), wait)
			defer cancel()
			stderr := &syncBuffer{}
			s, err := Start(ctx, Spec{Command: command, Cwd: t.TempDir(), Env: env, Stderr: stderr, AuthOnly: true})
			if err != nil {
				t.Fatalf("%s did not start to sign in: %v\n%s", provider, err, stderr.String())
			}
			t.Cleanup(func() {
				s.Kill()
				killGroup(t, s.cmd.Process.Pid)
			})
			var types, ids []string
			for _, m := range s.AuthMethods {
				types, ids = append(types, m.Type), append(ids, m.ID)
			}
			refused := IsAuthRequired(s.CheckSession(ctx))
			agent := slices.IndexFunc(s.AuthMethods, func(m AuthMethod) bool { return m.Type == AuthAgent && m.ID == want.agent })
			returned, link := false, ""
			if agent >= 0 {
				actx, acancel := context.WithTimeout(ctx, authWait)
				err := s.Authenticate(actx, s.AuthMethods[agent].ID)
				returned = actx.Err() == nil
				acancel()
				if err != nil && returned {
					t.Logf("authenticate %s: %v", s.AuthMethods[agent].ID, err)
				}
				b, _ := os.ReadFile(log)
				if m := anyLink.FindString(string(b) + "\n" + stderr.String()); m != "" {
					link = m
				}
			}
			loopback := false
			if u, err := url.Parse(link); err == nil {
				r, _ := url.Parse(u.Query().Get("redirect_uri"))
				loopback = r != nil && (r.Hostname() == "127.0.0.1" || r.Hostname() == "localhost")
			}
			t.Logf("%s %s: methods %s (%s), session/new refused %v, authenticate returned at once %v, link caught %v, loopback %v",
				s.Agent, s.Version, strings.Join(ids, ", "), strings.Join(types, ", "), refused, returned, link != "", loopback)
			if !slices.Equal(types, want.methods) {
				t.Errorf("%s advertises methods of types %v, want %v", provider, types, want.methods)
			}
			if refused != want.refusesNew {
				t.Errorf("%s: session/new refused with auth_required %v, want %v", provider, refused, want.refusesNew)
			}
			if want.returnsAtOnce && !returned {
				t.Errorf("%s: authenticate did not return within %v", provider, authWait)
			}
			if want.loopback && !loopback {
				t.Errorf("%s: the link %q comes back to no loopback address", provider, link)
			}
			if want.link && link == "" && !returned {
				t.Errorf("%s: the browser stand-in caught no link", provider)
			}
		})
	}
}
