package mcpserver

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// screen is the TUI's front end of a replay: the model the TUI draws, fed
// by attach.Adapter as the TUI's is.
type screen struct{ run *model.Run }

func (s *screen) Mode() string                                 { return "test" }
func (s *screen) Attached(func([]byte) error, *content.Reader) {}
func (s *screen) Changed(run *model.Run, _ model.Change)       { s.run = run.Clone() }

// For each recorded run of front/parity/testdata, at each stop of its
// replay, while each question waits and at the end, a status reports what
// the TUI shows of it: the run's state as its run bar's pill says it, each
// step with its state, its loop and its retry, each for_each item with its
// label and state, and each open request with the step it is about.
func TestAStatusReportsWhatTheTUIShowsOfARecordedRun(t *testing.T) {
	entries, err := os.ReadDir(parityData)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		src := filepath.Join(parityData, e.Name())
		if _, err := os.Stat(filepath.Join(src, rundir.EventsFile)); err != nil {
			continue
		}
		n++
		lines := eventLines(t, src)
		for _, stop := range stops(t, lines) {
			t.Run(fmt.Sprintf("%s/%d", e.Name(), stop), func(t *testing.T) {
				dir := t.TempDir()
				var b bytes.Buffer
				for _, l := range lines[:stop] {
					b.Write(l)
					b.WriteByte('\n')
				}
				if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), b.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
				tui := &screen{run: model.New()}
				if err := attach.Attach(context.Background(), dir, attach.Adapt(tui)); err != nil {
					t.Fatal(err)
				}
				// At a stop the run is live, as its process still ran then.
				rv, err := startTracker(t, newFakeRuns(supervisor.Run{ID: "r-1", Dir: dir, Events: dir, Live: tui.run.Exit == nil})).one("r-1")
				if err != nil {
					t.Fatal(err)
				}
				out := runOutput(rv, view{}, time.Now())
				compare(t, "the run's state", []string{pill(out.State, tui.run)}, []string{tuiPill(tui.run)})
				compare(t, "the steps", statusSteps(out), tuiSteps(tui.run))
				compare(t, "the items", statusItems(out), tuiItems(tui.run))
				compare(t, "the requests", statusRequests(out), tuiRequests(tui.run))
			})
		}
	}
	if n < 3 {
		t.Fatalf("%s holds %d recorded runs, want at least 3", parityData, n)
	}
}

// stops are where the replay of lines stops: at each question's last
// revision while it waits, and at the end.
func stops(t *testing.T, lines [][]byte) []int {
	t.Helper()
	at := map[string]int{}
	closed := map[string]bool{}
	for i, raw := range lines {
		l, err := events.Decode(raw)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		switch ev := l.Value.(type) {
		case *events.Question:
			if !closed[ev.ID] {
				at[ev.ID] = i + 1
			}
		case *events.Closed:
			closed[ev.ID] = true
		}
	}
	var out []int
	for _, n := range at {
		out = append(out, n)
	}
	out = append(out, len(lines))
	slices.Sort(out)
	return slices.Compact(out)
}

func compare(t *testing.T, what string, status, tui []string) {
	t.Helper()
	if !slices.Equal(status, tui) {
		t.Errorf("%s differ:\n  the status: %q\n  the TUI:    %q", what, status, tui)
	}
}

// tuiPill is the word the TUI's run bar paints its pill with: how a run
// that ended ended, else pausing or paused, waiting, or the run's state.
func tuiPill(run *model.Run) string {
	if run.Exit != nil {
		if run.End != "" {
			return run.End
		}
		if *run.Exit == 0 {
			return model.Passed
		}
		return model.Failed
	}
	switch {
	case run.Pause != "":
		return run.Pause
	case run.Idle():
		return model.Waiting
	case run.State == "":
		return events.RunStarting
	}
	return run.State
}

// pill is the pill a status in state says, of a run whose run event left
// run.
func pill(state string, run *model.Run) string {
	switch {
	case !live(state):
		return state
	case run.Pause != "":
		return run.Pause
	case state == runWaiting:
		return model.Waiting
	case run.State == "":
		return events.RunStarting
	}
	return run.State
}

func statusSteps(out RunOutput) []string {
	var rows []string
	for _, s := range out.Steps {
		rows = append(rows, fmt.Sprintf("%s %s run %d retry %d", s.Name, s.Status, s.Loops, len(s.Retries)))
	}
	return rows
}

func tuiSteps(run *model.Run) []string {
	var rows []string
	for _, s := range run.Steps {
		rows = append(rows, fmt.Sprintf("%s %s run %d retry %d", s.Name, s.Status, s.Loops, s.Retry))
	}
	return rows
}

func statusItems(out RunOutput) []string {
	var rows []string
	for _, s := range out.Steps {
		for _, it := range s.Items {
			rows = append(rows, s.Name+"["+strconv.Itoa(it.Index)+"] "+it.Label+" "+it.Status)
		}
	}
	return rows
}

func tuiItems(run *model.Run) []string {
	var rows []string
	for _, s := range run.Steps {
		for _, it := range s.Items {
			rows = append(rows, s.Name+"["+strconv.Itoa(it.Index)+"] "+it.Label+" "+it.Status)
		}
	}
	return rows
}

func statusRequests(out RunOutput) []string {
	var rows []string
	for _, r := range out.Pending {
		rows = append(rows, r.ID+" "+r.Kind+" "+r.Step)
	}
	return rows
}

func tuiRequests(run *model.Run) []string {
	var rows []string
	for _, r := range run.Requests {
		rows = append(rows, r.ID+" "+requestKind(r)+" "+r.Step)
	}
	return rows
}
