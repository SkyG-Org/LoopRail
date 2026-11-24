package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

const (
	watchPoll = time.Second
	// watchRecords is how many of the run's last log records a live screen
	// shows.
	watchRecords = 10
	// recordText caps the text of a record's line.
	recordText = 160
)

// watcher follows a run folder until the run ends. live redraws a screen
// in place, with the run's last log records under the steps; otherwise it
// prints a line per step status change.
type watcher struct {
	dir  string
	out  io.Writer
	live bool
	poll time.Duration

	follower *logs.Follower
	recent   []logs.Record
}

func (w *watcher) run(ctx context.Context) int {
	var seen map[string]string
	asked := map[string]bool{}
	var st rundir.State
	for {
		next, err := rundir.Read(w.dir)
		switch {
		case err == nil:
			st = next
		case seen == nil:
			fmt.Fprintf(w.out, "looprail: %v\n", err)
			return 2
		}
		act, _ := rundir.ReadActivity(w.dir)
		dead := st.Exit == nil && rundir.Dead(w.dir, st)
		if dead {
			// The run may have finished between the read and the lock check.
			if again, err := rundir.Read(w.dir); err == nil && again.Exit != nil {
				st, dead = again, false
			}
		}
		if w.live {
			w.keep()
			w.draw(st, act)
		} else {
			seen = w.changes(st, act, seen, asked)
		}
		if seen == nil {
			seen = map[string]string{}
		}
		switch {
		case st.Exit != nil:
			return w.finish(st)
		case dead:
			return w.dead(st)
		}
		select {
		case <-ctx.Done():
			fmt.Fprintln(w.out, "looprail: stopped watching; the run goes on")
			return 130
		case <-time.After(w.poll):
		}
	}
}

func (w *watcher) changes(st rundir.State, act rundir.Activity, seen map[string]string, asked map[string]bool) map[string]string {
	if seen == nil {
		fmt.Fprintf(w.out, "watching %s in %s\n", st.Looprail, w.dir)
		seen = map[string]string{}
	}
	now := time.Now()
	for _, s := range st.Steps {
		was, ok := seen[s.Name]
		if !ok {
			was = engine.Pending
		}
		seen[s.Name] = s.Status
		if s.Status == was {
			continue
		}
		line := fmt.Sprintf("%s  %s  %s", now.Format(time.TimeOnly), s.Name, s.Status)
		if s.Finished != nil {
			line += "  " + engine.Elapsed(s.Started, s.Finished, now)
		}
		fmt.Fprintln(w.out, line)
	}
	// The pause has a key no step name can be.
	if was := seen["\x00pause"]; st.Exit == nil && st.Pause != was {
		seen["\x00pause"] = st.Pause
		fmt.Fprintf(w.out, "%s  the run is %s\n", now.Format(time.TimeOnly), cmp.Or(st.Pause, "resumed"))
	}
	for _, q := range openQuestions(st, act) {
		key := questionLabel(q) + "\x00" + q.Ask
		if !asked[key] {
			asked[key] = true
			fmt.Fprintf(w.out, "%s  %s asks: %s (answer it in the harness)\n", now.Format(time.TimeOnly), questionLabel(q), firstLine(q.Ask))
		}
		// The response comes with a revision of the question, under its id.
		if r := responseOf(q); r != nil && !asked["\x00response\x00"+q.ID] {
			asked["\x00response\x00"+q.ID] = true
			fmt.Fprintf(w.out, "%s  %s  operator: %s\n", now.Format(time.TimeOnly), questionLabel(q), responseLine(r))
		}
	}
	w.operatorChanges(st, now, seen)
	return seen
}

// operatorChanges prints a line for the run's title the operator set, one
// for each new note of the operator, and one when it failed. Their keys in
// seen start with a byte no step name can.
func (w *watcher) operatorChanges(st rundir.State, now time.Time, seen map[string]string) {
	op := st.Operator
	if op == nil {
		return
	}
	if op.Title != "" && seen["\x00title"] != op.Title {
		seen["\x00title"] = op.Title
		fmt.Fprintf(w.out, "%s  run  title: %s\n", now.Format(time.TimeOnly), op.Title)
	}
	// The run's own note goes under the empty name, which sorts first.
	notes := maps.Clone(op.Notes)
	if notes == nil {
		notes = map[string]string{}
	}
	notes[""] = op.Note
	for _, step := range slices.Sorted(maps.Keys(notes)) {
		note, key := notes[step], "\x00note\x00"+step
		if note == "" || seen[key] == note {
			continue
		}
		seen[key] = note
		fmt.Fprintf(w.out, "%s  %s  operator: %s\n", now.Format(time.TimeOnly), cmp.Or(step, "run"), note)
	}
	if op.State == rundir.OperatorFailed && seen["\x00operator"] != op.Error {
		seen["\x00operator"] = op.Error
		fmt.Fprintf(w.out, "%s  the operator failed: %s\n", now.Format(time.TimeOnly), op.Error)
	}
}

// responseOf is the operator's response to q, nil before it responded.
func responseOf(q rundir.Question) *engine.OperatorResponse {
	if q.Failure == nil {
		return nil
	}
	return q.Failure.Operator
}

// responseLine is the operator's response on one line: what happened and
// the answer it recommends, or that it found none, or that a person
// stopped it.
func responseLine(r *engine.OperatorResponse) string {
	if r.Verdict == engine.VerdictStopped {
		return "the operator was stopped before it answered"
	}
	var parts []string
	if what := firstLine(strings.TrimSpace(r.WhatHappened)); what != "" {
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

// keep reads the records written since the last poll and keeps the last
// watchRecords of them. A folder it could not read is read again at the
// next poll.
func (w *watcher) keep() {
	if w.follower == nil {
		w.follower = logs.NewFollower(w.dir)
	}
	recs, _ := w.follower.Read()
	w.recent = append(w.recent, recs...)
	if n := len(w.recent); n > watchRecords {
		w.recent = slices.Clone(w.recent[n-watchRecords:])
	}
}

func (w *watcher) draw(st rundir.State, act rundir.Activity) {
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[J")
	b.WriteString(watchHeader(w.dir, st, act, time.Now()))
	b.WriteString("\n\n")
	var notes map[string]string
	if op := st.Operator; op != nil {
		notes = op.Notes
	}
	b.WriteString(term.TableNotes(st.Steps, notes, time.Now()))
	if op := st.Operator; op != nil && op.Note != "" {
		fmt.Fprintf(&b, "  operator: %s\n", op.Note)
	}
	if op := st.Operator; op != nil && op.State == rundir.OperatorFailed {
		fmt.Fprintf(&b, "  ! the operator failed: %s\n", op.Error)
	}
	if qs := openQuestions(st, act); len(qs) > 0 {
		b.WriteString("\nWaiting for an answer (answer it in the harness):\n")
		for _, q := range qs {
			fmt.Fprintf(&b, "  %s: %s\n", questionLabel(q), q.Ask)
			for _, l := range term.OperatorLines(responseOf(q)) {
				b.WriteString("    " + l + "\n")
			}
		}
	}
	if len(w.recent) > 0 {
		b.WriteString("\nLast records:\n")
		for _, r := range w.recent {
			b.WriteString("  " + recordLine(r) + "\n")
		}
	}
	io.WriteString(w.out, b.String())
}

// recordLine is r on one line: its time, step, source and kind, and the
// first line of its text.
func recordLine(r logs.Record) string {
	step := r.Step
	if step == "" {
		step = "-"
	}
	text := firstLine(strings.TrimSpace(r.Text))
	if runes := []rune(text); len(runes) > recordText {
		text = string(runes[:recordText]) + "…"
	}
	return fmt.Sprintf("%s  %s  %s %s  %s", r.At.Local().Format(time.TimeOnly), step, r.Source, r.Kind, text)
}

func (w *watcher) finish(st rundir.State) int {
	if !w.live {
		fmt.Fprintf(w.out, "\n%s\n\n%s", watchHeader(w.dir, st, rundir.Activity{}, time.Now()), term.Table(st.Steps, time.Now()))
	}
	if *st.Exit == 0 {
		return 0
	}
	return 1
}

func (w *watcher) dead(st rundir.State) int {
	if !w.live {
		fmt.Fprintf(w.out, "\n%s\n\n", term.Table(st.Steps, time.Now()))
	}
	cp, err := rundir.ReadCheckpoint(w.dir)
	if err != nil {
		fmt.Fprintln(w.out, "looprail: the run's process died before it finished, and it saved no checkpoint to continue from")
		return 1
	}
	fmt.Fprintf(w.out, "looprail: the run was interrupted: its process died before it finished. To continue it, run:\n  %s\n",
		runner.ResumeCommand(runner.Folder{Dir: w.dir, Path: st.File, Static: cp.Inputs}))
	return 1
}

func watchHeader(dir string, st rundir.State, act rundir.Activity, now time.Time) string {
	state := "running"
	switch {
	case st.Exit != nil && *st.Exit == 0:
		state = "passed"
	case st.Exit != nil:
		state = fmt.Sprintf("failed (exit %d)", *st.Exit)
	case st.Pause != "":
		state = st.Pause
	case len(openQuestions(st, act)) > 0:
		state = "waiting for an answer"
	}
	line := fmt.Sprintf("%s  run %s  %s", st.Looprail, filepath.Base(dir), state)
	if st.Exit == nil {
		last := act.Last
		if last.IsZero() {
			last = st.Started
		}
		line += fmt.Sprintf("  last event %s ago", now.Sub(last).Round(time.Second))
	}
	if st.Changes != nil {
		line += "  changes " + st.Changes.String()
	}
	return line
}

// openQuestions are the run's unanswered questions whose step still runs:
// a step that stopped asking left its question unanswered.
func openQuestions(st rundir.State, act rundir.Activity) []rundir.Question {
	status := map[string]string{}
	for _, s := range st.Steps {
		status[s.Name] = s.Status
	}
	var out []rundir.Question
	for _, q := range act.Open {
		if s, ok := status[q.Step]; ok && s != engine.Running {
			continue
		}
		out = append(out, q)
	}
	return out
}

func questionLabel(q rundir.Question) string {
	if q.Item == nil {
		return q.Step
	}
	return fmt.Sprintf("%s[%d]", q.Step, *q.Item)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
