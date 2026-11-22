package rundir

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// Format writes a record as the step list looprail status prints.
func Format(w io.Writer, st State) {
	switch {
	case st.Exit != nil:
		fmt.Fprintf(w, "%s: finished, exit %d\n", st.Looprail, *st.Exit)
	case st.Pause == engine.Pausing:
		fmt.Fprintf(w, "%s: pausing (a person paused it: the steps that run finish, and no new step starts)\n", st.Looprail)
	case st.Pause == engine.Paused:
		fmt.Fprintf(w, "%s: paused (a person paused it: no step runs until they resume it)\n", st.Looprail)
	default:
		fmt.Fprintf(w, "%s: not finished (still running, or its process died)\n", st.Looprail)
	}
	fmt.Fprintf(w, "started %s", st.Started.Local().Format(time.DateTime))
	if st.Finished != nil {
		fmt.Fprintf(w, ", finished %s", st.Finished.Local().Format(time.DateTime))
	}
	fmt.Fprint(w, "\n\n")

	nameW, kindW, statusW := len("STEP"), len("KIND"), len("STATUS")
	for _, s := range st.Steps {
		nameW, kindW, statusW = max(nameW, len(s.Name)), max(kindW, len(s.Kind)), max(statusW, len(statusText(s.Status)))
	}
	row := func(name, kind, status, loops, acc string) {
		fmt.Fprintf(w, "%-*s  %-*s  %-*s  %-5s  %s\n", nameW, name, kindW, kind, statusW, status, loops, acc)
	}
	row("STEP", "KIND", "STATUS", "LOOPS", "ACCEPTED")
	for _, s := range st.Steps {
		row(s.Name, s.Kind, statusText(s.Status), strconv.Itoa(s.Loops), accepted(s))
		for _, note := range notes(s) {
			fmt.Fprintf(w, "    %s\n", note)
		}
	}
	fmt.Fprintf(w, "\n%s\n", summary(st.Steps))
}

func statusText(status string) string {
	switch status {
	case engine.Failed:
		return "FAILED"
	case engine.Skipped:
		return "skipped"
	}
	return status
}

func accepted(s engine.StepState) string {
	if s.Kind != spec.KindShellGate && s.Kind != spec.KindAgentGate {
		return "-"
	}
	if s.Accepted {
		return "yes"
	}
	return "no"
}

func notes(s engine.StepState) []string {
	var out []string
	if s.Error != "" {
		out = append(out, "error: "+firstLine(s.Error))
	}
	if s.Outcome == engine.Limited {
		out = append(out, "outcome: limited (the harness hit a usage limit; not a crash)")
	}
	switch {
	case s.Outcome == engine.Rejected && s.Status == engine.Passed:
		out = append(out, "outcome: rejected (its rejection went on to its on_fail step; the run returns to it while max_loops allows)")
	case s.Outcome == engine.Rejected:
		out = append(out, "outcome: rejected (its verdict or exit was not accepted; not a crash)")
	}
	if s.Usage != nil {
		if b, err := json.Marshal(s.Usage); err == nil {
			out = append(out, "usage (a lower bound): "+string(b))
		}
	}
	if s.Failover != "" {
		out = append(out, "failover: "+s.Failover)
	}
	if len(s.Items) > 0 {
		count := map[string]int{}
		for _, it := range s.Items {
			count[it.Status]++
		}
		var parts []string
		for _, status := range spec.Statuses {
			if count[status] > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", count[status], status))
			}
		}
		out = append(out, "items: "+strings.Join(parts, ", "))
	}
	if answer, ok := s.Outputs["answer"].(string); ok && s.Kind == spec.KindHuman {
		out = append(out, fmt.Sprintf("answer: %q", answer))
	}
	return out
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func summary(steps []engine.StepState) string {
	by := map[string][]string{}
	for _, s := range steps {
		by[s.Status] = append(by[s.Status], s.Name)
	}
	var parts []string
	for _, status := range []string{engine.Passed, engine.Failed, engine.Skipped, engine.Running, engine.Pending} {
		names := by[status]
		if len(names) == 0 {
			continue
		}
		label := status
		if status == engine.Pending {
			label = "not run"
		}
		part := fmt.Sprintf("%d %s", len(names), label)
		if status != engine.Passed {
			part += " (" + strings.Join(names, ", ") + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}
