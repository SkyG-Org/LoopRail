package harness

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
)

// A harness that is not signed in fails session/new, or the prompt, with an
// AuthRequiredError; only a start to sign in is offered its terminal
// methods, with their arguments; and a sign-in then a logout change what
// session/new says.
func TestAHarnessThatIsNotSignedIn(t *testing.T) {
	// The fake agent's browser sign-in opens $BROWSER, and the machine's
	// can wait for a person: a browser that is not there leaves the fake
	// to print the link and go on.
	t.Setenv("BROWSER", filepath.Join(t.TempDir(), "no-browser"))
	ctx := context.Background()
	authFile := filepath.Join(t.TempDir(), "signed-in")
	methods := "-auth-methods=" + acptest.AuthBrowser + "," + acptest.AuthTerminal
	_, err := Start(ctx, Spec{Command: acptest.Command(t, "TestFakeAgent", "-auth-required", "-auth-file", authFile, methods)})
	var serr *StartError
	if !errors.As(err, &serr) || serr.Stage != "session/new" || !IsAuthRequired(err) {
		t.Fatalf("start: %v", err)
	}

	s, err := Start(ctx, Spec{Command: acptest.Command(t, "TestFakeAgent", "-auth-on-prompt", "-auth-file", authFile, methods)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.AuthMethods) != 1 || s.AuthMethods[0].Type != AuthAgent || !s.CanLogout {
		t.Errorf("a step's start was offered %+v, logout %v", s.AuthMethods, s.CanLogout)
	}
	if _, err := s.Prompt(ctx, "hi"); !IsAuthRequired(err) {
		t.Errorf("prompt: %v", err)
	}

	a, err := Start(ctx, Spec{Command: acptest.Command(t, "TestFakeAgent", "-auth-required", "-auth-file", authFile, methods), AuthOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if len(a.AuthMethods) != 2 || a.AuthMethods[1].Type != AuthTerminal || len(a.AuthMethods[1].Args) == 0 {
		t.Fatalf("a start to sign in was offered %+v", a.AuthMethods)
	}
	if err := a.CheckSession(ctx); !IsAuthRequired(err) {
		t.Errorf("check before: %v", err)
	}
	if err := acptest.Approve(authFile); err != nil {
		t.Fatal(err)
	}
	if err := a.Authenticate(ctx, acptest.AuthDevice); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckSession(ctx); err != nil {
		t.Errorf("check after: %v", err)
	}
	if err := a.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.CheckSession(ctx); !IsAuthRequired(err) {
		t.Errorf("check after logout: %v", err)
	}
}
