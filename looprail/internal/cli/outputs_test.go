package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const outputsLooprail = `
[metadata]
spec_version = "1.0.0"
name = "release"

[[step.build]]
kind = "shell"
description = "Builds."
run = ["""echo '{"path":"out/app","files":[{"name":"a"},{"name":"b"}]}' > $LOOPRAIL_OUTPUTS"""]

[step.build.outputs]
path = { description = "The binary.", schema = { type = "string" } }
files = {
  description = "The files.",
  schema = {
    type = "array",
    items = { type = "object", required = ["name"], properties = { name = { type = "string" } } }
  }
}

[[step.ship]]
kind = "shell"
description = "Ships."
needs = ["build"]
run = ["""%s"""]

[step.ship.outputs]
url = { description = "Where it went.", schema = { type = "string" } }

[outputs.artifact]
description = "The binary."
from = "{{ steps.build.outputs.path }}"

[outputs.files]
description = "The files."
from = "{{ steps.build.outputs.files }}"

[outputs.url]
description = "Where it went."
from = "{{ steps.ship.outputs.url }}"
`

// A root run's done event holds the outputs its [outputs] declare, with the
// JSON type the step wrote, and the record holds the same for status; a run
// that failed still reports the outputs whose steps passed, and an output
// with no value is absent. A run with --stop-with-parent that ends on its
// own, its parent still there, ends as one without it does.
func TestStdDoneCarriesTheDeclaredOutputs(t *testing.T) {
	for _, tc := range []struct {
		name, ship string
		flags      []string
		exit       int
		want       map[string]any
	}{
		{"passed", `echo '{"url":"https://x/1"}' > $LOOPRAIL_OUTPUTS`, []string{"--stop-with-parent"}, 0, map[string]any{"artifact": "out/app", "files": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}}, "url": "https://x/1"}},
		{"failed", "exit 1", nil, 1, map[string]any{"artifact": "out/app", "files": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wf := writeLooprail(t, strings.Replace(outputsLooprail, "%s", tc.ship, 1))
			dir := filepath.Join(t.TempDir(), "run")
			s := start(t, nil, append(append([]string{"run", "--std"}, tc.flags...), "--dir", dir, wf)...)
			var done map[string]any
			for done == nil {
				switch ev := s.until(); ev["event"] {
				case "question":
					s.send(`{"answer":"` + ev["id"].(string) + `","action":"stop"}`)
				case "done":
					done = ev
				}
			}
			if code := <-s.code; code != tc.exit {
				t.Fatalf("exit %d, want %d\nstderr: %s", code, tc.exit, s.stderr)
			}
			if got, _ := done["outputs"].(map[string]any); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("done carries the outputs %v, want %v", got, tc.want)
			}
			var out strings.Builder
			var errs strings.Builder
			if code := Run(t.Context(), []string{"status", "--json", dir}, strings.NewReader(""), &out, &errs); code != 0 {
				t.Fatalf("status exit %d: %s", code, errs.String())
			}
			var report struct {
				State struct {
					Outputs map[string]any `json:"outputs"`
				} `json:"state"`
			}
			if err := json.Unmarshal([]byte(out.String()), &report); err != nil || !reflect.DeepEqual(report.State.Outputs, tc.want) {
				t.Errorf("status --json carries the outputs %v (%v), want %v", report.State.Outputs, err, tc.want)
			}
		})
	}
}
