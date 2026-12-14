package userconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
)

// The names under the home.
const (
	dirName  = ".looprail"
	fileName = "config.toml"
	lockName = "config.lock"
)

// Path is the config file of home.
func Path(home string) string { return filepath.Join(home, dirName, fileName) }

// ShownPath is the config file as a person reads it, ~/.looprail/config.toml.
const ShownPath = "~/" + dirName + "/" + fileName

// File is the config file as loaded: its values, and those of an older
// file not yet moved into it.
type File struct {
	Home string
	// Path is the file under the home, and Resolved the file its links lead
	// to; Shown is Resolved with ~ for the home.
	Path, Resolved, Shown string
	Exists                bool
	// Managed is a file owned by root that nobody else can write, such as
	// one in the nix store: it is read, and never written.
	Managed bool
	// Warnings are said once on stderr by a command that loads settings,
	// such as an older notify file that is ignored.
	Warnings []string

	values map[string]any
	legacy map[string]legacyValue
	src    []byte
	// pending are the older files that still have something to move.
	pending legacyFiles
}

// legacyValue is a value of an older file not yet moved into the config
// file, which counts as the file's until it is.
type legacyValue struct {
	value any
	path  string
}

// Load reads home's config file, checking its owner and mode, and the older
// files not yet moved into it. It writes nothing. A home of "" has no file.
// On an error, the File still names the path.
func Load(home string) (*File, error) {
	f := &File{Home: home, values: map[string]any{}, legacy: map[string]legacyValue{}}
	if home == "" {
		return f, nil
	}
	f.Path = Path(home)
	l, err := locate(home, f.Path)
	f.Resolved, f.Shown, f.Exists = l.resolved, l.shown, l.exists
	if err != nil {
		return f, err
	}
	if l.exists {
		if f.src, err = readChecked(&l); err != nil {
			return f, err
		}
		f.Managed = l.managed
		var warnings []string
		if f.values, warnings, err = decode(f.Shown, f.src); err != nil {
			return f, err
		}
		f.Warnings = append(f.Warnings, warnings...)
	}
	f.readLegacy()
	return f, nil
}

// readChecked reads the file l found, checking the file it opened, so the
// file cannot be swapped between the check and the read.
func readChecked(l *located) ([]byte, error) {
	fh, err := os.OpenFile(l.resolved, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, &Error{Path: l.shown, Problem: "cannot be read: " + err.Error()}
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil {
		return nil, &Error{Path: l.shown, Problem: "cannot be read: " + err.Error()}
	}
	if err := l.check(fi); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(fh)
	if err != nil {
		return nil, &Error{Path: l.shown, Problem: "cannot be read: " + err.Error()}
	}
	return data, nil
}

// decode reads src against the schema: an unknown table or key, or a value
// of the wrong type, is an error at its line and column. A retired flag is
// left out, with a warning that says how to remove it.
func decode(shown string, src []byte) (map[string]any, []string, error) {
	var raw map[string]any
	if _, err := toml.Decode(string(src), &raw); err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return nil, nil, &Error{Path: shown, Line: pe.Position.Line, Col: pe.Position.Col, Problem: pe.Message}
		}
		return nil, nil, &Error{Path: shown, Problem: err.Error()}
	}
	values := map[string]any{}
	var warnings []string
	at := func(section, field, problem string) error {
		line, col := position(src, section, field)
		return &Error{Path: shown, Line: line, Col: col, Problem: problem}
	}
	for _, section := range slices.Sorted(maps.Keys(raw)) {
		if !slices.Contains(Sections(), section) {
			problem := fmt.Sprintf("[%s] is not a table of the config file; its tables are %s", section, strings.Join(Sections(), ", "))
			for _, s := range Sections() {
				if distance(strings.ToLower(section), s) <= 2 {
					problem = fmt.Sprintf("[%s] is not a table of the config file; did you mean [%s]?", section, s)
					break
				}
			}
			return nil, nil, at(section, "", problem)
		}
		table, ok := raw[section].(map[string]any)
		if !ok {
			return nil, nil, at(section, "", fmt.Sprintf("%s is a table, [%s], not %s", section, section, tomlType(raw[section])))
		}
		for _, field := range slices.Sorted(maps.Keys(table)) {
			name := section + "." + field
			k, ok := Lookup(name)
			if line, retired := Retired(name); !ok && retired {
				warnings = append(warnings, line)
				continue
			}
			if !ok {
				return nil, nil, at(section, field, UnknownKey(name).Error())
			}
			if err := k.Check(table[field]); err != nil {
				return nil, nil, at(section, field, err.Error())
			}
			values[name] = table[field]
		}
	}
	return values, warnings, nil
}

// position is the line and column of a table's header, or of a key, in src;
// 0, 0 when it is not found.
func position(src []byte, section, field string) (line, col int) {
	current := ""
	for i, text := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimSpace(text)
		indent := len(text) - len(strings.TrimLeft(text, " \t"))
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}
		if trimmed[0] == '[' {
			current = unquote(strings.Trim(strings.TrimSpace(strings.SplitN(trimmed, "#", 2)[0]), "[] \t"))
			if field == "" && current == section {
				return i + 1, indent + 1
			}
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		full := unquote(strings.TrimSpace(key))
		if current != "" {
			full = current + "." + full
		}
		if full == section+"."+field || field == "" && strings.HasPrefix(full, section+".") || full == section && field == "" {
			return i + 1, indent + 1
		}
	}
	return 0, 0
}

func unquote(s string) string {
	parts := strings.Split(s, ".")
	for i, p := range parts {
		parts[i] = strings.Trim(strings.TrimSpace(p), `"'`)
	}
	return strings.Join(parts, ".")
}

// Value is the file's own value of name, and where it came from: the file,
// or an older file not yet moved into it. A key of the file wins over the
// older file, but an older telemetry off beats telemetry.enabled = true.
func (f *File) Value(name string) (any, Source, bool) {
	v, inFile := f.values[name]
	l, inLegacy := f.legacy[name]
	switch {
	case inLegacy && name == "telemetry.enabled" && l.value == false && v != false:
		return false, Source{Kind: SourceLegacy, Name: l.path}, true
	case inFile:
		return v, Source{Kind: SourceFile}, true
	case inLegacy:
		return l.value, Source{Kind: SourceLegacy, Name: l.path}, true
	}
	return nil, Source{}, false
}

// Bool is the file's boolean name, when it has one.
func (f *File) Bool(name string) (value, ok bool) {
	v, _, ok := f.Value(name)
	b, isBool := v.(bool)
	return b, ok && isBool
}

// String is the file's string name, when it has one.
func (f *File) String(name string) (string, bool) {
	v, _, ok := f.Value(name)
	s, isString := v.(string)
	return s, ok && isString
}

// Notify is the notifier's settings the file holds.
func (f *File) Notify() notify.File {
	var n notify.File
	if on, ok := f.Bool("notify.enabled"); ok {
		n.Enabled = &on
	}
	if events, ok := f.String("notify.events"); ok {
		n.Events = &events
	}
	n.Detail, _ = f.Bool("notify.detail")
	n.Command, _ = f.String("notify.command")
	return n
}

// KindLimits are the global caps the file sets, by kind.
func (f *File) KindLimits() map[string]int {
	out := map[string]int{}
	for _, k := range Keys {
		if k.Section() != "global_limits" {
			continue
		}
		if v, _, ok := f.Value(k.Name); ok {
			if n, isInt := v.(int64); isInt {
				out[k.Field()] = int(n)
			}
		}
	}
	return out
}

// RunDir is the runs folder the file names, with ~ for the home, or "".
func (f *File) RunDir() string {
	dir, ok := f.String("run.dir")
	if !ok {
		return ""
	}
	return ExpandHome(f.Home, dir)
}

// ExpandHome is path with a leading ~ made home.
func ExpandHome(home, path string) string {
	if home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}

// RunDir is the runs folder home's config file names, or "" when it names
// none or cannot be read: a command that loads settings stops on a bad file
// on its own.
func RunDir(home string) string {
	f, err := Load(home)
	if err != nil {
		return ""
	}
	return f.RunDir()
}

// HasKey says whether the config file itself sets name.
func (f *File) HasKey(name string) bool {
	_, ok := f.values[name]
	return ok
}

// Text is the file's text, as it was loaded.
func (f *File) Text() []byte { return bytes.Clone(f.src) }

// FirstPage is the page web.first_page names in home's config file, with
// LOOPRAIL_WEB_FIRST_PAGE, which getenv reads, over it: FirstPageSimple,
// the default, or FirstPageExpert. A file that does not load, or a value
// that is neither, is an error that says so.
func FirstPage(home string, getenv func(string) string) (string, error) {
	f, err := Load(home)
	if err != nil {
		return "", err
	}
	k, _ := Lookup("web.first_page")
	s := f.Setting(k, Environment{Getenv: getenv})
	v, ok := s.Value.(string)
	if !ok {
		return FirstPageSimple, nil
	}
	if err := k.Check(v); err != nil {
		if s.Source.Kind == SourceEnv {
			return "", fmt.Errorf("%s=%s: %w", EnvFirstPage, v, err)
		}
		return "", err
	}
	return v, nil
}
