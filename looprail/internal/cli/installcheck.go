package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

// installCheckOn turns the install check before every command on. A test
// binary runs it only when a test turns it on, so no test reads or writes
// the install of the home it runs in.
var installCheckOn = !testing.Testing()

// installTerminal says whether w reaches a person, the only place the
// notice is printed; a test replaces it.
var installTerminal = func(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(f)
}

// installCommands are the commands that start looprail in a global and in
// a project install, as install writes them.
var installCommands = func() (global, project []string, err error) {
	self, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	return []string{self}, []string{"looprail"}, nil
}

// installScopes are the installs the check looks at from dir: the global
// one, and the project one unless dir is the home directory, which is then
// checked as the global install only.
func installScopes(env environ, dir string) (string, []install.Options, error) {
	home, err := env.home()
	if err != nil {
		return "", nil, err
	}
	global, project, err := installCommands()
	if err != nil {
		return "", nil, err
	}
	base := install.Options{Dir: dir, Home: home, Path: env.get("PATH"), Getenv: env.get}
	g := base
	g.Global, g.Command = true, global
	scopes := []install.Options{g}
	if !install.SamePath(dir, home) {
		p := base
		p.Command = project
		scopes = append(scopes, p)
	}
	return home, scopes, nil
}

// installSilent says whether a command prints no install notice: one that
// a harness or a script runs, one that prints JSON or the --std protocol,
// install itself, which checks and writes the install, and mcp, which
// gives the notice in its update field.
func installSilent(args []string) bool {
	switch args[0] {
	case "install", "mcp", "statusline", "hook", runner.Command:
		return true
	}
	if quiet(args[0]) {
		return true
	}
	for _, a := range args[1:] {
		if a == "--" {
			break
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if strings.HasPrefix(a, "-") && (name == "json" || name == "std") {
			return true
		}
	}
	return false
}

// installNotice checks the global and the project install before a
// command, at a terminal only, as checkScope does, and warns of the
// outdated ones at once, with the one command that updates them. It never
// changes the command's exit code.
func installNotice(env environ, args []string, stderr io.Writer) {
	if !installCheckOn || len(args) == 0 || installSilent(args) || update.SwitchedOff(env.get) || !installTerminal(stderr) {
		return
	}
	defer func() { _ = recover() }()
	dir, err := env.abs(".")
	if err != nil {
		return
	}
	home, scopes, err := installScopes(env, dir)
	if err != nil {
		return
	}
	auto := install.LoadSettings(home).AutoUpdate
	now := time.Now()
	o := ui.New(stderr, env.get)
	var outdated []install.Report
	for _, s := range scopes {
		n := checkScope(context.Background(), home, s, auto, now)
		switch {
		case n.outdated != nil:
			outdated = append(outdated, *n.outdated)
		case n.failed:
			o.Warning(n.text)
		case n.text != "":
			o.Line("looprail: " + n.text)
		}
	}
	if len(outdated) > 0 {
		o.Warning(installOutdated(outdated))
		o.Hints(installHints(outdated)...)
	}
}

// scopeNotice is what the check of one scope's install has to say: the
// install, when it is outdated, or what auto-update did.
type scopeNotice struct {
	outdated *install.Report
	text     string
	failed   bool
}

// checkScope checks the install of one scope at most once a day, and is
// what to say of it, nothing when there is nothing. An outdated install is
// named, or with auto it is updated. Every check is recorded, so a current
// install, an updated one and one whose update failed are checked again a
// day later. The outdated install and a failed update show only when the
// check could be recorded, so a home it cannot write to never shows them
// on every command. Once ctx is done it stops before it records or writes
// anything, and an update it started runs to its end.
func checkScope(ctx context.Context, home string, o install.Options, auto bool, now time.Time) scopeNotice {
	prefix := ""
	if auto {
		prefix = "auto "
	}
	key, ok := noticeKey(prefix, o)
	if !ok || !install.NoticeDue(home, key, now) {
		return scopeNotice{}
	}
	r := install.Check(o)
	if ctx.Err() != nil {
		return scopeNotice{}
	}
	marked := install.MarkNotice(home, key, now)
	switch {
	case !*r.Outdated:
		return scopeNotice{}
	case auto:
		text, failed := autoUpdate(o)
		if failed && !marked {
			return scopeNotice{}
		}
		return scopeNotice{text: text, failed: failed}
	case marked:
		return scopeNotice{outdated: &r}
	}
	return scopeNotice{}
}

// installKey names a scope's install in the notice's record.
func installKey(o install.Options) string {
	if o.Global {
		return "global"
	}
	return "project " + o.Dir
}

// noticeKey is the record of a scope's install check: prefix, the scope,
// and the version and the path of the looprail that checks it, so a newer
// build, or another binary, checks it again the same day. With no path to
// key it by it reports false, and the scope is not checked, as
// installScopes checks none when it cannot name the binary.
func noticeKey(prefix string, o install.Options) (string, bool) {
	self, err := installExecutable()
	if err != nil || self == "" {
		return "", false
	}
	return prefix + installKey(o) + " " + version + " " + self, true
}

// installExecutable is the path of the running looprail that keys the
// install check's record; a test replaces it.
var installExecutable = os.Executable

// installWhere names the install a report is of.
func installWhere(r install.Report) string {
	if r.Scope == "global" {
		return "the global looprail install in " + r.Dir
	}
	return "the looprail install in " + r.Dir
}

// installOutdated says where the outdated installs are and how many of
// their files differ, in one sentence.
func installOutdated(rs []install.Report) string {
	if len(rs) == 1 {
		return fmt.Sprintf("%s is outdated: %s from what this looprail writes.", installWhere(rs[0]), countFiles(len(rs[0].Files), "differs", "differ"))
	}
	var where []string
	for _, r := range rs {
		where = append(where, fmt.Sprintf("%s (%s)", installWhere(r), countFiles(len(r.Files), "", "")))
	}
	return strings.Join(where, " and ") + " are outdated: they differ from what this looprail writes."
}

// installFixes are the commands that update the outdated installs, one
// per install, the project's before the global one's: no one command
// updates both.
func installFixes(rs []install.Report) []ui.Hint {
	if len(rs) == 1 {
		return []ui.Hint{{Command: rs[0].Update, Reason: "updates it"}}
	}
	var project, global []ui.Hint
	for _, r := range rs {
		if r.Scope == "global" {
			global = append(global, ui.Hint{Command: r.Update, Reason: "updates the global install"})
		} else {
			project = append(project, ui.Hint{Command: r.Update, Reason: "updates the project install"})
		}
	}
	return append(project, global...)
}

// installHints are the commands that update the outdated installs, and
// the one that has looprail keep them updated.
func installHints(rs []install.Report) []ui.Hint {
	them := "it"
	if len(rs) > 1 {
		them = "them"
	}
	return append(installFixes(rs), ui.Hint{Command: "looprail install --auto-update on", Reason: "has looprail keep " + them + " updated"})
}

// installOutdatedText is the notice for outdated installs on one line:
// where they are, how many files differ, the commands that update them and
// the auto-update.
func installOutdatedText(rs []install.Report) string {
	them := "it"
	if len(rs) > 1 {
		them = "them"
	}
	var commands []string
	for _, h := range installFixes(rs) {
		commands = append(commands, h.Command)
	}
	return fmt.Sprintf("%s Run %s to update %s, or looprail install --auto-update on to have looprail keep %s updated.", capitalize(installOutdated(rs)), strings.Join(commands, " and "), them, them)
}

// countFiles is n files and the verb that goes with them, or with no verb
// n files alone.
func countFiles(n int, one, many string) string {
	what := fmt.Sprintf("%d files %s", n, many)
	if n == 1 {
		what = "1 file " + one
	}
	return strings.TrimSpace(what)
}

// installWrite writes the install that auto-update updates; a test
// replaces it.
var installWrite = install.Install

// autoUpdate updates an outdated install, and says what it did, or which
// file it could not write.
func autoUpdate(o install.Options) (string, bool) {
	r := installWrite(o)
	changed := 0
	for _, f := range r.Files {
		switch f.Status {
		case install.Failed:
			return fmt.Sprintf("could not update %s: %s: %s. Run %s to see what is wrong.", installWhere(r), f.Path, f.Error, install.UpdateCommand(o.Global)), true
		case install.Created, install.Updated, install.Removed:
			changed++
		}
	}
	what := "1 file"
	if changed != 1 {
		what = fmt.Sprintf("%d files", changed)
	}
	return fmt.Sprintf("Updated %s: %s. Restart the harness sessions to load it.", installWhere(r), what), false
}

// mcpInstallNotice is what the MCP server says of the global install and
// the one of the project it serves, on one line: that they are outdated, or
// with auto-update on that one was updated or could not be. With
// auto-update on each scope is checked as checkScope does, so a failed
// update is reported and tried again once a day. With it off an outdated
// install is named every session, as each starts a new conversation, and a
// current one is checked at most once a day, as mcpCheckScope does. Once
// ctx is done it checks no further scope, and an update it started runs to
// its end.
func mcpInstallNotice(ctx context.Context, env environ, project string) string {
	if !installCheckOn || update.SwitchedOff(env.get) {
		return ""
	}
	defer func() { _ = recover() }()
	home, scopes, err := installScopes(env, project)
	if err != nil {
		return ""
	}
	auto := install.LoadSettings(home).AutoUpdate
	now := time.Now()
	var said []string
	var outdated []install.Report
	for _, o := range scopes {
		if ctx.Err() != nil {
			return ""
		}
		if auto {
			if n := checkScope(ctx, home, o, true, now); n.text != "" {
				said = append(said, n.text)
			}
			continue
		}
		if r := mcpCheckScope(ctx, home, o, now); r != nil {
			outdated = append(outdated, *r)
		}
	}
	if len(outdated) > 0 {
		said = append(said, installOutdatedText(outdated))
	}
	return strings.Join(said, " ")
}

// mcpCheckScope is the install of one scope an MCP session names as
// outdated with auto-update off, or nil. Only a clean check is recorded,
// under its own key, so a current install is checked at most once a day,
// and an outdated one is checked and named every session. Once ctx is done
// it records nothing.
func mcpCheckScope(ctx context.Context, home string, o install.Options, now time.Time) *install.Report {
	key, ok := noticeKey("mcp ", o)
	if !ok || !install.NoticeDue(home, key, now) {
		return nil
	}
	r := install.Check(o)
	if ctx.Err() != nil {
		return nil
	}
	if *r.Outdated {
		return &r
	}
	install.MarkNotice(home, key, now)
	return nil
}

// mcpNotice is the lines of the update field of an MCP session: that a
// newer release is out, and the install notice. The install check starts
// with the session and runs off the request path, so neither an answer nor
// the release line waits for it.
type mcpNotice struct {
	done    chan struct{}
	cancel  context.CancelFunc
	release func() string
	install string
}

// mcpNoticeWait is how long an MCP session that ends waits for its install
// check, so the process does not exit while auto-update writes a file.
const mcpNoticeWait = 5 * time.Second

// startMCPNotice starts the install check of an MCP session, which starts
// nothing more once ctx is done or stop is called.
func startMCPNotice(ctx context.Context, env environ, project string) *mcpNotice {
	ctx, cancel := context.WithCancel(ctx)
	n := &mcpNotice{done: make(chan struct{}), cancel: cancel, release: mcpUpdateNotice}
	go func() {
		defer close(n.done)
		n.install = mcpInstallNotice(ctx, env, project)
	}()
	return n
}

// text is the lines to show: the release line at once, and the install
// line under it once the install check has finished. The session shows
// each line once, so the install line shows in the first answer after the
// check even when the release line showed before.
func (n *mcpNotice) text() string {
	release := n.release()
	select {
	case <-n.done:
	default:
		return release
	}
	return strings.TrimSpace(release + "\n" + n.install)
}

// stop has the install check start nothing more, and waits up to timeout
// for it to end, so an update it is writing gets finished. It reports
// whether the check ended in time.
func (n *mcpNotice) stop(timeout time.Duration) bool {
	n.cancel()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-n.done:
		return true
	case <-t.C:
		return false
	}
}

// installReports is the check of the global and the project install, for
// doctor.
func installReports(env environ) []install.Report {
	if !installCheckOn || update.SwitchedOff(env.get) {
		return nil
	}
	dir, err := env.abs(".")
	if err != nil {
		return nil
	}
	_, scopes, err := installScopes(env, dir)
	if err != nil {
		return nil
	}
	var out []install.Report
	for _, o := range scopes {
		out = append(out, install.Check(o))
	}
	return out
}

// installLine is doctor's line for the installs. It never fails doctor: an
// outdated install is news, and none at all is skipped.
func installLine(reports []install.Report) *doctorLine {
	var parts []string
	var outdated []install.Report
	installed := false
	for _, r := range reports {
		where := "project"
		if r.Scope == "global" {
			where = "global"
		}
		switch {
		case !*r.Installed:
		case *r.Outdated:
			installed = true
			outdated = append(outdated, r)
			parts = append(parts, fmt.Sprintf("%s outdated, %s", where, countFiles(len(r.Files), "differs", "differ")))
		default:
			installed = true
			parts = append(parts, where+" current")
		}
	}
	switch {
	case len(outdated) > 0:
		hints := installHints(outdated)
		return staticLine(sectionSetup, "install", doctorResult{
			state: doctorNews, detail: strings.Join(parts, "; "),
			fix: hints[0].Command, why: hints[0].Reason, also: hints[1:],
		})
	case installed:
		return staticLine(sectionSetup, "install", doctorResult{state: doctorOK, detail: strings.Join(parts, "; ")})
	}
	return staticLine(sectionSetup, "install", doctorResult{state: doctorSkipped, detail: "not installed", fix: "looprail install --global", why: "adds the skill and the MCP server to your agents"})
}
