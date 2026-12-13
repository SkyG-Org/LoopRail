package term

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

func TestStepsOfLeavesOutTheStepsOfALooprailStep(t *testing.T) {
	run := model.New()
	accepted, item := true, 0
	for _, ev := range []*events.Step{
		{Event: "step", Step: "review", Status: "passed", Loops: 2, Accepted: &accepted, Tokens: &events.Tokens{In: 1200}},
		{Event: "step", Step: "checks", Status: "running", Loops: 1},
		{Event: "step", Step: "checks", Item: &item, Status: "passed", Loops: 1},
		{Event: "step", Step: "checks[0]/probe", Status: "passed", Loops: 1},
	} {
		run.Apply(ev)
	}
	steps := StepsOf(run)
	var lines []string
	for _, s := range steps {
		lines = append(lines, s.Status+"  "+stepLabel(s))
	}
	want := []string{"passed  review  loop 2  accepted", "running  checks  1/1 items"}
	if !slices.Equal(lines, want) {
		t.Errorf("lines %q, want %q", lines, want)
	}
	if steps[0].Tokens == nil || steps[0].Tokens.In != 1200 {
		t.Errorf("the tokens of review: %+v", steps[0].Tokens)
	}
}

func TestResponseLinesOfAQuestionEvent(t *testing.T) {
	r := &events.OperatorResponse{Verdict: "answer", WhatHappened: "The test could not open testdata/x.\nMore.",
		Recommended: &events.Recommendation{Choice: "retry"}}
	if got := strings.Join(ResponseLines(r), "\n"); !strings.Contains(got, "  Recommended answer: retry") {
		t.Errorf("lines:\n%s", got)
	}
	if got := ResponseLine(r); got != "The test could not open testdata/x.; it recommends retry" {
		t.Errorf("the line is %q", got)
	}
	if ResponseLines(nil) != nil {
		t.Error("no response has lines")
	}
}

func TestAStoppedInvestigationsLineSaysSo(t *testing.T) {
	got := ResponseLine(&events.OperatorResponse{Verdict: "stopped", WhatHappened: "A person stopped the operator before it answered."})
	if got != "the operator was stopped before it answered" {
		t.Errorf("the line is %q", got)
	}
}
