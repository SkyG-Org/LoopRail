package oprun

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// The caps of the digest a session starts with: the whole of it, and its
// recent notes, step lines and earlier investigations within that.
const (
	digestBytes         = 24 << 10
	digestNotes         = 8 << 10
	digestSteps         = 8 << 10
	digestInvestigation = 4 << 10
	digestLine          = 400
)

// headDigest opens the digest.
const headDigest = "## What you know of this run"

// digest is what a session knows of the run when it starts, built from the
// run folder with no model call: the run's title, its steps and their
// status, the most recent notes, the result of each earlier investigation
// for an investigation or an answer, the last status update and the open
// questions, cut to
// digestBytes.
func (o *Operator) digest(j *job) string {
	var b strings.Builder
	b.WriteString(headDigest + "\n\nLooprail wrote this from the run folder as your session started. It is no more than a start: the tools read the rest.\n")
	if person, err := rundir.PersonTitle(o.dir); err == nil && person != "" {
		fmt.Fprintf(&b, "\nThe run's title, which a person set and notes.title cannot change: %s\n", person)
	} else if title, err := o.folder.Title(); err == nil && title != "" {
		fmt.Fprintf(&b, "\nThe run's title: %s\n", title)
	}
	if st, err := rundir.Read(o.dir); err == nil && len(st.Steps) > 0 {
		b.WriteString("\n### The steps, as run.status gives them\n\n")
		var lines strings.Builder
		for _, s := range st.Steps {
			fmt.Fprintf(&lines, "- %s\n", stepLine(s))
		}
		b.WriteString(cutText(lines.String(), digestSteps))
	}
	if notes, err := o.folder.Notes(); err == nil && len(notes) > 0 {
		b.WriteString("\n### Your most recent notes, newest last\n\n")
		var kept []string
		size := 0
		for _, n := range slices.Backward(notes) {
			line := "- " + noteLine(n) + "\n"
			if size+len(line) > digestNotes {
				break
			}
			size += len(line)
			kept = append(kept, line)
		}
		if len(kept) < len(notes) {
			fmt.Fprintf(&b, "%d older notes are in operator/notes.md: read them with notes.read.\n\n", len(notes)-len(kept))
		}
		for _, line := range slices.Backward(kept) {
			b.WriteString(line)
		}
	}
	if statuses, err := o.folder.Statuses(); err == nil && len(statuses) > 0 {
		b.WriteString("\n### Your last status update\n\n")
		b.WriteString(statusLines(statuses[len(statuses)-1]))
	}
	if j.kind == operator.TurnInvestigation || j.kind == operator.TurnAnswer {
		if turns, err := o.folder.Turns(); err == nil {
			var lines strings.Builder
			for _, t := range turns {
				if t.Kind != operator.TurnInvestigation || t.Ended == nil {
					continue
				}
				fmt.Fprintf(&lines, "- Turn %d, on step %s: %s. %s\n", t.N, t.Step, orText(t.Verdict, t.Outcome), oneLine(t.Result, digestLine))
			}
			if lines.Len() > 0 {
				b.WriteString("\n### Earlier investigations of this run\n\nGive one response when the causes match.\n\n")
				b.WriteString(cutText(lines.String(), digestInvestigation))
			}
		}
	}
	if a, err := rundir.ReadActivity(o.dir); err == nil {
		questions := slices.DeleteFunc(slices.Clone(a.Open), rundir.Question.Waits)
		if len(questions) > 0 {
			b.WriteString("\n### The open questions\n\n")
			for _, q := range questions {
				fmt.Fprintf(&b, "- %s, on step %s: %s\n", q.ID, stepKey(q.Step, q.Item), oneLine(q.Ask, digestLine))
			}
		}
		if len(questions) < len(a.Open) {
			b.WriteString("\n### The steps waiting on their condition\n\nNo answer ends a wait: it ends once its condition holds, or its timeout, if it has one, passes.\n\n")
			for _, q := range a.Open {
				if !q.Waits() {
					continue
				}
				fmt.Fprintf(&b, "- Step %s, waiting for: %s", stepKey(q.Step, q.Item), oneLine(q.Description, digestLine))
				if q.Since != nil {
					fmt.Fprintf(&b, ", since %s", q.Since.UTC().Format(time.RFC3339))
				}
				b.WriteString("\n")
			}
		}
	}
	return cutText(b.String(), digestBytes)
}

// statusLines is a status update as lines of the digest: when it was
// posted, its headline, its estimate and confidence, and its worries.
func statusLines(s operator.Status) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- Posted %s: %s\n", s.Time.UTC().Format(time.RFC3339), oneLine(s.Headline, digestLine))
	if e := s.ETA; e != nil {
		by := "looprail's, computed"
		if e.Own() {
			by = "your own"
		}
		fmt.Fprintf(&b, "- Estimate: done between %s and %s, %s confidence, %s\n", e.From.UTC().Format(time.RFC3339), e.To.UTC().Format(time.RFC3339), s.Confidence, by)
	} else {
		fmt.Fprintf(&b, "- Estimate: unknown, %s confidence\n", s.Confidence)
	}
	for _, w := range s.Worries {
		fmt.Fprintf(&b, "- Worry: %s\n", oneLine(w, digestLine))
	}
	return b.String()
}

// stepLine is a step as one line of the digest.
func stepLine(s engine.StepState) string {
	line := fmt.Sprintf("%s (%s): %s, %d loop(s)", s.Name, s.Kind, s.Status, s.Loops)
	if s.Retry > 0 {
		line += fmt.Sprintf(", %d retries", s.Retry)
	}
	if s.Outcome != "" {
		line += ", outcome " + s.Outcome
	}
	if s.Error != "" {
		line += ", error: " + oneLine(s.Error, digestLine)
	}
	return line
}

func noteLine(n operator.Note) string {
	on := "the run"
	if n.Step != "" {
		on = n.Step
	}
	line := on + ": " + oneLine(n.Text, digestLine)
	if len(n.Issues) > 0 {
		line += " Issues: " + oneLine(strings.Join(n.Issues, "; "), digestLine)
	}
	return line
}

func orText(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// oneLine folds s onto one line of at most most bytes.
func oneLine(s string, most int) string {
	return cutText(strings.Join(strings.Fields(s), " "), most)
}

// cutText is s cut to at most most bytes on a rune, saying so when it is.
func cutText(s string, most int) string {
	if len(s) <= most {
		return s
	}
	keep := most
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	return s[:keep] + fmt.Sprintf("… (cut: %d more bytes)\n", len(s)-keep)
}

// The caps of what a note turn's prompt holds of each step: its failure
// summaries, each, and the end of its log.
const (
	factSummaries = 2
	factSummary   = 2 << 10
	factLogLines  = 20
	factLog       = 3 << 10
)

// runKinds are the kinds only the run's own log holds; a step run's log
// holds the others.
var runKinds = []string{logs.KindStep, logs.KindQuestion, logs.KindAnswer, logs.KindClosed, logs.KindWait, logs.KindOperator, logs.KindResolution}

// stepFacts is what a note on ev needs, for a note turn's prompt: the
// step's status, loops, retries, time and error, its latest failure
// summaries and the last lines of its log, each cut.
func (o *Operator) stepFacts(ev engine.Event) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s\n\nStep %s ended %s after %d loop(s)", headStepEnded, ev.Step, ev.Step, ev.Status, ev.Loops)
	if ev.Retry > 0 {
		fmt.Fprintf(&b, ", on retry %d", ev.Retry)
	}
	if ev.Started != nil && ev.Finished != nil {
		fmt.Fprintf(&b, ", in %s", ev.Finished.Sub(*ev.Started).Round(time.Second))
	}
	b.WriteString(".")
	if ev.Outcome != "" {
		fmt.Fprintf(&b, " Its outcome: %s.", ev.Outcome)
	}
	if ev.Error != "" {
		fmt.Fprintf(&b, " Its error: %s", oneLine(ev.Error, factSummary))
	}
	b.WriteString("\n")
	for _, s := range o.summaries(ev.Step) {
		fmt.Fprintf(&b, "\nA failure summary, as log.summary gives it:\n\n%s\n", cutText(strings.TrimSpace(s), factSummary))
	}
	if tail := o.logTail(ev.Step); tail != "" {
		fmt.Fprintf(&b, "\nThe last lines of its log:\n\n```\n%s```\n", cutText(tail, factLog))
	}
	return b.String()
}

// summaries are the latest failure summaries the run wrote for step, as
// log.summary reads them, oldest first.
func (o *Operator) summaries(step string) []string {
	found, err := optools.FailureSummaries(o.dir, step, factSummaries)
	if err != nil {
		return nil
	}
	var out []string
	for _, s := range found {
		if strings.TrimSpace(s.Text) != "" {
			out = append(out, s.Text)
		}
	}
	return out
}

// logTail is the last lines of step's log, as log.read gives them.
func (o *Operator) logTail(step string) string {
	page, err := logs.Search(o.dir, logs.Query{Filter: logs.Filter{Step: step, Kind: logs.OneOf{Values: runKinds, Not: true}}, Limit: 5 * factLogLines})
	if err != nil {
		return ""
	}
	var lines []string
	for _, r := range page.Records {
		if r.Step != step {
			continue
		}
		lines = append(lines, oneLine(fmt.Sprintf("%s %s %s: %s", r.At.UTC().Format("15:04:05.000"), r.Source, r.Kind, r.Text), digestLine)+"\n")
		if len(lines) == factLogLines {
			break
		}
	}
	slices.Reverse(lines)
	return o.hide(strings.Join(lines, ""))
}
