package spec

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// builtinRuntimes holds the runtimes looprail provides itself, by name,
// which a script step may name besides a [runtimes.<name>] of its file
// (LRP-0047). Their names are reserved. A builtin runtime is added by
// registering it here; looprail provides none yet.
var builtinRuntimes = map[string]bool{}

// BuiltinRuntime tells whether looprail provides the runtime name itself.
func BuiltinRuntime(name string) bool {
	return builtinRuntimes[name]
}

// BuiltinRuntimes lists the names of the builtin runtimes, sorted.
func BuiltinRuntimes() []string {
	return sortedKeys(builtinRuntimes)
}

// runtimes checks the [runtimes.<name>] tables of the file: each name, and
// each command, which it keeps as a list of strings.
func (v *validator) runtimes() {
	for _, name := range sortedKeys(v.f.Runtimes) {
		r := v.f.Runtimes[name]
		field := "runtimes." + tmpl.QuoteName(name)
		switch {
		case badName(name):
			v.add(field, ruleRuntimesName, "a runtime's name must not be empty or hold \", { or }")
		case BuiltinRuntime(name):
			v.add(field, ruleRuntimesName, fmt.Sprintf("%q is the name of a builtin runtime", name))
		}
		command, problem := runtimeCommand(r.RawCommand)
		if problem != "" {
			v.add(field+".command", ruleRuntimesTable, problem)
			continue
		}
		r.Command = command
	}
}

// runtimeCommand reads a runtime's command as a list of strings whose first
// is not blank, or says what is wrong with it.
func runtimeCommand(raw any) ([]string, string) {
	if raw == nil {
		return nil, "is required; give the command and its arguments, such as [\"python3\", \"-I\"]"
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, "must be a list of strings, the command and its arguments"
	}
	if len(list) == 0 {
		return nil, "is empty; give the command and its arguments"
	}
	out := make([]string, len(list))
	for i, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil, fmt.Sprintf("entry %d is not a string", i)
		}
		out[i] = s
	}
	if strings.TrimSpace(out[0]) == "" {
		return nil, "its first entry, the command, is blank"
	}
	return out, ""
}

// script checks a script step's source and runtime, and reads the file it
// names.
func (v *validator) script(s *Step) {
	switch {
	case s.Script == "" && s.ScriptFile == "":
		v.add(s.Field, ruleScriptSource, "needs script, the script's text, or file, the path of a file that holds it")
	case s.Script != "" && s.ScriptFile != "":
		v.add(s.Field+".file", ruleScriptSource, "a script step sets script or file, not both")
	case s.ScriptFile != "":
		path := s.ScriptFile
		if !filepath.IsAbs(path) {
			path = filepath.Join(v.f.Dir, path)
		}
		s.ScriptPath = Resolved(path)
		b, err := os.ReadFile(path)
		if err != nil && v.f.inherited.continuing {
			// The run's saved text may stand for it: see UnreadScripts.
			s.unreadScript = err.Error()
			break
		}
		if err != nil {
			v.add(s.Field+".file", ruleScriptSource, err.Error())
			break
		}
		s.ScriptText = string(b)
		v.f.scripts[s.ScriptPath] = s.ScriptText
	case strings.TrimSpace(s.Script) == "":
		v.add(s.Field+".script", ruleScriptSource, "is blank")
	default:
		s.ScriptText = s.Script
	}
	if s.Runtime == "" {
		return
	}
	if r := v.f.Runtimes[s.Runtime]; r != nil {
		s.ExternalRuntime = r
		return
	}
	if !BuiltinRuntime(s.Runtime) {
		v.add(s.Field+".runtime", ruleScriptRuntime, s.Runtime, builtinRuntimesText())
	}
}

func builtinRuntimesText() string {
	names := BuiltinRuntimes()
	if len(names) == 0 {
		return "looprail provides none"
	}
	return "looprail provides " + joinOr(names)
}

// unusedRuntimes reports the runtimes no script step of the file names. A
// runtime is the file's own, so a looprail it runs never names it.
func (v *validator) unusedRuntimes() {
	for _, name := range sortedKeys(v.f.Runtimes) {
		if !slices.ContainsFunc(v.f.Steps, func(s *Step) bool { return s.Kind == KindScript && s.Runtime == name }) {
			v.add("runtimes."+tmpl.QuoteName(name), ruleRuntimesUnused, name)
		}
	}
}

// scriptRefs checks the templates in every string of a script step's
// input, which may reference neither env nor what the step cannot see.
func (v *validator) scriptRefs(sc scope, field string, value any) {
	switch value := value.(type) {
	case string:
		t, err := tmpl.Parse(value)
		if err != nil {
			v.errs = append(v.errs, atErr(field, "", err))
			return
		}
		for _, r := range t.Refs() {
			if r.Parts[0] == EnvNamespace {
				v.add(field, ruleScriptInput, fmt.Sprintf("{{ %s }}: a script step's input may not reference env", r))
				continue
			}
			if _, err := v.resolve(sc, r); err != nil {
				v.add(field, ruleScriptInput, fmt.Sprintf("{{ %s }}: %v", r, err))
			}
		}
		sc.step.templates = append(sc.step.templates, t)
	case map[string]any:
		for _, k := range sortedKeys(value) {
			v.scriptRefs(sc, field+"."+tmpl.QuoteName(k), value[k])
		}
	case []any:
		for i, e := range value {
			v.scriptRefs(sc, fmt.Sprintf("%s[%d]", field, i), e)
		}
	case []map[string]any:
		for i, e := range value {
			v.scriptRefs(sc, fmt.Sprintf("%s[%d]", field, i), e)
		}
	}
}

// ScriptInputValue is the step's input as written, {} when it sets none.
func (s *Step) ScriptInputValue() any {
	if s.ScriptInput == nil {
		return map[string]any{}
	}
	return s.ScriptInput
}

// Scripts lists the text of every script file the file and the looprails
// it runs read, by its Resolved path.
func (f *File) Scripts() map[string]string {
	out := maps.Clone(f.scripts)
	if out == nil {
		out = map[string]string{}
	}
	for _, s := range f.Steps {
		if s.Child != nil {
			maps.Copy(out, s.Child.Scripts())
		}
	}
	return out
}

// UseScripts has every script step that reads a file run the text saved
// holds for its path, as a run first loaded it, in place of the text the
// file holds now, through the looprails the file runs too (LRP-0047). A
// path saved does not hold keeps its text.
func (f *File) UseScripts(saved map[string]string) {
	for _, s := range f.Steps {
		if s.Child != nil {
			s.Child.UseScripts(saved)
		}
		if s.ScriptPath == "" {
			continue
		}
		if text, ok := saved[s.ScriptPath]; ok {
			if f.scripts == nil {
				f.scripts = map[string]string{}
			}
			s.ScriptText, s.unreadScript = text, ""
			f.scripts[s.ScriptPath] = text
		}
	}
}

// UnreadScripts reports, as script-source, each script file that could not
// be read when the file loaded to continue a run (Source.Continuing) and
// that no saved text, given to UseScripts, stands for, through the
// looprails the file runs too.
func (f *File) UnreadScripts() error {
	var errs Errors
	for _, s := range f.Steps {
		if s.Child != nil {
			if err := s.Child.UnreadScripts(); err != nil {
				var cerrs Errors
				errors.As(err, &cerrs)
				fe := at(s.Field+".looprail", ruleRunInvalid, s.Looprail, err)
				fe.Looprail, fe.Nested = s.Looprail, cerrs
				errs = append(errs, fe)
			}
		}
		if s.unreadScript != "" {
			errs = append(errs, at(s.Field+".file", ruleScriptSource, s.unreadScript))
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}
