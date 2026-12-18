// Package catalog validates looprail files and lists the looprails of a
// project and of the home directory. looprail validate and list print what
// it finds, and so do the MCP tools. Where a looprail's logins stand it
// reads from the grants and records kept, and it never starts a harness.
package catalog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const (
	ScopeProject = "project"
	ScopeGlobal  = "global"
)

// LoadError is one load error as JSON: the same field and message the text
// output prints as "field: message", the rule it breaks and, for a run
// block whose looprail does not load, that looprail's own errors.
type LoadError struct {
	Field    string      `json:"field"`
	Message  string      `json:"message"`
	Rule     string      `json:"rule,omitempty"`
	Looprail string      `json:"loop,omitempty"`
	Errors   []LoadError `json:"errors,omitempty"`
}

func loadErrors(errs spec.Errors) []LoadError {
	out := make([]LoadError, len(errs))
	for i, e := range errs {
		out[i] = LoadError{Field: e.Field, Message: e.Msg, Rule: e.Rule, Looprail: e.Looprail, Errors: loadErrors(e.Nested)}
	}
	return out
}

// LoadAll loads the looprail at path and every looprail it runs, with run
// block paths relative to base, and returns what is wrong.
func LoadAll(path, base string) (*spec.File, spec.Errors) {
	f, err := spec.Load(path)
	if err == nil {
		err = f.LoadRuns(base)
	}
	if err == nil {
		return f, nil
	}
	var errs spec.Errors
	if !errors.As(err, &errs) {
		errs = spec.Errors{{Msg: err.Error()}}
	}
	return nil, errs
}

// Validation is what looprail validate reports for one file.
type Validation struct {
	File   string      `json:"file"`
	Valid  bool        `json:"valid"`
	Errors []LoadError `json:"errors"`

	errs spec.Errors
}

// Validate loads the looprail at path and every looprail it runs, with run
// block paths relative to base.
func Validate(path, base string) Validation {
	_, v := Load(path, base)
	return v
}

// Load is Validate with the file it loaded, for a command that reports the
// same errors and then works on the looprail.
func Load(path, base string) (*spec.File, Validation) {
	f, errs := LoadAll(path, base)
	return f, Validation{File: path, Valid: len(errs) == 0, Errors: loadErrors(errs), errs: errs}
}

func (v Validation) JSON() []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return append(b, '\n')
}

func (v Validation) Text() string {
	if v.Valid {
		return v.File + " is valid\n"
	}
	return fmt.Sprintf("%s is not valid:\n%s\n", v.File, v.ErrorText())
}

// ErrorText is the errors as Text prints them, without the line naming the
// file.
func (v Validation) ErrorText() string {
	return fmt.Sprint(v.errs)
}

// Listed is one looprail file found by List. A file that does not load has
// no description or inputs, and carries its errors. Its name is still its
// name field when that can be read, or else its file name, so it keeps the
// name from a file of another scope.
type Listed struct {
	Name        string         `json:"name,omitempty"`
	Description string         `json:"description,omitempty"`
	Scope       string         `json:"scope"`
	File        string         `json:"file"`
	Inputs      []events.Field `json:"inputs,omitempty"`
	Steps       []Step         `json:"steps,omitempty"`
	Clash       bool           `json:"clash,omitempty"`
	Errors      []LoadError    `json:"errors,omitempty"`
	// Login is needed, may-need or signed-in for a looprail that names a
	// server with auth, or runs one that does, and Servers those servers;
	// Logins sets them (LRP-0046). It is needed too when the record of a
	// harness of Harnesses, those its agents run on, says so.
	Login     string         `json:"login,omitempty"`
	Servers   []ServerLogin  `json:"servers,omitempty"`
	Harnesses []HarnessLogin `json:"harnesses,omitempty"`

	decls []spec.Input
	file  *spec.File
}

// Decls are the static inputs of a listed looprail that loads, as its file
// declares them.
func (l Listed) Decls() []spec.Input { return l.decls }

// Step is one step or looprail step of a listed looprail. A looprail step has kind
// run and no description.
type Step struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}

func steps(f *spec.File) []Step {
	out := make([]Step, len(f.Steps))
	for i, s := range f.Steps {
		out[i] = Step{Name: s.Name, Kind: s.Kind, Description: s.Description}
	}
	return out
}

type Clash struct {
	Name  string   `json:"name"`
	Files []string `json:"files"`
}

type Listing struct {
	Looprails []Listed `json:"loops"`
	Clashes   []Clash  `json:"clashes"`
}

// LooprailsDir is the looprails folder of a scope's directory.
func LooprailsDir(dir string) string {
	return filepath.Join(dir, ".agents", "looprails")
}

// Files lists the looprail files in dir, the .toml and .json files, and
// not those of its subfolders.
func Files(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".toml" && ext != ".json" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if st, err := os.Stat(path); err != nil || st.IsDir() {
			continue
		}
		out = append(out, path)
	}
	return out, nil
}

// scan lists the looprail files in dir, a scope's looprails folder. A
// folder that does not exist is an empty scope.
func scan(dir, scope, base string) ([]Listed, error) {
	paths, err := Files(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Listed
	for _, path := range paths {
		l := Listed{Scope: scope, File: path}
		f, errs := LoadAll(path, base)
		if errs != nil {
			l.Name, l.Errors = NameOf(path), loadErrors(errs)
		} else {
			l.Name, l.Description, l.Inputs, l.Steps, l.decls, l.file = f.Name, f.Description, events.Fields(f.Static), steps(f), f.Static, f
		}
		out = append(out, l)
	}
	return out, nil
}

// List finds the looprails of the project in dir and the global ones in
// home, or only the global ones. A name more than one file has is a clash.
func List(dir, home string, global bool) (Listing, error) {
	type place struct{ dir, scope string }
	places := []place{{LooprailsDir(home), ScopeGlobal}}
	project, _ := filepath.Abs(LooprailsDir(dir))
	if abs, _ := filepath.Abs(LooprailsDir(home)); !global && project != abs {
		places = append([]place{{LooprailsDir(dir), ScopeProject}}, places...)
	}
	res := Listing{Looprails: []Listed{}, Clashes: []Clash{}}
	for _, p := range places {
		found, err := scan(p.dir, p.scope, dir)
		if err != nil {
			return res, err
		}
		res.Looprails = append(res.Looprails, found...)
	}
	files := map[string][]string{}
	var names []string
	for _, l := range res.Looprails {
		if l.Name == "" {
			continue
		}
		if files[l.Name] == nil {
			names = append(names, l.Name)
		}
		files[l.Name] = append(files[l.Name], l.File)
	}
	for _, name := range names {
		if len(files[name]) > 1 {
			res.Clashes = append(res.Clashes, Clash{Name: name, Files: files[name]})
		}
	}
	for i, l := range res.Looprails {
		res.Looprails[i].Clash = len(files[l.Name]) > 1
	}
	return res, nil
}

// Match is one looprail file a bare name stands for, and the scope it is in.
type Match struct {
	Scope string
	File  string
}

// Find returns the looprail files of the project in dir and of the home that
// a bare name stands for: files whose name without .toml or .json is name,
// or whose name field is. Files that do not load still match, so run can
// report why.
func Find(name, dir, home string) ([]Match, error) {
	var out []Match
	seen := map[string]bool{}
	for _, p := range Places(dir, home) {
		paths, err := Files(p.Dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
			if stem != name && NameOf(path) != name || seen[path] {
				continue
			}
			seen[path] = true
			out = append(out, Match{Scope: p.Scope, File: path})
		}
	}
	return out, nil
}

// Place is a folder a bare name is looked up in, and its scope.
type Place struct {
	Scope string
	Dir   string
}

// Places are the folders Find looks a bare name up in, in order: the
// looprails folder of the project in dir, then the home's, left out when it
// is the project's.
func Places(dir, home string) []Place {
	project := Place{Scope: ScopeProject, Dir: LooprailsDir(dir)}
	global := Place{Scope: ScopeGlobal, Dir: LooprailsDir(home)}
	if sameDir(project.Dir, global.Dir) {
		return []Place{project}
	}
	return []Place{project, global}
}

func sameDir(a, b string) bool {
	a, _ = filepath.Abs(a)
	b, _ = filepath.Abs(b)
	return a == b
}

func (res Listing) JSON() []byte {
	b, _ := json.MarshalIndent(res, "", "  ")
	return append(b, '\n')
}

// WriteText writes the listing as looprail list prints it.
func (res Listing) WriteText(w io.Writer) {
	if len(res.Looprails) == 0 {
		fmt.Fprintln(w, "no looprails found")
		return
	}
	for _, l := range res.Looprails {
		if l.Errors != nil {
			fmt.Fprintf(w, "%s (%s) is not valid:\n", l.File, l.Scope)
			for _, line := range errorLines(l.Errors) {
				fmt.Fprintf(w, "  %s\n", line)
			}
			continue
		}
		fmt.Fprintf(w, "%s (%s) %s\n", l.Name, l.Scope, l.File)
		if l.Description != "" {
			fmt.Fprintf(w, "  %s\n", l.Description)
		}
		for _, in := range l.decls {
			fmt.Fprintf(w, "  input %s: %s\n", in.Name, DescribeInput(in))
			if in.Description != "" {
				fmt.Fprintf(w, "    %s\n", in.Description)
			}
		}
		for _, s := range l.Steps {
			fmt.Fprintf(w, "  step %s (%s)\n", s.Name, s.Kind)
			if s.Description != "" {
				fmt.Fprintf(w, "    %s\n", s.Description)
			}
		}
	}
	for _, c := range res.Clashes {
		fmt.Fprintf(w, "clash: %s is the name of %s\n", c.Name, strings.Join(c.Files, " and "))
	}
}

func errorLines(errs []LoadError) []string {
	var lines []string
	for _, e := range errs {
		text := e.Message
		if e.Field != "" {
			text = e.Field + ": " + text
		}
		lines = append(lines, strings.Split(text, "\n")...)
	}
	return lines
}

// DescribeInput is an input's schema, and whether it is required or its
// default, as list prints it.
func DescribeInput(in spec.Input) string {
	d := in.Schema.Describe()
	if in.Default == nil {
		return d + ", required"
	}
	return fmt.Sprintf("%s, default %v", d, in.Default)
}

// NameOf is the name of a looprail file read cheaply, without loading or
// checking it: its [metadata] name, or its file name when that cannot be
// read.
func NameOf(path string) string {
	var f struct {
		Metadata struct {
			Name string `toml:"name" json:"name"`
		} `toml:"metadata" json:"metadata"`
	}
	if data, err := os.ReadFile(path); err == nil {
		if strings.EqualFold(filepath.Ext(path), ".json") {
			json.Unmarshal(data, &f)
		} else {
			toml.Unmarshal(data, &f)
		}
	}
	if strings.TrimSpace(f.Metadata.Name) != "" {
		return f.Metadata.Name
	}
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}
