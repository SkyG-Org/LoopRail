package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/std"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

const renderStateChild = `
[metadata]
spec_version = "1.0.0"
name = "fix-part"
description = "Fixes one part until nothing is left."

[state.errors]
description = "The errors not yet fixed."
schema = {
  type = "array",
  items = {
    type = "object",
    required = ["file", "message"],
    properties = { file = { type = "string" }, message = { type = "string", description = "What is wrong." } }
  }
}

[state.tries]
description = "How many fixes ran."
schema = { type = "integer" }
default = 1

[[step.fix]]
kind = "shell"
description = "Fixes the errors."
run = ["fix {{ state.tries }}"]

[[step.clean]]
kind = "shell-gate"
description = "Passes once no error is left."
needs = ["fix"]
run = ["test \"$(jq '.errors | length' $LOOPRAIL_STATE)\" = 0"]
accept_exit = [0]

[outputs.left]
description = "The errors left."
from = "{{ state.errors }}"
`

// writeRenderStateLooprail writes a parent whose [state] holds entries of
// several types, with a step that reads one, a looprail step whose child
// keeps a state of its own and hands an output back from it, and a step
// that takes that output.
func writeRenderStateLooprail(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	child := filepath.Join(dir, "fix-part.toml")
	writeFile(t, child, renderStateChild)
	parent := filepath.Join(dir, "ship.toml")
	writeFile(t, parent, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "ship"
description = "Ships each part."

[state.mode]
description = "How hard to look."
schema = { type = "string", enum = ["quick", "deep"] }
default = "quick"

[state.done]
description = "Whether every part shipped."
schema = { type = "boolean" }

[state.note]
description = "One line on how it went."
schema = { type = "string" }

[state.score]
description = "How well it went."
schema = { type = "number" }
default = 0.5

[[step.plan]]
kind = "shell"
description = "Plans the parts."
run = ["plan {{ state.mode }}"]

[[step.part]]
kind = "looprail"
description = "Fixes the part."
looprail = %q
needs = ["plan"]

[[step.report]]
kind = "shell"
description = "Reports what is left."
needs = ["part"]
run = ["echo {{ steps.part.outputs.left }}"]
`, relative(t, child)))
	return parent
}

var renderStateData = regexp.MustCompile(`<script type="application/json" class="statedata">(.*?)</script>`)

// The page render draws carries the state part of the design event the
// --std protocol sends for the same file: the same state, the same
// entries each step references, and the same state and outputs from state
// of the looprail a step runs.
func TestRenderCarriesTheStateTheDesignEventSends(t *testing.T) {
	parent := writeRenderStateLooprail(t)
	page := renderPage(t, parent)
	m := renderStateData.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the page carries no state data")
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(m[1]), &got); err != nil {
		t.Fatal(err)
	}

	f, v := catalog.Load(parent, ".")
	if !v.Valid {
		t.Fatal(v.Text())
	}
	var line bytes.Buffer
	if err := std.New(strings.NewReader(""), &line).Begin(f, "."); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal(line.Bytes(), &sent); err != nil {
		t.Fatalf("%v: %s", err, line.String())
	}
	if sent["event"] != "design" {
		t.Fatalf("Begin sent %s", line.String())
	}

	for _, k := range []string{"looprail", "path", "state"} {
		if !reflect.DeepEqual(got[k], sent[k]) {
			t.Errorf("%s: the page has %v, the design %v", k, got[k], sent[k])
		}
	}
	steps, sentSteps := got["steps"].([]any), sent["steps"].([]any)
	if len(steps) != len(sentSteps) {
		t.Fatalf("the page has %d steps, the design %d", len(steps), len(sentSteps))
	}
	for i, s := range steps {
		ps, ds := s.(map[string]any), sentSteps[i].(map[string]any)
		for _, k := range []string{"step", "state", "state_file", "takes", "runs"} {
			if !reflect.DeepEqual(ps[k], ds[k]) {
				t.Errorf("%v.%s: the page has %v, the design %v", ds["step"], k, ps[k], ds[k])
			}
		}
	}

	state := sent["state"].([]any)
	if len(state) != 4 || state[0].(map[string]any)["default"] != "quick" || state[3].(map[string]any)["default"] != 0.5 {
		t.Errorf("the design's state is %v", state)
	}
	runs := sentSteps[1].(map[string]any)["runs"].(map[string]any)
	if len(runs["state"].([]any)) != 2 || !reflect.DeepEqual(runs["state_outputs"], map[string]any{"left": "errors"}) {
		t.Errorf("part runs %v", runs)
	}
	for _, want := range []string{`data-path="part/clean"`, `href="#overview~state" data-to="state"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %s", want)
		}
	}
}

// A looprail that keeps no state, running one that keeps none, renders as
// it did before render drew state.
func TestRenderOfALooprailWithNoStateShowsNone(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	markup := regexp.MustCompile(`(?s)<script>.*?</script>|<style>.*?</style>`).ReplaceAllString(page, "")
	for _, gone := range []string{"statedata", `data-to="state"`, "data-path=", "looprail.stateFile"} {
		if strings.Contains(markup, gone) || gone == "looprail.stateFile" && strings.Contains(page, gone) {
			t.Errorf("the page of a looprail with no state holds %s", gone)
		}
	}
}
