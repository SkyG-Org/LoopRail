package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/front/tui"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

const watchPoll = time.Second

// watcher follows a run folder until the run ends. live redraws a screen
// in place; otherwise it prints a line per step status change.
type watcher struct {
	dir  string
	out  io.Writer
	live bool
	poll time.Duration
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
	for _, q := range openQuestions(st, act) {
		key := questionLabel(q) + "\x00" + q.Ask
		if !asked[key] {
			asked[key] = true
			fmt.Fprintf(w.out, "%s  %s asks: %s (answer it in the harness)\n", now.Format(time.TimeOnly), questionLabel(q), firstLine(q.Ask))
		}
	}
	return seen
}

func (w *watcher) draw(st rundir.State, act rundir.Activity) {
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[J")
	b.WriteString(watchHeader(w.dir, st, act, time.Now()))
	b.WriteString("\n\n")
	b.WriteString(tui.Table(st.Steps, time.Now()))
	if qs := openQuestions(st, act); len(qs) > 0 {
		b.WriteString("\nWaiting for an answer (answer it in the harness):\n")
		for _, q := range qs {
			fmt.Fprintf(&b, "  %s: %s\n", questionLabel(q), q.Ask)
		}
	}
	io.WriteString(w.out, b.String())
}

func (w *watcher) finish(st rundir.State) int {
	if !w.live {
		fmt.Fprintf(w.out, "\n%s\n\n%s", watchHeader(w.dir, st, rundir.Activity{}, time.Now()), tui.Table(st.Steps, time.Now()))
	}
	if *st.Exit == 0 {
		return 0
	}
	return 1
}

func (w *watcher) dead(st rundir.State) int {
	if !w.live {
		fmt.Fprintf(w.out, "\n%s\n\n", tui.Table(st.Steps, time.Now()))
	}
	cp, err := rundir.ReadCheckpoint(w.dir)
	if err != nil {
		fmt.Fprintln(w.out, "looprail: the run's process died before it finished, and it saved no checkpoint to continue from")
		return 1
	}
	fmt.Fprintf(w.out, "looprail: the run was interrupted: its process died before it finished. To continue it, run:\n  %s\n",
		resumeCommand(runFolder{dir: w.dir, path: st.File, static: cp.Inputs}))
	return 1
}

func watchHeader(dir string, st rundir.State, act rundir.Activity, now time.Time) string {
	state := "running"
	switch {
	case st.Exit != nil && *st.Exit == 0:
		state = "passed"
	case st.Exit != nil:
		state = fmt.Sprintf("failed (exit %d)", *st.Exit)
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
