package progress

import (
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// replayBurst is how soon after a reader began following a run an event
// still counts as part of the replay of what the run wrote before: a span
// that opened and closed in it was not seen happen.
const replayBurst = 2 * time.Second

// Span is how long one question waited for a person, or, when Wait is
// set, how long one wait step waited on its condition (LRP-0041): To is
// zero while it is open.
type Span struct {
	ID, Step string
	From, To time.Time
	Wait     bool
}

// Settle is when an item of a for_each step that runs no looprail
// settled: its step's loop path, as LoopOf names it, and its index from 0.
// The loop path tells apart the runs of a step in two loops of a looprail
// step above it, which share the step's name in the events.
type Settle struct {
	Loop string
	Item int
	At   time.Time
}

// Waits is what no event times: when each question and each wait step's
// wait opened and closed, when each item of a for_each step that runs no
// looprail settled, and when the run ended. A reader that follows the run
// live fills it with Observe; a reader of a run folder builds it with
// Recorded. Its zero value is not usable. It is not safe for concurrent
// use.
type Waits struct {
	since time.Time
	spans []Span
	open  map[string]int
	// items are when each item was first seen settled, by its key, as
	// loop#item, loop as LoopOf names its step.
	items map[string]time.Time
	ended time.Time
}

// NewWaits starts watching at now.
func NewWaits(now time.Time) *Waits {
	return &Waits{since: now, open: map[string]int{}, items: map[string]time.Time{}}
}

// Recorded is the waits of a run whose record holds it from its start: the
// spans of its questions and waits, when its items settled, and when it
// ended, zero while it goes. A span still open has a zero To.
func Recorded(spans []Span, settles []Settle, ended time.Time) *Waits {
	w := &Waits{spans: slices.Clone(spans), open: map[string]int{}, items: map[string]time.Time{}, ended: ended}
	for i, s := range w.spans {
		if s.To.IsZero() {
			w.open[s.ID+"\x00"+s.Step] = i
		}
	}
	for _, s := range settles {
		w.items[itemKey(s.Loop, s.Item)] = s.At
	}
	return w
}

func itemKey(loop string, item int) string { return loop + "#" + strconv.Itoa(item) }

// LoopOf is the loop path Settle and ItemEnd name step by: its LoopPath, as
// w@2/fan, or its name in the events when it has none, as a step of the
// run itself does.
func LoopOf(step *model.Step) string {
	if step.LoopPath != "" {
		return step.LoopPath
	}
	return step.Name
}

// Observe takes the model as it stands at now.
func (w *Waits) Observe(run *model.Run, now time.Time) {
	seen := map[string]bool{}
	open := func(id, step string, from time.Time, wait bool) {
		key := id + "\x00" + step
		seen[key] = true
		if _, ok := w.open[key]; !ok {
			w.open[key] = len(w.spans)
			w.spans = append(w.spans, Span{ID: id, Step: step, From: from, Wait: wait})
		}
	}
	for _, r := range run.Requests {
		if r.Kind == model.KindQuestion {
			open(r.ID, r.Step, now, false)
		}
	}
	for _, wt := range run.Waits {
		from := now
		if wt.Since != nil {
			from = *wt.Since
		}
		open(wt.ID, wt.Step, from, true)
	}
	for key, i := range w.open {
		if seen[key] {
			continue
		}
		delete(w.open, key)
		if w.burst(now) && w.spans[i].From.Sub(w.since) < replayBurst {
			w.spans[i].To = w.spans[i].From
			continue
		}
		w.spans[i].To = now
	}
	for _, s := range run.Steps {
		for _, it := range s.Items {
			key := itemKey(LoopOf(s), it.Index)
			if _, ok := w.items[key]; !ok && model.Settled(it.Status) {
				w.items[key] = now
			}
		}
	}
	if run.State == "done" && w.ended.IsZero() {
		w.ended = now
	}
}

// burst says now is still in the replay of what the run wrote before the
// reader began following it.
func (w *Waits) burst(now time.Time) bool { return now.Sub(w.since) < replayBurst }

// Clone is a copy that Observe on w leaves alone.
func (w *Waits) Clone() *Waits {
	return &Waits{since: w.since, spans: slices.Clone(w.spans), open: maps.Clone(w.open), items: maps.Clone(w.items), ended: w.ended}
}

// Since is when the reader began following the run: zero for the waits of
// a record.
func (w *Waits) Since() time.Time { return w.since }

// lateSlack is how long before the reader began following the run
// something may start and still count as seen: a page starts just before
// its run.
const lateSlack = 5 * time.Second

// Unseen says what started at t started before the reader began following
// the run: questions that opened and closed since then are not in Waited,
// and the reader has only the run's record of it.
func (w *Waits) Unseen(t time.Time) bool {
	return !w.since.IsZero() && t.Before(w.since.Add(-lateSlack))
}

// Waited is how long questions waited for a person within [from, to], only
// those of the step named step when it is not empty. A question still open
// counts until now. Questions open at the same time count once: it is the
// time the run waited, which grows as a clock does while any of them is
// open. A wait step's wait is no question: Held counts it.
func (w *Waits) Waited(from, to, now time.Time, step string) time.Duration {
	return w.within(from, to, now, step, func(s Span) bool { return !s.Wait })
}

// Held is how long wait steps waited on their condition within [from, to],
// as Waited counts the questions: neither time waiting for a person nor
// time at work.
func (w *Waits) Held(from, to, now time.Time, step string) time.Duration {
	return w.within(from, to, now, step, func(s Span) bool { return s.Wait })
}

// idle is how long the run waited within [from, to], for a person or on a
// wait step's condition: the time no work counts.
func (w *Waits) idle(from, to, now time.Time, step string) time.Duration {
	return w.within(from, to, now, step, func(Span) bool { return true })
}

// within is how long the spans pick takes were open within [from, to],
// those open at the same time once.
func (w *Waits) within(from, to, now time.Time, step string, pick func(Span) bool) time.Duration {
	type cut struct{ a, b time.Time }
	var cuts []cut
	for _, s := range w.spans {
		if step != "" && s.Step != step || !pick(s) {
			continue
		}
		end := s.To
		if end.IsZero() {
			end = now
		}
		a, b := later(s.From, from), earlier(end, to)
		if b.After(a) {
			cuts = append(cuts, cut{a, b})
		}
	}
	slices.SortFunc(cuts, func(x, y cut) int { return x.a.Compare(y.a) })
	var total time.Duration
	var upTo time.Time
	for _, c := range cuts {
		a := later(c.a, upTo)
		if c.b.After(a) {
			total += c.b.Sub(a)
			upTo = c.b
		}
	}
	return total
}

// OpenSince is when the question, or wait, id of step opened, zero when it
// is not open or was not seen.
func (w *Waits) OpenSince(id, step string) time.Time {
	if i, ok := w.open[id+"\x00"+step]; ok {
		return w.spans[i].From
	}
	return time.Time{}
}

// AnyOpen says a question waits now.
func (w *Waits) AnyOpen() bool { return w.anyOpen(false) }

// AnyHeld says a wait step waits on its condition now.
func (w *Waits) AnyHeld() bool { return w.anyOpen(true) }

func (w *Waits) anyOpen(wait bool) bool {
	for _, i := range w.open {
		if w.spans[i].Wait == wait {
			return true
		}
	}
	return false
}

// ItemEnd is when item of the step whose loop path is loop settled, loop
// as LoopOf names it, and whether that was seen happen rather than
// replayed.
func (w *Waits) ItemEnd(loop string, item int) (time.Time, bool) {
	at, ok := w.items[itemKey(loop, item)]
	return at, ok && w.seen(at)
}

// End is when the run ended, and whether that was seen happen.
func (w *Waits) End() (time.Time, bool) {
	return w.ended, !w.ended.IsZero() && w.seen(w.ended)
}

// seen says what happened at t was seen happen, not replayed: the waits of
// a record saw everything.
func (w *Waits) seen(t time.Time) bool { return w.since.IsZero() || t.Sub(w.since) >= replayBurst }

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
