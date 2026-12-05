package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

func installCmd(args []string, stdout, stderr io.Writer) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	return runInstall(args, stdout, stderr, []string{self}, []string{"looprail"})
}

// runInstall writes the skill and the MCP registration for every harness.
// global and project are the commands that start looprail in each scope,
// which the registration runs with "mcp" and the scope's flags after it.
// A project's files are committed and shared, so its command is the bare
// name found on PATH rather than this machine's path to the binary.
func runInstall(args []string, stdout, stderr io.Writer, global, project []string) int {
	fs := newFlags("install", stderr)
	asJSON := fs.Bool("json", false, "print what was written as JSON")
	dir := fs.String("dir", ".", "`path` the project to install into")
	asGlobal := fs.Bool("global", false, "install into your home instead")
	check := fs.Bool("check", false, "write nothing: list the files that differ from what this looprail writes, and exit 1 when the install is outdated")
	auto := fs.String("auto-update", "", "`on|off` have any command that finds the global or the project install outdated update it, instead of saying so; not with --check or --json")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: install takes no arguments: looprail install [--json] [--dir path] [--global] [--check] [--auto-update on|off]")
		return 2
	}
	if *auto != "" && (*check || *asJSON) {
		fmt.Fprintln(stderr, "looprail: install --auto-update takes neither --check nor --json")
		return 2
	}
	if *auto != "" && *auto != "on" && *auto != "off" {
		fmt.Fprintf(stderr, "looprail: --auto-update takes on or off, not %q\n", *auto)
		return 2
	}
	abs, err := filepath.Abs(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	options := func(asGlobal bool) install.Options {
		command := project
		if asGlobal {
			command = global
		}
		return install.Options{Dir: abs, Home: home, Global: asGlobal, Path: os.Getenv("PATH"), Getenv: os.Getenv, Command: command}
	}
	if *check {
		return installCheck(options(*asGlobal), *asJSON, stdout)
	}
	if *auto != "" {
		scopes := []install.Options{options(true)}
		if !samePath(abs, home) {
			scopes = append(scopes, options(false))
		}
		return setAutoUpdate(home, *auto == "on", scopes, stdout, stderr)
	}
	update.Start()
	r := install.Install(options(*asGlobal))
	telemetry.Record(installEvent(r))
	if *asJSON {
		stdout.Write(r.JSON())
	} else {
		r.WriteText(stdout)
		// Install is when someone wires looprail into their agent, so it
		// prints the notice every time, not once like Notice.
		if telemetry.Status().On {
			fmt.Fprint(stderr, telemetry.NoticeText())
		}
		update.Notice(stderr)
	}
	if r.Failed() {
		return 1
	}
	return 0
}

// installCheck prints how the install in one scope differs from what this
// build writes, and exits 1 when it is outdated.
func installCheck(o install.Options, asJSON bool, stdout io.Writer) int {
	r := install.Check(o)
	if asJSON {
		stdout.Write(r.JSON())
	} else {
		switch {
		case !*r.Installed:
			fmt.Fprintf(stdout, "%s: looprail is not installed there. %s installs it.\n", r.Dir, r.Update)
		case !*r.Outdated:
			fmt.Fprintf(stdout, "%s is current.\n", capitalize(installWhere(r)))
		default:
			fmt.Fprintf(stdout, "%s is outdated: %s from what this looprail writes.\n", capitalize(installWhere(r)), countFiles(len(r.Files), "differs", "differ"))
			for _, f := range r.Files {
				line := f.Status + " " + f.Path + ": " + f.What()
				if f.Reason != "" {
					line += ", " + f.Reason
				}
				fmt.Fprintln(stdout, line)
			}
			fmt.Fprintf(stdout, "Run %s to update it, or looprail install --auto-update on to have looprail keep it updated.\n", r.Update)
		}
	}
	if *r.Outdated {
		return 1
	}
	return 0
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// setAutoUpdate saves the auto-update setting. Turning it on updates every
// outdated install in scopes at once, removals included.
func setAutoUpdate(home string, on bool, scopes []install.Options, stdout, stderr io.Writer) int {
	if err := install.SaveSettings(home, install.Settings{AutoUpdate: on}); err != nil {
		fmt.Fprintf(stderr, "looprail: could not save the auto-update setting: %v\n", err)
		return 1
	}
	failed := false
	for _, o := range scopes {
		if !on || !*install.Check(o).Outdated {
			continue
		}
		r := install.Install(o)
		failed = failed || r.Failed()
		fmt.Fprintf(stdout, "Updated %s:\n", installWhere(r))
		r.WriteText(stdout)
	}
	if on {
		fmt.Fprintf(stdout, "Auto-update is on: a looprail command that finds the global install, or the install of the project it runs in, outdated updates it. %s saves it.\n", install.SettingsPath(home))
	} else {
		fmt.Fprintf(stdout, "Auto-update is off: a looprail command that finds an install outdated says so, once a day, and writes nothing. %s saves it.\n", install.SettingsPath(home))
	}
	if failed {
		return 1
	}
	return 0
}

// telemetryHarnesses maps install's harness names to the fixed names the
// install event sends.
var telemetryHarnesses = map[string]string{
	"Claude Code": "claude",
	"Codex":       "codex",
	"Grok":        "grok",
	"goose":       "goose",
	"pi":          "pi",
}

// installEvent is the install event for r: its scope, the harnesses a file
// was written or already right for, and how many files failed. No path,
// command or note goes into it.
func installEvent(r install.Report) telemetry.InstallEvent {
	e := telemetry.InstallEvent{Scope: telemetry.ScopeProject}
	if r.Scope == string(telemetry.ScopeGlobal) {
		e.Scope = telemetry.ScopeGlobal
	}
	for _, f := range r.Files {
		if f.Status == install.Failed {
			e.Failed++
			continue
		}
		for _, h := range f.Harnesses {
			if name, ok := telemetryHarnesses[h]; ok && !slices.Contains(e.Harnesses, name) {
				e.Harnesses = append(e.Harnesses, name)
			}
		}
	}
	return e
}
