package cli

import (
	"flag"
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

func init() {
	register(&node{
		name: "install", group: "Setup", position: 10,
		summary: "Add the skill and MCP server to your agents", example: "looprail install --global",
		details: []string{
			"Registers looprail mcp for Claude Code, Codex, Grok and goose, in the project or, with --global, in your home.",
			"For Claude Code it also adds the progress hook and, when none is set, the status line to .claude/settings.json.",
			"Each file carries a looprail-install marker with its checksum, or for JSON an entry in ~/.looprail/install/manifest.json. A marked file this build no longer writes is removed.",
			"--check writes nothing: it lists the files that differ and exits 1 when the install is outdated. Every other command says so on stderr, once a day, at a terminal.",
			"--check also names a config an older build wrote that this one no longer writes, whether the install is current or not.",
			"--auto-update on has those commands update an outdated global or project install instead, and updates it now; off, the default, stops that. LOOPRAIL_UPDATE_CHECK=off or DO_NOT_TRACK=1 stops the check.",
		},
		values: map[string]value{"dir": {complete: completeFolder}, "auto-update": {complete: completeChoices, choices: []string{"on", "off"}}},
		exits: []exitCode{
			{0, "Every file was written or already right; with --check, the install is current or there is none."},
			{1, "A file could not be merged or removed; with --check, the install is outdated."},
			{2, "The invocation was wrong."},
		},
		output: outputOf[install.Report],
		flags:  func(fs *flag.FlagSet) { installFlags(fs) },
		run:    func(c *call) int { return installCmd(c.args, c.stdout, c.stderr) },
	})
}

// installOptions are the flags of install.
type installOptions struct {
	asJSON, global, check bool
	dir, auto             string
}

// installFlags registers the flags of install on fs.
func installFlags(fs *flag.FlagSet) *installOptions {
	o := &installOptions{}
	fs.BoolVar(&o.asJSON, "json", false, "print what was written as JSON")
	fs.StringVar(&o.dir, "dir", ".", "`path` the project to install into")
	fs.BoolVar(&o.global, "global", false, "install into your home instead")
	fs.BoolVar(&o.check, "check", false, "write nothing: list the files that differ from what this looprail writes, name a config an older build wrote that this one no longer writes, and exit 1 when the install is outdated")
	fs.StringVar(&o.auto, "auto-update", "", "`on|off` have any command that finds the global or the project install outdated update it, instead of saying so; not with --check or --json")
	return o
}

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
	o := installFlags(fs)
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: install takes no arguments")
		return usageError(stderr, "install")
	}
	if o.auto != "" && (o.check || o.asJSON) {
		fmt.Fprintln(stderr, "looprail: install --auto-update takes neither --check nor --json")
		return 2
	}
	if o.auto != "" && o.auto != "on" && o.auto != "off" {
		fmt.Fprintf(stderr, "looprail: --auto-update takes on or off, not %q\n", o.auto)
		return 2
	}
	abs, err := filepath.Abs(o.dir)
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
	if o.check {
		return installCheck(options(o.global), o.asJSON, stdout)
	}
	if o.auto != "" {
		scopes := []install.Options{options(true)}
		if !install.SamePath(abs, home) {
			scopes = append(scopes, options(false))
		}
		return setAutoUpdate(home, o.auto == "on", scopes, stdout, stderr)
	}
	update.Start()
	r := install.Install(options(o.global))
	telemetry.Record(installEvent(r))
	if o.asJSON {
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
			fmt.Fprintln(stdout, capitalize(installOutdated(r)))
			for _, f := range r.Files {
				line := f.Status + " " + f.Path + ": " + f.What()
				if f.Reason != "" {
					line += ", " + f.Reason
				}
				fmt.Fprintln(stdout, line)
			}
			fmt.Fprintln(stdout, installRun(r))
		}
		for _, n := range r.Notes {
			fmt.Fprintln(stdout, n)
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
