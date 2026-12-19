package spec

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/jq"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// RuntimeStarlark is the builtin runtime that runs a Starlark script inside
// looprail, through package scripting: the script defines def main(input):
// and returns the step's result.
const RuntimeStarlark = "starlark"

// RuntimeJQ is the builtin runtime that runs a jq filter inside looprail,
// through package jq: the filter takes the step's input and emits one value,
// the step's result.
const RuntimeJQ = "jq"

// builtinRuntimes holds the runtimes looprail provides itself, by name,
// which a script step may name besides a [runtimes.<name>] of its file
// (LRP-0047), each with the check its script passes when the file loads.
// Their names are reserved. A builtin runtime is added by registering it
// here, and its runner in package kinds.
var builtinRuntimes = map[string]func(name, text string) []string{
	RuntimeStarlark: checkStarlark,
	RuntimeJQ:       checkJQ,
}

// BuiltinRuntime tells whether looprail provides the runtime name itself.
func BuiltinRuntime(name string) bool {
	return builtinRuntimes[name] != nil
}

// checkStarlark compiles a Starlark script without running it, and says
// what is wrong with it, each problem with its line and column when it has
// them: a syntax error, a name it cannot reach, a load, or no main.
func checkStarlark(name, text string) []string {
	err := scripting.Validate(name, []byte(text))
	if err == nil {
		return nil
	}
	var se *scripting.Error
	if !errors.As(err, &se) || len(se.Diagnostics) == 0 {
		return []string{err.Error()}
	}
	out := make([]string, len(se.Diagnostics))
	for i, d := range se.Diagnostics {
		out[i] = d.Msg
		if d.Pos.Line != 0 {
			out[i] = fmt.Sprintf("line %d, column %d: %s", d.Pos.Line, d.Pos.Col, d.Msg)
		}
	}
	return out
}

// checkJQ parses and compiles a jq filter without running it, and says what
// is wrong with it: a syntax error with its line and column, a module, or a
// refused function it calls.
func checkJQ(_, text string) []string {
	if _, err := jq.Compile(text); err != nil {
		return []string{err.Error()}
	}
	return nil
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
			// The run's saved text may stand for it: see ContinuedScripts.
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
	if check := builtinRuntimes[s.Runtime]; check != nil {
		v.builtinScript(s, check)
		return
	}
	if r := v.f.Runtimes[s.Runtime]; r != nil {
		s.ExternalRuntime = r
		return
	}
	v.add(s.Field+".runtime", ruleScriptRuntime, s.Runtime, builtinRuntimesText())
}

// builtinScript has a builtin runtime check a script step's text, and fails
// the step with script-source at its script or file for each problem the
// runtime finds (LRP-0047). When the file loads to continue a run, a script
// file's text is checked only by File.ContinuedScripts, once the run's saved
// text, which a changed file never replaces, stands for it.
func (v *validator) builtinScript(s *Step, check func(name, text string) []string) {
	if s.ScriptFile != "" && v.f.inherited.continuing {
		s.continuedCheck = check
		return
	}
	v.errs = append(v.errs, s.builtinProblems(check)...)
}

// builtinProblems has a builtin runtime check the step's text, and gives
// each problem it finds as script-source at the step's script or file.
func (s *Step) builtinProblems(check func(name, text string) []string) Errors {
	if s.ScriptText == "" {
		return nil
	}
	field, name := s.Field+".script", "script"
	if s.ScriptFile != "" {
		field, name = s.Field+".file", s.ScriptFile
	}
	var errs Errors
	for _, problem := range check(name, s.ScriptText) {
		errs = append(errs, at(field, ruleScriptSource, fmt.Sprintf("the %s runtime rejects the script: %s", s.Runtime, problem)))
	}
	return errs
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

// ContinuedScripts finishes the checks of the script files of a file loaded
// to continue a run (Source.Continuing), once UseScripts has given them the
// run's saved text, through the looprails the file runs too. It reports, as
// script-source, each script file that could not be read and that no saved
// text stands for, and each problem a builtin runtime finds in the text a
// script file's step now runs.
func (f *File) ContinuedScripts() error {
	var errs Errors
	for _, s := range f.Steps {
		if s.Child != nil {
			if err := s.Child.ContinuedScripts(); err != nil {
				var cerrs Errors
				errors.As(err, &cerrs)
				fe := at(s.Field+".looprail", ruleRunInvalid, s.Looprail, err)
				fe.Looprail, fe.Nested = s.Looprail, cerrs
				errs = append(errs, fe)
			}
		}
		if s.unreadScript != "" {
			errs = append(errs, at(s.Field+".file", ruleScriptSource, s.unreadScript))
		} else if s.continuedCheck != nil {
			errs = append(errs, s.builtinProblems(s.continuedCheck)...)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}
