package engine

import (
	"cmp"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// summaryWidth is how many characters a step's input and output keep on
// their line, before the ellipsis of a longer one.
const summaryWidth = 100

// summaryLine is s on one line, cut to summaryWidth characters plus the
// ASCII "...". The --std protocol carries this line as a step's input and
// output, so its ellipsis stays "..." and not text.Ellipsis.
func summaryLine(s string) string {
	s = text.OneLine(s)
	if r := []rune(s); len(r) > summaryWidth {
		return string(r[:summaryWidth]) + "..."
	}
	return s
}

// describe says what a step runs on and is given, from its definition.
func describe(f *spec.File, s *spec.Step) (model, brief, input string) {
	dir := f.Dir
	if s.Agent != nil && (s.Kind == spec.KindAgent || s.Kind == spec.KindAgentGate) {
		model = f.RowModel(s.Agent.Name, s.Env)
	}
	if s.Brief != "" {
		brief = s.Brief
		if !filepath.IsAbs(brief) {
			brief = filepath.Join(dir, brief)
		}
		if abs, err := filepath.Abs(brief); err == nil {
			brief = abs
		}
	}
	switch {
	case len(s.Run) > 0 && s.Description != "":
		input = s.Description
	case len(s.Run) > 0:
		input = s.Run[0]
		if len(s.Run) > 1 {
			input += fmt.Sprintf(" (+%d more)", len(s.Run)-1)
		}
	case s.Ask != "":
		input = s.Ask
	case s.Kind == spec.KindAPI:
		input = cmp.Or(s.Method, "GET") + " " + s.URL
	case s.Kind == spec.KindMCP:
		input = "tool " + s.Tool
	case s.Kind == spec.KindWait:
		input = "waiting for: " + s.Description
	case s.Kind == spec.KindScript:
		input = scriptInput(s)
	case brief != "":
		input = "brief " + filepath.Base(brief)
	case s.Looprail != "":
		input = "runs " + s.Looprail
	}
	if len(s.Needs) > 0 {
		input = strings.TrimSpace(input + " [needs " + strings.Join(s.Needs, ", ") + "]")
	}
	return model, brief, summaryLine(input)
}

// summarize is a one-line view of a step's outputs.
func summarize(st StepState) string {
	if len(st.Entries) > 0 {
		return fmt.Sprintf("%d items", len(st.Entries))
	}
	keys := make([]string, 0, len(st.Outputs))
	for k := range st.Outputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%v", k, st.Outputs[k])
	}
	return summaryLine(strings.Join(parts, "; "))
}

// scriptInput is what a script step runs on and runs: its runtime, by
// name, and its file, or an inline script.
func scriptInput(s *spec.Step) string {
	what := "an inline script"
	if s.ScriptFile != "" {
		what = s.ScriptFile
	}
	return "runtime " + s.Runtime + ": " + what
}

// runtimeOf is the runtime a script step runs on, by name, "" for a step of
// any other kind.
func runtimeOf(s *spec.Step) string {
	if s.Kind != spec.KindScript {
		return ""
	}
	return s.Runtime
}
