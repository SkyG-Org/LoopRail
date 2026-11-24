package term

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func intp(n spec.Int) *spec.Int { return &n }

func floatp(f float64) *float64 { return &f }

func TestStepLines(t *testing.T) {
	for _, c := range []struct {
		s    engine.StepState
		want string
	}{
		{engine.StepState{Name: "code", Status: engine.Passed}, "  ok passed   code"},
		{engine.StepState{Name: "review", Status: engine.Passed, Loops: 2, Accepted: true}, "  ok passed   review  loop 2  accepted"},
		{engine.StepState{Name: "fix", Status: engine.Failed, Outcome: engine.Limited, Error: "usage limit"}, "  !! failed   fix  limited: usage limit"},
		{engine.StepState{Name: "file", Status: engine.Running, Items: []engine.ItemState{{Status: engine.Passed}, {Status: engine.Running}}}, "  .. running  file  1/2 items"},
	} {
		if got := StepLine(c.s); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}

func TestDescribe(t *testing.T) {
	d := spec.Decl{Type: "float", Min: floatp(0), Max: floatp(1.5)}
	if got := Describe(d); got != "float, min 0, max 1.5" {
		t.Errorf("got %q", got)
	}
	d = spec.Decl{Type: "string", MaxLength: intp(40), Default: "x"}
	if got := Describe(d); got != "string, max_length 40, default x" {
		t.Errorf("got %q", got)
	}
}

func TestTableShowsElapsedModelBriefInputOutput(t *testing.T) {
	start := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	end := start.Add(3*time.Minute + 7*time.Second)
	got := Table([]engine.StepState{
		{Name: "code", Status: engine.Passed, Started: &start, Finished: &end, Model: "claude-agent-acp opus", Brief: "/w/briefs/code.md", Input: "brief code.md", Output: "branch=x", Tokens: &engine.Tokens{In: 120400, Out: 6100}},
		{Name: "build", Status: engine.Running, Started: &start, Input: "make", Tokens: &engine.Tokens{Context: 38200}},
		{Name: "ship", Status: engine.Pending},
	}, start.Add(12*time.Second))
	for _, want := range []string{"ELAPSED", "TOKENS", "120.4k in / 6.1k out", "38.2k context", "3m07s", "claude-agent-acp opus", "file:///w/briefs/code.md", "brief code.md", "branch=x", "12s"} {
		if !strings.Contains(got, want) {
			t.Errorf("table lacks %q:\n%s", want, got)
		}
	}
}

func TestCutDropsTabsAndControlCharacters(t *testing.T) {
	got := Cut("ok  \texample/x\t(cached)\r")
	if want := "ok   example/x (cached)"; got != want {
		t.Errorf("cut = %q, want %q", got, want)
	}
}

func TestAResponseThatFoundNoAnswerSaysWhatItLookedAt(t *testing.T) {
	lines := OperatorLines(&engine.OperatorResponse{Verdict: engine.VerdictGiveUp, WhatHappened: "exit 1",
		LookedAt: []string{"the log", "the brief"}, RuledOut: []string{"the network"}, WouldHelp: []string{"the CI logs"}})
	want := []string{"The operator found no answer.", "  What happened: exit 1", "  What it looked at: the log; the brief",
		"  What it ruled out: the network", "  What would help: the CI logs"}
	if !slices.Equal(lines, want) {
		t.Errorf("lines:\n%s", strings.Join(lines, "\n"))
	}
	if OperatorLines(nil) != nil {
		t.Error("no response has lines")
	}
	if got := OperatorLines(&engine.OperatorResponse{Verdict: engine.VerdictStopped, WhatHappened: "A person stopped the operator before it answered."}); !slices.Equal(got, []string{"The operator was stopped before it answered."}) {
		t.Errorf("a stopped investigation shows as %q", got)
	}
}
