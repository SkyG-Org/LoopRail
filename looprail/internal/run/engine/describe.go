package engine

import (
	"cmp"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

const summaryWidth = 100

// describe says what a step runs on and is given, from its definition.
func describe(f *spec.File, s *spec.Step) (model, brief, input string) {
	dir := f.Dir
	switch {
	case s.Agent == nil || s.Kind != spec.KindAgent && s.Kind != spec.KindAgentGate:
	case s.Agent.Name != "":
		model = f.RowModel(s.Agent.Name, s.Env)
	default:
		model = strings.Join(append(append([]string{}, s.Agent.Command[:min(1, len(s.Agent.Command))]...), modelName(s.Agent.Model)), " ")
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
	case brief != "":
		input = "brief " + filepath.Base(brief)
	case s.Looprail != "":
		input = "runs " + s.Looprail
	}
	if len(s.Needs) > 0 {
		input = strings.TrimSpace(input + " [needs " + strings.Join(s.Needs, ", ") + "]")
	}
	return model, brief, oneLine(input)
}

func modelName(m string) string {
	if m == "" {
		return "default model"
	}
	return m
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
	return oneLine(strings.Join(parts, "; "))
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > summaryWidth {
		return string(r[:summaryWidth]) + "..."
	}
	return s
}

// Elapsed says how long a step ran as 1h02m, 3m07s or 12s: until end, or
// until now while it has not ended. It is "-" for a step that has not
// started.
func Elapsed(start, end *time.Time, now time.Time) string {
	if start == nil {
		return "-"
	}
	to := now
	if end != nil {
		to = *end
	}
	d := max(to.Sub(*start), 0).Round(time.Second)
	switch {
	case d >= time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
