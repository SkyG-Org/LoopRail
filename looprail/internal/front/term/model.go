package term

import (
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/live"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// StepsOf are the run's own steps in the model, as the step list draws
// them, in the order the events first named them. The steps of its
// looprail steps' runs, whose names hold a slash, are left out, as the
// run's record leaves them out.
func StepsOf(run *model.Run) []*model.Step {
	var out []*model.Step
	for _, s := range run.Steps {
		if !strings.Contains(s.Name, "/") {
			out = append(out, s)
		}
	}
	return out
}

// tokensText is what agents spent as the table shows it: "120.4k in / 6.1k
// out", with ", 45.2k context" while a turn runs, or "-" for none. A cut-off
// turn's unknown spend reads "unknown (cut off)" alone, or " + unknown" after
// the figures.
func tokensText(t *events.Tokens) string {
	if t == nil {
		return "-"
	}
	if s := TokensText(*t); s != "" {
		return s
	}
	return "-"
}

// TokensText is what agents spent on one line, as tokensText writes it, and
// empty for none.
func TokensText(t events.Tokens) string {
	var parts []string
	switch {
	case t.In > 0 || t.Out > 0:
		spent := countTokens(t.In) + " in / " + countTokens(t.Out) + " out"
		if t.Unknown {
			spent += " + unknown"
		}
		parts = append(parts, spent)
	case t.Unknown:
		parts = append(parts, "unknown (cut off)")
	}
	if t.Context > 0 {
		parts = append(parts, countTokens(t.Context)+" context")
	}
	return strings.Join(parts, ", ")
}

// countTokens writes a token count short: 850, 12.3k, 1.24M.
func countTokens(n int) string {
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1_000_000:
		return strconv.FormatFloat(float64(n)/1000, 'f', 1, 64) + "k"
	}
	return strconv.FormatFloat(float64(n)/1_000_000, 'f', 2, 64) + "M"
}

// RecordLine is a log record on one line: its time, step, source and kind,
// and the first line of its text, cut.
func RecordLine(r logs.Record) string {
	step := r.Step
	if step == "" {
		step = "-"
	}
	return r.At.Local().Format(time.TimeOnly) + "  " + step + "  " + r.Source + " " + r.Kind + "  " + live.Summary(r)
}

// ResponseLine is the operator's response on one line: what happened and
// the answer it recommends, or that it found none, or that a person
// stopped it.
func ResponseLine(r *events.OperatorResponse) string {
	if r.Verdict == events.VerdictStopped {
		return "the operator was stopped before it answered"
	}
	var parts []string
	if what, _, _ := strings.Cut(strings.TrimSpace(r.WhatHappened), "\n"); what != "" {
		parts = append(parts, what)
	}
	switch {
	case r.Verdict == events.VerdictGiveUp:
		parts = append(parts, "it found no answer")
	case r.Recommended != nil && r.Recommended.Choice != "":
		parts = append(parts, "it recommends "+r.Recommended.Choice)
	}
	return strings.Join(parts, "; ")
}
