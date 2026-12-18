package harnessauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

// fakeAsk is a person at the form: the test reads each form it shows and
// answers it.
type fakeAsk struct {
	forms   chan events.Authorize
	answers chan events.AuthorizeChoice
	closed  chan string
}

func newAsk() *fakeAsk {
	return &fakeAsk{forms: make(chan events.Authorize, 1000), answers: make(chan events.AuthorizeChoice, 1), closed: make(chan string, 10)}
}

func (a *fakeAsk) Authorize(ctx context.Context, f events.Authorize) (events.AuthorizeChoice, error) {
	select {
	case a.forms <- f:
	default:
	}
	select {
	case c := <-a.answers:
		return c, nil
	case <-ctx.Done():
		return events.AuthorizeChoice{}, ctx.Err()
	}
}

func (a *fakeAsk) Authorized(id string) { a.closed <- id }

// until reads the forms shown until one's acting harness is as want says.
func (a *fakeAsk) until(t *testing.T, what string, want func(events.Authorize, events.AuthorizeHarness) bool) events.Authorize {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case f := <-a.forms:
			if h, i := f.ActingHarness(); i >= 0 && want(f, h) {
				return f
			}
		case <-deadline:
			t.Fatalf("no form with %s", what)
		}
	}
}

// Each kind of method a harness advertises signs in through the form: a
// browser link that comes back to the harness by a paste, a device code
// the person approves elsewhere, a terminal login that asks for a code,
// and a choice between methods. The harness takes a session after, its
// record says so and holds no secret, and no form shows what was typed.
func TestSignInThroughTheForm(t *testing.T) {
	for _, c := range []struct {
		name, methods string
		person        func(t *testing.T, a *fakeAsk, authFile string)
	}{
		{"browser", acptest.AuthBrowser, func(t *testing.T, a *fakeAsk, _ string) {
			f := a.until(t, "a link back here", func(_ events.Authorize, h events.AuthorizeHarness) bool { return h.Redirect != "" })
			h, _ := f.ActingHarness()
			link, _ := url.Parse(h.Link)
			if got := link.Query().Get("redirect_uri"); got != h.Redirect || !strings.HasPrefix(h.Redirect, "http://127.0.0.1:") {
				t.Errorf("redirect %q of %q", h.Redirect, h.Link)
			}
			if err := Deliver(context.Background(), f.Intake, events.AuthorizeChoice{Form: f.ID, Action: events.AuthorizePaste, URL: "http://elsewhere/?code=c"}); err == nil {
				t.Error("a paste of another address was taken")
			}
			if err := Deliver(context.Background(), f.Intake, events.AuthorizeChoice{Form: f.ID, Action: events.AuthorizePaste, URL: h.Redirect + "?code=c&state=s1"}); err != nil {
				t.Error(err)
			}
		}},
		{"device", acptest.AuthDevice, func(t *testing.T, a *fakeAsk, authFile string) {
			a.until(t, "the device link", func(_ events.Authorize, h events.AuthorizeHarness) bool {
				return h.Link == acptest.DeviceLink && h.Redirect == ""
			})
			if err := acptest.Approve(authFile); err != nil {
				t.Error(err)
			}
		}},
		{"terminal", acptest.AuthTerminal, func(t *testing.T, a *fakeAsk, _ string) {
			f := a.until(t, "the terminal's prompt", func(_ events.Authorize, h events.AuthorizeHarness) bool {
				return slices.Contains(h.Terminal, strings.TrimSpace(acptest.TerminalPrompt)) || slices.Contains(h.Terminal, acptest.TerminalPrompt)
			})
			if err := Deliver(context.Background(), f.Intake, events.AuthorizeChoice{Form: f.ID, Action: events.AuthorizeInput, Text: "CODE-SECRET-9"}); err != nil {
				t.Error(err)
			}
		}},
		{"choice", acptest.AuthNoop + "," + acptest.AuthDevice, func(t *testing.T, a *fakeAsk, authFile string) {
			f := a.until(t, "a choice", func(_ events.Authorize, h events.AuthorizeHarness) bool {
				return h.State == events.AuthorizeChoose && len(h.Methods) == 2
			})
			a.answers <- events.AuthorizeChoice{Form: f.ID, Action: events.AuthorizeMethodPick, Method: acptest.AuthDevice}
			a.until(t, "the device link", func(_ events.Authorize, h events.AuthorizeHarness) bool { return h.Link == acptest.DeviceLink })
			acptest.Approve(authFile)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			authFile := filepath.Join(dir, "signed-in")
			argv := acptest.Command(t, "TestFakeAgent", "-auth-required", "-auth-file", authFile, "-auth-methods", c.methods)
			h := Harness{Name: "fake", Command: argv, Agents: []string{"coder"}}
			store := Store{Dir: filepath.Join(dir, "auth", DirName)}
			ask := newAsk()
			s := New(Options{Store: store, Ask: ask, File: "f.toml", Cwd: dir})
			if st := s.Check(context.Background(), []Harness{h}); st[0].State != StateNeeded {
				t.Fatalf("checked %+v", st[0])
			}
			done := make(chan error, 1)
			go func() { done <- s.SignIn(context.Background(), []Harness{h}, "") }()
			c.person(t, ask, authFile)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(30 * time.Second):
				t.Fatal("the sign-in did not end")
			}
			rec, err := store.Load(h.Key())
			if err != nil || rec == nil || rec.State != StateSignedIn || rec.SignedIn.IsZero() || rec.Method == "" {
				t.Fatalf("record %+v, %v", rec, err)
			}
			b, _ := os.ReadFile(filepath.Join(store.Dir, h.Key()+".json"))
			if strings.Contains(string(b), "CODE-SECRET") || strings.Contains(string(b), "code=c") {
				t.Errorf("the record holds a secret: %s", b)
			}
			if fi, err := os.Stat(filepath.Join(store.Dir, h.Key()+".json")); err != nil || fi.Mode().Perm() != 0o600 {
				t.Errorf("record mode %v, %v", fi, err)
			}
			for len(ask.forms) > 0 {
				f := <-ask.forms
				for _, h := range f.Harnesses {
					if strings.Contains(strings.Join(h.Terminal, "\n"), "CODE-SECRET") {
						t.Errorf("a form shows the input: %q", h.Terminal)
					}
				}
			}
			again := New(Options{Store: store, Cwd: dir})
			if st := again.Check(context.Background(), []Harness{h}); st[0].State != StateSignedIn {
				t.Errorf("after the sign-in: %+v", st[0])
			}
		})
	}
}

// A method that returns with nothing signed in fails the entry with what
// it said it does and how to sign in outside looprail, and the form stays
// until the person cancels; nobody to ask is a NeedError.
func TestASignInThatTakesNothing(t *testing.T) {
	dir := t.TempDir()
	argv := acptest.Command(t, "TestFakeAgent", "-auth-required", "-auth-file", filepath.Join(dir, "signed-in"), "-auth-methods", acptest.AuthNoop)
	h := Harness{Name: "fake", Command: argv, Agents: []string{"coder"}}
	store := Store{Dir: filepath.Join(dir, "auth", DirName)}
	var need *NeedError
	if err := New(Options{Store: store, Cwd: dir}).SignIn(context.Background(), []Harness{h}, ""); !errors.As(err, &need) || !strings.Contains(err.Error(), "fake (agent coder)") {
		t.Fatalf("unattended: %v", err)
	}
	ask := newAsk()
	s := New(Options{Store: store, Ask: ask, Cwd: dir})
	done := make(chan error, 1)
	go func() { done <- s.SignIn(context.Background(), []Harness{h}, "review") }()
	f := ask.until(t, "the failure", func(_ events.Authorize, h events.AuthorizeHarness) bool { return h.State == events.AuthorizeFailed })
	got, _ := f.ActingHarness()
	if f.Step != "review" || !strings.Contains(got.Error, "Sign in with noop") || !strings.Contains(got.Error, "sign in to ") {
		t.Errorf("form %+v", f)
	}
	ask.answers <- events.AuthorizeChoice{Form: f.ID, Action: events.AuthorizeCancel}
	if err := <-done; !errors.Is(err, ErrDeclined) {
		t.Fatalf("cancelled: %v", err)
	}
	if id := <-ask.closed; id != f.ID {
		t.Errorf("closed %s", id)
	}
}
