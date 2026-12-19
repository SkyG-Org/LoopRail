package kinds

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// starlarkCount is the step of the task's example, its script given by
// source, with the state it reads and sets.
func starlarkCount(source string) string {
	return `
[state.issues]
description = "The open issues."
schema = { type = "array", items = { type = "string" } }
default = ["a", "b", "c"]

[state.total]
description = "How many issues are open."
schema = { type = "integer", minimum = 0 }
default = 0

[[step.count]]
kind = "script"
description = "Counts the open issues."
runtime = "starlark"
input = { issues = "{{ state.issues }}" }
` + source + `
state_update = { set = { total = "{{ outputs.total }}" } }

[step.count.outputs]
total = { description = "How many issues are open.", schema = { type = "integer", minimum = 0 } }
`
}

const starlarkCountScript = "def main(input):\n    print(\"counting\")\n    return {\"total\": len(input[\"issues\"])}\n"

// A step on the starlark runtime runs its script inside looprail, with no
// PATH to find a command on, inline or from a file: it sets state.total to
// the number of issues, and what the script prints goes to output.log,
// after its line, not to its result.
func TestAStarlarkScriptCountsTheIssues(t *testing.T) {
	for _, c := range []struct{ name, source, line string }{
		{"inline", "script = '''\n" + starlarkCountScript + "'''", "starlark script"},
		{"file", `file = "scripts/count.star"`, "starlark scripts/count.star"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "scripts", "count.star"), []byte(starlarkCountScript), 0o644); err != nil {
				t.Fatal(err)
			}
			f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+starlarkCount(c.source)), spec.Source{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", "")
			st := &stateStates{dir: t.TempDir()}
			e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: st, RunDir: st.dir, Output: io.Discard}
			if code := e.Run(context.Background()); code != 0 {
				t.Fatalf("exit %d: %+v", code, st.get("count"))
			}
			if got := st.last()["total"]; got != int64(3) {
				t.Errorf("state.total %#v, want 3", got)
			}
			if out := st.get("count").Outputs; len(out) != 1 {
				t.Errorf("outputs %v, want total alone", out)
			}
			if log := outputLog(t, st.dir, "count"); log != "$ "+c.line+"\ncounting\n" {
				t.Errorf("output.log %q, want its line and what the script printed", log)
			}
			builtinShowsItsLine(t, &st.states, st.dir, "count", c.line)
		})
	}
}

// A step on the starlark runtime fails, saying why, when its script loops
// past its timeout or its step budget, fails, returns a value that is not
// JSON-safe, or returns a result that does not match its outputs.
func TestAStarlarkScriptFailsSayingWhy(t *testing.T) {
	loop := "def main(input):\n    for i in range(1 << 62):\n        pass\n"
	for _, c := range []struct {
		name, script, timeout string
		steps                 uint64
		want                  string
	}{
		{"timeout", loop, "300ms", 0, "the starlark script timed out after 300ms"},
		{"step budget", loop, "", 1000, "the starlark script ran past its step budget of 1000 steps"},
		{"fails", "def main(input):\n    return 1 // 0\n", "", 0, "the starlark script failed: script:2:14: runtime: floored division by zero"},
		{"not JSON-safe", "def main(input):\n    return {\"total\": main}\n", "", 0, "the starlark script returned a value that is not JSON-safe: $.total: function cannot be written as JSON"},
		{"outputs", "def main(input):\n    return [1]\n", "", 0, "the starlark script returned an array, not an object holding the outputs total"},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := "[metadata]\nspec_version = \"" + spec.Version + "\"\nname = \"t\"\n\n[[step.s]]\nkind = \"script\"\ndescription = \"Runs s.\"\nruntime = \"starlark\"\nscript = '''\n" + c.script + "'''\n"
			if c.timeout != "" {
				text += "timeout = \"" + c.timeout + "\"\n"
			}
			text += "\n[step.s.outputs]\ntotal = { description = \"A number.\", schema = { type = \"integer\" } }\n"
			f, err := spec.Parse([]byte(text), spec.Source{Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			st := &states{}
			e := &engine.Engine{File: f, Runners: map[string]engine.Runner{spec.KindScript: Script{maxSteps: c.steps}}, Observer: st, RunDir: t.TempDir(), Output: io.Discard}
			start := time.Now()
			if code := e.Run(context.Background()); code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if got := st.get("s").Error; !strings.Contains(got, c.want) {
				t.Errorf("error %q, want it to hold %q", got, c.want)
			}
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("it took %s to stop", took)
			}
		})
	}
}

// A for_each step on the starlark runtime runs no more items at once than
// [limits.script] lets it.
func TestStarlarkItemsKeepToTheLimit(t *testing.T) {
	f, err := spec.Parse([]byte(`[metadata]
spec_version = "`+spec.Version+`"
name = "t"

[limits.script]
max_parallel = 2

[state.items]
description = "The items."
schema = { type = "array", items = { type = "integer" } }
default = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]

[[step.s]]
kind = "script"
description = "Runs s."
runtime = "starlark"
for_each = "{{ state.items }}"
input = "{{ each }}"
script = '''
def main(input):
    n = 0
    for i in range(200000):
        n += i
    return n
'''
`), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	c := &concurrent{Runner: Script{}}
	st := &states{}
	e := &engine.Engine{File: f, Runners: map[string]engine.Runner{spec.KindScript: c}, Observer: st, RunDir: t.TempDir(), Output: io.Discard, Limits: f.Limits}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d: %+v", code, st.get("s"))
	}
	if c.runs != 10 || c.most > 2 {
		t.Errorf("%d items ran, at most %d at once; want 10, at most 2", c.runs, c.most)
	}
}

// concurrent counts the tasks its Runner runs and the most that run at
// once.
type concurrent struct {
	engine.Runner
	mu              sync.Mutex
	now, most, runs int
}

func (c *concurrent) Run(ctx context.Context, t *engine.Task) engine.Result {
	c.mu.Lock()
	c.now++
	c.runs++
	c.most = max(c.most, c.now)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.now--
		c.mu.Unlock()
	}()
	return c.Runner.Run(ctx, t)
}
