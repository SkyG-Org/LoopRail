package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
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
// command, at a terminal only, as checkScope does. It never changes the
// command's exit code.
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
	for _, o := range scopes {
		if line := checkScope(home, o, auto, now); line != "" {
			fmt.Fprintln(stderr, "looprail: "+line)
		}
	}
}

// checkScope checks the install of one scope at most once a day, and is
// the line to show of it, empty when there is none. An outdated install is
// named, or with auto it is updated. Every check is recorded, so a current
// install, an updated one and one whose update failed are checked again a
// day later. The outdated line and a failed update
// show only when the check could be recorded, so a home it cannot write to
// never shows them on every command.
func checkScope(home string, o install.Options, auto bool, now time.Time) string {
	key := installKey(o)
	if auto {
		key = "auto " + key
	}
	if !install.NoticeDue(home, key, now) {
		return ""
	}
	r := install.Check(o)
	marked := install.MarkNotice(home, key, now)
	switch {
	case !*r.Outdated:
		return ""
	case auto:
		line, failed := autoUpdate(o)
		if failed && !marked {
			return ""
		}
		return line
	case marked:
		return installOutdatedText(r)
	}
	return ""
}

// installKey names a scope's install in the notice's record.
func installKey(o install.Options) string {
	if o.Global {
		return "global"
	}
	return "project " + o.Dir
}

// installWhere names the install a report is of.
func installWhere(r install.Report) string {
	if r.Scope == "global" {
		return "the global looprail install in " + r.Dir
	}
	return "the looprail install in " + r.Dir
}

// installOutdatedText is the notice for an outdated install: where it is,
// how many files differ, the command that updates it and the auto-update.
func installOutdatedText(r install.Report) string {
	return installOutdated(r) + " " + installRun(r)
}

// installOutdated says where an outdated install is and how many of its
// files differ.
func installOutdated(r install.Report) string {
	return fmt.Sprintf("%s is outdated: %s from what this looprail writes.", installWhere(r), countFiles(len(r.Files), "differs", "differ"))
}

// installRun names the command that updates an outdated install, and the
// auto-update.
func installRun(r install.Report) string {
	return fmt.Sprintf("Run %s to update it, or looprail install --auto-update on to have looprail keep it updated.", r.Update)
}

func countFiles(n int, one, many string) string {
	if n == 1 {
		return "1 file " + one
	}
	return fmt.Sprintf("%d files %s", n, many)
}

// autoUpdate updates an outdated install, and says what it did, or which
// file it could not write.
func autoUpdate(o install.Options) (string, bool) {
	r := install.Install(o)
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
// the one of the project it serves: that one is outdated, or with
// auto-update on that it was updated or could not be. With auto-update on
// each scope is checked as checkScope does, so a failed update is reported
// and tried again once a day. With it off an outdated install is named
// every session, as each starts a new conversation, and a current one is
// checked at most once a day, as mcpCheckScope does.
func mcpInstallNotice(env environ, project string) string {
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
	var lines []string
	for _, o := range scopes {
		if auto {
			if line := checkScope(home, o, true, now); line != "" {
				lines = append(lines, line)
			}
			continue
		}
		if line := mcpCheckScope(home, o, now); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// mcpCheckScope is the line an MCP session shows of the install of one
// scope with auto-update off. Only a clean check is recorded, under its
// own key, so a current install is checked at most once a day, and an
// outdated one is checked and named every session.
func mcpCheckScope(home string, o install.Options, now time.Time) string {
	key := "mcp " + installKey(o)
	if !install.NoticeDue(home, key, now) {
		return ""
	}
	r := install.Check(o)
	if *r.Outdated {
		return installOutdatedText(r)
	}
	install.MarkNotice(home, key, now)
	return ""
}

// mcpNotice is the line of the update field of an MCP session: that a
// newer release is out, and the install notice. The install check starts
// with the session and runs off the request path, so no answer waits for
// it.
type mcpNotice struct {
	done    chan struct{}
	install string
}

// startMCPNotice starts the install check of an MCP session.
func startMCPNotice(env environ, project string) *mcpNotice {
	n := &mcpNotice{done: make(chan struct{})}
	go func() {
		defer close(n.done)
		n.install = mcpInstallNotice(env, project)
	}()
	return n
}

// text is the line to show, empty until the install check has finished,
// so the first answer after it shows both lines at once.
func (n *mcpNotice) text() string {
	release := mcpUpdateNotice()
	select {
	case <-n.done:
	default:
		return ""
	}
	return strings.TrimSpace(release + "\n" + n.install)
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
	var parts, fixes []string
	outdated, installed := false, false
	for _, r := range reports {
		where := "project"
		if r.Scope == "global" {
			where = "global"
		}
		switch {
		case !*r.Installed:
		case *r.Outdated:
			outdated, installed = true, true
			parts = append(parts, fmt.Sprintf("%s outdated, %s", where, countFiles(len(r.Files), "differs", "differ")))
			fixes = append(fixes, r.Update)
		default:
			installed = true
			parts = append(parts, where+" current")
		}
	}
	switch {
	case outdated:
		return staticLine("install", doctorResult{state: doctorNews, detail: strings.Join(parts, " · "), fix: "run " + strings.Join(slices.Compact(fixes), " and ") + ", or looprail install --auto-update on"})
	case installed:
		return staticLine("install", doctorResult{state: doctorOK, detail: strings.Join(parts, " · ")})
	}
	return staticLine("install", doctorResult{state: doctorSkipped, detail: "not installed", fix: "looprail install --global"})
}
