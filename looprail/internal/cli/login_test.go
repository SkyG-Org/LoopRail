package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// A harness that is not signed in, as claude-agent-acp on a faked PATH:
// doctor says so, with looprail login as its fix and the ways it offers in
// its JSON, and leaves a needed record, which list marks. looprail login,
// by provider and off a terminal, signs it in with the method picked by
// its number, through the device link it prints, and list's mark clears; --status of the looprail, and --logout
// by its command, follow.
func TestLoginSignsInToTheHarnessesDoctorAndListFind(t *testing.T) {
	authFile := filepath.Join(t.TempDir(), "signed-in")
	fakePath(t, "-auth-required", "-auth-file", authFile, "-auth-methods", acptest.AuthDevice+","+acptest.AuthTerminal)
	t.Setenv("LOOPRAIL_RUN_DIR", t.TempDir())
	t.Setenv("COLUMNS", "1000")
	f := newListFixture(t)
	f.add(t, f.project, "brief.md", "Code.")
	f.add(t, f.project, "loop.toml", `[metadata]
spec_version = "1.2.6"
name = "loop"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"

[[step.code]]
kind = "agent"
description = "Codes."
agent = { name = "coder" }
brief = "brief.md"
`)
	records := processEnviron().harnessRecords()
	key := harnessauth.Key([]string{"claude-agent-acp"})

	code, r := doctorJSON(t)
	checkShape(t, r)
	claude := r["harnesses"].([]any)[0].(map[string]any)
	if code != 1 || claude["ok"] != false || fmt.Sprint(claude["auth_methods"]) != "[map[description:Sign in with device id:device name:device type:agent] map[description:Sign in with terminal id:terminal name:terminal type:terminal]]" {
		t.Errorf("doctor --json: exit %d, %v", code, claude)
	}
	if rec, err := records.Load(key); err != nil || rec == nil || rec.State != harnessauth.StateNeeded {
		t.Errorf("doctor's record %+v, %v", rec, err)
	}
	var out bytes.Buffer
	if code := Run(context.Background(), []string{"doctor"}, nil, &out, io.Discard); code != 1 || !hasCheck(out.String(), "FAIL", "claude-agent-acp", "not signed in\n") || !strings.Contains(out.String(), "-> looprail login claude ") {
		t.Errorf("doctor: exit %d\n%s", code, out.String())
	}

	listed := func(want string) {
		t.Helper()
		l := f.listJSON(t).Looprails[0]
		if len(l.Harnesses) != 1 || l.Harnesses[0].Name != "claude" || l.Harnesses[0].Login != want || l.Harnesses[0].Agents[0] != "coder" {
			t.Errorf("list --json: %+v", l)
		}
		mark := map[string]string{catalog.LoginNeeded: catalog.LoginNeeded}[want]
		if l.Login != mark {
			t.Errorf("list --json: login %q, want %q", l.Login, mark)
		}
		_, text, _ := runCLI(t, "list", "--project", f.project)
		if strings.Contains(text, "needs login") != (mark != "") {
			t.Errorf("list, with the harness %s:\n%s", want, text)
		}
	}
	listed(catalog.LoginNeeded)

	if code, out, errOut := runCLI(t, "login", "--status", "claude"); code != 1 || !strings.Contains(out, "needs login") || !strings.Contains(out, "claude auth login") {
		t.Errorf("login --status: exit %d\n%s\n%s", code, out, errOut)
	}

	stdin, in := io.Pipe()
	defer in.Close()
	var said lockedBuffer
	done := make(chan int, 1)
	go func() { done <- Run(context.Background(), []string{"login", "claude"}, stdin, &said, &said) }()
	if !waitfor.Until(func() bool { return strings.Contains(said.String(), "2. terminal (terminal)") }) {
		t.Fatalf("no methods to pick from:\n%s", said.String())
	}
	io.WriteString(in, "1\n")
	if !waitfor.Until(func() bool { return strings.Contains(said.String(), "open "+acptest.DeviceLink) }) {
		t.Fatalf("no device link:\n%s", said.String())
	}
	if err := acptest.Approve(authFile); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 0 || !hasCheck(said.String(), "ok", "claude", "signed in (since ") {
		t.Fatalf("login: exit %d\n%s", code, said.String())
	}
	listed(catalog.LoginSignedIn)

	if code, out, errOut := runCLI(t, "login", "--status", "--project", f.project, "loop"); code != 0 || !hasCheck(out, "ok", "claude (agent coder)", "signed in (since ") {
		t.Errorf("login --status loop: exit %d\n%s\n%s", code, out, errOut)
	}
	if code, out, errOut := runCLI(t, "login", "--logout", "--", "claude-agent-acp"); code != 0 || !strings.Contains(out, "signed out") {
		t.Errorf("login --logout: exit %d\n%s\n%s", code, out, errOut)
	}
	if rec, _ := records.Load(key); rec != nil {
		t.Errorf("the record outlived the logout: %+v", rec)
	}
	if _, err := os.Stat(authFile); err == nil {
		t.Error("the harness is still signed in")
	}
	noLogout := acptest.Command(t, "TestFakeAgent")
	if code, out, errOut := runCLI(t, append([]string{"login", "--logout", "--"}, noLogout...)...); code != 0 || !strings.Contains(out, "offers no logout") {
		t.Errorf("login --logout of a harness with none: exit %d\n%s\n%s", code, out, errOut)
	}
	if code, _, errOut := runCLI(t, "login", "claude", "codex"); code != 2 || !strings.Contains(errOut, "one looprail or provider") {
		t.Errorf("two harnesses: exit %d: %s", code, errOut)
	}
}

// A harness that takes a session signed in or not, as claude-agent-acp
// does, is not called signed in by doctor or login --status, and looprail
// login signs in to it through its terminal method all the same. The
// login runs the fake's own command: the PATH's stand-in drops the
// arguments its terminal method runs it with.
func TestLoginSignsInToAHarnessThatTellsOnlyAtAPrompt(t *testing.T) {
	authFile := filepath.Join(t.TempDir(), "signed-in")
	flags := []string{"-auth-on-prompt", "-auth-file", authFile, "-auth-methods", acptest.AuthTerminal}
	fakePath(t, flags...)
	t.Setenv("LOOPRAIL_RUN_DIR", t.TempDir())
	t.Setenv("COLUMNS", "1000")
	records := processEnviron().harnessRecords()

	Run(context.Background(), []string{"doctor"}, nil, io.Discard, io.Discard)
	if rec, err := records.Load(harnessauth.Key([]string{"claude-agent-acp"})); err != nil || rec == nil || rec.State != harnessauth.StateUnconfirmed {
		t.Errorf("doctor's record %+v, %v", rec, err)
	}
	if code, out, errOut := runCLI(t, "login", "--status", "claude"); code != 1 || !hasCheck(out, "FAIL", "claude", "unconfirmed") {
		t.Errorf("login --status: exit %d\n%s\n%s", code, out, errOut)
	}

	argv := acptest.Command(t, "TestFakeAgent", flags...)
	name := filepath.Base(argv[0])
	stdin, in := io.Pipe()
	defer in.Close()
	var said lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- Run(context.Background(), append([]string{"login", "--"}, argv...), stdin, &said, &said)
	}()
	if !waitfor.Until(func() bool { return strings.Contains(said.String(), "Signing in to the fake harness.") }) {
		t.Fatalf("no terminal sign-in:\n%s", said.String())
	}
	io.WriteString(in, "CODE-1\n")
	if code := <-done; code != 0 || !hasCheck(said.String(), "ok", name, "signed in (since ") {
		t.Fatalf("login: exit %d\n%s", code, said.String())
	}
	if code, out, errOut := runCLI(t, append([]string{"login", "--status", "--"}, argv...)...); code != 0 || !hasCheck(out, "ok", name, "signed in (since ") {
		t.Errorf("login --status after: exit %d\n%s\n%s", code, out, errOut)
	}
}

// Off a terminal, each line answers the harness the form acts on: a number
// picks a method only while one is to be picked, and is typed into a
// terminal sign-in otherwise, an address is pasted, and a word the form
// does not take now is refused.
func TestLoginLineAnswers(t *testing.T) {
	methods := []events.AuthorizeMethod{{ID: "device", Name: "device", Type: events.MethodAgent}, {ID: "terminal", Name: "terminal", Type: events.MethodTerminal}}
	form := func(h events.AuthorizeHarness) events.Authorize {
		h.Name, h.Methods = "claude", methods
		return events.Authorize{ID: "f1", Harnesses: []events.AuthorizeHarness{h}}
	}
	choose := form(events.AuthorizeHarness{State: events.AuthorizeChoose})
	typing := form(events.AuthorizeHarness{State: events.AuthorizeOpen, Method: "terminal"})
	pasting := form(events.AuthorizeHarness{State: events.AuthorizeOpen, Method: "device", Link: "https://x/a", Redirect: "http://127.0.0.1:1/cb", Skippable: true})
	for _, c := range []struct {
		name string
		f    events.Authorize
		line string
		want events.AuthorizeChoice
		err  string
	}{
		{"a method", choose, "2", events.AuthorizeChoice{Form: "f1", Action: events.AuthorizeMethodPick, Method: "terminal"}, ""},
		{"no such method", choose, "3", events.AuthorizeChoice{}, "from 1 to 2"},
		{"a code of digits", typing, "123456", events.AuthorizeChoice{Form: "f1", Action: events.AuthorizeInput, Text: "123456"}, ""},
		{"a paste", pasting, " http://127.0.0.1:1/cb?code=c ", events.AuthorizeChoice{Form: "f1", Action: events.AuthorizePaste, URL: "http://127.0.0.1:1/cb?code=c"}, ""},
		{"skip", pasting, "skip", events.AuthorizeChoice{Form: "f1", Action: events.AuthorizeSkip}, ""},
		{"no skip", choose, "skip", events.AuthorizeChoice{}, "not now"},
		{"no text to type", choose, "hello", events.AuthorizeChoice{}, "not now"},
		{"cancel", typing, "cancel", events.AuthorizeChoice{Form: "f1", Action: events.AuthorizeCancel}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := lineChoice(c.f, c.line)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Errorf("got %+v, %v; want an error with %q", got, err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("got %+v, %v; want %+v", got, err, c.want)
			}
		})
	}

	var out bytes.Buffer
	a := &lineAsker{out: &ui.Out{W: &out}}
	a.show(choose)
	a.show(form(events.AuthorizeHarness{State: events.AuthorizeOpen, Method: "terminal", Terminal: []string{"Signing in.", "Paste the code: "}}))
	a.show(form(events.AuthorizeHarness{State: events.AuthorizeOpen, Method: "terminal", Terminal: []string{"Paste the code: ", "Signed in."}}))
	want := "claude: pick a way to sign in\n  1. device (agent)\n  2. terminal (terminal)\n  type a method's number, 1 to 2, retry or cancel\n" +
		"claude: signing in with terminal\n  | Signing in.\n  | Paste the code: \n  type the text the sign-in asks for, retry or cancel\n  | Signed in.\n"
	if out.String() != want {
		t.Errorf("the lines:\n%s\nwant\n%s", out.String(), want)
	}
}
