package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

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
	pos, err := parseFlags(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		fmt.Fprintln(stderr, "looprail: install takes no arguments: looprail install [--json] [--dir path] [--global]")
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
	command := project
	if *asGlobal {
		command = global
	}
	update.Start()
	r := install.Install(install.Options{Dir: abs, Home: home, Global: *asGlobal, Path: os.Getenv("PATH"), Getenv: os.Getenv, Command: command})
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
