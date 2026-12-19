package kinds

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/lrp"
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
	saved := readFile(t, filepath.Join(r.runDir, "steps", "s", "1", ScriptDir, ScriptFile))
	if saved != text {
		t.Errorf("the saved script %q, want %q as written", saved, text)
	}
	if st.Runtime != "sh" {
		t.Errorf("the step's runtime %q, want sh", st.Runtime)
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
		{"text after", "echo '{} garbage'", "", false, "printed text that is not JSON after its JSON value"},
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

// When an external runtime's result is rejected, output.log keeps the start
// of what its command printed, and a command that prints past the cap fails
// saying so.
func TestAScriptsRejectedOutputIsInItsLog(t *testing.T) {
	for _, c := range []struct{ name, script, want, log string }{
		{"not JSON", "echo hello world", "printed text that is not JSON", "looprail: the command printed:\nhello world\nlooprail: "},
		{"too much", "yes a | head -c 17825792", "printed more than 16 MiB", "looprail: the rest of what it printed is cut, after 64 KiB\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := runLooprail(t, shRuntime+"\n[[step.s]]\nkind = \"script\"\ndescription = \"Runs s.\"\nruntime = \"sh\"\nscript = \""+c.script+"\"\n", nil)
			if r.code != 1 || !strings.Contains(r.st.get("s").Error, c.want) {
				t.Fatalf("exit %d, error %q; want it to fail holding %q", r.code, r.st.get("s").Error, c.want)
			}
			log := outputLog(t, r.runDir, "s")
			if !strings.Contains(log, c.log) {
				t.Errorf("output.log %.300q, want it to hold %q", log, c.log)
			}
			if len(log) > shownStdout+1024 {
				t.Errorf("output.log holds %d bytes, want at most the first %d of what the command printed", len(log), shownStdout)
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
	if got := readFile(t, filepath.Join(runDir, "steps", "s", "1", ScriptDir, "count.sh")); got != "echo '{\"n\": 1}'\n" {
		t.Errorf("the saved script %q", got)
	}
}

// A script file named as a file of the step's folder, start-state.json, is
// saved in its own folder, so the step's start-state.json still holds the
// start state.
func TestAScriptFileNamedAsAFileOfTheStepsFolderMeetsNone(t *testing.T) {
	dir := t.TempDir()
	script := "echo '{}'\n"
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "start-state.json"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"
`+shRuntime+`
[state.n]
description = "A number."
schema = { type = "integer" }
default = 7

[[step.s]]
kind = "script"
description = "Runs s."
runtime = "sh"
file = "scripts/start-state.json"
`), spec.Source{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	st := &stateStates{dir: t.TempDir()}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: st, RunDir: st.dir, Output: io.Discard}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d: %+v", code, st.get("s"))
	}
	step := filepath.Join(st.dir, "steps", "s", "1")
	var start map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(step, "start-state.json"))), &start); err != nil || start["n"] != float64(7) {
		t.Errorf("start-state.json %v, %v; want the start state", start, err)
	}
	if got := readFile(t, filepath.Join(step, ScriptDir, "start-state.json")); got != script {
		t.Errorf("the saved script %q, want %q", got, script)
	}
}

// The first example of LRP-0047, its state declared, loads as written, runs
// and sets state.total to the number of issues its input holds. Where
// python3 is not installed, as in the dev shell, a stand-in on PATH takes
// its place: it checks it got -I and the example's script, and counts the
// issues on its stdin as the script does.
func TestTheFirstScriptExampleOfLRP0047CountsTheIssues(t *testing.T) {
	set, err := lrp.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	var example string
	for _, p := range set.Proposals() {
		if p.Number == 47 {
			if m := regexp.MustCompile("(?s)```toml\n(.*?)```").FindStringSubmatch(p.Body); m != nil {
				example = m[1]
			}
		}
	}
	if example == "" {
		t.Fatal("LRP-0047 has no TOML example")
	}
	example = strings.Replace(example, `spec_version = "1.2.7"`, `spec_version = "`+spec.Version+`"`, 1)
	example += `
[state.issues]
description = "The open issues."
schema = { type = "array", items = { type = "string" } }
default = ["a", "b", "c"]

[state.total]
description = "How many issues are open."
schema = { type = "integer", minimum = 0 }
`
	f, err := spec.Parse([]byte(example), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if r := f.Steps[0].ExternalRuntime; r == nil || !slices.Equal(r.Command, []string{"python3", "-I"}) {
		t.Fatalf("the step runs on %+v, want the helper runtime", r)
	}
	if _, err := exec.LookPath("python3"); err != nil {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		bin := t.TempDir()
		stub := "#!/bin/sh\nexec '" + self + "' -test.run='^TestPython3Stub$' -test.count=1 -- \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("PYTHON3_STUB", "1")
	}
	st := &stateStates{dir: t.TempDir()}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: st, RunDir: st.dir, Output: io.Discard}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d: %+v", code, st.get("count"))
	}
	if got := st.last()["total"]; got != int64(3) {
		t.Errorf("state.total %#v, want 3", got)
	}
}

// TestPython3Stub stands in for python3 when the test above finds none: it
// runs only as that test's runtime command. It prints its result and exits
// at once, so the test binary's own PASS never reaches stdout.
func TestPython3Stub(t *testing.T) {
	if os.Getenv("PYTHON3_STUB") != "1" {
		t.Skip("run by TestTheFirstScriptExampleOfLRP0047CountsTheIssues")
	}
	args := flag.Args()
	if len(args) != 2 || args[0] != "-I" {
		fmt.Fprintf(os.Stderr, "args %q, want -I and the script's path\n", args)
		os.Exit(2)
	}
	script, err := os.ReadFile(args[1])
	if err != nil || !strings.Contains(string(script), `print(json.dumps({"total": len(data["issues"])}))`) {
		fmt.Fprintf(os.Stderr, "script %q (%v), want the example's\n", script, err)
		os.Exit(2)
	}
	var data struct{ Issues []any }
	if err := json.NewDecoder(os.Stdin).Decode(&data); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Printf("{\"total\": %d}\n", len(data.Issues))
	os.Exit(0)
}
