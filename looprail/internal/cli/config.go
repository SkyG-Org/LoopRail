package cli

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

const configUsage = "looprail config [list [--json] | get <key> [--verbose] [--json] | set <key> <value> | unset <key> | path [--resolved] | edit [key]]"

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

// configCmd shows and changes the person's config file.
func configCmd(env environ, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlags("config", stderr)
	asJSON := fs.Bool("json", false, "with list or get, print JSON: each setting's value, its source, the file's own value and its default")
	verbose := fs.Bool("verbose", false, "with get, add the source, the file's own value, the default and the order of the sources")
	resolved := fs.Bool("resolved", false, "with path, print only the file a link leads to")
	pos := args
	// set takes its value as it is, so a value such as -done.passed is no
	// flag.
	if len(args) != 3 || args[0] != "set" {
		var err error
		if pos, err = parseFlags(fs, args); err != nil {
			return 2
		}
	}
	sub, rest := "list", []string(nil)
	if len(pos) > 0 {
		sub, rest = pos[0], pos[1:]
	}
	usage := func() int {
		fmt.Fprintf(stderr, "looprail: usage: %s\n", configUsage)
		return 2
	}
	switch {
	case !slices.Contains(configSubcommands, sub):
		return usage()
	case *asJSON && sub != "list" && sub != "get", *verbose && sub != "get", *resolved && sub != "path":
		return usage()
	}
	home, _ := env.home()
	c := configRun{env: env, home: home, stdout: stdout, stderr: stderr}
	if sub == "path" {
		if len(rest) > 0 {
			return usage()
		}
		return c.path(*resolved)
	}
	cfg, ok := env.settings(stderr)
	if !ok {
		return 2
	}
	c.cfg = cfg
	switch {
	case sub == "list" && len(rest) == 0:
		return c.list(*asJSON)
	case sub == "get" && len(rest) == 1:
		return c.get(rest[0], *verbose, *asJSON)
	case sub == "set" && len(rest) == 2:
		return c.set(rest[0], rest[1])
	case sub == "unset" && len(rest) == 1:
		return c.unset(rest[0])
	case sub == "edit" && len(rest) <= 1:
		return c.edit(rest, stdin)
	}
	return usage()
}

// configRun is one config command: the environment it reads, the file as
// loaded and its output.
type configRun struct {
	env            environ
	home           string
	cfg            *userconfig.File
	stdout, stderr io.Writer
}

func (c *configRun) settings() []userconfig.Setting {
	return c.cfg.Settings(settingsEnvironment(c.env))
}

func (c *configRun) setting(k userconfig.Key) userconfig.Setting {
	return c.cfg.Setting(k, settingsEnvironment(c.env))
}

func (c *configRun) report(settings []userconfig.Setting) configReport {
	r := configReport{File: c.cfg.Path, Resolved: c.cfg.Resolved, Exists: c.cfg.Exists, Managed: c.cfg.Managed, Settings: []configSetting{}}
	for _, s := range settings {
		r.Settings = append(r.Settings, settingJSON(s))
	}
	return r
}

// key is the key name names, or says what to use instead.
func (c *configRun) key(name string) (userconfig.Key, bool) {
	k, ok := userconfig.Lookup(name)
	if !ok {
		fmt.Fprintf(c.stderr, "looprail: %v\n", userconfig.UnknownKey(name))
	}
	return k, ok
}

func (c *configRun) list(asJSON bool) int {
	settings := c.settings()
	if asJSON {
		return printJSON(c.stdout, c.report(settings), 0)
	}
	width, live := terminalWidth(c.stdout, c.env)
	if !live {
		for _, s := range settings {
			fmt.Fprintln(c.stdout, plainSetting(s))
		}
		return 0
	}
	v := &doctorView{}
	title := c.cfg.Shown
	if title == "" {
		title = userconfig.ShownPath
	}
	if c.cfg.Managed {
		title += " · managed, read-only"
	} else if !c.cfg.Exists {
		title += " · not written yet"
	}
	fmt.Fprintln(c.stdout, v.fit([]seg{{bold, "looprail config"}, {dim, " · " + title}}, "", width, false))
	pad := 0
	for _, s := range settings {
		pad = max(pad, len(s.Key.Field()))
	}
	section := ""
	for _, s := range settings {
		if s.Key.Section() != section {
			section = s.Key.Section()
			fmt.Fprintln(c.stdout, "\n"+bold+section+reset)
		}
		mark, value := settingMark(s), seg{"", s.Text()}
		if s.Value == nil {
			value.color = dim
		}
		segs := []seg{{"", "  "}, mark, {"", " " + fmt.Sprintf("%-*s  ", pad, s.Key.Field())}, value}
		fmt.Fprintln(c.stdout, v.fit(segs, s.Source.String(), width, false))
		if s.FileSource != nil {
			fmt.Fprintln(c.stdout, v.fit([]seg{{"", strings.Repeat(" ", pad+6)}, {dim, "file has " + userconfig.Format(s.File) + ", which " + s.Source.String() + " outranks"}}, "", width, false))
		}
	}
	return 0
}

// settingMark is a setting's mark: ✓ set in the file, ○ the default, and ↑
// something that outranks the file.
func settingMark(s userconfig.Setting) seg {
	switch s.Source.Kind {
	case userconfig.SourceFile, userconfig.SourceLegacy:
		return seg{green, "✓"}
	case userconfig.SourceDefault:
		return seg{dim, "○"}
	}
	return seg{cyan, "↑"}
}

// plainSetting is a setting on one line, as config list prints it when
// stdout is no terminal.
func plainSetting(s userconfig.Setting) string {
	line := fmt.Sprintf("%s = %s (%s", s.Key.Name, s.Text(), s.Source)
	if s.FileSource != nil {
		line += "; file: " + userconfig.Format(s.File)
	}
	return line + ")"
}

// terminalWidth is stdout's width, and whether it is a terminal to color.
func terminalWidth(w io.Writer, env environ) (int, bool) {
	f, ok := w.(*os.File)
	if !ok || env.get("NO_COLOR") != "" || !useColor(w) {
		return 0, false
	}
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col < 20 {
		return 80, true
	}
	return int(ws.Col), true
}

func (c *configRun) get(name string, verbose, asJSON bool) int {
	k, ok := c.key(name)
	if !ok {
		return 2
	}
	s := c.setting(k)
	if asJSON {
		return printJSON(c.stdout, c.report([]userconfig.Setting{s}), 0)
	}
	if !verbose {
		fmt.Fprintln(c.stdout, s.Text())
		return 0
	}
	fmt.Fprintf(c.stdout, "%s = %s\n", k.Name, s.Text())
	fmt.Fprintf(c.stdout, "source:  %s\n", s.Source)
	file := "not set"
	if v, src, ok := c.cfg.Value(k.Name); ok {
		file = userconfig.Format(v)
		if src.Kind == userconfig.SourceLegacy {
			file += " (" + src.String() + ")"
		}
	}
	fmt.Fprintf(c.stdout, "file:    %s\n", file)
	fmt.Fprintf(c.stdout, "default: %s\n", k.Default)
	fmt.Fprintf(c.stdout, "order:   %s\n", k.Order())
	fmt.Fprintf(c.stdout, "about:   %s\n", k.Doc)
	return 0
}

func (c *configRun) set(name, text string) int {
	k, ok := c.key(name)
	if !ok {
		return 2
	}
	v, err := k.Parse(text)
	if err != nil {
		fmt.Fprintf(c.stderr, "looprail: %v\n", err)
		return 2
	}
	old := "default " + k.Default
	if fv, _, ok := c.cfg.Value(k.Name); ok {
		old = userconfig.Format(fv)
	}
	cfg, err := userconfig.Update(c.home, func(e *userconfig.Editor) error { return e.Set(k.Name, v) })
	if err != nil {
		printSettingsError(c.stderr, err)
		return settingsExit(err)
	}
	c.cfg = cfg
	fmt.Fprintf(c.stdout, "%s: %s → %s\n", k.Name, old, userconfig.Format(v))
	c.sayOutranked(c.setting(k))
	return 0
}

func (c *configRun) unset(name string) int {
	k, ok := c.key(name)
	if !ok {
		return 2
	}
	cfg, err := userconfig.Update(c.home, func(e *userconfig.Editor) error { return e.Unset(k.Name) })
	if err != nil {
		printSettingsError(c.stderr, err)
		return settingsExit(err)
	}
	c.cfg = cfg
	s := c.setting(k)
	if s.Source.Kind == userconfig.SourceDefault {
		fmt.Fprintf(c.stdout, "%s is unset: the default, %s, is in force.\n", k.Name, k.Default)
		return 0
	}
	fmt.Fprintf(c.stdout, "%s is unset from the file: %s is in force, from %s.\n", k.Name, s.Text(), s.Source)
	return 0
}

// sayOutranked says when the value just written is not the one in force,
// as when an environment variable set in the shell outranks the file.
func (c *configRun) sayOutranked(s userconfig.Setting) {
	switch s.Source.Kind {
	case userconfig.SourceEnv:
		fmt.Fprintf(c.stdout, "%s is set in your shell, and outranks the file: %s is in force.\n", s.Source.Name, s.Text())
	case userconfig.SourceForced:
		fmt.Fprintf(c.stdout, "It is forced off here (%s), whatever the file says.\n", s.Source.Name)
	case userconfig.SourceLegacy:
		fmt.Fprintf(c.stdout, "%s still holds %s, which wins until it is moved into the file.\n", s.Source.Name, s.Text())
	}
}

// path prints where the config file is: with resolved, only the file its
// links lead to; otherwise the path, the link's target, and whether it is
// managed. It loads no settings, so it works on a file that fails to load.
func (c *configRun) path(resolved bool) int {
	f, err := userconfig.Load(c.home)
	if f.Path == "" {
		fmt.Fprintln(c.stderr, "looprail: there is no home folder, so there is no config file")
		return 2
	}
	if resolved {
		fmt.Fprintln(c.stdout, f.Resolved)
		return 0
	}
	fmt.Fprintln(c.stdout, f.Path)
	if f.Resolved != f.Path {
		fmt.Fprintf(c.stdout, "  a link to %s\n", f.Resolved)
	}
	switch {
	case err != nil:
		printSettingsError(c.stderr, err)
		return 2
	case f.Managed:
		fmt.Fprintln(c.stdout, "  managed and read-only: root owns it, so change it where it is managed")
	case !f.Exists:
		fmt.Fprintln(c.stdout, "  not written yet: looprail config set makes it")
	}
	return 0
}

// edit opens the settings on screen, at key when one is named.
func (c *configRun) edit(args []string, stdin io.Reader) int {
	at := ""
	if len(args) == 1 {
		k, ok := c.key(args[0])
		if !ok {
			return 2
		}
		at = k.Name
	}
	in, out, ok := terminals(stdin, c.stdout)
	if !ok {
		fmt.Fprintln(c.stderr, "looprail: config edit needs a terminal; use looprail config set <key> <value>")
		return 2
	}
	return browseConfig(c, at, in, out)
}
