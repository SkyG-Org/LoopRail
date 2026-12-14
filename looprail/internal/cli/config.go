package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// configFileExit is the part of an exit 2 every config action shares.
const configFileExit = "the config file cannot be used: other users can read or write it, or it does not parse"

var keyArgument = argument{name: "key", required: true, complete: completeSettingKey, about: "A setting such as notify.events or global_limits.agent, as config list names it."}

// configJSON registers --json, which prints what, as a config command's one
// flag.
func configJSON(what string) func(*flag.FlagSet) any { return jsonFlag(configJSONUsage(what)) }

func configJSONUsage(what string) string {
	return "print " + what + " as JSON: the value, its source, the file's own value and the default, with the file's path"
}

func init() {
	register(&node{
		name: "config", group: "Setup", position: 50,
		summary: "Show and change your own settings in ~/.looprail/config.toml", example: "looprail config",
		details: []string{
			"With no action, it lists every setting as config list does. Its actions are commands of their own: list, get, set, unset, path and edit.",
			"The order of every setting is flag, then environment variable, then the file, then the default. Telemetry is off when any source says off, and --kind-limit merges over [global_limits] kind by kind.",
			"The file must be yours alone (mode 0600), or owned by root and writable by nobody else, which is read and never written. Any other file, or one that does not parse, stops the command with exit 2.",
			"The first command that loads settings moves ~/.looprail/telemetry/config.json's off and ~/.looprail/notify/config.json into it, once, and says so on stderr.",
		},
		exits:  []exitCode{{0, "Done."}, {2, "The invocation was wrong, or " + configFileExit + "."}},
		output: outputOf[configReport],
		flags:  configJSON("every setting"),
		run:    configListCmd,
	})
	register(&node{
		name: "list", parent: "config", position: 10,
		summary: "Print every setting with its value and its source", example: "looprail config list --json",
		details: []string{
			"Prints the settings by section, each with its value and its source: file, default, env NAME, flag, legacy <path> or forced <switch>, and the file's own value when something outranks it.",
			"It prints the same layout at a terminal and in a pipe, colored only at a terminal. A script reads --json.",
		},
		exits:  []exitCode{{0, "Done."}, {2, "The invocation was wrong, or " + configFileExit + "."}},
		output: outputOf[configReport],
		flags:  configJSON("every setting"),
		run:    configListCmd,
	})
	register(&node{
		name: "get", parent: "config", position: 20, usage: "<key>",
		summary: "Print the value of one setting", example: "looprail config get --verbose notify.events",
		details: []string{
			"Prints the value in force. --verbose adds its source, the file's own value, the default, the order of the sources and what the setting does.",
		},
		arguments: []argument{keyArgument},
		exits:     []exitCode{{0, "Done."}, {2, "The invocation or the key was wrong, or " + configFileExit + "."}},
		output:    outputOf[configReport],
		flags:     configGetFlags,
		run:       configGetCmd,
	})
	register(&node{
		name: "set", parent: "config", position: 30, usage: "<key> <value>",
		summary: "Write one setting's value to the config file", example: "looprail config set global_limits.agent 2",
		details: []string{
			"Checks the value as the setting's flag checks it, refuses an empty notify.events or notify.command, and changes only that key's line of the file, keeping its comments.",
			"The value is taken as it is, so one that starts with -, such as -done.passed, is no flag. It says so when a variable or a switch outranks the file.",
			"Only -h, -help and --help still ask for its help, as for every command. To store one of them, put -- before it: looprail config set <key> -- --help.",
		},
		arguments: []argument{keyArgument, {name: "value", required: true, complete: completeSettingValue, about: "The value, checked as the setting's flag checks it: true or false, a whole number of at least 1 for a global limit, or text."}},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write the file."},
			{2, "The invocation, the key or the value was wrong, or " + configFileExit + ", or it is managed and read-only."},
		},
		literal: func(_ *flag.FlagSet, args []string) bool { return len(args) == 2 },
		run:     configSetCmd,
	})
	register(&node{
		name: "unset", parent: "config", position: 40, usage: "<key>",
		summary: "Remove one setting from the config file, so the default is in force", example: "looprail config unset notify.events",
		details: []string{
			"Removes the key's line from the file, and says what is in force after it: the default, or the source that outranks it.",
		},
		arguments: []argument{keyArgument},
		exits: []exitCode{
			{0, "Done."},
			{1, "It could not write the file."},
			{2, "The invocation or the key was wrong, or " + configFileExit + ", or it is managed and read-only."},
		},
		run: configUnsetCmd,
	})
	register(&node{
		name: "path", parent: "config", position: 50,
		summary: "Print where the config file is", example: "looprail config path --resolved",
		details: []string{
			"Prints the file, the file a link leads to, and whether it is managed or not written yet. It loads no settings, so it works on a file that does not load.",
		},
		exits: []exitCode{{0, "Done."}, {2, "The invocation was wrong, there is no home folder, or " + configFileExit + "."}},
		flags: configPathFlags,
		run:   configPathCmd,
	})
	register(&node{
		name: "edit", parent: "config", position: 60, usage: "[key]",
		summary: "Open the settings at a terminal, to change them in place", example: "looprail config edit notify.events",
		details: []string{
			"Shows the settings, one a row: ↑/↓ move, enter changes a value, u unsets it, / filters, e opens the file in $EDITOR and q quits. A managed file is shown read-only.",
		},
		arguments: []argument{{name: "key", complete: completeSettingKey, about: "The setting to open at, such as notify.events."}},
		exits:     []exitCode{{0, "Done."}, {2, "The invocation or the key was wrong, there is no terminal, or " + configFileExit + "."}},
		run:       configEditCmd,
	})
}

// configGetOptions are the flags of config get.
type configGetOptions struct{ asJSON, verbose bool }

func configGetFlags(fs *flag.FlagSet) any {
	o := &configGetOptions{}
	fs.BoolVar(&o.asJSON, "json", false, configJSONUsage("the setting"))
	fs.BoolVar(&o.verbose, "verbose", false, "add the source, the file's own value, the default, the order of the sources and what the setting does")
	return o
}

// configPathOptions are the flags of config path.
type configPathOptions struct{ resolved bool }

func configPathFlags(fs *flag.FlagSet) any {
	o := &configPathOptions{}
	fs.BoolVar(&o.resolved, "resolved", false, "print only the file a link leads to")
	return o
}

// configSubcommands are config's actions, which completion offers.
var configSubcommands = []string{"list", "get", "set", "unset", "path", "edit"}

// configReport is what config list --json and config get --json print.
type configReport struct {
	// File is the config file, ~/.looprail/config.toml, and Resolved the
	// file its links lead to.
	File     string `json:"file"`
	Resolved string `json:"resolved"`
	Exists   bool   `json:"exists"`
	// Managed is a file owned by root that nobody else can write, which is
	// read and never written.
	Managed  bool            `json:"managed"`
	Settings []configSetting `json:"settings"`
}

// configSetting is one setting as it stands.
type configSetting struct {
	Key  string `json:"key"`
	Type string `json:"type"`
	// Value is the value in force, null for the built-in default; Text is
	// it as a person reads it.
	Value any    `json:"value"`
	Text  string `json:"text"`
	// Source is what decided it: kind is forced, flag, env, file, legacy
	// or default, and name the variable, switch or older file.
	Source userconfig.Source `json:"source"`
	// File is the config file's own value, when something outranks it.
	File       any                `json:"file,omitempty"`
	FileSource *userconfig.Source `json:"file_source,omitempty"`
	Default    string             `json:"default"`
	Env        string             `json:"env,omitempty"`
	Flag       string             `json:"flag,omitempty"`
	Doc        string             `json:"doc"`
}

func settingJSON(s userconfig.Setting) configSetting {
	return configSetting{Key: s.Key.Name, Type: string(s.Key.Type), Value: s.Value, Text: s.Text(), Source: s.Source,
		File: s.File, FileSource: s.FileSource, Default: s.Key.Default, Env: s.Key.Env, Flag: s.Key.Flag, Doc: s.Key.Doc}
}

// configRun is one config command: its call, the environment it reads, the
// file as loaded and its output.
type configRun struct {
	call           *call
	env            environ
	home           string
	cfg            *userconfig.File
	stdout, stderr io.Writer
	out, errOut    *ui.Out
}

func newConfigRun(c *call) *configRun {
	home, _ := c.env.home()
	return &configRun{call: c, env: c.env, home: home, stdout: c.stdout, stderr: c.stderr,
		out: ui.New(c.stdout, c.env.get), errOut: c.errs()}
}

// startConfig checks c, a call of a config command, got from least to most
// arguments.
func startConfig(c *call, least, most int) (*configRun, []string, int) {
	r, pos := newConfigRun(c), c.pos
	if len(pos) < least || len(pos) > most {
		if c.node.path == "config" && len(pos) > 0 {
			// An action after a flag, as in config --json get <key>, is
			// no action of the bare config: dispatch takes the action
			// only as the word after config.
			if action := commandNode("config " + pos[0]); action != nil {
				r.errOut.Error(fmt.Sprintf("the flags of config %s go after it, as in %s", pos[0], usageLine(action)))
				return nil, nil, 2
			}
			r.errOut.Error(fmt.Sprintf("%q is no action of config, which are %s", pos[0], strings.Join(configSubcommands, ", ")))
		}
		return nil, nil, r.usage()
	}
	return r, pos, 0
}

// load reads the settings, which fails with exit 2 on a file that cannot be
// used.
func (r *configRun) load() bool {
	cfg, ok := r.env.settings(r.stderr)
	r.cfg = cfg
	return ok
}

func (r *configRun) usage() int { return r.call.usage() }

func (r *configRun) fail(err error) {
	var cerr *userconfig.Error
	if errors.As(err, &cerr) {
		r.errOut.Error(cerr.Text())
		return
	}
	r.errOut.Error(err.Error())
}

func (r *configRun) settings() []userconfig.Setting {
	return r.cfg.Settings(settingsEnvironment(r.env))
}

func (r *configRun) setting(k userconfig.Key) userconfig.Setting {
	return r.cfg.Setting(k, settingsEnvironment(r.env))
}

func (r *configRun) report(settings []userconfig.Setting) configReport {
	rep := configReport{File: r.cfg.Path, Resolved: r.cfg.Resolved, Exists: r.cfg.Exists, Managed: r.cfg.Managed, Settings: []configSetting{}}
	for _, s := range settings {
		rep.Settings = append(rep.Settings, settingJSON(s))
	}
	return rep
}

// key is the key name names. An unknown one is a wrong invocation, which
// says what to use instead and prints the usage.
func (r *configRun) key(name string) (userconfig.Key, bool) {
	k, ok := userconfig.Lookup(name)
	if !ok {
		r.fail(userconfig.UnknownKey(name))
		r.usage()
	}
	return k, ok
}

func configListCmd(c *call) int {
	r, _, code := startConfig(c, 0, 0)
	if r == nil {
		return code
	}
	if !r.load() {
		return 2
	}
	settings := r.settings()
	if c.asJSON() {
		return printJSON(r.stdout, r.report(settings), 0)
	}
	r.list(settings)
	return 0
}

// list prints the settings by section, in the same layout at a terminal and
// in a pipe.
func (r *configRun) list(settings []userconfig.Setting) {
	o := r.out
	title := r.cfg.Shown
	if title == "" {
		title = userconfig.ShownPath
	}
	if r.cfg.Managed {
		title += " " + o.Sym(ui.Dot) + " managed, read-only"
	} else if !r.cfg.Exists {
		title += " " + o.Sym(ui.Dot) + " not written yet"
	}
	o.Title("config", title)
	for i := 0; i < len(settings); {
		section := settings[i].Key.Section()
		var kvs []ui.KV
		for ; i < len(settings) && settings[i].Key.Section() == section; i++ {
			kvs = append(kvs, ui.KV{Key: settings[i].Key.Field(), Value: r.shown(settings[i])})
		}
		o.Line("")
		o.Heading(section)
		o.KeyValues(kvs...)
	}
}

// shown is a setting's value as list prints it, with its source, and the
// file's own value when something outranks it.
func (r *configRun) shown(s userconfig.Setting) string {
	o := r.out
	value := s.Text()
	if s.Value == nil {
		value = o.Faint(value)
	}
	source := s.Source.String()
	if s.FileSource != nil {
		source += "; the file has " + userconfig.Format(s.File)
	}
	return value + " " + o.Faint("("+source+")")
}

func configGetCmd(c *call) int {
	o := c.opts.(*configGetOptions)
	r, pos, code := startConfig(c, 1, 1)
	if r == nil {
		return code
	}
	if !r.load() {
		return 2
	}
	k, ok := r.key(pos[0])
	if !ok {
		return 2
	}
	s := r.setting(k)
	switch {
	case o.asJSON:
		return printJSON(r.stdout, r.report([]userconfig.Setting{s}), 0)
	case !o.verbose:
		r.out.Line(s.Text())
		return 0
	}
	file := "not set"
	if v, src, ok := r.cfg.Value(k.Name); ok {
		file = userconfig.Format(v)
		if src.Kind == userconfig.SourceLegacy {
			file += " (" + src.String() + ")"
		}
	}
	r.out.KeyValues(
		ui.KV{Key: "setting", Value: k.Name},
		ui.KV{Key: "value", Value: s.Text()},
		ui.KV{Key: "source", Value: s.Source.String()},
		ui.KV{Key: "file", Value: file},
		ui.KV{Key: "default", Value: k.Default},
		ui.KV{Key: "order", Value: k.Order()},
		ui.KV{Key: "about", Value: k.Doc},
	)
	return 0
}

func configSetCmd(c *call) int {
	// Two arguments are taken as they are, so a value such as -done.passed
	// is no flag. Dispatch has already printed the help for -h, -help or
	// --help, as for every command, so a value that is one of them comes
	// after --, which leaves three arguments for dispatch to take apart.
	r, pos, code := startConfig(c, 2, 2)
	if r == nil {
		return code
	}
	if !r.load() {
		return 2
	}
	k, ok := r.key(pos[0])
	if !ok {
		return 2
	}
	v, err := k.Parse(pos[1])
	if err != nil {
		r.fail(err)
		return 2
	}
	old := "default " + k.Default
	if fv, _, ok := r.cfg.Value(k.Name); ok {
		old = userconfig.Format(fv)
	}
	cfg, err := userconfig.Update(r.home, func(e *userconfig.Editor) error { return e.Set(k.Name, v) })
	if err != nil {
		r.fail(err)
		return settingsExit(err)
	}
	r.cfg = cfg
	r.out.Line(fmt.Sprintf("%s: %s %s %s", k.Name, old, r.out.Sym(ui.Arrow), userconfig.Format(v)))
	r.sayOutranked(r.setting(k))
	return 0
}

func configUnsetCmd(c *call) int {
	r, pos, code := startConfig(c, 1, 1)
	if r == nil {
		return code
	}
	if !r.load() {
		return 2
	}
	if _, retired := userconfig.Retired(pos[0]); retired {
		return r.unsetRetired(pos[0])
	}
	k, ok := r.key(pos[0])
	if !ok {
		return 2
	}
	cfg, err := userconfig.Update(r.home, func(e *userconfig.Editor) error { return e.Unset(k.Name) })
	if err != nil {
		r.fail(err)
		return settingsExit(err)
	}
	r.cfg = cfg
	s := r.setting(k)
	if s.Source.Kind == userconfig.SourceDefault {
		r.out.Line(fmt.Sprintf("%s is unset: the default, %s, is in force.", k.Name, k.Default))
		return 0
	}
	r.out.Line(fmt.Sprintf("%s is unset from the file: %s is in force, from %s.", k.Name, s.Text(), s.Source))
	return 0
}

// unsetRetired takes a retired flag, which is no setting, out of the file.
func (r *configRun) unsetRetired(name string) int {
	cfg, err := userconfig.Update(r.home, func(e *userconfig.Editor) error { return e.Unset(name) })
	if err != nil {
		r.fail(err)
		return settingsExit(err)
	}
	r.cfg = cfg
	r.out.Line(fmt.Sprintf("%s is unset: it is no longer a flag, and the file no longer has it.", name))
	return 0
}

// sayOutranked says when the value just written is not the one in force,
// as when an environment variable set in the shell outranks the file.
func (r *configRun) sayOutranked(s userconfig.Setting) {
	switch s.Source.Kind {
	case userconfig.SourceEnv:
		r.out.Line(fmt.Sprintf("%s is set in your shell, and outranks the file: %s is in force.", s.Source.Name, s.Text()))
	case userconfig.SourceForced:
		r.out.Line(fmt.Sprintf("It is forced off here (%s), whatever the file says.", s.Source.Name))
	case userconfig.SourceLegacy:
		r.out.Line(fmt.Sprintf("%s still holds %s, which wins until it is moved into the file.", s.Source.Name, s.Text()))
	}
}

// configPathCmd prints where the config file is: with --resolved, only the
// file its links lead to; otherwise the path, the link's target, and
// whether it is managed. It loads no settings, so it works on a file that
// fails to load.
func configPathCmd(c *call) int {
	r, _, code := startConfig(c, 0, 0)
	if r == nil {
		return code
	}
	f, err := userconfig.Load(r.home)
	if f.Path == "" {
		r.errOut.Error("there is no home folder, so there is no config file")
		return 2
	}
	if c.opts.(*configPathOptions).resolved {
		r.out.Line(f.Resolved)
		return 0
	}
	r.out.Line(f.Path)
	if f.Resolved != f.Path {
		r.out.Line("  a link to " + f.Resolved)
	}
	switch {
	case err != nil:
		r.fail(err)
		return 2
	case f.Managed:
		r.out.Line("  managed and read-only: root owns it, so change it where it is managed")
	case !f.Exists:
		r.out.Line("  not written yet: looprail config set makes it")
	}
	return 0
}

// configEditCmd opens the settings on screen, at the key named.
func configEditCmd(c *call) int {
	r, pos, code := startConfig(c, 0, 1)
	if r == nil {
		return code
	}
	if !r.load() {
		return 2
	}
	at := ""
	if len(pos) == 1 {
		k, ok := r.key(pos[0])
		if !ok {
			return 2
		}
		at = k.Name
	}
	in, out, ok := terminals(c.stdin, r.stdout)
	if !ok {
		r.errOut.Error("config edit needs a terminal; use looprail config set <key> <value>")
		return 2
	}
	return browseConfig(r, at, in, out)
}
