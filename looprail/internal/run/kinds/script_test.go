package kinds

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// shRuntime is a runtime that runs a script with sh, as the tests' scripts
// are shell.
const shRuntime = "\n[runtimes.sh]\ncommand = [\"sh\", \"-eu\"]\n"

// A script step's script is saved as written, a {{ }} in it untouched, and
// runs with the rendered input on stdin, a reference alone keeping its
// type; its result sets the outputs it declares, which state_update puts.
func TestAScriptRunsItsTextWithTheInputAndSetsItsOutputs(t *testing.T) {
	work := t.TempDir()
	text := "# {{ state.x }}\ninput=$(cat)\nprintf '{\"got\": %s, \"cwd\": \"%s\"}' \"$input\" \"$(pwd)\"\necho to-stderr >&2\n"
	r := runLooprail(t, `
[state.x]
description = "A value."
schema = { type = "array", items = { type = "integer" } }
default = [1, 2]

[state.got]
description = "What the script got."
schema = { type = "object" }
default = {}
`+shRuntime+`
[[step.s]]
kind = "script"
description = "Runs s."
runtime = "sh"
cwd = "`+work+`"
input = { list = "{{ state.x }}", text = "n={{ state.x }}" }
script = '''
`+text+`'''
state_update = { set = { got = "{{ outputs.got }}" } }

[step.s.outputs]
got = { description = "The input.", schema = { type = "object" } }
cwd = { description = "Where it ran.", schema = { type = "string" } }
`, nil)
	if r.code != 0 {
		t.Fatalf("exit %d: %+v\n%s", r.code, r.st.get("s"), r.output)
	}
	st := r.st.get("s")
	got, _ := st.Outputs["got"].(map[string]any)
	if !equal(got["list"], []any{int64(1), int64(2)}) || got["text"] != "n=[1,2]" {
		t.Errorf("got %#v, want the list with its type and the text rendered", st.Outputs["got"])
	}
	if real, _ := filepath.EvalSymlinks(work); st.Outputs["cwd"] != work && st.Outputs["cwd"] != real {
		t.Errorf("cwd %v, want %s", st.Outputs["cwd"], work)
	}
	saved := readFile(t, filepath.Join(r.runDir, "steps", "s", "1", ScriptFile))
	if saved != text {
		t.Errorf("the saved script %q, want %q as written", saved, text)
	}
	if log := outputLog(t, r.runDir, "s"); !strings.Contains(log, "to-stderr") {
		t.Errorf("output.log %q, want the script's stderr", log)
	}
}

// A script step fails, saying which, when its command exits non-zero, is
// killed by its timeout, prints two JSON values or prints text that is not
// JSON, and when its result does not match the outputs it declares.
func TestAScriptStepFailsSayingWhy(t *testing.T) {
	outputs := "\n[step.s.outputs]\nn = { description = \"A number.\", schema = { type = \"integer\", minimum = 0 } }\n"
	for _, c := range []struct {
		name, script, timeout string
		outputs               bool
		want                  string
	}{
		{"exit", "exit 3", "", false, "exited 3"},
		{"timeout", "sleep 5", "100ms", false, "timed out after 100ms"},
		{"two values", "echo '{} {}'", "", false, "printed more than one JSON value"},
		{"not JSON", "echo hello", "", false, "printed text that is not JSON"},
		{"nothing", "true", "", false, "printed no JSON value"},
		{"missing", "echo '{}'", "", true, "output n is missing"},
		{"extra", "echo '{\"n\": 1, \"m\": 2}'", "", true, "output m is not declared"},
		{"schema", "echo '{\"n\": -1}'", "", true, "output n:"},
		{"not an object", "echo '[1]'", "", true, "printed an array, not an object holding the outputs n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := shRuntime + "\n[[step.s]]\nkind = \"script\"\ndescription = \"Runs s.\"\nruntime = \"sh\"\nscript = \"" + strings.ReplaceAll(c.script, "\"", "\\\"") + "\"\n"
			if c.timeout != "" {
				text += "timeout = \"" + c.timeout + "\"\n"
			}
			if c.outputs {
				text += outputs
			}
			f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+text), spec.Source{Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			st := &states{}
			e := &engine.Engine{File: f, Runners: map[string]engine.Runner{spec.KindScript: Script{grace: 10 * time.Millisecond}}, Observer: st, RunDir: t.TempDir(), Output: io.Discard}
			if code := e.Run(context.Background()); code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if got := st.get("s").Error; !strings.Contains(got, c.want) || !strings.Contains(got, "the runtime's command (sh -eu ") {
				t.Errorf("error %q, want one naming the command and holding %q", got, c.want)
			}
		})
	}
}

// A script step that declares no outputs ignores its result, which must
// still be one JSON value.
func TestAScriptWithNoOutputsIgnoresItsResult(t *testing.T) {
	r := runLooprail(t, shRuntime+`
[[step.s]]
kind = "script"
description = "Runs s."
runtime = "sh"
script = "echo '[1, 2]'"
`, nil)
	if r.code != 0 || r.st.get("s").Outputs != nil {
		t.Fatalf("exit %d, outputs %v; want it passed with none", r.code, r.st.get("s").Outputs)
	}
}

// The items of a for_each script step take a slot each of [limits.script],
// and of the home's script kind limit.
func TestScriptItemsKeepToTheLimits(t *testing.T) {
	for _, c := range []struct {
		name   string
		limits map[string]int
		kind   int
		max    int
	}{
		{"limits.script", map[string]int{"script": 2}, 0, 2},
		{"kind limit", nil, 1, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			work := t.TempDir()
			f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[state.items]
description = "The items."
schema = { type = "array", items = { type = "integer" } }
default = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]
`+shRuntime+`
[[step.s]]
kind = "script"
description = "Runs s."
runtime = "sh"
for_each = "{{ state.items }}"
cwd = "`+work+`"
input = "{{ each }}"
script = '''
mkdir "run.$$"
ls | grep -c '^run\.' >> counts
sleep 0.1
rmdir "run.$$"
echo '{}'
'''
`), spec.Source{Dir: work})
			if err != nil {
				t.Fatal(err)
			}
			var kind *engine.KindSlots
			if c.kind > 0 {
				limits := spec.DefaultKindLimits(1)
				limits[spec.KindLimitScript] = c.kind
				kind = &engine.KindSlots{Dir: t.TempDir(), Limits: limits}
			}
			st := &states{}
			e := &engine.Engine{File: f, Runners: Runners(), Observer: st, RunDir: t.TempDir(), Output: io.Discard, Limits: c.limits, KindSlots: kind}
			if code := e.Run(context.Background()); code != 0 {
				t.Fatalf("exit %d: %+v", code, st.get("s"))
			}
			lines := strings.Fields(readFile(t, filepath.Join(work, "counts")))
			if len(lines) != 10 {
				t.Fatalf("%d items ran, want 10", len(lines))
			}
			for _, l := range lines {
				if n, _ := strconv.Atoi(l); n > c.max {
					t.Fatalf("%d commands ran at once, over %d: %v", n, c.max, lines)
				}
			}
		})
	}
}

// A script file is saved under its own name, so a runtime that goes by the
// extension still knows it.
func TestAScriptFileKeepsItsName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "count.sh"), []byte("echo '{\"n\": 1}'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"
`+shRuntime+`
[[step.s]]
kind = "script"
description = "Runs s."
runtime = "sh"
file = "count.sh"

[step.s.outputs]
n = { description = "A number.", schema = { type = "integer" } }
`), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	st := &states{}
	runDir := t.TempDir()
	e := &engine.Engine{File: f, Runners: Runners(), Observer: st, RunDir: runDir, Output: io.Discard}
	if code := e.Run(context.Background()); code != 0 || st.get("s").Outputs["n"] != int64(1) {
		t.Fatalf("exit %d, outputs %v", code, st.get("s").Outputs)
	}
	if got := readFile(t, filepath.Join(runDir, "steps", "s", "1", "count.sh")); got != "echo '{\"n\": 1}'\n" {
		t.Errorf("the saved script %q", got)
	}
}
