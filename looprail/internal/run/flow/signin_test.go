package flow

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth/mcpauthtest"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// signInFront answers every question with stop, and signs in as person.
type signInFront struct {
	stopFront
	*mcpauthtest.Person
}

func signInFile(url, name string, extra string) string {
	return `[metadata]
spec_version = "1.2.6"
name = "` + name + `"
` + extra + `
[mcp-servers.tracker]
url = "` + url + `"
auth = { type = "oauth" }

[[step.find]]
kind = "mcp"
description = "Finds the open issues."
server = "tracker"
tool = "search"
arguments = { query = "open" }
`
}

// freeRedirect is a redirect address on a port no other test uses.
func freeRedirect(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return "http://" + ln.Addr().String() + "/callback"
}

func TestServersAreSignedInToBeforeTheSteps(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	other := mcpauthtest.Start(t, mcpauthtest.Options{})
	dir := t.TempDir()
	authDir, redirect := filepath.Join(dir, "auth"), freeRedirect(t)
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("child.toml", signInFile(srv.URL, "child", ""))
	parent := write("parent.toml", signInFile(srv.URL, "parent", "")+"\n[[step.child]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nneeds = [\"find\"]\nlooprail = \"child.toml\"\n")
	derived := write("derived.toml", signInFile("{{ inputs.base }}/mcp", "derived", "\n[inputs.static]\nhost = { description = \"The host.\", schema = { type = \"string\" } }\n\n[inputs.derived]\nbase = \"{{ inputs.host }}\"\n"))
	missing := write("missing.toml", signInFile("{{ env.LOOPRAIL_TEST_NO_SUCH_VAR }}", "missing", ""))
	run := func(path string, static map[string]any, person *mcpauthtest.Person, unattended bool) (int, string, error) {
		t.Helper()
		f, err := spec.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.LoadRuns(dir); err != nil {
			t.Fatal(err)
		}
		runDir := filepath.Join(t.TempDir(), "run")
		var out bytes.Buffer
		code, err := Run(context.Background(), Config{File: f, Static: static, Dir: runDir, Mode: Fresh, Front: signInFront{Person: person}, Output: &out,
			Unattended: unattended, AuthDir: authDir, redirect: redirect})
		return code, runDir, err
	}

	unattended, _, err := run(parent, map[string]any{}, &mcpauthtest.Person{}, true)
	var setupErr *SetupError
	if unattended != 2 || !errors.As(err, &setupErr) || !strings.Contains(err.Error(), "tracker ("+srv.URL+")") || srv.Calls.Load() != 0 {
		t.Fatalf("unattended: %d %v, calls %d", unattended, err, srv.Calls.Load())
	}

	person := &mcpauthtest.Person{}
	code, runDir, err := run(parent, map[string]any{}, person, false)
	if code != 0 || err != nil {
		t.Fatalf("attended: %d %v (%v)", code, err, person.Err())
	}
	if len(person.Ended()) != 1 || srv.SignIns.Load() != 1 || srv.Calls.Load() != 2 {
		t.Errorf("forms %d, sign-ins %d, calls %d", len(person.Ended()), srv.SignIns.Load(), srv.Calls.Load())
	}
	g, _ := mcpauth.Store{Dir: authDir}.Load(mcpauth.Server{URL: srv.URL}.Key())
	if g == nil {
		t.Fatal("no grant kept")
	}
	filepath.Walk(runDir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte(g.Token.Access)) || bytes.Contains(b, []byte(g.Token.Refresh)) {
				t.Errorf("%s holds a token", p)
			}
		}
		return nil
	})

	again := &mcpauthtest.Person{}
	if code, _, err := run(parent, map[string]any{}, again, true); code != 0 || err != nil || srv.SignIns.Load() != 1 {
		t.Errorf("unattended with the grant: %d %v, sign-ins %d", code, err, srv.SignIns.Load())
	}

	for _, s := range []*mcpauthtest.Server{srv, other} {
		person := &mcpauthtest.Person{}
		if code, _, err := run(derived, map[string]any{"host": s.Issuer}, person, false); code != 0 || err != nil {
			t.Fatalf("derived %s: %d %v", s.Issuer, code, err)
		}
	}
	if other.SignIns.Load() != 1 || srv.SignIns.Load() != 1 {
		t.Errorf("derived: sign-ins %d and %d, want one for the new address", srv.SignIns.Load(), other.SignIns.Load())
	}

	if code, _, err := run(missing, map[string]any{}, &mcpauthtest.Person{}, false); code != 2 || err == nil || !strings.Contains(err.Error(), "$LOOPRAIL_TEST_NO_SUCH_VAR") {
		t.Errorf("a missing variable: %d %v", code, err)
	}
}

// TestNoSignInHoldsForALooprailStepsRun checks a run with NoSignIn, as
// run --detach starts, has a looprail step whose looprail needs a sign-in
// fail that step, with nobody asked and nothing sent to the server.
func TestNoSignInHoldsForALooprailStepsRun(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "child.toml"), []byte(signInFile(srv.URL, "child", "")), 0o600); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(dir, "parent.toml")
	text := "[metadata]\nspec_version = \"1.2.6\"\nname = \"parent\"\n\n[[step.child]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n"
	if err := os.WriteFile(parent, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(parent)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	person := &mcpauthtest.Person{}
	var out bytes.Buffer
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(t.TempDir(), "run"), Mode: Fresh,
		Front: signInFront{Person: person}, Output: &out, NoSignIn: true, AuthDir: filepath.Join(dir, "auth"), redirect: freeRedirect(t)})
	if code == 0 || len(person.Forms()) != 0 || srv.Calls.Load() != 0 || srv.Registrations.Load() != 0 {
		t.Errorf("exit %d, %v, forms %d, calls %d, registrations %d", code, err, len(person.Forms()), srv.Calls.Load(), srv.Registrations.Load())
	}
}
