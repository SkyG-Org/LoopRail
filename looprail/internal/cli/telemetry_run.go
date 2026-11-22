package cli

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/flow"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
)

// The commands an error event names in where.
const (
	whereRun    = "run"
	whereStatus = "status"
)

// maxRuleErrors caps the invalid_file events one run records.
const maxRuleErrors = 10

// customHarness is the harness of an agent whose command is no built-in
// recipe's.
const customHarness = "custom"

// via is how the run is driven: mcp for a --std run the MCP server's
// supervisor started, else the front end its flags pick.
func (o runOptions) via() telemetry.Via {
	switch {
	case o.std && o.viaMCP:
		return telemetry.ViaMCP
	case o.std:
		return telemetry.ViaStd
	case o.web:
		return telemetry.ViaWeb
	case o.web2:
		return telemetry.ViaWeb2
	}
	return telemetry.ViaTUI
}

// runTelemetry gathers what one top-level run reports when it ends: its
// run_end event and its error events. It holds no content: the file is only
// read for its steps' kinds and its agents' harnesses.
type runTelemetry struct {
	via    telemetry.Via
	start  time.Time
	file   *spec.File
	report flow.Report
	errors []telemetry.ErrorEvent
}

func newRunTelemetry(opts runOptions) *runTelemetry {
	return &runTelemetry{via: opts.via(), start: time.Now()}
}

func (t *runTelemetry) fail(class telemetry.ErrorClass) {
	t.errors = append(t.errors, telemetry.ErrorEvent{Class: class, Where: whereRun})
}

// invalidFile records an invalid_file error for each distinct rule err
// breaks, at most maxRuleErrors, and one with no rule when err names none.
func (t *runTelemetry) invalidFile(err error) {
	var found []string
	add := func(rule string) {
		if !slices.Contains(found, rule) && len(found) < maxRuleErrors {
			found = append(found, rule)
		}
	}
	var errs spec.Errors
	if errors.As(err, &errs) {
		for _, fe := range errs {
			add(fe.Rule)
		}
	} else if r := rules.Of(err); r != nil {
		add(r.ID)
	}
	if len(found) == 0 {
		found = []string{""}
	}
	for _, rule := range found {
		t.errors = append(t.errors, telemetry.ErrorEvent{Class: telemetry.ClassInvalidFile, Where: whereRun, Rule: rule})
	}
}

// models records why verifyModels stopped the run.
func (t *runTelemetry) models(err error) {
	var ve *verifyError
	if !errors.As(err, &ve) {
		return
	}
	if ve.missing {
		t.fail(telemetry.ClassHarnessMissing)
	}
	if ve.refused {
		t.fail(telemetry.ClassModelRefused)
	}
}

// end records the run's error events and its run_end event.
func (t *runTelemetry) end(ctx context.Context, code int) {
	ev := t.runEnd(ctx, code)
	if ev.Outcome == telemetry.OutcomeFailed && ev.FailedKind != "" {
		t.errors = append(t.errors, telemetry.ErrorEvent{Class: telemetry.ClassStepFailed, Where: whereRun, Kind: ev.FailedKind})
	}
	for _, e := range t.errors {
		telemetry.Record(e)
	}
	telemetry.Record(ev)
}

func (t *runTelemetry) runEnd(ctx context.Context, code int) telemetry.RunEndEvent {
	ev := telemetry.RunEndEvent{
		Via: t.via, Mode: telemetry.ModeFresh, Exit: code, Ms: time.Since(t.start).Milliseconds(),
		Questions: t.report.Questions,
	}
	if t.report.Continued {
		ev.Mode = telemetry.ModeContinue
	}
	if t.file != nil {
		ev.Steps, ev.Nested = stepKinds(t.file)
		ev.Harnesses = harnesses(t.file)
	}
	ev.Outcome = t.outcome(ctx, code)
	failed := ev.Outcome == telemetry.OutcomeFailed
	byName := map[string]*spec.Step{}
	if t.file != nil {
		for _, s := range t.file.Steps {
			byName[s.Name] = s
		}
	}
	var first *engine.StepState
	for i, st := range t.report.Steps {
		ev.LoopsUsed += max(st.Returns-t.report.Before[st.Name], 0)
		ev.GateRejects += st.Rejections
		if failed && exhausted(byName[st.Name], st) {
			ev.LoopsExhausted = true
		}
		if st.Status == engine.Failed && (first == nil || earlier(st, *first)) {
			first = &t.report.Steps[i]
		}
	}
	if first != nil && failed {
		ev.FailedKind = first.Kind
	}
	return ev
}

func (t *runTelemetry) outcome(ctx context.Context, code int) telemetry.Outcome {
	started := t.report.Ran && slices.ContainsFunc(t.report.Steps, func(st engine.StepState) bool { return st.Status != engine.Pending })
	if !started {
		return telemetry.OutcomeNotStarted
	}
	end := endOf(ctx, t.report, code)
	if end == rundir.EndFailed && t.report.Stopped {
		return telemetry.OutcomeCancelled
	}
	return telemetry.Outcome(end)
}

// endOf is how a run that returned code ended: as its record says, so the
// record and telemetry never disagree, or by the same rule when the report
// holds none.
func endOf(ctx context.Context, report flow.Report, code int) string {
	return cmp.Or(report.End, flow.End(ctx, code, serverGone(ctx)))
}

// exhausted says whether st, a step of s, failed with all its loops used: a
// gate that rejected, or any other step that failed with no usage limit.
// The cap spans invocations, so it counts every return.
func exhausted(s *spec.Step, st engine.StepState) bool {
	if s == nil || s.OnFail == "" || s.MaxLoops == nil || st.Returns < int(*s.MaxLoops) {
		return false
	}
	if isGate(st.Kind) {
		return st.Outcome == engine.Rejected
	}
	return st.Status == engine.Failed && st.Outcome != engine.Limited
}

// earlier says whether a finished before b, a step with no finish time
// coming last.
func earlier(a, b engine.StepState) bool {
	switch {
	case a.Finished == nil:
		return false
	case b.Finished == nil:
		return true
	}
	return a.Finished.Before(*b.Finished)
}

func isGate(kind string) bool {
	return kind == spec.KindShellGate || kind == spec.KindAgentGate
}

func isAgentStep(s *spec.Step) bool {
	return (s.Kind == spec.KindAgent || s.Kind == spec.KindAgentGate) && s.Agent != nil
}

// stepKinds counts the file's steps by kind, and its looprail steps.
func stepKinds(f *spec.File) (map[string]int, int) {
	kinds := map[string]int{}
	for _, s := range f.Steps {
		kinds[s.Kind]++
	}
	return kinds, kinds[spec.KindLooprail]
}

// harnesses are the built-in harnesses the file's agents start, by
// provider name, and custom for any other command.
func harnesses(f *spec.File) []string {
	var out []string
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, sa := range f.Agents() {
		add(harnessName(sa.Agent.Provider, sa.Agent.Command))
	}
	for _, s := range f.Steps {
		if !isAgentStep(s) || s.Agent.Name == "" {
			continue
		}
		if named := f.NamedAgents[s.Agent.Name]; named != nil {
			for _, llm := range named.LLM {
				if llm.Endpoint == "" {
					add(harnessName(llm.Provider, llm.Command))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// harnessName is the provider of the built-in recipe command starts, or
// that provider names when there is no command, else custom. A command
// is whatever the file says, so it is never sent itself.
func harnessName(provider string, command []string) string {
	for _, r := range harness.Recipes() {
		if len(command) == 0 {
			if provider == r.Provider {
				return r.Provider
			}
			continue
		}
		if len(command) >= len(r.Command) && filepath.Base(command[0]) == r.Command[0] && slices.Equal(command[1:len(r.Command)], r.Command[1:]) {
			return r.Provider
		}
	}
	return customHarness
}

// recordError records an error event of a command outside a run.
func recordError(class telemetry.ErrorClass, where string) {
	telemetry.Record(telemetry.ErrorEvent{Class: class, Where: where})
}
