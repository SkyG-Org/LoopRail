package web

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// lastRun is the run of the last run message the page got.
func lastRun(t *testing.T, c *client) *runView {
	t.Helper()
	var run *runView
	for _, m := range heard(t, c) {
		if m.Type == "run" {
			run = m.Run
		}
	}
	if run == nil {
		t.Fatal("the page got no run message")
	}
	return run
}

func TestResumeIsTheRunsCommandUntilStoppedOverridesIt(t *testing.T) {
	a := attachTo(t, t.TempDir())
	if got := a.w.Resume(); got != "" {
		t.Errorf("before any event: resume %q", got)
	}
	c := a.page()
	own := "looprail runs resume x-1"
	a.feed(t, events.Run{Event: "run", State: events.RunDone, Dir: "/runs/x-1", Checkpoint: "checkpoint.json", Resume: own})
	if got := a.w.Resume(); got != own {
		t.Errorf("a run that kept its checkpoint: resume %q, want %q", got, own)
	}
	if got := lastRun(t, c).Resume; got != own {
		t.Errorf("the page's run message: resume %q, want %q", got, own)
	}

	other := "looprail runs resume --force x-1"
	a.w.Stopped(other)
	if got := lastRun(t, c).Resume; got != other {
		t.Errorf("after Stopped, the page's run message: resume %q, want %q", got, other)
	}
	if got := a.w.Resume(); got != other {
		t.Errorf("after Stopped: resume %q, want %q", got, other)
	}
	if got := a.snapshot(t)["run"].(map[string]any)["resume"]; got != other {
		t.Errorf("a page that connects after Stopped: resume %v, want %q", got, other)
	}
}
