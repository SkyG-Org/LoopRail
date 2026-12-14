package optools

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type activityIn struct {
	Step string `json:"step" jsonschema:"The step, as run_status names it; a step of a looprail step is <step>/<name>, or <step>[<item>]/<name> in a for_each item."`
	Item *int   `json:"item,omitempty" jsonschema:"Which item of a for_each step, from 0; the step itself by default."`
}

func (s *Server) progressTools() []tool {
	return []tool{
		{"run.progress", typed(s.runProgress),
			"How far the run is: step n of m, the step that runs now and its state, item i of n at each for_each depth on the way to it, the rounds of the steps that run again, and the gates that sent the run back so far. A step in a looprail step's item's run that has a title also comes as shown, named by that title in place of the index, as run-waves[wave 3]/single-ticket[#1563]/code."},
		{"run.timing", typed(s.runTiming),
			"How long the run's finished work took, a page of steps at a time: each step's last pass once it finished, its earlier passes and its items that passed, every duration with the time the run waited for a person taken out, which it gives apart."},
		{"run.eta", typed(s.runETA),
			"How long the run, and the step that runs now, have left, as looprail computes it from the run's earlier passes or items: a range from the fastest to the slowest sample with its basis, or unknown with the reason, as for a first pass of a step not seen to end. It is a check on your own estimate and the fallback when you give none."},
		{"step.activity", typed(s.stepActivity),
			"What a running step, or an item of it, does now: its agent's last tool calls from its log, how long since its last record, whether it is producing output or idle, what it waits for as looprail records it, such as a person's answer or background tasks, and whether an item has not started yet. When its log cannot be read, such as a for_each step called without item, or holds no record yet, it answers unknown or no_log, never idle."},
		{"run.limits", typed(s.runLimits),
			"Each limit of the run with its slots in use, its cap and how many units wait for one, the running steps that wait for something as looprail records it, the items of running steps not started yet, and for each step its provider refused, for a usage limit or with a 4xx or 5xx API error, its error and when the limit resets as far as the error says, which an API error never does."},
	}
}

// clock is the time the progress tools read the run at.
func (s *Server) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func seconds(d time.Duration) float64 { return d.Round(time.Millisecond).Seconds() }

type placeView struct {
	Step string `json:"step"`
	// Shown is Step with each looprail step's item in it named by its run's
	// title, as run-waves[wave 3]/single-ticket; absent when none has one.
	Shown  string `json:"shown,omitempty"`
	Name   string `json:"name"`
	Item   int    `json:"item,omitempty"`
	Label  string `json:"label,omitempty"`
	Passed int    `json:"passed"`
	Of     int    `json:"of"`
}

type roundView struct {
	Step  string `json:"step"`
	Round int    `json:"round"`
}

type backView struct {
	Step  string `json:"step"`
	Times int    `json:"times"`
	More  bool   `json:"at_least,omitempty"`
	Max   int    `json:"max_loops,omitempty"`
}

type progressOut struct {
	Done  int    `json:"steps_done"`
	Total int    `json:"steps_total"`
	Step  string `json:"step,omitempty"`
	// Shown is Step as the fronts show it, as Run.ShownName names it.
	Shown  string `json:"shown,omitempty"`
	State  string `json:"state,omitempty"`
	Others int    `json:"other_steps_live,omitempty"`
	// Items are where the step that runs now is in each for_each step on
	// the way to it, outermost first; item is 0 for the step that runs now,
	// whose items run side by side.
	Items    []placeView `json:"items,omitempty"`
	Rounds   []roundView `json:"rounds,omitempty"`
	SentBack []backView  `json:"sent_back,omitempty"`
	Ended    bool        `json:"ended,omitempty"`
}

func (s *Server) runProgress(context.Context, struct{}) (any, error) {
	snap, err := RunProgress(s.runDir, s.clock())
	if err != nil {
		return nil, err
	}
	p := snap.Progress()
	out := progressOut{Done: p.Done, Total: p.Total, Step: p.Key, Shown: shownName(snap.Run, p.Key), State: p.State, Others: p.Others, Ended: snap.Ended}
	for _, pl := range p.Items {
		out.Items = append(out.Items, placeView{Step: pl.Key, Shown: shownName(snap.Run, pl.Key), Name: pl.Step, Item: pl.Item, Label: text.ClipBytes(pl.Label, maxLineBytes, text.CutBytes), Passed: pl.Passed, Of: pl.Of})
	}
	for _, r := range p.Rounds {
		out.Rounds = append(out.Rounds, roundView{Step: r.Key, Round: r.Round})
	}
	for _, b := range p.SentBack {
		out.SentBack = append(out.SentBack, backView{Step: b.Key, Times: b.Times, More: b.More, Max: b.Max})
	}
	return out, nil
}

type passView struct {
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
	Took     float64   `json:"took_seconds"`
	Waited   float64   `json:"waited_seconds,omitempty"`
	Held     float64   `json:"waited_on_a_condition_seconds,omitempty"`
}

type itemTimeView struct {
	Item   int     `json:"item"`
	Label  string  `json:"label,omitempty"`
	Took   float64 `json:"took_seconds"`
	Waited float64 `json:"waited_seconds,omitempty"`
	Held   float64 `json:"waited_on_a_condition_seconds,omitempty"`
}

type stepTimeView struct {
	Step     string         `json:"step"`
	Finished bool           `json:"finished"`
	Took     float64        `json:"took_seconds,omitempty"`
	Waited   float64        `json:"waited_seconds,omitempty"`
	Held     float64        `json:"waited_on_a_condition_seconds,omitempty"`
	Passes   []passView     `json:"earlier_passes,omitempty"`
	Items    []itemTimeView `json:"items,omitempty"`
}

type timingOut struct {
	Elapsed float64        `json:"elapsed_seconds"`
	Waited  float64        `json:"waited_for_a_person_seconds"`
	Held    float64        `json:"waited_on_a_condition_seconds"`
	Steps   []stepTimeView `json:"steps"`
	Total   int            `json:"total_steps"`
	Next    int            `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

func viewStepTime(st progress.StepTiming) stepTimeView {
	v := stepTimeView{Step: st.Key, Finished: st.Finished}
	if st.Finished {
		v.Took, v.Waited, v.Held = seconds(st.Took), seconds(st.Waited), seconds(st.Held)
	}
	for _, p := range st.Passes {
		v.Passes = append(v.Passes, passView{Started: p.Started.UTC(), Finished: p.Finished.UTC(), Took: seconds(p.Took), Waited: seconds(p.Waited), Held: seconds(p.Held)})
	}
	for _, it := range st.Items {
		v.Items = append(v.Items, itemTimeView{Item: it.Item, Label: text.ClipBytes(it.Label, maxLineBytes, text.CutBytes), Took: seconds(it.Took), Waited: seconds(it.Waited), Held: seconds(it.Held)})
	}
	return v
}

func (s *Server) runTiming(_ context.Context, in pageIn) (any, error) {
	snap, err := RunProgress(s.runDir, s.clock())
	if err != nil {
		return nil, err
	}
	tm := snap.Timing()
	steps, next, more, err := pageItems(tm.Steps, in.Offset, in.Limit, Name("run.timing"), "steps", func(_ int, st progress.StepTiming) stepTimeView {
		return viewStepTime(st)
	})
	if err != nil {
		return nil, err
	}
	return timingOut{Elapsed: seconds(tm.Elapsed), Waited: seconds(tm.Waited), Held: seconds(tm.Held), Steps: steps, Total: len(tm.Steps), Next: next, More: more}, nil
}

// basisView is what an estimate is drawn from.
type basisView struct {
	From    string    `json:"from"`
	Samples []float64 `json:"samples_seconds"`
	Fastest float64   `json:"fastest_seconds"`
	Slowest float64   `json:"slowest_seconds"`
	Of      int       `json:"items_of,omitempty"`
	In      float64   `json:"in_seconds"`
	Unseen  bool      `json:"may_hold_unseen_waits,omitempty"`
}

// estimateView is one estimate: a range of time left, from now, or
// unknown with the reason.
type estimateView struct {
	Kind   string     `json:"kind"`
	Why    string     `json:"why,omitempty"`
	Reason string     `json:"reason,omitempty"`
	Step   string     `json:"step,omitempty"`
	Lo     float64    `json:"lo_seconds,omitempty"`
	Hi     float64    `json:"hi_seconds,omitempty"`
	From   *time.Time `json:"earliest_end,omitempty"`
	To     *time.Time `json:"latest_end,omitempty"`
	// Text is the range as a person reads it, or unknown.
	Text  string     `json:"text"`
	Basis *basisView `json:"basis,omitempty"`
	// Says is the basis in one line, as a status update saves it.
	Says string `json:"basis_text,omitempty"`
}

type etaOut struct {
	Now    time.Time    `json:"now"`
	Run    estimateView `json:"run"`
	Step   estimateView `json:"step"`
	Waited float64      `json:"waited_for_a_person_seconds"`
	Held   float64      `json:"waited_on_a_condition_seconds"`
}

// whyText says why an estimate is unknown.
var whyText = map[progress.Why]string{
	progress.LittleWork: "the run has done under five minutes of work, the time it waited for a person or on a wait step taken out, or no step started",
	progress.NoSamples:  "this is a first pass of a step not seen to end, and fewer than two items of a for_each step it is in passed",
	progress.OneSample:  "the step has one earlier pass, and one sample is no range",
	progress.Overran:    "the work already ran about as long as its slowest sample",
	progress.MoreLeft:   "steps are left that the samples do not cover",
	progress.Ended:      "the run ended: nothing is left",
	progress.Holding:    "the step that runs now is a wait step waiting on its condition, and nothing says when it will hold",
}

// durationText is d as an estimate tells it.
func durationText(d time.Duration) string {
	t := progress.Rounded(d).String()
	if strings.HasSuffix(t, "m0s") {
		t = strings.TrimSuffix(t, "0s")
	}
	if strings.HasSuffix(t, "h0m") {
		t = strings.TrimSuffix(t, "0m")
	}
	return t
}

// viewEstimate is e read at now.
func viewEstimate(e progress.Estimate, now time.Time) estimateView {
	v := estimateView{Kind: strings.ToLower(string(e.Kind)), Step: e.Key}
	if b := e.Basis; b.From != "" {
		bv := &basisView{From: string(b.From), Samples: []float64{}, Fastest: seconds(b.Fastest), Slowest: seconds(b.Slowest), Of: b.Of, In: seconds(b.In), Unseen: b.Unseen}
		for _, d := range b.Samples {
			bv.Samples = append(bv.Samples, seconds(d))
		}
		v.Basis, v.Says = bv, basisText(e)
	}
	if e.Kind == progress.Unknown {
		v.Why, v.Reason, v.Text = string(e.Why), whyText[e.Why], "unknown"
		return v
	}
	from, to := now.Add(e.Lo).UTC(), now.Add(e.Hi).UTC()
	v.Lo, v.Hi, v.From, v.To = seconds(e.Lo), seconds(e.Hi), &from, &to
	switch {
	case e.Kind == progress.Floor:
		v.Text = "at least " + durationText(e.Lo)
	case e.Lo <= progress.Soon:
		v.Text = "up to " + durationText(e.Hi)
	default:
		v.Text = durationText(e.Lo) + " to " + durationText(e.Hi)
	}
	return v
}

// basisText says in one line what e is drawn from.
func basisText(e progress.Estimate) string {
	b := e.Basis
	var t string
	switch b.From {
	case progress.Passes:
		passes := "earlier passes"
		if len(b.Samples) == 1 {
			passes = "earlier pass"
		}
		t = fmt.Sprintf("%d %s of %s took %s to %s; this one is %s in", len(b.Samples), passes, e.Key, durationText(b.Fastest), durationText(b.Slowest), durationText(b.In))
	case progress.Items:
		t = fmt.Sprintf("%d of %d items of %s passed %s to %s after it started; it is %s in", len(b.Samples), b.Of, e.Key, durationText(b.Fastest), durationText(b.Slowest), durationText(b.In))
	default:
		return ""
	}
	t += ", the time the run waited for a person or on a wait step taken out"
	if b.Unseen {
		t += "; some samples began before looprail saw the run's waits, so they may hold time it waited for a person"
	}
	return t
}

// eta is run.eta's answer for the run folder read at now: the one function
// run.eta and status.post compute the estimate with.
func (s *Server) eta(now time.Time) (etaOut, error) {
	snap, err := RunProgress(s.runDir, now)
	if err != nil {
		return etaOut{}, err
	}
	return etaOut{Now: now.UTC(), Run: viewEstimate(snap.RunEstimate(), now), Step: viewEstimate(snap.Estimate(), now), Waited: seconds(snap.Waited()), Held: seconds(snap.Held())}, nil
}

func (s *Server) runETA(context.Context, struct{}) (any, error) {
	return s.eta(s.clock())
}

// quietAfter is how long a unit's log may go without a record before
// step.activity calls it idle.
const quietAfter = time.Minute

// recentCalls is how many of a unit's last tool calls step.activity gives.
const recentCalls = 5

type callView struct {
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	Text   string    `json:"text"`
}

type activityOut struct {
	Step   string `json:"step"`
	Item   *int   `json:"item,omitempty"`
	Status string `json:"status"`
	Loop   int    `json:"loop"`
	// Doing is producing, idle, waiting, not_started, not_running, or, when
	// its log cannot be read or holds no record, unknown or no_log.
	Doing   string     `json:"doing"`
	Calls   []callView `json:"last_tool_calls"`
	Last    *time.Time `json:"last_record,omitempty"`
	Quiet   float64    `json:"since_last_record_seconds,omitempty"`
	Elapsed float64    `json:"elapsed_seconds,omitempty"`
	Waiting string     `json:"waiting,omitempty"`
	ForSlot bool       `json:"waits_for_slot,omitempty"`
	Note    string     `json:"note,omitempty"`
}

// waitsForSlot says what a unit waits for, as StepState.Waiting says it,
// is a slot.
func waitsForSlot(waiting string) bool { return strings.Contains(strings.ToLower(waiting), "slot") }

// notStarted says what an item of a running step that has not started may
// wait for. Looprail does not record which, so neither tool claims one.
const notStarted = "an item not started waits for a slot of its step's limit or of the home's limit on its kind, in item order, or for a paused run to go on; looprail does not record which, and run_limits gives each limit's waiting count"

func (s *Server) stepActivity(_ context.Context, in activityIn) (any, error) {
	step, _, err := s.findStep(in.Step)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	out := activityOut{Step: in.Step, Item: in.Item, Status: step.Status, Loop: step.Loops, Calls: []callView{}, Waiting: step.Waiting, ForSlot: waitsForSlot(step.Waiting)}
	if in.Item != nil {
		if *in.Item < 0 || *in.Item >= len(step.Items) {
			return nil, fmt.Errorf("step %q has %d items, so no item %d", in.Step, len(step.Items), *in.Item)
		}
		out.Status = step.Items[*in.Item].Status
	}
	if step.Started != nil && step.Status == engine.Running {
		out.Elapsed = seconds(now.Sub(*step.Started))
	}
	_, recs, err := s.unitRecords(in.Step, nil, in.Item, nil)
	if err != nil {
		out.Note = err.Error()
	}
	var calls []logs.Record
	for _, r := range recs {
		if r.Kind == logs.KindCall {
			calls = append(calls, r)
		}
	}
	for _, r := range calls[max(len(calls)-recentCalls, 0):] {
		out.Calls = append(out.Calls, callView{At: r.At.UTC(), Source: r.Source, Text: text.ClipBytes(r.Text, maxLineBytes, text.CutBytes)})
	}
	if len(recs) > 0 {
		last := recs[len(recs)-1].At.UTC()
		out.Last, out.Quiet = &last, seconds(max(now.Sub(last), 0))
	}
	switch {
	case step.Status == engine.Running && out.Status == engine.Pending:
		// The step's Waiting is its running units', not this item's.
		out.Doing, out.Waiting, out.ForSlot, out.Note = "not_started", "", false, notStarted
	case step.Status != engine.Running || out.Status != engine.Running:
		out.Doing = "not_running"
		if out.Note == "" {
			out.Note = fmt.Sprintf("it is %s, not running: its log is as it left it", out.Status)
		}
	case out.Waiting != "":
		out.Doing = "waiting"
	case err != nil:
		// A log it cannot read says nothing of what the unit does.
		out.Doing = "unknown"
	case out.Last == nil:
		out.Doing = "no_log"
		out.Note = "its log holds no record yet, so what it does is unknown; a step that just started has none"
	case now.Sub(*out.Last) < quietAfter:
		out.Doing = "producing"
	default:
		out.Doing = "idle"
	}
	return out, nil
}

// resetText finds when a usage limit resets in the error the harness gave,
// as the operator's step-limited turn finds it.
var resetText = regexp.MustCompile(`(?i)\bresets?\b[^.\n]*`)

// resetUnknown is when a limit resets, for an error that does not say.
const resetUnknown = "unknown: the error does not say"

type limitView struct {
	Key     string `json:"key"`
	InUse   int    `json:"in_use"`
	Max     int    `json:"max,omitempty"`
	Waiting int    `json:"waiting,omitempty"`
}

type waitView struct {
	Step    string `json:"step"`
	Item    *int   `json:"item,omitempty"`
	Waiting string `json:"waiting"`
	ForSlot bool   `json:"waits_for_slot,omitempty"`
}

type limitedView struct {
	Step   string `json:"step"`
	Item   *int   `json:"item,omitempty"`
	Error  string `json:"error"`
	Resets string `json:"resets"`
}

// notStartedView is the items of a running step that have not started.
type notStartedView struct {
	Step  string `json:"step"`
	Items []int  `json:"items"`
}

type limitsOut struct {
	Limits  []limitView `json:"limits"`
	Waiting []waitView  `json:"waiting"`
	// NotStarted are the items of running steps not started yet, which
	// may wait for a slot: see notStarted.
	NotStarted []notStartedView `json:"items_not_started,omitempty"`
	Pending    []string         `json:"pending,omitempty"`
	Limited    []limitedView    `json:"provider_limited"`
	Note       string           `json:"note,omitempty"`
}

// maxLimitErrorBytes is the most of a limited step's error run.limits
// gives.
const maxLimitErrorBytes = 2000

func (s *Server) runLimits(context.Context, struct{}) (any, error) {
	st, err := s.state()
	if err != nil {
		return nil, err
	}
	out := limitsOut{Limits: []limitView{}, Waiting: []waitView{}, Limited: []limitedView{}}
	for _, k := range slices.Sorted(maps.Keys(st.Limits)) {
		u := st.Limits[k]
		out.Limits = append(out.Limits, limitView{Key: k, InUse: u.InUse, Max: u.Max, Waiting: u.Waiting})
	}
	runs := append([]rundir.ChildRun{{State: st}}, rundir.ChildRuns(s.runDir)...)
	full := false
	add := func(fn func()) {
		if len(out.Waiting)+len(out.NotStarted)+len(out.Pending)+len(out.Limited) >= maxItems {
			full = true
			return
		}
		fn()
	}
	for _, run := range runs {
		// A run that ended waits for nothing, though its record may hold
		// steps it never ran.
		live := run.State.Exit == nil && run.State.Finished == nil
		for _, step := range run.State.Steps {
			name := run.Prefix + step.Name
			switch {
			case !live:
			case step.Status == engine.Running:
				if step.Waiting != "" {
					add(func() {
						out.Waiting = append(out.Waiting, waitView{Step: name, Waiting: step.Waiting, ForSlot: waitsForSlot(step.Waiting)})
					})
				}
				var items []int
				for _, it := range step.Items {
					if it.Status == engine.Pending {
						items = append(items, it.Index)
					}
				}
				if len(items) > 0 {
					add(func() { out.NotStarted = append(out.NotStarted, notStartedView{Step: name, Items: items}) })
				}
			case step.Status == engine.Pending:
				add(func() { out.Pending = append(out.Pending, name) })
			}
			if step.Outcome == engine.Limited {
				add(func() { out.Limited = append(out.Limited, limited(name, nil, step.Error)) })
			}
			for _, it := range step.Items {
				if it.Outcome == engine.Limited {
					i := it.Index
					add(func() { out.Limited = append(out.Limited, limited(name, &i, it.Error)) })
				}
			}
		}
	}
	switch {
	case full:
		out.Note = fmt.Sprintf("the lists stop at %d entries", maxItems)
	case len(out.NotStarted) > 0:
		out.Note = notStarted
	}
	return out, nil
}

// limited is a step or item its provider refused, for a usage limit or with
// an API error, with when the limit resets as far as its error says.
func limited(step string, item *int, errText string) limitedView {
	reset := resetUnknown
	if m := resetText.FindString(errText); m != "" {
		reset = strings.TrimSpace(m)
	}
	return limitedView{Step: step, Item: item, Error: text.ClipBytes(errText, maxLimitErrorBytes, text.CutBytes), Resets: reset}
}

// shownName is the step key as the fronts show it, its looprail steps'
// items named by their runs' titles, as run-waves[wave 3]/single-ticket,
// or "" when it is key itself.
func shownName(run *model.Run, key string) string {
	if shown := run.ShownName(key); shown != key {
		return shown
	}
	return ""
}
