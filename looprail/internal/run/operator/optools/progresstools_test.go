package optools

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// replayRun is the run folder of the first lines of the recorded run
// name, as replayFolder writes it, with a run record of the run's own
// steps and limits as its events leave them, and a client of its tools
// that reads it at the time of its latest step event. It returns the
// client, the folder, that time and the page's snapshot.
func replayRun(t *testing.T, name string, lines int) (*client, string, time.Time, *progress.Snapshot) {
	t.Helper()
	dir, now, page := replayFolder(t, name, lines)
	run, err := appliedEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := rundir.State{Looprail: name, Started: now.Add(-time.Hour), Limits: map[string]engine.Usage{}}
	for k, l := range run.Limits {
		u := engine.Usage{Max: l.Max, InUse: l.InUse}
		if l.Waiting != nil {
			u.Waiting = *l.Waiting
		}
		st.Limits[k] = u
	}
	for _, s := range run.Steps {
		if strings.Contains(s.Name, "/") {
			continue
		}
		step := engine.StepState{Name: s.Name, Kind: s.Kind, Status: s.Status, Loops: s.Loops, Started: s.Started, Finished: s.Finished,
			Waiting: s.Waiting, Error: s.Error, Outcome: s.Outcome}
		for _, it := range s.Items {
			step.Items = append(step.Items, engine.ItemState{Index: it.Index, Status: it.Status, Error: it.Error})
		}
		st.Steps = append(st.Steps, step)
	}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, rundir.StateFile), string(b))
	c := connect(t, dir)
	c.srv.now = func() time.Time { return now }
	return c, dir, now, page
}

// The progress tools read a replayed run as the simple page that followed
// it live shows it: the same progress, timings and estimates, a first pass
// of a step not seen to end unknown, and every read tool answers.
func TestProgressToolsReadAReplayedRunAsThePage(t *testing.T) {
	for _, tc := range []struct {
		run   string
		lines int
		kind  string
		why   progress.Why
	}{
		{"single_ticket", 1500, "range", ""},
		{"single_ticket", 1810, "floor", ""},
		{"single_ticket", 300, "unknown", progress.NoSamples},
		{"wave_tickets", 2200, "unknown", progress.NoSamples},
	} {
		c, _, now, page := replayRun(t, tc.run, tc.lines)

		var eta etaOut
		c.call("run.eta", nil, &eta)
		for _, e := range []struct {
			what string
			got  estimateView
			want progress.Estimate
		}{{"step", eta.Step, page.Estimate()}, {"run", eta.Run, page.RunEstimate()}} {
			if e.got.Kind != strings.ToLower(string(e.want.Kind)) || e.got.Lo != seconds(e.want.Lo) || e.got.Hi != seconds(e.want.Hi) ||
				e.got.Why != string(e.want.Why) || e.got.Step != e.want.Key {
				t.Errorf("%s line %d: run.eta's %s %+v, want %+v", tc.run, tc.lines, e.what, e.got, e.want)
			}
			if e.want.Kind != progress.Unknown && (e.got.From == nil || !e.got.From.Equal(now.Add(e.want.Lo)) || e.got.Basis == nil || e.got.Says == "") {
				t.Errorf("%s line %d: run.eta's %s gives no ends or basis: %+v", tc.run, tc.lines, e.what, e.got)
			}
		}
		if eta.Step.Kind != tc.kind || eta.Step.Why != string(tc.why) {
			t.Errorf("%s line %d: run.eta's step %+v, want %s %s", tc.run, tc.lines, eta.Step, tc.kind, tc.why)
		}
		if tc.kind == "unknown" && (eta.Step.Text != "unknown" || eta.Step.Reason == "" || eta.Step.From != nil) {
			t.Errorf("%s line %d: an unknown estimate %+v", tc.run, tc.lines, eta.Step)
		}

		var p progressOut
		c.call("run.progress", nil, &p)
		want := page.Progress()
		if p.Done != want.Done || p.Total != want.Total || p.Step != want.Key || p.State != want.State || len(p.Items) != len(want.Items) ||
			len(p.Rounds) != len(want.Rounds) || len(p.SentBack) != len(want.SentBack) {
			t.Errorf("%s line %d: run.progress %+v, want %+v", tc.run, tc.lines, p, want)
		}

		var tm timingOut
		c.call("run.timing", map[string]any{"limit": maxItems}, &tm)
		wantTm := page.Timing()
		if tm.Total != len(wantTm.Steps) || len(tm.Steps) != len(wantTm.Steps) || tm.Elapsed != seconds(wantTm.Elapsed) || tm.Waited != seconds(wantTm.Waited) {
			t.Errorf("%s line %d: run.timing %+v, want %+v", tc.run, tc.lines, tm, wantTm)
		}
		for i := range min(len(tm.Steps), len(wantTm.Steps)) {
			if got, w := tm.Steps[i], viewStepTime(wantTm.Steps[i]); got.Step != w.Step || got.Took != w.Took || len(got.Passes) != len(w.Passes) || len(got.Items) != len(w.Items) {
				t.Errorf("%s line %d: run.timing step %d %+v, want %+v", tc.run, tc.lines, i, got, w)
			}
		}

		var limits limitsOut
		c.call("run.limits", nil, &limits)
		if len(limits.Limits) == 0 {
			t.Errorf("%s line %d: run.limits gives no limit: %+v", tc.run, tc.lines, limits)
		}
		if want.Key != "" && !strings.Contains(want.Key, "/") {
			var act activityOut
			c.call("step.activity", map[string]any{"step": want.Key}, &act)
			if act.Status != engine.Running || act.Doing == "not_running" {
				t.Errorf("%s line %d: step.activity of %s %+v", tc.run, tc.lines, want.Key, act)
			}
		}
	}
}

// appendRecords adds recs to the run log replayFolder wrote, after its
// records.
func appendRecords(t *testing.T, dir string, recs ...logs.Record) {
	t.Helper()
	path := filepath.Join(dir, "logs", "0001", logs.RunProducer, "000001.jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for i, r := range recs {
		r.V, r.Seq, r.Session, r.Source = logs.Version, uint64(1_000_000+i), 1, logs.SourceLooprail
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
}

// The time a question of the running step waited for a person, within its
// pass, is left out of how far in the pass is, so run.eta's range is that
// much later, and run.timing gives the wait apart.
func TestRunETALeavesOutTheTimeWaitingForAPerson(t *testing.T) {
	c, dir, now, _ := replayRun(t, "single_ticket", 1500)
	var before etaOut
	c.call("run.eta", nil, &before)
	if before.Step.Basis == nil || before.Step.Kind == "unknown" {
		t.Fatalf("no estimate to shift: %+v", before.Step)
	}
	wait := time.Duration(before.Step.Basis.In/2) * time.Second
	from := now.Add(-2 * wait)
	appendRecords(t, dir,
		logs.Record{At: from, Kind: logs.KindQuestion, Step: before.Step.Step, Data: data(t, logs.QuestionData{ID: "w-1"})},
		logs.Record{At: from.Add(wait), Kind: logs.KindAnswer, Step: before.Step.Step, Data: data(t, logs.ClosedData{ID: "w-1"})})
	var after etaOut
	c.call("run.eta", nil, &after)
	shift := seconds(wait)
	if after.Step.Kind == "unknown" || after.Step.Lo != before.Step.Lo+shift || after.Step.Hi != before.Step.Hi+shift || after.Step.Basis.In != before.Step.Basis.In-shift {
		t.Errorf("a wait of %v: run.eta %+v, before it %+v", wait, after.Step, before.Step)
	}
	if after.Waited != before.Waited+shift {
		t.Errorf("waited %v, before it %v", after.Waited, before.Waited)
	}
	var tm timingOut
	c.call("run.timing", nil, &tm)
	if tm.Waited != after.Waited {
		t.Errorf("run.timing waited %v, run.eta %v", tm.Waited, after.Waited)
	}
}

// step.activity gives a running step's last tool calls, how long since its
// last record and what it waits for, and run.limits each limit, the units
// that wait and when a provider's limit resets.
func TestStepActivityAndRunLimits(t *testing.T) {
	t.Setenv("OPTOOLS_TOKEN", "s3cret-value")
	t.Setenv(operator.SecretsEnv, "OPTOOLS_TOKEN")
	f := newFixture(t)
	started := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	var st rundir.State
	b, err := os.ReadFile(filepath.Join(f.runDir, rundir.StateFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	st.Limits = map[string]engine.Usage{"agent": {Max: 1, InUse: 1, Waiting: 2}, "shell": {InUse: 0}}
	st.Steps = append(st.Steps,
		engine.StepState{Name: "lint", Kind: "agent", Status: engine.Running, Started: &started, Waiting: "2 background tasks: looprail-dev test"},
		engine.StepState{Name: "each", Kind: "agent", Status: engine.Running, Started: &started,
			Items: []engine.ItemState{{Index: 0, Status: engine.Running}, {Index: 1, Status: engine.Pending}}},
		engine.StepState{Name: "docs", Kind: "agent", Status: engine.Failed, Outcome: engine.Limited,
			Error: "usage limit reached for s3cret-value. Your limit resets at 3pm (UTC). Try again later."})
	b, err = json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.runDir, rundir.StateFile), string(b))
	l, err := logs.Open(f.runDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	unit := l.Step("each", 0, new(0), nil)
	for i := range 7 {
		unit.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindCall, Text: "read file " + string(rune('a'+i))})
	}
	unit.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "reading"})
	unit.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	c := connect(t, f.runDir)

	var act activityOut
	c.srv.now = func() time.Time { return time.Now() }
	c.call("step.activity", map[string]any{"step": "each", "item": 0}, &act)
	if len(act.Calls) != recentCalls || act.Calls[recentCalls-1].Text != "read file g" || act.Last == nil || act.Doing != "producing" || act.ForSlot {
		t.Errorf("step.activity of a working item %+v", act)
	}
	c.srv.now = func() time.Time { return time.Now().Add(time.Hour) }
	c.call("step.activity", map[string]any{"step": "each", "item": 0}, &act)
	if act.Doing != "idle" || act.Quiet < 3500 {
		t.Errorf("step.activity of a quiet item %+v", act)
	}
	c.call("step.activity", map[string]any{"step": "each", "item": 1}, &act)
	if act.Doing != "not_started" || act.ForSlot || act.Waiting != "" || len(act.Calls) != 0 || act.Note != notStarted {
		t.Errorf("step.activity of an item not started %+v", act)
	}
	act = activityOut{}
	c.call("step.activity", map[string]any{"step": "each"}, &act)
	if act.Doing != "unknown" || act.Note == "" || act.Last != nil {
		t.Errorf("step.activity of a running step whose log it cannot read %+v", act)
	}
	c.call("step.activity", map[string]any{"step": "lint"}, &act)
	if act.Doing != "waiting" || act.Waiting != "2 background tasks: looprail-dev test" || act.ForSlot {
		t.Errorf("step.activity of a step waiting for its tasks %+v", act)
	}
	c.call("step.activity", map[string]any{"step": "code"}, &act)
	if act.Doing != "not_running" || act.Status != engine.Failed || len(act.Calls) != 0 || act.Last == nil {
		t.Errorf("step.activity of a failed step %+v", act)
	}
	if msg := c.fails("step.activity", map[string]any{"step": "each", "item": 5}); !strings.Contains(msg, "2 items") {
		t.Errorf("step.activity of an item past the list: %s", msg)
	}

	text := c.text("run.limits", nil)
	if strings.Contains(text, "s3cret-value") || !strings.Contains(text, "[env.OPTOOLS_TOKEN]") {
		t.Errorf("run.limits leaks the secret: %s", text)
	}
	var limits limitsOut
	c.call("run.limits", nil, &limits)
	if len(limits.Limits) != 2 || limits.Limits[0] != (limitView{Key: "agent", InUse: 1, Max: 1, Waiting: 2}) {
		t.Errorf("run.limits limits %+v", limits.Limits)
	}
	if len(limits.Waiting) != 1 || limits.Waiting[0].Step != "lint" || limits.Waiting[0].ForSlot {
		t.Errorf("run.limits waiting %+v", limits.Waiting)
	}
	if len(limits.NotStarted) != 1 || limits.NotStarted[0].Step != "each" || !slices.Equal(limits.NotStarted[0].Items, []int{1}) || limits.Note != notStarted {
		t.Errorf("run.limits items not started %+v %q", limits.NotStarted, limits.Note)
	}
	if len(limits.Pending) != 1 || limits.Pending[0] != "test" {
		t.Errorf("run.limits pending %+v", limits.Pending)
	}
	if len(limits.Limited) != 1 || limits.Limited[0].Step != "docs" || limits.Limited[0].Resets != "resets at 3pm (UTC)" {
		t.Errorf("run.limits limited %+v", limits.Limited)
	}
	st.Steps[len(st.Steps)-1].Error = "usage limit reached"
	b, _ = json.Marshal(st)
	writeFile(t, filepath.Join(f.runDir, rundir.StateFile), string(b))
	c.call("run.limits", nil, &limits)
	if len(limits.Limited) != 1 || limits.Limited[0].Resets != resetUnknown {
		t.Errorf("run.limits of an error that names no reset %+v", limits.Limited)
	}
}

// status.post works once in a status turn: it saves the update with the
// run's estimate as run.eta gives it at that time, unknown while the run's
// is, even when the running step's is known, in the operator's folder and
// the turn's journal, its secrets hidden. A call that fails to save uses the
// turn's one post, so a retry never saves a second update. An estimate
// whose eta_from is past, or whose eta_to is more than 7 days off, is
// refused without using it.
func TestStatusPost(t *testing.T) {
	t.Setenv("OPTOOLS_TOKEN", "s3cret-value")
	t.Setenv(operator.SecretsEnv, "OPTOOLS_TOKEN")
	args := map[string]any{"headline": "Coding with s3cret-value", "detail": "The code step runs.", "worries": []string{"slow"}, "confidence": "medium"}
	for _, tc := range []struct {
		lines     int
		stepKnown bool
	}{{1500, true}, {300, false}} {
		c, dir, now, page := replayRun(t, "single_ticket", tc.lines)
		if msg := c.fails("status.post", args); !strings.Contains(msg, "no operator turn") {
			t.Errorf("status.post with no turn: %s", msg)
		}
		startTurn(t, dir, operator.TurnNote)
		if msg := c.fails("status.post", args); !strings.Contains(msg, "status") || !strings.Contains(msg, "note turn") {
			t.Errorf("status.post in a note turn: %s", msg)
		}
		failed := startTurn(t, dir, operator.TurnStatus)
		if msg := c.fails("status.post", map[string]any{"headline": "x", "confidence": "sure"}); !strings.Contains(msg, "confidence") {
			t.Errorf("status.post with a bad confidence: %s", msg)
		}
		statusPath := filepath.Join(dir, operator.Dir, "status.jsonl")
		if err := os.MkdirAll(statusPath, 0o755); err != nil {
			t.Fatal(err)
		}
		if msg := c.fails("status.post", args); !strings.Contains(msg, "none is saved") {
			t.Errorf("status.post with status.jsonl unwritable: %s", msg)
		}
		if err := os.Remove(statusPath); err != nil {
			t.Fatal(err)
		}
		if msg := c.fails("status.post", args); !strings.Contains(msg, "already used") {
			t.Errorf("status.post after a failed post in its turn: %s", msg)
		}
		if _, err := os.Stat(statusPath); !os.IsNotExist(err) {
			t.Errorf("a refused retry wrote status.jsonl: %v", err)
		}
		if entries := journal(t, dir, failed); len(entries) != 0 {
			t.Errorf("a failed post journaled %+v", entries)
		}
		turn := startTurn(t, dir, operator.TurnStatus)
		withETA := func(from, to string) map[string]any {
			m := maps.Clone(args)
			m["eta_from"], m["eta_to"], m["eta_basis"] = from, to, "build took 10m"
			return m
		}
		if msg := c.fails("status.post", withETA("20m", "169h")); !strings.Contains(msg, "eta_to, 169h, is more than 7 days from now") {
			t.Errorf("status.post with eta_to past the bound: %s", msg)
		}
		if msg := c.fails("status.post", withETA(now.Add(-time.Minute).Format(time.RFC3339), "40m")); !strings.Contains(msg, "eta_from") || !strings.Contains(msg, "is before now") {
			t.Errorf("status.post with eta_from past: %s", msg)
		}
		var out statusPostOut
		c.call("status.post", args, &out)
		if msg := c.fails("status.post", args); !strings.Contains(msg, "already posted") {
			t.Errorf("a second status.post: %s", msg)
		}
		saved := out.Status
		if !saved.Time.Equal(now) || saved.Headline != "Coding with [env.OPTOOLS_TOKEN]" || saved.Confidence != "medium" || len(saved.Worries) != 1 {
			t.Errorf("line %d: status.post saved %+v", tc.lines, saved)
		}
		if page.RunEstimate().Kind != progress.Unknown || (page.Estimate().Kind != progress.Unknown) != tc.stepKnown {
			t.Fatalf("line %d: the page's estimates are run %+v, step %+v", tc.lines, page.RunEstimate(), page.Estimate())
		}
		if saved.ETA != nil || out.ETA.Kind != "unknown" || out.ETA.Why != string(page.RunEstimate().Why) {
			t.Errorf("line %d: an unknown estimate saved as %+v, %+v", tc.lines, saved.ETA, out.ETA)
		}
		folder, err := operator.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		all, err := folder.Statuses()
		if err != nil || len(all) != 1 || all[0].Headline != saved.Headline || (all[0].ETA == nil) != (saved.ETA == nil) {
			t.Errorf("line %d: status.jsonl %+v, %v", tc.lines, all, err)
		}
		entries := journal(t, dir, turn)
		if len(entries) != 1 || entries[0].Kind != operator.EntryStatus || entries[0].Status.Headline != saved.Headline {
			t.Errorf("line %d: journal %+v", tc.lines, entries)
		}
		for _, rel := range []string{"status.jsonl", filepath.Join("turns", strconv.Itoa(turn.N), "journal.jsonl")} {
			b, err := os.ReadFile(filepath.Join(dir, operator.Dir, rel))
			if err != nil || strings.Contains(string(b), "s3cret-value") {
				t.Errorf("%s = %q, %v", rel, b, err)
			}
		}
	}
}

// A status update saves the run's estimate as run.eta views it, and never
// the running step's in its place.
func TestStatusOfSavesOnlyTheRunsEstimate(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	in := statusPostIn{Headline: "Testing", Confidence: operator.ConfidenceHigh}
	step := progress.Estimate{Kind: progress.Range, Key: "test", Lo: 10 * time.Minute, Hi: 20 * time.Minute,
		Basis: progress.Basis{From: progress.Passes, Samples: []time.Duration{15 * time.Minute, 25 * time.Minute}, Fastest: 15 * time.Minute, Slowest: 25 * time.Minute, In: 5 * time.Minute}}
	known := etaOut{Now: now, Run: viewEstimate(step, now), Step: viewEstimate(step, now)}
	st := statusOf(in, nil, known)
	if st.ETA == nil || !st.ETA.From.Equal(now.Add(10*time.Minute)) || !st.ETA.To.Equal(now.Add(20*time.Minute)) || st.ETA.Basis != known.Run.Says || st.ETA.Basis == "" || st.ETA.Source != events.ETAComputed {
		t.Errorf("a known run estimate saved as %+v", st.ETA)
	}
	unknown := etaOut{Now: now, Run: viewEstimate(progress.Estimate{Kind: progress.Unknown, Why: progress.MoreLeft}, now), Step: viewEstimate(step, now)}
	if st := statusOf(in, nil, unknown); st.ETA != nil || !st.Time.Equal(now) {
		t.Errorf("an unknown run estimate, the step's known, saved as %+v", st)
	}
}

// The operator's own estimate wins over run.eta's, is saved with its
// source, and is checked against run.eta's range when that is known.
func TestStatusOfSavesTheOperatorsOwnEstimate(t *testing.T) {
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	run := progress.Estimate{Kind: progress.Range, Key: "test", Lo: 10 * time.Minute, Hi: 20 * time.Minute,
		Basis: progress.Basis{From: progress.Passes, Samples: []time.Duration{15 * time.Minute, 25 * time.Minute}, Fastest: 15 * time.Minute, Slowest: 25 * time.Minute, In: 5 * time.Minute}}
	known := etaOut{Now: now, Run: viewEstimate(run, now)}
	unknown := etaOut{Now: now, Run: viewEstimate(progress.Estimate{Kind: progress.Unknown, Why: progress.NoSamples}, now)}
	for _, tc := range []struct {
		name     string
		from, to string
		eta      etaOut
		check    bool
	}{
		{"durations, run.eta unknown", "20m", "40m", unknown, false},
		{"close to run.eta", "15m", "30m", known, false},
		{"far below run.eta", "1m", "2m", known, true},
		{"far above run.eta", "2h", "3h", known, true},
		{"4 times run.eta, the ranges close", "50m", "70m", known, true},
		{"3 times run.eta", "40m", "50m", known, false},
		{"absolute times", now.Add(12 * time.Minute).Format(time.RFC3339), now.Add(18 * time.Minute).Format(time.RFC3339), known, false},
		{"7 days at most", "144h", "168h", unknown, false},
	} {
		in := statusPostIn{Headline: "Testing", Confidence: operator.ConfidenceMedium, ETAFrom: tc.from, ETATo: tc.to, ETABasis: "build took 10m; 4 steps left"}
		own, err := ownEstimate(in, now)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		st := statusOf(in, own, tc.eta)
		if st.ETA == nil || st.ETA.Source != events.ETAOperator || st.ETA.Basis != in.ETABasis || !st.ETA.From.Equal(own.From) || (st.ETA.Check != "") != tc.check {
			t.Errorf("%s: saved %+v", tc.name, st.ETA)
		}
	}
	for _, in := range []statusPostIn{
		{ETAFrom: "20m"},
		{ETAFrom: "20m", ETATo: "40m"},
		{ETABasis: "a guess"},
		{ETAFrom: "40m", ETATo: "20m", ETABasis: "x"},
		{ETAFrom: "-5m", ETATo: "20m", ETABasis: "x"},
		{ETAFrom: "soon", ETATo: "20m", ETABasis: "x"},
		{ETAFrom: now.Add(-time.Hour).Format(time.RFC3339), ETATo: now.Add(-time.Minute).Format(time.RFC3339), ETABasis: "x"},
		{ETAFrom: now.Add(-time.Minute).Format(time.RFC3339), ETATo: "40m", ETABasis: "x"},
		{ETAFrom: "20m", ETATo: "169h", ETABasis: "x"},
		{ETAFrom: "20m", ETATo: now.Add(8 * 24 * time.Hour).Format(time.RFC3339), ETABasis: "x"},
	} {
		if _, err := ownEstimate(in, now); err == nil {
			t.Errorf("ownEstimate(%+v) took it", in)
		}
	}
}
