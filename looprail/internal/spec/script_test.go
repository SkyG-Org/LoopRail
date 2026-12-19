package spec

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	scriptTop  = "[metadata]\nspec_version = \"1.2.7\"\nname = \"x\"\n"
	scriptStep = "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"helper\"\n"
	helper     = "\n[runtimes.helper]\ncommand = [\"python3\", \"-I\"]\n"
)

// Each load rule of LRP-0047 fails a file that breaks it, at its field.
func TestScriptLoadRules(t *testing.T) {
	for _, c := range []struct {
		name, text, rule, field string
	}{
		{"no source", scriptTop + scriptStep + helper, "script-source", "step.count"},
		{"both sources", scriptTop + scriptStep + "script = \"x\"\nfile = \"x.py\"\n" + helper, "script-source", "step.count.file"},
		{"blank script", scriptTop + scriptStep + "script = \" \\n \"\n" + helper, "script-source", "step.count.script"},
		{"unread file", scriptTop + scriptStep + "file = \"scripts/missing\"\n" + helper, "script-source", "step.count.file"},
		{"no such runtime", scriptTop + "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"anything\"\nscript = \"x\"\n", "script-runtime", "step.count.runtime"},
		{"env in input", scriptTop + scriptStep + "script = \"x\"\ninput = { a = [\"{{ env.TOKEN }}\"] }\n" + helper, "script-input", "step.count.input.a[0]"},
		{"unknown input", scriptTop + scriptStep + "script = \"x\"\ninput = \"{{ inputs.nope }}\"\n" + helper, "script-input", "step.count.input"},
		{"unneeded step", scriptTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\n" + scriptStep + "script = \"x\"\ninput = { s = \"{{ steps.a.status }}\" }\n" + helper, "script-input", "step.count.input.s"},
		{"runtime name", scriptTop + "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"a}\"\nscript = \"x\"\n\n[runtimes.\"a}\"]\ncommand = [\"x\"]\n", "runtimes-name", `runtimes."a}"`},
		{"no command", scriptTop + scriptStep + "script = \"x\"\n\n[runtimes.helper]\n", "runtimes-table", "runtimes.helper.command"},
		{"other key", scriptTop + scriptStep + "script = \"x\"\n" + helper + "cwd = \"/\"\n", "runtimes-table", "runtimes.helper.cwd"},
		{"command not strings", scriptTop + scriptStep + "script = \"x\"\n\n[runtimes.helper]\ncommand = [\"python3\", 3]\n", "runtimes-table", "runtimes.helper.command"},
		{"blank command", scriptTop + scriptStep + "script = \"x\"\n\n[runtimes.helper]\ncommand = [\"\"]\n", "runtimes-table", "runtimes.helper.command"},
		{"unused runtime", scriptTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\n" + helper, "runtimes-unused", "runtimes.helper"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := parse(t, c.text)
			var errs Errors
			if !errors.As(err, &errs) {
				t.Fatalf("got %v, want it to fail %s", err, c.rule)
			}
			for _, fe := range errs {
				if fe.Rule != c.rule || fe.Field != c.field {
					t.Errorf("error %s (%s), want only %s at %s", fe.Error(), fe.Rule, c.rule, c.field)
				}
			}
		})
	}
}

// A script step's input holds any value, while a human step keeps the
// decoder's own errors and unknown keys for its input.
func TestInputDecodesByKind(t *testing.T) {
	f, err := parse(t, scriptTop+scriptStep+"script = \"x\"\ninput = [1, \"{{ state.n }}\", { a = true }]\n"+helper+"\n[state.n]\ndescription = \"N.\"\nschema = { type = \"integer\" }\n")
	if err != nil {
		t.Fatal(err)
	}
	if in, ok := f.Steps[0].ScriptInput.([]any); !ok || len(in) != 3 {
		t.Errorf("input %#v, want the list as written", f.Steps[0].ScriptInput)
	}
	if _, err := parse(t, scriptTop+scriptStep+"script = \"x\"\ninput = { d = 2026-01-02 }\n"+helper); err != nil {
		t.Errorf("a date in input: %v, want it to load", err)
	}
	human := scriptTop + "\n[[step.h]]\nkind = \"human\"\ndescription = \"Asks.\"\nask = \"?\"\n"
	if _, err := parse(t, human+"input = { kind = \"text\", nope = 1 }\n"); err == nil || !strings.Contains(err.Error(), `step.h.input.nope: "nope" is not a field of input`) {
		t.Errorf("got %v, want the unknown key of a human input", err)
	}
	if _, err := parse(t, human+"input = \"text\"\n"); err == nil || !strings.Contains(err.Error(), "step.h.input") {
		t.Errorf("got %v, want a type error at a human step's input", err)
	}
	if _, err := parse(t, scriptTop+"\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\ninput = { kind = \"text\" }\n"); err == nil || !strings.Contains(err.Error(), "step.a.input: a shell step has no input") {
		t.Errorf("got %v, want a shell step to have no input", err)
	}
}

// A file of spec 1.2.6 loads as before, and fails to load where it uses
// what LRP-0047 brings in.
func TestScriptNeedsSpec127(t *testing.T) {
	old := strings.Replace(scriptTop, "1.2.7", "1.2.6", 1)
	if _, err := parse(t, old+"\n[limits.shell]\nmax_parallel = 2\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\n"); err != nil {
		t.Fatalf("a 1.2.6 file: %v", err)
	}
	_, err := parse(t, old+"\n[limits.script]\nmax_parallel = 2\n"+scriptStep+"script = \"x\"\n"+helper)
	for _, field := range []string{"step.count.kind", "step.count.runtime", "runtimes", "limits.script"} {
		if err == nil || !strings.Contains(err.Error(), field+": ") || !strings.Contains(err.Error(), "needs spec_version 1.2.7") {
			t.Errorf("got %v, want %s to need 1.2.7", err, field)
		}
	}
}

// A script file is read at load, and a run that continues runs the text
// it saved, not the file as it is now.
func TestScriptFileTextIsKeptForAContinuedRun(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scripts", "x")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := []byte(scriptTop + scriptStep + "file = \"scripts/x\"\n" + helper + "\n[limits.script]\nmax_parallel = 2\n")
	f, err := Parse(text, Source{Path: "x.toml", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	saved := f.Scripts()
	if s := f.Steps[0]; s.ScriptText != "first" || saved[s.ScriptPath] != "first" || s.ExternalRuntime == nil || !s.StartsProcess() {
		t.Fatalf("step %+v, scripts %v", s, saved)
	}
	if f.Limits["script"] != 2 || f.Steps[0].LimitKey() != "script" || f.Steps[0].KindLimit() != KindLimitScript {
		t.Errorf("limits %v, key %q, kind limit %q", f.Limits, f.Steps[0].LimitKey(), f.Steps[0].KindLimit())
	}
	if err := os.WriteFile(path, []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}
	again, err := Parse(text, Source{Path: "x.toml", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if again.Steps[0].ScriptText != "second" {
		t.Fatalf("a new load reads %q", again.Steps[0].ScriptText)
	}
	again.UseScripts(saved)
	if again.Steps[0].ScriptText != "first" || again.Scripts()[again.Steps[0].ScriptPath] != "first" {
		t.Errorf("a continued run runs %q, want the text it first loaded", again.Steps[0].ScriptText)
	}
}

// --kind-limit and --limit take script, as the user config's
// global_limits.script does.
func TestScriptLimitKeysParse(t *testing.T) {
	if k, n, err := ParseKindLimit("script=1"); err != nil || k != KindLimitScript || n != 1 {
		t.Errorf("--kind-limit script=1: %q %d %v", k, n, err)
	}
	if k, n, err := ParseLimit("script=2"); err != nil || k != "script" || n != 2 {
		t.Errorf("--limit script=2: %q %d %v", k, n, err)
	}
	if DefaultKindLimits(3)[KindLimitScript] != 12 || DefaultKindLimits(0)[KindLimitScript] != 4 {
		t.Errorf("default script kind limits %v", DefaultKindLimits(3))
	}
}

// starlarkStep is a script step on the builtin runtime starlark.
const starlarkStep = "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"starlark\"\n"

// A script step on the builtin runtime starlark loads with no table of the
// file, starts no process, and keeps to the script limits.
func TestAStarlarkScriptLoads(t *testing.T) {
	f, err := parse(t, scriptTop+starlarkStep+"script = '''\ndef main(input):\n    return {\"total\": len(input[\"issues\"])}\n'''\n")
	if err != nil {
		t.Fatal(err)
	}
	s := f.Steps[0]
	if !BuiltinRuntime(RuntimeStarlark) || s.ExternalRuntime != nil || s.StartsProcess() {
		t.Errorf("step %+v: want it on the builtin runtime, starting no process", s)
	}
	if s.LimitKey() != "script" || s.KindLimit() != KindLimitScript {
		t.Errorf("limit key %q, kind limit %q; want script for both", s.LimitKey(), s.KindLimit())
	}
}

// The starlark runtime rejects at load a script with a syntax error, no
// main, or a load, with script-source at its script or file, naming the
// line and the column; a table cannot take its name.
func TestStarlarkLoadRules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.star"), []byte("def main(input):\n    return (\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, text, rule, field, want string
	}{
		{"syntax", starlarkStep + "script = '''\ndef main(input)\n    return 1\n'''\n", "script-source", "step.count.script", "the starlark runtime rejects the script: line 2, column 1: got newline, want ':'"},
		{"no main", starlarkStep + "script = \"def other(input):\\n    return 1\\n\"\n", "script-source", "step.count.script", "script must define def main(input)"},
		{"load", starlarkStep + "script = '''\nload(\"x.star\", \"y\")\ndef main(input):\n    return 1\n'''\n", "script-source", "step.count.script", "line 1, column 1: load is not allowed"},
		{"file", starlarkStep + "file = \"bad.star\"\n", "script-source", "step.count.file", "line 3, column 1: "},
		{"table", starlarkStep + "script = \"def main(input):\\n    return 1\\n\"\n\n[runtimes.starlark]\ncommand = [\"python3\"]\n", "runtimes-name", "runtimes.starlark", `"starlark" is the name of a builtin runtime`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(scriptTop+c.text), Source{Path: "x.toml", Dir: dir})
			var errs Errors
			if !errors.As(err, &errs) || len(errs) == 0 {
				t.Fatalf("got %v, want it to fail %s", err, c.rule)
			}
			for _, fe := range errs {
				if fe.Rule != c.rule || fe.Field != c.field || !strings.Contains(fe.Error(), c.want) {
					t.Errorf("error %s (%s), want only %s at %s holding %q", fe.Error(), fe.Rule, c.rule, c.field, c.want)
				}
			}
		})
	}
}

// A file loaded to continue a run checks a starlark script file's text only
// once the run's saved text stands for it: a file changed since that no
// longer compiles never fails the load, and the text the run keeps is
// checked.
func TestStarlarkContinuedFileChecksTheSavedText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "count.star")
	if err := os.WriteFile(path, []byte("def main(input)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := []byte(scriptTop + starlarkStep + "file = \"count.star\"\n")
	load := func() *File {
		t.Helper()
		f, err := Parse(text, Source{Path: "x.toml", Dir: dir, Continuing: true})
		if err != nil {
			t.Fatalf("continued load: %v", err)
		}
		return f
	}
	f := load()
	f.UseScripts(map[string]string{f.Steps[0].ScriptPath: "def main(input):\n    return 1\n"})
	if err := f.ContinuedScripts(); err != nil {
		t.Errorf("with valid saved text: %v", err)
	}
	f = load()
	f.UseScripts(map[string]string{})
	err := f.ContinuedScripts()
	var errs Errors
	if !errors.As(err, &errs) || len(errs) != 1 || errs[0].Rule != "script-source" || errs[0].Field != "step.count.file" {
		t.Errorf("with no saved text: got %v, want script-source at step.count.file", err)
	}
}

// jqStep is a script step on the builtin runtime jq.
const jqStep = "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"jq\"\n"

// A script step on the builtin runtime jq loads with no table of the file
// and starts no process; it rejects at load a filter with a syntax error,
// naming the line and the column, or one that calls a refused function,
// with script-source at its script or file; a table cannot take its name.
func TestJQLoadRules(t *testing.T) {
	f, err := parse(t, scriptTop+jqStep+"script = '{ total: (.issues | length) }'\n")
	if err != nil {
		t.Fatal(err)
	}
	if s := f.Steps[0]; s.ExternalRuntime != nil || s.StartsProcess() || s.LimitKey() != "script" {
		t.Errorf("step %+v: want it on the builtin runtime, starting no process, under the script limit", s)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.jq"), []byte(".a |\n  (\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, text, rule, field, want string
	}{
		{"syntax", jqStep + "script = '.issues[] | select(.state == \"open\" | .title'\n", "script-source", "step.count.script", `the jq runtime rejects the script: line 1, column 45: unexpected EOF`},
		{"file", jqStep + "file = \"bad.jq\"\n", "script-source", "step.count.file", "line 3, column 1: unexpected EOF"},
		{"now", jqStep + "script = 'now'\n", "script-source", "step.count.script", "now/0 is refused"},
		{"table", jqStep + "script = '.'\n\n[runtimes.jq]\ncommand = [\"jq\"]\n", "runtimes-name", "runtimes.jq", `"jq" is the name of a builtin runtime`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(scriptTop+c.text), Source{Path: "x.toml", Dir: dir})
			var errs Errors
			if !errors.As(err, &errs) || len(errs) == 0 {
				t.Fatalf("got %v, want it to fail %s", err, c.rule)
			}
			for _, fe := range errs {
				if fe.Rule != c.rule || fe.Field != c.field || !strings.Contains(fe.Error(), c.want) {
					t.Errorf("error %s (%s), want only %s at %s holding %q", fe.Error(), fe.Rule, c.rule, c.field, c.want)
				}
			}
		})
	}
}
