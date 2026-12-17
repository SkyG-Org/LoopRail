package tui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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
