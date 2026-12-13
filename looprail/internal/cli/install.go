package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

func init() {
	register(&node{
		name: "install", group: "Setup", position: 10,
		summary: "Add looprail to your agents, and its schema to your editor", example: "looprail install --global",
		details: []string{
			"Registers looprail mcp for Claude Code, Codex, Grok and goose, in the project or, with --global, in your home, and for Claude Code the progress hook and, when none is set, the status line.",
			"In a project at a terminal it offers to add the JSON Schema to tombi.toml, for completion, field docs on hover and checks as you type; --tombi answers without asking.",
			"Each file carries a looprail-install marker with its checksum, or for JSON and tombi.toml an entry in ~/.looprail/install/manifest.json. A marked file this build no longer writes is removed.",
			"--check writes nothing: it lists the files that differ, exits 1 when the install is outdated, and names a config an older build wrote that this one no longer writes, whether current or not.",
			"Every other command says so on stderr at a terminal, at most once a day per build: a newer build, or the same version at another path, checks again at once.",
			"--auto-update on has those commands update an outdated global or project install instead, and updates it now; off, the default, stops that. LOOPRAIL_UPDATE_CHECK=off or DO_NOT_TRACK=1 stops the check.",
		},
		values:     map[string]value{"project": {complete: completeFolder}, "dir": {complete: completeFolder}, "auto-update": {complete: completeChoices, choices: []string{"on", "off"}}, "tombi": {complete: completeChoices, choices: []string{"yes", "no"}}},
		deprecated: []string{"dir"},
		exits: []exitCode{
			{0, "Every file was written or already right; with --check, the install is current or there is none."},
			{1, "A file could not be merged or removed; with --check, the install is outdated."},
			{2, "The invocation was wrong."},
		},
		output: outputOf[install.Report],
		flags:  installFlags,
		run:    installCmd,
	})
}

// installOptions are the flags of install.
type installOptions struct {
	asJSON, global, check bool
	dir, auto, tombi      string
	// oldDir says --dir, the old name of --project, was given.
	oldDir bool
}

// installFlags registers the flags of install on fs. --dir is the old
// name of --project.
func installFlags(fs *flag.FlagSet) any {
	o := &installOptions{}
	fs.BoolVar(&o.asJSON, "json", false, "print what was written as JSON")
	fs.StringVar(&o.dir, "project", ".", "`path` the project to install into")
	oldDirFlag(fs, &o.dir, &o.oldDir)
	fs.BoolVar(&o.global, "global", false, "install into your home instead")
	fs.BoolVar(&o.check, "check", false, "write nothing: list the files that differ from what this looprail writes, name a config an older build wrote that this one no longer writes, and exit 1 when the install is outdated")
	fs.StringVar(&o.auto, "auto-update", "", "`on|off` have any command that finds the global or the project install outdated update it, instead of saying so; not with --check or --json")
	fs.StringVar(&o.tombi, "tombi", "", "`yes|no` add, or not, the JSON Schema's entry to the project's tombi.toml, without asking. With neither, no terminal or --json, install asks nothing and keeps only an entry you said yes to. Not with --global, --check or --auto-update")
	return o
}

// oldDirFlag registers --dir, the old name of --project, on fs: it sets
// dir as --project does, and used once given.
func oldDirFlag(fs *flag.FlagSet, dir *string, used *bool) {
	fs.Var(oldName{dir, used}, "dir", "`path` deprecated: the old name of --project")
}

// oldName is a string flag's old name, which notes it was given.
type oldName struct {
	value *string
	used  *bool
}

func (f oldName) String() string {
	if f.value == nil {
		return ""
	}
	return *f.value
}

func (f oldName) Set(s string) error {
	*f.value, *f.used = s, true
	return nil
}

func (f oldName) Get() any { return f.String() }

// warnOldDir warns on o that --dir, the old name of --project, was used.
func warnOldDir(o *ui.Out, used bool) {
	if used {
		o.Warning("--dir is deprecated: use --project")
	}
}

func installCmd(c *call) int {
	self, err := os.Executable()
	if err != nil {
		c.errs().Error(err.Error())
		return 2
	}
	return installRun(c, []string{self}, []string{"looprail"})
}

// runInstall writes the skill and the MCP registration for every harness.
// global and project are the commands that start looprail in each scope,
// which the registration runs with "mcp" and the scope's flags after it.
// A project's files are committed and shared, so its command is the bare
// name found on PATH rather than this machine's path to the binary.
func runInstall(args []string, stdin io.Reader, stdout, stderr io.Writer, global, project []string) int {
	c, err := callOf(context.Background(), processEnviron(), "install", args, stdin, stdout, stderr)
	if err != nil {
		return 2
	}
	return installRun(c, global, project)
}

// installRun is the call c of install, with global and project as runInstall
// takes them.
func installRun(c *call, global, project []string) int {
	stdin, stdout, stderr := c.stdin, c.stdout, c.stderr
	errs, o := c.errs(), c.opts.(*installOptions)
	if len(c.pos) > 0 {
		errs.Error("install takes no arguments")
		return c.usage()
	}
	if o.auto != "" && (o.check || o.asJSON) {
		errs.Error("install --auto-update takes neither --check nor --json")
		return 2
	}
	if o.auto != "" && o.auto != "on" && o.auto != "off" {
		errs.Error(fmt.Sprintf("--auto-update takes on or off, not %q", o.auto))
		return 2
	}
	if o.tombi != "" && o.tombi != "yes" && o.tombi != "no" {
		errs.Error(fmt.Sprintf("--tombi takes yes or no, not %q", o.tombi))
		return 2
	}
	if o.tombi != "" && (o.global || o.check || o.auto != "") {
		errs.Error("install --tombi is for a project install: it takes neither --global, --check nor --auto-update")
		return 2
	}
	warnOldDir(errs, o.oldDir)
	abs, err := filepath.Abs(o.dir)
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	home, err := os.UserHomeDir()
	if err != nil {
		errs.Error(err.Error())
		return 2
	}
	options := func(asGlobal bool) install.Options {
		command := project
		if asGlobal {
			command = global
		}
		return install.Options{Dir: abs, Home: home, Global: asGlobal, Path: os.Getenv("PATH"), Getenv: os.Getenv, Command: command}
	}
	out := ui.New(stdout, os.Getenv)
	if o.check {
		return installCheck(options(o.global), o.asJSON, out)
	}
	if o.auto != "" {
		scopes := []install.Options{options(true)}
		if !install.SamePath(abs, home) {
			scopes = append(scopes, options(false))
		}
		return setAutoUpdate(home, o.auto == "on", scopes, out, errs)
	}
	update.Start()
	opts := options(o.global)
	opts.Tombi = install.Tombi(o.tombi)
	if !o.global && !o.asJSON && opts.Tombi == install.TombiKeep && promptTerminals(stdin, stdout) {
		opts.Tombi = askTombi(stdin, out, opts)
	}
	r := install.Install(opts)
	telemetry.Record(installEvent(r))
	if o.asJSON {
		stdout.Write(r.JSON())
	} else {
		out.Title("install", r.Scope)
		writeInstall(out, r)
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

// writeInstall draws what install did: where, for which command, the
// harnesses it found none of, a check line per file and the notes.
func writeInstall(o *ui.Out, r install.Report) {
	kvs := []ui.KV{
		{Key: "scope", Value: r.Scope},
		{Key: "dir", Value: r.Dir},
		{Key: "command", Value: strings.Join(append([]string{r.Command}, r.Args...), " ")},
	}
	if len(r.Skipped) > 0 {
		kvs = append(kvs, ui.KV{Key: "skipped", Value: strings.Join(r.Skipped, ", ") + ": not found"})
	}
	o.KeyValues(kvs...)
	var checks []ui.Check
	for _, f := range r.Files {
		c := ui.Check{State: ui.OK, Name: shortPath(f.Path, r.Dir, ""), Detail: f.Status + ", " + f.What()}
		if f.Status == install.Failed {
			c.State, c.Detail = ui.Failed, c.Detail+": "+f.Error
		}
		checks = append(checks, c)
	}
	if len(checks) > 0 {
		o.Line("")
		o.Heading("Files")
		o.Checks(checks...)
	}
	writeNotes(o, r.Notes)
}

// writeNotes draws an install's notes, each its own paragraph.
func writeNotes(o *ui.Out, notes []string) {
	for _, n := range notes {
		o.Line("")
		o.Text(0, n)
	}
}

// installCheck draws how the install in one scope differs from what this
// build writes, and exits 1 when it is outdated.
func installCheck(opts install.Options, asJSON bool, o *ui.Out) int {
	r := install.Check(opts)
	if asJSON {
		o.W.Write(r.JSON())
	} else {
		o.Title("install --check", r.Scope)
		state := "current"
		switch {
		case !*r.Installed:
			state = "not installed"
		case *r.Outdated:
			state = "outdated: " + countFiles(len(r.Files), "differs", "differ") + " from what this looprail writes"
		}
		o.KeyValues(ui.KV{Key: "scope", Value: r.Scope}, ui.KV{Key: "dir", Value: r.Dir}, ui.KV{Key: "install", Value: state})
		var hints []ui.Hint
		switch {
		case !*r.Installed:
			hints = []ui.Hint{{Command: r.Update, Reason: "installs it"}}
		case *r.Outdated:
			var checks []ui.Check
			for _, f := range r.Files {
				detail := f.Status + ", " + f.What()
				if f.Reason != "" {
					detail += ", " + f.Reason
				}
				checks = append(checks, ui.Check{State: ui.Outdated, Name: shortPath(f.Path, r.Dir, ""), Detail: detail})
			}
			o.Line("")
			o.Heading("Files")
			o.Checks(checks...)
			hints = installHints([]install.Report{r})
		}
		writeNotes(o, r.Notes)
		if len(hints) > 0 {
			o.Line("")
			o.Hints(hints...)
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
func setAutoUpdate(home string, on bool, scopes []install.Options, out, errs *ui.Out) int {
	if err := install.SaveSettings(home, install.Settings{AutoUpdate: on}); err != nil {
		errs.Error(fmt.Sprintf("could not save the auto-update setting: %v", err))
		return 1
	}
	failed := false
	for _, o := range scopes {
		if !on || !*install.Check(o).Outdated {
			continue
		}
		r := install.Install(o)
		failed = failed || r.Failed()
		out.Heading("Updated " + installWhere(r))
		writeInstall(out, r)
		out.Line("")
	}
	if on {
		out.Text(0, fmt.Sprintf("Auto-update is on: a looprail command that finds the global install, or the install of the project it runs in, outdated updates it. %s saves it.", install.SettingsPath(home)))
	} else {
		out.Text(0, fmt.Sprintf("Auto-update is off: a looprail command that finds an install outdated says so, at most once a day per build, and writes nothing. %s saves it.", install.SettingsPath(home)))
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

// tombiQuestion is what install asks at a terminal before it writes the
// project's tombi.toml.
const tombiQuestion = "Set up tombi.toml, so editors complete, describe and check this project's looprail files? [y/N] "

// askTombi asks at the terminal whether to write the tombi.toml entry, and
// says what the answer is. A project that opted in is not asked: install
// keeps the entry. A tombi.toml that holds the entry without that opt-in is
// still the person's, so they are asked. Only y or yes writes it; anything
// else, the end of stdin included, writes nothing.
func askTombi(stdin io.Reader, o *ui.Out, opts install.Options) install.Tombi {
	if install.TombiOptedIn(opts) {
		return install.TombiYes
	}
	fmt.Fprint(o.W, tombiQuestion)
	line, _ := readLine(stdin)
	if keeps(line) {
		return install.TombiYes
	}
	o.Line("tombi.toml left as it is; looprail install --tombi=yes writes it.")
	return install.TombiKeep
}
