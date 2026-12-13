package operator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

const scriptExt = ".star"

var scriptName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func checkScriptName(name string) error {
	if !scriptName.MatchString(name) {
		return fmt.Errorf("script name %q: %w: a name is letters, digits, - and _", name, ErrEscapes)
	}
	return nil
}

// ScriptPath is the path of scripts/<name>.star.
func (f *Folder) ScriptPath(name string) (string, error) {
	if err := checkScriptName(name); err != nil {
		return "", err
	}
	return f.Path(scriptsDir + "/" + name + scriptExt)
}

// ScriptRunPath is the path of scripts/<name>.<n>.json, the record of the
// script's run n.
func (f *Folder) ScriptRunPath(name string, n int) (string, error) {
	if err := checkScriptName(name); err != nil {
		return "", err
	}
	return f.Path(scriptsDir + "/" + runsOf(name).name(n))
}

func runsOf(name string) numbered { return numbered{prefix: name + ".", suffix: ".json"} }

// WriteScript saves a script's source, its secrets hidden, to
// scripts/<name>.star, replacing an earlier one of that name, and returns
// its path. WithSecrets gives the source back to run.
func (f *Folder) WriteScript(name, source string) (string, error) {
	p, err := f.ScriptPath(name)
	if err != nil {
		return "", err
	}
	if _, err := f.mkdir(scriptsDir); err != nil {
		return "", err
	}
	return p, fsx.Replace(p, []byte(f.hidden(source)), fsx.Options{})
}

// WithSecrets is a saved script's source with each [env.NAME] whose NAME
// is one of secrets replaced by value(NAME), so the script runs with the
// secret it was written with while its file keeps it hidden. Any other
// [env.X] stays as it is. The value is escaped as the body of a Starlark
// string literal, so a placeholder in one, quoted with ' or " and single or
// triple, holds the value exactly, whatever quotes, backslashes or line
// breaks it has; a raw string (r"…") keeps the escapes as written. empty
// names, once each and in the order they first appear, the secrets put in
// whose value is empty or unset, so the script ran without them.
func WithSecrets(source string, secrets []string, value func(string) string) (src string, empty []string) {
	src = hiddenSecret.ReplaceAllStringFunc(source, func(m string) string {
		name := hiddenSecret.FindStringSubmatch(m)[1]
		if !slices.Contains(secrets, name) {
			return m
		}
		v := value(name)
		if v == "" && !slices.Contains(empty, name) {
			empty = append(empty, name)
		}
		return starlarkEscape(v)
	})
	return src, empty
}

// starlarkEscape is s as the body of a Starlark string literal: a
// backslash, either quote and every ASCII control character are escaped,
// and every other byte is kept.
func starlarkEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' || c == '"' || c == '\'':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ReadScript reads scripts/<name>.star.
func (f *Folder) ReadScript(name string) (string, error) {
	p, err := f.ScriptPath(name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	return string(b), err
}

// ScriptRun is one run of a script: the input it was given and its result,
// or the error that ended it.
type ScriptRun struct {
	Input  json.RawMessage `json:"input"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// RecordScriptRun writes a run of the script name, its secrets hidden, to
// the next scripts/<name>.<n>.json, and returns n.
func (f *Folder) RecordScriptRun(name string, run ScriptRun) (int, error) {
	if err := checkScriptName(name); err != nil {
		return 0, err
	}
	run.Input, run.Result, run.Error = f.hiddenJSON(run.Input), f.hiddenJSON(run.Result), f.hidden(run.Error)
	b, err := json.Marshal(run)
	if err != nil {
		return 0, err
	}
	dir, err := f.mkdir(scriptsDir)
	if err != nil {
		return 0, err
	}
	return createNumbered(dir, runsOf(name), append(b, '\n'))
}

// hiddenJSON is v with the folder's secrets hidden. A secret hidden from
// a bare JSON token, such as a number, leaves text that is not JSON: that
// text is kept as a JSON string. Empty stays empty.
func (f *Folder) hiddenJSON(v json.RawMessage) json.RawMessage {
	if len(v) == 0 {
		return v
	}
	text := f.hidden(string(v))
	if json.Valid([]byte(text)) {
		return json.RawMessage(text)
	}
	b, _ := json.Marshal(text)
	return b
}

// ReadScriptRun reads scripts/<name>.<n>.json.
func (f *Folder) ReadScriptRun(name string, n int) (ScriptRun, error) {
	p, err := f.ScriptRunPath(name, n)
	if err != nil {
		return ScriptRun{}, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ScriptRun{}, err
	}
	var run ScriptRun
	if err := json.Unmarshal(b, &run); err != nil {
		return ScriptRun{}, fmt.Errorf("%s: %w", filepath.Base(p), err)
	}
	return run, nil
}

// Script is a saved script and the numbers of its recorded runs, in order.
type Script struct {
	Name string `json:"name"`
	Runs []int  `json:"runs,omitempty"`
}

// Scripts lists the saved scripts by name, each with its runs.
func (f *Folder) Scripts() ([]Script, error) {
	entries, err := os.ReadDir(filepath.Join(f.root, scriptsDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), scriptExt); ok && scriptName.MatchString(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	out := make([]Script, 0, len(names))
	for _, name := range names {
		s := Script{Name: name}
		for _, e := range entries {
			if n, ok := runsOf(name).number(e.Name()); ok {
				s.Runs = append(s.Runs, n)
			}
		}
		slices.Sort(s.Runs)
		out = append(out, s)
	}
	return out, nil
}
