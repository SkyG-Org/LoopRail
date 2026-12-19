package kinds

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const jqTitlesFilter = `{ titles: [.issues[] | select(.state == "open") | .title] }`

// jqTitles is the step of the task's example, its filter given by source,
// with the state it reads and sets.
func jqTitles(source string) string {
	return `
[state.issues]
description = "The issues."
schema = { type = "array" }
default = [{ title = "a", state = "open" }, { title = "b", state = "closed" }, { title = "c", state = "open" }]

[state.titles]
description = "The titles of the open issues."
schema = { type = "array", items = { type = "string" } }
default = []

[[step.list_titles]]
kind = "script"
description = "Lists the titles of the open issues."
runtime = "jq"
input = { issues = "{{ state.issues }}" }
` + source + `
state_update = { set = { titles = "{{ outputs.titles }}" } }

[step.list_titles.outputs]
titles = { description = "The titles of the open issues.", schema = { type = "array", items = { type = "string" } } }
`
}

// A step on the jq runtime runs its filter inside looprail, with no PATH to
// find a jq on, inline or from a file: it sets state.titles to the titles
// of the open issues, and shows and logs its line as a command.
func TestAJQFilterListsTheOpenTitles(t *testing.T) {
	for _, c := range []struct{ name, source, line string }{
		{"inline", "script = '" + jqTitlesFilter + "'", "jq script"},
		{"file", `file = "scripts/titles.jq"`, "jq scripts/titles.jq"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "scripts", "titles.jq"), []byte(jqTitlesFilter+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+jqTitles(c.source)), spec.Source{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", "")
			st := &stateStates{dir: t.TempDir()}
			e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: st, RunDir: st.dir, Output: io.Discard}
			if code := e.Run(context.Background()); code != 0 {
				t.Fatalf("exit %d: %+v", code, st.get("list_titles"))
			}
			got, _ := st.last()["titles"].([]any)
			if !slices.Equal(got, []any{"a", "c"}) {
				t.Errorf("state.titles %#v, want a and c", st.last()["titles"])
			}
			builtinShowsItsLine(t, &st.states, st.dir, "list_titles", c.line)
		})
	}
}

// A step on the jq runtime fails, saying why, when its filter gives more
// than one value or none, fails, runs past its timeout, or gives a result
// that does not match its outputs. Each failure is retried.
func TestAJQFilterFailsSayingWhy(t *testing.T) {
	for _, c := range []struct {
		name, filter, timeout, want string
		attempts                    int
	}{
		{"two values", ".issues[]", "", "the jq filter gave 2 values where 1 is needed", 2},
		{"none", "empty", "", "the jq filter gave none", 2},
		{"fails", `error("no titles")`, "", "the jq filter failed: error: no titles", 2},
		{"timeout", "[range(1e12)] | length", "1s", "the jq filter timed out after 1s", 2},
		{"outputs", "[1]", "", "the jq filter gave an array, not an object holding the outputs total", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			text := "[metadata]\nspec_version = \"" + spec.Version + "\"\nname = \"t\"\n\n[[step.s]]\nkind = \"script\"\ndescription = \"Runs s.\"\nruntime = \"jq\"\nretries = 1\ninput = { issues = [1, 2] }\nscript = '" + c.filter + "'\n"
			if c.timeout != "" {
				text += "timeout = \"" + c.timeout + "\"\n"
			}
			text += "\n[step.s.outputs]\ntotal = { description = \"A number.\", schema = { type = \"integer\" } }\n"
			f, err := spec.Parse([]byte(text), spec.Source{Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			st := &states{}
			dir := t.TempDir()
			e := &engine.Engine{File: f, Runners: map[string]engine.Runner{spec.KindScript: Script{}}, Observer: st, RunDir: dir, Output: io.Discard}
			start := time.Now()
			if code := e.Run(context.Background()); code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if got := st.get("s").Error; !strings.Contains(got, c.want) {
				t.Errorf("error %q, want it to hold %q", got, c.want)
			}
			if n := strings.Count(outputLog(t, dir, "s"), "looprail: the jq filter"); n != c.attempts {
				t.Errorf("%d attempts failed, want %d", n, c.attempts)
			}
			if took := time.Since(start); took > 20*time.Second {
				t.Errorf("it took %s to stop", took)
			}
		})
	}
}

// builtinShowsItsLine checks that step, which passed on a builtin runtime,
// showed line as its command, started its output.log with it, and wrote one
// result record, ok, as a step on an external runtime does.
func builtinShowsItsLine(t *testing.T, st *states, dir, step, line string) {
	t.Helper()
	if f := st.get(step).Files; f == nil || !slices.Equal(f.Commands, []string{line}) {
		t.Errorf("the step's commands %+v, want %q", f, line)
	}
	if log := outputLog(t, dir, step); !strings.HasPrefix(log, "$ "+line+"\n") {
		t.Errorf("output.log %q, want it to start with $ %s", log, line)
	}
	results := stepRecords(t, dir, step, logs.KindResult)
	if len(results) != 1 || results[0].Text != "ok" {
		t.Errorf("result records %+v, want one, ok", results)
	}
}
