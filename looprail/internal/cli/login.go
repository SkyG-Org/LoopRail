package cli

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

func init() {
	register(&node{
		name: "login", group: "Setup", position: 15, usage: "[looprail | provider] [-- command...]",
		summary: "Sign in to the agent harnesses of a looprail or a provider",
		example: "looprail login claude",
		details: []string{
			"A looprail, by name or path: the harnesses its agents, its operator's and its looprails' run on. A provider, as claude or codex: its harness. After --, that command. None: each provider's on PATH.",
			"Checks each harness, then signs in to each that needs it, the way it offers over ACP, runs no step, and says where each stands. Each harness keeps its own tokens: looprail keeps only what it found.",
			"--status checks each harness and says where it stands, and signs in to none. --logout signs out through ACP's logout where offered, forgets what looprail found, and says when it is not offered.",
			"At a terminal the sign-in is a form. Off one it prints each change as lines, and reads an answer a line: a method's number, skip, retry, cancel, an http(s) address to paste, or text to type.",
			"A pasted address and typed text go only to the sign-in, never to the output or a log. looprail list marks a looprail needs login while what looprail found says a harness of it needs one.",
		},
		arguments: []argument{
			{name: "looprail | provider", complete: completeLooprail, about: "A looprail's name or path, as run takes it, or a provider: claude, codex, grok, goose or pi. A provider's name is the provider. Each provider's harness on PATH when left out."},
			{name: "command", variadic: true, complete: completeNone, about: "After --, the command that starts the harness, as a [harnesses] row or an llm row's command gives it."},
		},
		values:    map[string]value{"project": {complete: completeFolder}},
		conflicts: [][]string{{"status", "logout"}},
		exits: []exitCode{
			{0, "Every harness is signed in, or was skipped; with --logout, each was signed out or forgotten."},
			{1, "A harness is not signed in, could not be checked, or its sign-in failed or was cancelled; with --logout, a harness could not be signed out."},
			{2, "The invocation was wrong, or the looprail was not found or does not load."},
		},
		flags: loginFlags,
		run:   loginCmd,
	})
}

// loginOptions are the flags of login.
type loginOptions struct {
	status, logout bool
	project        string
}

func loginFlags(fs *flag.FlagSet) any {
	o := &loginOptions{}
	fs.BoolVar(&o.status, "status", false, "check each harness and say where it stands, with when it was signed in and checked, and sign in to nothing")
	fs.BoolVar(&o.logout, "logout", false, "sign out of each harness through ACP's logout where it offers one, and forget what looprail found of it")
	fs.StringVar(&o.project, "project", ".", "`path` the project, whose looprails a name is looked up in")
	return o
}

// loginCmd signs in to the harnesses login names, or says where they
// stand, or signs out of them.
func loginCmd(c *call) int {
	ctx, env, o, errs := c.ctx, c.env, c.opts.(*loginOptions), c.errs()
	if o.status && o.logout {
		errs.Error("login takes --status or --logout, not both")
		return c.usage()
	}
	pos, command, dashed := splitCommand(c.args, c.pos)
	if len(pos) > 1 || dashed && (len(pos) > 0 || len(command) == 0) {
		errs.Error("login takes one looprail or provider, or a command after --")
		return c.usage()
	}
	project, err := env.abs(o.project)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	hs, file, err := loginHarnesses(env, project, pos, command)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	out := ui.New(c.stdout, env.get)
	if len(hs) == 0 {
		out.Line(noHarnesses(pos, dashed))
		return 0
	}
	records := env.harnessRecords()
	via := &askVia{}
	s := harnessauth.New(harnessauth.Options{Store: records, Ask: via, File: file, Env: env.vars, Cwd: env.wd, Recheck: true})
	if o.logout {
		return logoutHarnesses(ctx, s, hs, out)
	}
	out.Line("Checking " + harnessNames(hs) + ".")
	statuses := s.Check(ctx, hs)
	if o.status {
		return writeLoginStatus(out, statuses, records, s)
	}
	var need []harnessauth.Harness
	for _, st := range statuses {
		if signInTo(st) {
			need = append(need, st.Harness)
		}
	}
	if len(need) > 0 {
		if err := signInWith(ctx, c.stdin, c.stdout, out, via, "Sign in to "+harnessNames(need), func(ctx context.Context) error {
			return s.SignIn(ctx, need, "")
		}); err != nil {
			if errors.Is(err, harnessauth.ErrDeclined) {
				out.Line("The sign-in was cancelled.")
			} else {
				errs.Error(err.Error())
			}
		}
	}
	return writeLoginStatus(out, s.Check(ctx, hs), records, s)
}

// signInTo says login signs in to the harness st is of: one that refused a
// session, or one that took a session that proves no sign-in, as
// claude-agent-acp does, and offers a way to sign in.
func signInTo(st harnessauth.Status) bool {
	return st.State == harnessauth.StateNeeded || st.State == harnessauth.StateUnconfirmed && len(st.Methods) > 0
}

// splitCommand cuts the command after the -- that ends the flags of args
// from pos, the arguments that are no flag, and says whether there was
// one.
func splitCommand(args, pos []string) (before, command []string, dashed bool) {
	for i, a := range args {
		if a != "--" {
			continue
		}
		after := args[i+1:]
		if len(after) <= len(pos) && slices.Equal(pos[len(pos)-len(after):], after) {
			return pos[:len(pos)-len(after)], after, true
		}
	}
	return pos, nil, false
}

// loginHarnesses are the harnesses login names: those of a command, of a
// provider, of a looprail with the file it is, or with nothing named
// those of the providers on PATH.
func loginHarnesses(env environ, project string, pos, command []string) ([]harnessauth.Harness, string, error) {
	switch {
	case len(command) > 0:
		return []harnessauth.Harness{{Name: filepath.Base(command[0]), Command: command}}, "", nil
	case len(pos) == 0:
		var out []harnessauth.Harness
		for _, r := range harness.Recipes() {
			if _, err := exec.LookPath(r.Command[0]); err == nil {
				out = append(out, harnessauth.Harness{Name: r.Provider, Command: r.Command})
			}
		}
		return out, "", nil
	case slices.Contains(harness.Providers(), pos[0]):
		argv, err := harness.ResolveCommand(pos[0], nil, nil)
		return []harnessauth.Harness{{Name: pos[0], Command: argv}}, "", err
	}
	path, err := looprailToSignIn(env, project, pos[0])
	if err != nil {
		return nil, "", err
	}
	f, errs := catalog.LoadAll(path, project)
	if errs != nil {
		return nil, "", fmt.Errorf("%s is not valid:\n%v", path, errs)
	}
	return fileHarnesses(f), path, nil
}

// looprailToSignIn is the file of the looprail arg names: its path, or the
// one file of the project's or the home's looprails with that name.
func looprailToSignIn(env environ, project, arg string) (string, error) {
	if !isName(arg) {
		return env.abs(arg)
	}
	home, err := env.home()
	if err != nil {
		return "", err
	}
	found, err := catalog.Find(arg, project, home)
	switch {
	case err != nil:
		return "", err
	case len(found) == 0:
		return "", fmt.Errorf("%q is no provider (%s), and no looprail of that name is in .agents/looprails of the project or of your home; see looprail list", arg, strings.Join(harness.Providers(), ", "))
	case len(found) > 1:
		return "", fmt.Errorf("%q is the name of %d looprails (%s); pass the file's path", arg, len(found), matchList(found))
	}
	return found[0].File, nil
}

// fileHarnesses are the harnesses of f and of the looprails it runs.
func fileHarnesses(f *spec.File) []harnessauth.Harness {
	var out []harnessauth.Harness
	for _, h := range catalog.Harnesses(f) {
		out = append(out, h.Harness)
	}
	return out
}

func noHarnesses(pos []string, dashed bool) string {
	if len(pos) == 0 && !dashed {
		return "No provider's harness is on PATH: name a looprail, or a command after --."
	}
	return pos[0] + " runs no agent: it has no harness to sign in to."
}

func harnessNames(hs []harnessauth.Harness) string {
	names := make([]string, len(hs))
	for i, h := range hs {
		names[i] = h.Name
	}
	return strings.Join(names, ", ")
}

// signInWith runs signIn with via showing its forms: on a screen of its
// own when stdin and stdout are a terminal, else as lines on out, with
// one answer a line read from stdin.
func signInWith(ctx context.Context, stdin io.Reader, stdout io.Writer, out *ui.Out, via *askVia, title string, signIn func(context.Context) error) error {
	if in, term, ok := terminals(stdin, stdout); ok {
		return tui.SignIn(ctx, title, in, term, func(ctx context.Context, ask mcpauth.Asker) error {
			via.Asker = ask
			return signIn(ctx)
		})
	}
	lines := newLineAsker(stdin, out)
	defer lines.close()
	via.Asker = lines
	return signIn(ctx)
}

// askVia is an Asker that shows the forms through the one it is given
// once the sign-in's screen is up.
type askVia struct{ mcpauth.Asker }

// writeLoginStatus says where each harness stands, from what its check
// found, what the person skipped in s and the record kept, and is the
// exit code: 0 when each is signed in or skipped.
func writeLoginStatus(out *ui.Out, statuses []harnessauth.Status, records harnessauth.Store, s *harnessauth.Session) int {
	code := 0
	var checks []ui.Check
	for _, st := range statuses {
		c := ui.Check{Name: st.Label()}
		rec, _ := records.Load(st.Key())
		switch {
		case s.Skipped(st.Command):
			c.State, c.Detail = ui.Skipped, "skipped: its agents run on their other llm rows"
		case st.State == harnessauth.StateSignedIn:
			c.State, c.Detail = ui.OK, "signed in"+recordTimes(rec)
		case st.State == harnessauth.StateNeeded:
			code = 1
			c.State, c.Detail = ui.Failed, "needs login"+recordTimes(rec)+". Sign in with `"+loginFix(st.Command)+"`, or outside looprail: "+harnessauth.Hint(st.Command)
		case st.State == harnessauth.StateUnconfirmed:
			code = 1
			c.State, c.Detail = ui.Failed, "unconfirmed"+recordTimes(rec)+": it takes a session signed in or not, and says only at a prompt. Sign in with `"+loginFix(st.Command)+"` for looprail to know"
		default:
			code = 1
			c.State, c.Detail = ui.Failed, "unknown"
			if st.Err != nil {
				c.Detail += ": " + st.Err.Error()
			}
		}
		checks = append(checks, c)
	}
	out.Checks(checks...)
	return code
}

// recordTimes is when the record says the harness was signed in and
// last checked.
func recordTimes(rec *harnessauth.Record) string {
	if rec == nil {
		return ""
	}
	var parts []string
	if rec.State == harnessauth.StateSignedIn && !rec.SignedIn.IsZero() {
		parts = append(parts, "since "+rec.SignedIn.Local().Format(time.DateTime))
	}
	if !rec.Checked.IsZero() {
		parts = append(parts, "checked "+rec.Checked.Local().Format(time.DateTime))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

// logoutHarnesses signs out of each harness where it offers ACP's logout,
// and forgets each record, saying what came of it.
func logoutHarnesses(ctx context.Context, s *harnessauth.Session, hs []harnessauth.Harness, out *ui.Out) int {
	code := 0
	var checks []ui.Check
	for _, h := range hs {
		c := ui.Check{Name: h.Label()}
		offered, err := s.Logout(ctx, h)
		switch {
		case err != nil:
			code = 1
			c.State, c.Detail = ui.Failed, "not signed out: "+err.Error()
		case offered:
			c.State, c.Detail = ui.OK, "signed out, and what looprail found of it forgotten"
		default:
			c.State, c.Detail = ui.Skipped, "offers no logout: looprail forgot what it found, and the harness keeps its sign-in until you sign it out yourself"
			if hint := harnessauth.KnownHint(h.Command[0]); hint != "" {
				c.Detail += "; it signs in with `" + hint + "`"
			}
		}
		checks = append(checks, c)
	}
	out.Checks(checks...)
	return code
}

// lineAsker shows the authorize form of a sign-in of harnesses off a
// terminal: each change as plain lines, and one answer a line. A pasted
// address and typed text go to the form's intake, and are never written
// out.
type lineAsker struct {
	out   *ui.Out
	lines chan string
	done  chan struct{}

	form   string
	shown  map[int]events.AuthorizeHarness
	prompt string
}

func newLineAsker(in io.Reader, out *ui.Out) *lineAsker {
	a := &lineAsker{out: out, lines: make(chan string), done: make(chan struct{})}
	go func() {
		defer close(a.lines)
		sc := bufio.NewScanner(in)
		for sc.Scan() {
			select {
			case a.lines <- sc.Text():
			case <-a.done:
				return
			}
		}
	}()
	return a
}

func (a *lineAsker) close() { close(a.done) }

// Authorize shows f's changes, and waits for an answer that ends its
// sign-in: a paste or an input goes to the intake, and the next line is
// read.
func (a *lineAsker) Authorize(ctx context.Context, f events.Authorize) (events.AuthorizeChoice, error) {
	a.show(f)
	for {
		select {
		case <-ctx.Done():
			return events.AuthorizeChoice{}, ctx.Err()
		case line, ok := <-a.lines:
			if !ok {
				return events.AuthorizeChoice{}, errors.New("stdin ended before the sign-in did")
			}
			c, err := lineChoice(f, line)
			if err != nil {
				a.out.Line("  " + err.Error())
				continue
			}
			if c.Action != events.AuthorizePaste && c.Action != events.AuthorizeInput {
				return c, nil
			}
			if err := harnessauth.Deliver(ctx, f.Intake, c); err != nil {
				a.out.Line("  " + err.Error())
			}
		}
	}
}

func (a *lineAsker) Authorized(string) {}

// lineChoice is the answer line gives the acting harness of f: a method's
// number while one is to be picked, skip, retry or cancel, an address to
// paste, or else text to type.
func lineChoice(f events.Authorize, line string) (events.AuthorizeChoice, error) {
	h, _ := f.ActingHarness()
	acts := events.HarnessActions(h)
	word := strings.TrimSpace(line)
	c := events.AuthorizeChoice{Form: f.ID}
	n, numErr := strconv.Atoi(word)
	switch {
	case numErr == nil && slices.Contains(acts, events.AuthorizeMethodPick):
		if n < 1 || n > len(h.Methods) {
			return c, fmt.Errorf("pick a method from 1 to %d", len(h.Methods))
		}
		c.Action, c.Method = events.AuthorizeMethodPick, h.Methods[n-1].ID
	case word == events.AuthorizeSkip, word == events.AuthorizeRetry, word == events.AuthorizeCancel:
		c.Action = word
	case strings.HasPrefix(word, "http://"), strings.HasPrefix(word, "https://"):
		c.Action, c.URL = events.AuthorizePaste, word
	default:
		c.Action, c.Text = events.AuthorizeInput, line
	}
	if !slices.Contains(acts, c.Action) {
		return c, errors.New("not now: " + actionWords(h, acts))
	}
	if r := c.Check(); r != nil {
		return c, errors.New(r.Reason)
	}
	return c, nil
}

// stateWords say where a harness of the form stands.
var stateWords = map[string]string{
	events.AuthorizePending:  "waits its turn",
	events.AuthorizeWaiting:  "waits",
	events.AuthorizeChoose:   "pick a way to sign in",
	events.AuthorizeOpen:     "signing in",
	events.AuthorizeFailed:   "not signed in",
	events.AuthorizeSignedIn: "signed in",
	events.AuthorizeSkipped:  "skipped",
}

// harnessState says where h stands, with the method it signs in with.
func harnessState(h events.AuthorizeHarness) string {
	if h.State != events.AuthorizeOpen {
		return stateWords[h.State]
	}
	for _, m := range h.Methods {
		if m.ID == h.Method {
			return "signing in with " + m.Name
		}
	}
	return "starting its sign-in"
}

// show writes what changed on f since the form was last shown.
func (a *lineAsker) show(f events.Authorize) {
	if f.ID != a.form {
		a.form, a.shown, a.prompt = f.ID, map[int]events.AuthorizeHarness{}, ""
	}
	for i, h := range f.Harnesses {
		old, seen := a.shown[i]
		a.shown[i] = h
		if !seen || old.State != h.State || old.Method != h.Method {
			a.out.Line(h.Name + ": " + harnessState(h))
		}
		if h.State == events.AuthorizeChoose && (!seen || old.State != h.State) {
			for j, m := range h.Methods {
				line := fmt.Sprintf("  %d. %s (%s)", j+1, m.Name, m.Type)
				if m.Description != "" {
					line += ": " + m.Description
				}
				a.out.Line(line)
			}
		}
		if h.Link != "" && h.Link != old.Link {
			a.out.Line("  open " + h.Link)
		}
		if h.Redirect != "" && h.Redirect != old.Redirect {
			a.out.Line("  if the browser does not come back to " + h.Redirect + ", paste here the address it ended on")
		}
		for _, l := range newLines(old.Terminal, h.Terminal) {
			a.out.Line("  | " + l)
		}
		if h.Error != "" && h.Error != old.Error {
			a.out.Line("  " + h.Error)
		}
	}
	h, i := f.ActingHarness()
	if i < 0 || h.State == events.AuthorizePending || h.State == events.AuthorizeOpen && h.Method == "" {
		return
	}
	if p := actionWords(h, events.HarnessActions(h)); p != a.prompt {
		a.prompt = p
		a.out.Line("  " + p)
	}
}

// actionWords say what a line may answer for h.
func actionWords(h events.AuthorizeHarness, acts []string) string {
	words := map[string]string{
		events.AuthorizeMethodPick: fmt.Sprintf("a method's number, 1 to %d", len(h.Methods)),
		events.AuthorizePaste:      "the address the browser ended on",
		events.AuthorizeInput:      "the text the sign-in asks for",
	}
	var parts []string
	for _, act := range acts {
		parts = append(parts, cmp.Or(words[act], act))
	}
	return "type " + strings.Join(parts[:len(parts)-1], ", ") + " or " + parts[len(parts)-1]
}

// newLines are the lines of cur after those old already showed: a
// terminal's last lines move up as it prints more.
func newLines(old, cur []string) []string {
	for k := min(len(old), len(cur)); k > 0; k-- {
		if slices.Equal(old[len(old)-k:], cur[:k]) {
			return cur[k:]
		}
	}
	return cur
}
