package runner

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func TestHarnessName(t *testing.T) {
	for _, c := range []struct {
		provider string
		command  []string
		want     string
	}{
		{"", []string{"claude-agent-acp"}, "claude"},
		{"", []string{"/nix/store/abc/bin/codex-acp", "--flag"}, "codex"},
		{"", []string{"grok", "agent", "stdio"}, "grok"},
		{"", []string{"grok", "chat"}, "custom"},
		{"goose", nil, "goose"},
		{"claude", []string{"./my-wrapper"}, "custom"},
		{"mine", nil, "custom"},
	} {
		if got := harnessName(c.provider, c.command); got != c.want {
			t.Errorf("%q %q: %s, want %s", c.provider, c.command, got, c.want)
		}
	}
}

func TestRunOutcome(t *testing.T) {
	ran := []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Failed}}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	t.Setenv(EnvKillAfter, "1h")
	r, w := io.Pipe()
	gone, answers, stop := Supervised(context.Background(), r, io.Discard, func() {})
	defer stop()
	w.Close()
	io.Copy(io.Discard, answers)
	for _, c := range []struct {
		name   string
		ctx    context.Context
		report flow.Report
		code   int
		want   telemetry.Outcome
	}{
		{"setup failed", context.Background(), flow.Report{}, 2, telemetry.OutcomeNotStarted},
		{"nothing ran", cancelled, flow.Report{Ran: true, Steps: []engine.StepState{{Status: engine.Pending}}}, 1, telemetry.OutcomeNotStarted},
		{"passed", context.Background(), flow.Report{Ran: true, Steps: ran}, 0, telemetry.OutcomePassed},
		{"failed", context.Background(), flow.Report{Ran: true, Steps: ran}, 1, telemetry.OutcomeFailed},
		{"signal", cancelled, flow.Report{Ran: true, Steps: ran}, 1, telemetry.OutcomeCancelled},
		{"a person's stop", context.Background(), flow.Report{Ran: true, Steps: ran, Stopped: true}, 1, telemetry.OutcomeCancelled},
		{"server gone", gone, flow.Report{Ran: true, Steps: ran}, 1, telemetry.OutcomeInterrupted},
	} {
		tel := &runTelemetry{report: c.report}
		if got := tel.outcome(c.ctx, c.code); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestRunEndClassification(t *testing.T) {
	one := spec.Int(1)
	file := &spec.File{Steps: []*spec.Step{
		{Name: "gate", Kind: spec.KindShellGate, OnFail: "work", MaxLoops: &one},
		{Name: "work", Kind: spec.KindShell},
		{Name: "ask", Kind: spec.KindHuman},
	}}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	now := time.Now()
	work := engine.StepState{Name: "work", Kind: spec.KindShell, Status: engine.Passed, Finished: &now}
	for _, c := range []struct {
		name   string
		ctx    context.Context
		report flow.Report
		code   int
		want   telemetry.RunEndEvent
	}{
		{"a person's stop", context.Background(), flow.Report{Ran: true, Stopped: true, Steps: []engine.StepState{
			work, {Name: "ask", Kind: spec.KindHuman, Status: engine.Failed, Finished: &now},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeCancelled}},
		{"a signal mid-gate", cancelled, flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Returns: 1, Rejections: 1},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeCancelled, GateRejects: 1, LoopsUsed: 1}},
		{"a gate rejected at its cap", context.Background(), flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Outcome: engine.Rejected, Returns: 1, Rejections: 2},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeFailed, FailedKind: spec.KindShellGate, GateRejects: 2, LoopsUsed: 1, LoopsExhausted: true}},
		{"an ahead gate at its cap", context.Background(), flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Passed, Outcome: engine.Rejected, Returns: 1, Rejections: 2},
		}}, 0, telemetry.RunEndEvent{Outcome: telemetry.OutcomePassed, GateRejects: 2, LoopsUsed: 1}},
		{"a gate that crashed at its cap", context.Background(), flow.Report{Ran: true, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Returns: 1},
		}}, 1, telemetry.RunEndEvent{Outcome: telemetry.OutcomeFailed, FailedKind: spec.KindShellGate, LoopsUsed: 1}},
		{"a continued run", context.Background(), flow.Report{Ran: true, Continued: true, Before: map[string]int{"gate": 1}, Steps: []engine.StepState{
			work, {Name: "gate", Kind: spec.KindShellGate, Status: engine.Passed, Accepted: true, Returns: 1},
		}}, 0, telemetry.RunEndEvent{Outcome: telemetry.OutcomePassed, Mode: telemetry.ModeContinue}},
	} {
		tel := &runTelemetry{file: file, report: c.report}
		got := tel.runEnd(c.ctx, c.code)
		want := c.want
		want.Mode = cmp.Or(want.Mode, telemetry.ModeFresh)
		want.Exit, want.Ms, want.Steps = c.code, got.Ms, got.Steps
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, want)
		}
	}
}

// TestRunTelemetryCapsInvalidFileRules covers runTelemetry.invalidFile, the
// invalid-file event of a run. TestRecordInvalidFileCountsEachRuleOnceAndAtMostTen
// in the cli package covers the same cap in recordInvalidFile, the event of
// validate.
func TestRunTelemetryCapsInvalidFileRules(t *testing.T) {
	var errs spec.Errors
	for i := range 12 {
		rule := fmt.Sprintf("rule-%d", i)
		errs = append(errs, spec.FieldError{Rule: rule}, spec.FieldError{Rule: rule}, spec.FieldError{Rule: "rule-0"})
	}
	tel := &runTelemetry{}
	tel.invalidFile(errs)
	var rules []string
	for _, e := range tel.errors {
		if e.Class != telemetry.ClassInvalidFile || e.Where != WhereRun {
			t.Errorf("error %+v", e)
		}
		rules = append(rules, e.Rule)
	}
	want := []string{"rule-0", "rule-1", "rule-2", "rule-3", "rule-4", "rule-5", "rule-6", "rule-7", "rule-8", "rule-9"}
	if !slices.Equal(rules, want) {
		t.Errorf("rules %v, want %v", rules, want)
	}
}
