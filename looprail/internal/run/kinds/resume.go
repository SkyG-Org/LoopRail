package kinds

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// interruptedMarker starts what a unit of a "run" or "item" agent is told
// when it runs again in the loop a stopped run left in flight.
const interruptedMarker = "This step was interrupted"

// ResumePrompt tells a unit of a "run" or "item" agent, in a run that
// continues one that stopped, what it kept from that run: that its step was
// interrupted and runs again, when it was in flight, and that its session
// is a new one, when kept says the earlier one could not be continued. It
// is empty for any other unit, a "step" agent's among them.
func ResumePrompt(t *engine.Task, kept carried) string {
	l := t.Session
	if l == nil || l.Lifetime != spec.LifetimeRun && l.Lifetime != spec.LifetimeItem {
		return ""
	}
	var b strings.Builder
	if t.Resume {
		at := ""
		if when, ok := interruptedAt(t); ok {
			at = " at " + when.UTC().Format(time.DateTime) + " UTC"
		}
		fmt.Fprintf(&b, "\n%s%s, before it finished: the run stopped, and it runs again now from the brief above. Its working directory may hold part of that first attempt: check what is already there before you redo anything, and do not repeat a change or a command it already made.\n", interruptedMarker, at)
		if kept.loaded {
			b.WriteString("This is the same session, so what you did before the interruption is in your conversation.\n")
		}
	}
	if kept.lost {
		b.WriteString("\nYour session from before the run stopped could not be continued, so this is a new one: you have no context from the steps before this one in this run")
		if t.Resume {
			b.WriteString(", nor from the first attempt at this one")
		}
		b.WriteString(". Work from the brief above and what the run's files and state hold.\n")
	}
	return b.String()
}

// interruptedAt is when the unit's step and item last wrote to the run's
// log before the run stopped, false when it never did.
func interruptedAt(t *engine.Task) (time.Time, bool) {
	session := t.Log.Session()
	if t.RunDir == "" || session == 0 {
		return time.Time{}, false
	}
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return time.Time{}, false
	}
	recs, err := logs.All(runDir, logs.NoNested())
	if err != nil {
		return time.Time{}, false
	}
	var last time.Time
	for _, r := range recs {
		if r.Session < session && r.Step == t.Step.Name && sameItem(r.Item, t) && r.At.After(last) {
			last = r.At
		}
	}
	return last, !last.IsZero()
}
