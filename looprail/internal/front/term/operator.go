package term

import (
	"fmt"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// ResponseLines are the operator's response to a failure question, as a
// question event carries it, in its sections and marked as the operator's:
// what happened, the likely cause and how sure it is, the recommended
// answer with its text, the fix step with its full command or brief, the
// access it did not have and what would help. A response that found no answer says what it looked at and ruled
// out instead, and an investigation a person stopped says only that. A nil
// response has no lines.
func ResponseLines(r *events.OperatorResponse) []string {
	if r == nil {
		return nil
	}
	var out []string
	add := func(label, text string) {
		if text = strings.TrimSpace(text); text != "" {
			out = append(out, "  "+label+": "+strings.Join(strings.Fields(Clean(text)), " "))
		}
	}
	if r.Verdict == events.VerdictStopped {
		return []string{"The operator was stopped before it answered."}
	}
	if r.Verdict == events.VerdictGiveUp {
		out = append(out, "The operator found no answer.")
		add("What happened", r.WhatHappened)
		add("What it looked at", strings.Join(r.LookedAt, "; "))
		add("What it ruled out", strings.Join(r.RuledOut, "; "))
		add("What would help", strings.Join(r.WouldHelp, "; "))
		return out
	}
	out = append(out, "The operator's response:")
	add("What happened", r.WhatHappened)
	cause := "Likely cause"
	if r.Confidence != "" {
		cause += " (" + r.Confidence + " confidence)"
	}
	add(cause, r.LikelyCause)
	if rec := r.Recommended; rec != nil && rec.Choice != "" {
		answer := rec.Choice
		if rec.Text != "" {
			answer += ", with: " + rec.Text
		}
		add("Recommended answer", answer)
		add("Evidence", rec.Evidence)
	}
	if f := r.Fix; f != nil {
		add(fmt.Sprintf("Fix step fix-%d (%s)", f.Number, f.Kind), f.Description)
		block := func(prefix, text string) {
			for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
				out = append(out, prefix+l)
			}
		}
		if f.Script {
			out = append(out, "    one script, run as one command:")
			block("    ", strings.Join(f.Commands, "\n"))
		} else {
			for _, c := range f.Commands {
				out = append(out, "    $ "+c)
			}
		}
		if brief := strings.TrimRight(f.Brief, "\n"); brief != "" {
			block("    ", brief)
		}
		if len(f.Verify) > 0 {
			out = append(out, "    then verifies, in the same step:")
			for _, c := range f.Verify {
				out = append(out, "    $ "+c)
			}
		}
		add("To revert it", f.Reverts)
		add("What it checked", strings.Join(f.Checked, "; "))
	}
	add("Access it did not have", strings.Join(r.MissingAccess(), "; "))
	add("What would help", strings.Join(r.WouldHelp, "; "))
	return out
}
