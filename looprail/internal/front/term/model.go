package term

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// recordText caps the text of a record's line.
const recordText = 160

// StepsOf are the run's own steps in the model, as the step list draws
// them, in the order the events first named them. The steps of its
// looprail steps' runs, whose names hold a slash, are left out, as the
// run's record leaves them out.
func StepsOf(run *model.Run) []engine.StepState {
	var out []engine.StepState
	for _, s := range run.Steps {
		if !strings.Contains(s.Name, "/") {
			out = append(out, stepState(s))
		}
	}
	return out
}

// stepState is the model's step as the step list draws it.
func stepState(s *model.Step) engine.StepState {
	st := engine.StepState{Name: s.Name, Kind: s.Kind, Status: s.Status, Loops: s.Loops, Accepted: s.Accepted != nil && *s.Accepted,
		Outputs: s.Outputs, Error: s.Error, Outcome: s.Outcome, Retry: s.Retry, Feedback: s.Feedback,
		Started: s.Started, Finished: s.Finished, Model: s.Model, Brief: s.Brief, Input: s.Input, Output: s.Output,
		Waiting: s.Waiting}
	for _, it := range s.Items {
		st.Items = append(st.Items, engine.ItemState{Index: it.Index, Status: it.Status, Outputs: it.Outputs, Error: it.Error, Outcome: it.Outcome})
	}
	if t := s.Tokens; t != nil {
		st.Tokens = &engine.Tokens{In: t.In, Out: t.Out, Context: t.Context}
	}
	return st
}

// Elapsed is how long a step ran, from start to end, or to now while it
// runs, as the step list shows it: "-" before it started.
func Elapsed(start, end *time.Time, now time.Time) string {
	return engine.Elapsed(start, end, now)
}

// Changes is what the run's agents changed and read, as an event carries
// it, on one line: "-" for nothing.
func Changes(c *events.Changes) string {
	if c == nil {
		return (*engine.Changes)(nil).String()
	}
	return (&engine.Changes{Added: c.Added, Removed: c.Removed, FilesEdited: c.FilesEdited, FilesRead: c.FilesRead}).String()
}

// RecordLine is a log record on one line: its time, step, source and kind,
// and the first line of its text, cut.
func RecordLine(r logs.Record) string {
	step := r.Step
	if step == "" {
		step = "-"
	}
	text, _, _ := strings.Cut(strings.TrimSpace(r.Text), "\n")
	if runes := []rune(text); len(runes) > recordText {
		text = string(runes[:recordText]) + "…"
	}
	return r.At.Local().Format(time.TimeOnly) + "  " + step + "  " + r.Source + " " + r.Kind + "  " + text
}

// ResponseLines are operatorLines of the operator's response as a question
// event carries it. A nil response has no lines.
func ResponseLines(r *events.OperatorResponse) []string {
	return operatorLines(operatorResponse(r))
}

// ResponseLine is the operator's response on one line: what happened and
// the answer it recommends, or that it found none, or that a person
// stopped it.
func ResponseLine(r *events.OperatorResponse) string {
	if r.Verdict == engine.VerdictStopped {
		return "the operator was stopped before it answered"
	}
	var parts []string
	if what, _, _ := strings.Cut(strings.TrimSpace(r.WhatHappened), "\n"); what != "" {
		parts = append(parts, what)
	}
	switch {
	case r.Verdict == engine.VerdictGiveUp:
		parts = append(parts, "it found no answer")
	case r.Recommended != nil && r.Recommended.Choice != "":
		parts = append(parts, "it recommends "+r.Recommended.Choice)
	}
	return strings.Join(parts, "; ")
}

// operatorResponse is r as the engine has it: the question event carries
// the engine's response field for field, under the same names.
func operatorResponse(r *events.OperatorResponse) *engine.OperatorResponse {
	if r == nil {
		return nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return nil
	}
	var out engine.OperatorResponse
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return &out
}
