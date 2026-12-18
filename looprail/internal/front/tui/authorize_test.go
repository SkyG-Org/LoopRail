package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const (
	authOpenForm   = `{"event":"authorize","id":"authorize-1","file":"triage.toml","redirect":"http://127.0.0.1:33418/callback","servers":[{"name":"tracker","url":"https://mcp.example.com/mcp","issuer":"https://login.example.com","scopes":["issues:read"],"state":"open","link":"https://login.example.com/authorize?state=s1"},{"name":"notes","url":"https://notes.example.com/mcp","state":"pending"}]}`
	authFailedForm = `{"event":"authorize","id":"authorize-1","file":"triage.toml","redirect":"http://127.0.0.1:33418/callback","servers":[{"name":"tracker","url":"https://mcp.example.com/mcp","state":"failed","error":"the authorization server answered access_denied"},{"name":"notes","url":"https://notes.example.com/mcp","state":"pending"}]}`
)

func TestTheSignInTakesTheScreenWithItsTwoSteps(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`, authOpenForm)
	d.after(time.Second)
	screen := d.screen()
	for _, want := range []string{"Sign in to the MCP servers of triage.toml", "tracker", "signing in", "notes", "next",
		"1  Open this link in a browser and sign in", "https://login.example.com/authorize?state=s1", "2  Come back here",
		"Authorization server: https://login.example.com", "Scopes: issues:read",
		"1  Open the link in this machine's browser", "2  Copy the link", "3  Paste the address the browser ended on", "4  Cancel the run"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen shows no %q:\n%s", want, screen)
		}
	}
	d.feed(authFailedForm)
	screen = d.screen()
	for _, want := range []string{"The sign-in failed: the authorization server answered access_denied", "1  Try again, with a new link", "2  Cancel the run"} {
		if !strings.Contains(screen, want) {
			t.Errorf("after a failure the screen shows no %q:\n%s", want, screen)
		}
	}
	d.feed(`{"event":"closed","id":"authorize-1"}`)
	if len(d.run.Requests) != 0 || strings.Contains(d.screen(), "Sign in to the MCP servers") {
		t.Errorf("the closed form still shows:\n%s", d.screen())
	}
}

func TestTheSignInIsAnsweredFromTheScreen(t *testing.T) {
	replies, _ := answering(t, []string{`{"event":"run","state":"starting"}`, authFailedForm}, 1, press("1"))
	if len(replies) != 1 || replies[0]["authorize"].(map[string]any)["action"] != "retry" || replies[0]["authorize"].(map[string]any)["form"] != "authorize-1" {
		t.Errorf("replies %v, want retry", replies)
	}
	replies, _ = answering(t, []string{`{"event":"run","state":"starting"}`, authOpenForm}, 1, press("4"))
	if len(replies) != 1 || replies[0]["authorize"].(map[string]any)["action"] != "cancel" {
		t.Errorf("replies %v, want cancel", replies)
	}
}

// The sign-in looprail list starts draws the form as the run's screen
// does, its cancel choice saying Cancel, hands the choices to the form
// that waits, and a pasted address only to the form's redirect address.
func TestTheSignInScreenOfNoRunDrawsTheRunsForm(t *testing.T) {
	var form events.Authorize
	if err := json.Unmarshal([]byte(authOpenForm), &form); err != nil {
		t.Fatal(err)
	}
	m := &signIn{title: "Sign in to the MCP servers of tracker", pane: newRequestsPane()}
	m.pane.cancel = "Cancel"
	answers := make(chan events.AuthorizeChoice, 1)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(signInForm{form: form, answers: answers})
	screen := m.View()
	for _, want := range []string{"Sign in to the MCP servers of tracker", "1  Open this link in a browser and sign in", "2  Come back here",
		"3  Paste the address the browser ended on", "4  Cancel"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen shows no %q:\n%s", want, screen)
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	if screen := m.View(); !strings.Contains(screen, "It starts with http://127.0.0.1:33418/callback") || !strings.Contains(screen, "· 0 of 2 done") {
		t.Errorf("the paste field says not where the address starts, or the title not how many are done:\n%s", screen)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if m.left {
		t.Error("q in the paste field left the screen")
	}
	for _, r := range "http://127.0.0.1:9/callback?code=c&state=s1" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("the paste did nothing")
	}
	m.Update(cmd())
	if said := m.pane.said[form.ID]; !strings.Contains(said, "not the one the browser ended on") {
		t.Errorf("a paste to another address: %q", said)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("4")})
	select {
	case c := <-answers:
		if c.Form != form.ID || c.Action != events.AuthorizeCancel {
			t.Errorf("the choice %+v", c)
		}
	default:
		t.Error("cancel answered nothing")
	}
}

// Esc, q or ctrl+c leave the list's sign-in screen at once while a server
// does not answer, cancel the sign-in and count it as cancelled.
func TestTheSignInScreenIsLeftWhileAServerDoesNotAnswer(t *testing.T) {
	for _, key := range []string{"\x1b", "q", "\x03"} {
		in, typed := io.Pipe()
		t.Cleanup(func() { typed.Close() })
		out := &syncBuffer{}
		done := make(chan error, 1)
		go func() {
			done <- SignIn(t.Context(), "Sign in to the MCP servers of tracker", in, out, func(ctx context.Context, _ mcpauth.Asker) error {
				<-ctx.Done()
				return ctx.Err()
			})
		}()
		waitfor.WaitFor(t, "the screen that looks for the servers", func() bool { return out.shows("Looking for the servers") })
		if _, err := typed.Write([]byte(key)); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if !errors.Is(err, mcpauth.ErrDeclined) {
				t.Errorf("%q: the sign-in gave %v, want it cancelled", key, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%q did not leave the screen", key)
		}
	}
}

const (
	harnessChoose = `{"event":"authorize","id":"authorize-harness-1","file":"triage.toml","servers":[],"redirect":"","intake":"http://127.0.0.1:9/i","harnesses":[{"name":"pi","command":["pi","--mode","acp"],"agents":["coder"],"state":"choose","skippable":true,"hint":"run pi /login","methods":[{"id":"browser","name":"Browser","description":"Signs in in a browser.","type":"agent"},{"id":"login","name":"Terminal login","type":"terminal","args":["/login"]}]},{"name":"grok","command":["grok"],"state":"pending"}]}`
	harnessOpen   = `{"event":"authorize","id":"authorize-harness-1","file":"triage.toml","servers":[],"redirect":"","intake":"http://127.0.0.1:9/i","harnesses":[{"name":"pi","command":["pi","--mode","acp"],"agents":["coder"],"state":"open","method":"login","link":"https://login.example.com/device","terminal":["Open https://login.example.com/device","Code: ***"],"skippable":true,"hint":"run pi /login","methods":[{"id":"browser","name":"Browser","type":"agent"},{"id":"login","name":"Terminal login","type":"terminal","args":["/login"]}]},{"name":"grok","command":["grok"],"state":"pending"}]}`
)

// A form of harnesses shows the methods to pick from, then the link and
// the terminal's last lines of the one picked, with the choices its state
// allows.
func TestTheHarnessSignInShowsItsMethodsThenItsTerminal(t *testing.T) {
	d := drive(t, 140, `{"event":"run","state":"starting"}`, harnessChoose)
	d.after(time.Second)
	screen := d.screen()
	for _, want := range []string{"Sign in to the agent harnesses of triage.toml · 0 of 2 done", "choose a method", "pi --mode acp", "Agents: coder",
		"· Browser: Signs in in a browser.", "1  Sign in with Browser", "2  Sign in with Terminal login", "3  Skip pi: its agents run on another llm row",
		"4  Start the sign-in again", "5  Cancel the run", "Outside looprail: run pi /login"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen shows no %q:\n%s", want, screen)
		}
	}
	d.feed(harnessOpen)
	screen = d.screen()
	for _, want := range []string{"Method: Terminal login", "1  Open this link in a browser and sign in", "https://login.example.com/device",
		"│ Code: ***", "1  Open the link in this machine's browser", "2  Copy the link", "3  Type into the sign-in", "4  Sign in full screen in this terminal",
		"5  Skip pi", "6  Start the sign-in again", "7  Cancel the run"} {
		if !strings.Contains(screen, want) {
			t.Errorf("once open the screen shows no %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "Paste the address") {
		t.Errorf("a sign-in with no redirect offers a paste:\n%s", screen)
	}
}

// A method, a typed line and skip each answer the form, the typed line in a
// field that shows stars and is empty once it is sent.
func TestTheHarnessSignInIsAnsweredFromTheScreen(t *testing.T) {
	start := `{"event":"run","state":"starting"}`
	replies, _ := answering(t, []string{start, harnessChoose}, 1, press("2"))
	if a := replies[0]["authorize"].(map[string]any); a["action"] != "method" || a["method"] != "login" || a["form"] != "authorize-harness-1" {
		t.Errorf("the method reply %v", a)
	}

	// A typed line goes to the form's intake, and never into the replies,
	// which take the skip after it.
	typed := make(chan events.AuthorizeChoice, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c events.AuthorizeChoice
		json.NewDecoder(r.Body).Decode(&c)
		typed <- c
	}))
	t.Cleanup(srv.Close)
	open := strings.Replace(harnessOpen, "http://127.0.0.1:9/i", srv.URL+"/i", 1)
	replies, _ = answering(t, []string{start, open}, 1, press("3"), typing("hunter2"), press("enter"), press("5"))
	if len(replies) != 1 || replies[0]["authorize"].(map[string]any)["action"] != "skip" {
		t.Errorf("the replies %v, want the skip alone", replies)
	}
	select {
	case c := <-typed:
		if c.Action != events.AuthorizeInput || c.Text != "hunter2" || c.Form != "authorize-harness-1" {
			t.Errorf("the intake got %+v", c)
		}
	case <-time.After(5 * time.Second):
		t.Error("the intake got no input")
	}

	d := drive(t, 140, start, harnessOpen)
	d.after(time.Second)
	d.press("3", "h", "u", "n", "t", "e", "r", "2")
	if screen := d.screen(); strings.Contains(screen, "hunter2") || !strings.Contains(screen, "*******") {
		t.Errorf("the typed line shows in plain, or not as stars:\n%s", screen)
	}
	l := d.requests().authList(d.run.Requests[0])
	move, _ := l.key(press("enter"))
	if move.text != "hunter2" || l.input.Value() != "" || l.typing {
		t.Errorf("Enter gave %q and left %q in the field", move.text, l.input.Value())
	}
}

// The full-screen sign-in runs the first word of the harness's command,
// then the arguments of its terminal method, and only for a terminal
// method that runs or failed.
func TestTheFullScreenSignInRunsTheTerminalMethod(t *testing.T) {
	var form events.Authorize
	if err := json.Unmarshal([]byte(harnessOpen), &form); err != nil {
		t.Fatal(err)
	}
	h := form.Harnesses[0]
	if got := fullScreenArgv(h); !slices.Equal(got, []string{"pi", "/login"}) {
		t.Errorf("the argv %q", got)
	}
	h.Method = "browser"
	if got := fullScreenArgv(h); got != nil {
		t.Errorf("an agent method runs %q", got)
	}
	h.Method, h.State = "login", events.AuthorizePending
	if got := fullScreenArgv(h); got != nil {
		t.Errorf("a pending harness runs %q", got)
	}

	// Back from the full screen, the form is answered with retry.
	var ran []string
	full := fullScreen
	fullScreen = func(c *exec.Cmd, done tea.ExecCallback) tea.Cmd {
		ran = c.Args
		return func() tea.Msg { return done(nil) }
	}
	t.Cleanup(func() { fullScreen = full })
	replies, _ := answering(t, []string{`{"event":"run","state":"starting"}`, harnessOpen}, 1, press("4"))
	if !slices.Equal(ran, []string{"pi", "/login"}) || replies[0]["authorize"].(map[string]any)["action"] != "retry" {
		t.Errorf("the full screen ran %q and answered %v", ran, replies)
	}
}

// The sign-in screen of no run hands a line typed into a harness's sign-in
// to the form's intake, never to the form's answers.
func TestTheSignInScreenOfNoRunTypesIntoTheIntake(t *testing.T) {
	got := make(chan events.AuthorizeChoice, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var c events.AuthorizeChoice
		json.NewDecoder(r.Body).Decode(&c)
		got <- c
	}))
	t.Cleanup(srv.Close)
	var form events.Authorize
	if err := json.Unmarshal([]byte(harnessOpen), &form); err != nil {
		t.Fatal(err)
	}
	form.Intake = srv.URL + "/i"
	m := &signIn{title: "Sign in to pi", pane: newRequestsPane()}
	answers := make(chan events.AuthorizeChoice, 1)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.Update(signInForm{form: form, answers: answers})
	if screen := m.View(); !strings.Contains(screen, "· 0 of 2 done") {
		t.Errorf("the title says not how many harnesses are done:\n%s", screen)
	}
	m.Update(press("3"))
	m.Update(press("q"))
	if m.left {
		t.Fatal("q in the field left the screen")
	}
	_, cmd := m.Update(press("enter"))
	if cmd == nil {
		t.Fatal("the input did nothing")
	}
	m.Update(cmd())
	select {
	case c := <-got:
		if c.Form != form.ID || c.Action != events.AuthorizeInput || c.Text != "q" {
			t.Errorf("the intake got %+v", c)
		}
	default:
		t.Error("the intake got nothing")
	}
	select {
	case c := <-answers:
		t.Errorf("the input went to the form's answers: %+v", c)
	default:
	}
	if noted := m.pane.noted[form.ID]; noted != "Looprail typed it into the sign-in." {
		t.Errorf("the screen notes %q", noted)
	}
}
