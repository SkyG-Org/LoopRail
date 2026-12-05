package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	if !samePath(dir, home) {
		p := base
		p.Command = project
		scopes = append(scopes, p)
	}
	return home, scopes, nil
}

func samePath(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		ra = filepath.Clean(a)
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		rb = filepath.Clean(b)
	}
	return ra == rb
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
// command. An outdated one is named on stderr, at most once a day each,
// at a terminal only; with auto-update on it is updated instead. An update
// that failed is reported, and tried again, at most once a day. It never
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
	for _, o := range scopes {
		key := installKey(o)
		if auto {
			key = "failed " + key
		}
		if !install.NoticeDue(home, key, now) {
			continue
		}
		r := install.Check(o)
		if !*r.Outdated {
			continue
		}
		if auto {
			line, failed := autoUpdate(o)
			if failed && !install.MarkNotice(home, key, now) {
				continue
			}
			fmt.Fprintln(stderr, "looprail: "+line)
			continue
		}
		if install.MarkNotice(home, key, now) {
			fmt.Fprintln(stderr, "looprail: "+installOutdatedText(r))
		}
	}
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
	return fmt.Sprintf("%s is outdated: %s from what this looprail writes. Run %s to update it, or looprail install --auto-update on to have looprail keep it updated.",
		installWhere(r), countFiles(len(r.Files), "differs", "differ"), r.Update)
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
			return fmt.Sprintf("could not update %s: %s: %s. Run %s to see what is wrong.", installWhere(r), f.Path, f.Error, installUpdateCommand(o)), true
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

func installUpdateCommand(o install.Options) string {
	if o.Global {
		return "looprail install --global"
	}
	return "looprail install"
}

// mcpInstallNotice is what the MCP server says of the global install and
// the one of the project it serves: that one is outdated, or with
// auto-update on that it was updated. It is computed once a session.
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
	var lines []string
	for _, o := range scopes {
		r := install.Check(o)
		switch {
		case !*r.Outdated:
		case auto:
			line, _ := autoUpdate(o)
			lines = append(lines, line)
		default:
			lines = append(lines, installOutdatedText(r))
		}
	}
	return strings.Join(lines, "\n")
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
