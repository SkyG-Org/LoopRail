package kinds

import (
	"context"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// listScope resolves every reference to list.
type listScope struct{ list any }

func (s listScope) Resolve(tmpl.Ref) (any, bool, error) { return s.list, true, nil }

type askNobody struct{ asked bool }

func (a *askNobody) Ask(context.Context, engine.Question) (engine.Answer, error) {
	a.asked = true
	return engine.Answer{}, nil
}

// What a step's input names is looked up when it runs: a list that cannot
// be options, or a file that is not there, fails the step without stopping
// the run, so its failover applies, and nobody is asked.
func TestAHumanStepFailsOnWhatItsInputNames(t *testing.T) {
	f, err := spec.Parse([]byte(`
[metadata]
spec_version = "`+spec.Version+`"
name = "x"

[state.items]
description = "The items."
default = []
schema = { type = "array" }

[[step.pick]]
kind = "human"
description = "Picks."
ask = "Which?"
input = { kind = "multi_choice", options = "{{ state.items }}" }

[[step.show]]
kind = "human"
description = "Shows a file."
ask = "Fine?"
input = { kind = "confirm", attachments = [{ path = "missing.md" }] }
`), spec.Source{Path: "x.toml", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		step string
		list any
		err  string
	}{
		{"pick", []any{"a", map[string]any{"id": "b"}}, "option 2 is not of the shape of the first"},
		{"pick", []any{map[string]any{"label": "A"}}, "option 1 has no id"},
		{"pick", []any{"a", "a"}, `"a", which is listed twice`},
		{"pick", "a", "is not a list"},
		{"show", nil, "input.attachments"},
	} {
		var step *spec.Step
		for _, s := range f.Steps {
			if s.Name == tt.step {
				step = s
			}
		}
		a := &askNobody{}
		res := Human{}.Run(context.Background(), &engine.Task{Step: step, File: f, Scope: listScope{tt.list}, Attention: a, Cwd: t.TempDir(), RunDir: t.TempDir()})
		if res.Err == nil || res.Stop || !strings.Contains(res.Err.Error(), tt.err) || a.asked {
			t.Errorf("%s %v: %+v (asked %v), want a failure with %q that does not stop the run", tt.step, tt.list, res, a.asked, tt.err)
		}
	}
}
