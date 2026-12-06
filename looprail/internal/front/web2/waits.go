package web2

import (
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// replayBurst is how soon after the page began following a run an event
// still counts as part of the replay of what the run wrote before: a span
// that opened and closed in it was not seen happen.
const replayBurst = 2 * time.Second

// span is how long one question waited for a person, as the page saw it:
// To is zero while it is open.
type span struct {
	ID, Step string
	From, To time.Time
}

// Waits is what the page itself saw happen, which no event times: when each
// question opened and closed, when each item of a for_each step that runs
// no looprail settled, and when the run ended; and the inputs the run asked
// a person for, which the model keeps no more once they were answered. Its
// zero value is not usable: make one with NewWaits. It is not safe for
// concurrent use.
type Waits struct {
	since time.Time
	spans []span
	open  map[string]int
	// items are when each item was first seen settled, by its key, as
	// step#item.
	items map[string]time.Time
	ended time.Time
	// asked are the inputs the confirmation or the inputs form asked for,
	// in the order they asked.
	asked []asked
}

// asked is one input as the run asked a person for it, in the confirmation
// or the inputs form: its default, when it has one, and its source as the
// confirmation says it, given, default or required; required for the
// inputs form, which asks only for what is missing.
type asked struct {
	name       string
	def        any
	hasDefault bool
	source     string
}

// NewWaits starts watching at now.
func NewWaits(now time.Time) *Waits {
	return &Waits{since: now, open: map[string]int{}, items: map[string]time.Time{}}
}

// Observe takes the model as it stands at now.
func (w *Waits) Observe(run *model.Run, now time.Time) {
	seen := map[string]bool{}
	for _, r := range run.Requests {
		if r.Kind != model.KindQuestion {
			continue
		}
		key := r.ID + "\x00" + r.Step
		seen[key] = true
		if _, ok := w.open[key]; !ok {
			w.open[key] = len(w.spans)
			w.spans = append(w.spans, span{ID: r.ID, Step: r.Step, From: now})
		}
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
			key := s.Name + "#" + strconv.Itoa(it.Index)
			if _, ok := w.items[key]; !ok && model.Settled(it.Status) {
				w.items[key] = now
			}
		}
	}
	if run.State == "done" && w.ended.IsZero() {
		w.ended = now
	}
	for _, r := range run.Requests {
		switch {
		case r.Kind == model.KindConfirm && r.Confirm != nil:
			for _, in := range r.Confirm.Inputs {
				w.ask(asked{name: in.Name, def: in.Default, hasDefault: in.Default != nil, source: in.Source})
			}
		case r.Kind == model.KindInputs:
			for _, f := range r.Fields {
				w.ask(asked{name: f.Name, def: f.Default, hasDefault: f.Default != nil, source: "required"})
			}
		}
	}
}

// ask keeps a, in place of what was kept of the same input.
func (w *Waits) ask(a asked) {
	if i := slices.IndexFunc(w.asked, func(x asked) bool { return x.name == a.name }); i >= 0 {
		w.asked[i] = a
		return
	}
	w.asked = append(w.asked, a)
}

// burst says now is still in the replay of what the run wrote before the
// page began following it.
func (w *Waits) burst(now time.Time) bool { return now.Sub(w.since) < replayBurst }

// Clone is a copy that Observe on w leaves alone.
func (w *Waits) Clone() *Waits {
	return &Waits{since: w.since, spans: slices.Clone(w.spans), open: maps.Clone(w.open), items: maps.Clone(w.items), ended: w.ended, asked: slices.Clone(w.asked)}
}

// Since is when the page began following the run.
func (w *Waits) Since() time.Time { return w.since }

// lateSlack is how long before the page began following the run something
// may start and still count as seen: the page starts just before its run.
const lateSlack = 5 * time.Second

// unseen says what started at t started before the page began following
// the run: questions that opened and closed since then are not in waited,
// and the page has only the run's record of it.
func (w *Waits) unseen(t time.Time) bool { return t.Before(w.since.Add(-lateSlack)) }

// waited is how long questions waited for a person within [from, to], as
// the page saw them, only those of the step named step when it is not
// empty. A question still open counts until now. Questions open at the
// same time count once: it is the time the run waited, which grows as a
// clock does while any of them is open.
func (w *Waits) waited(from, to, now time.Time, step string) time.Duration {
	type cut struct{ a, b time.Time }
	var cuts []cut
	for _, s := range w.spans {
		if step != "" && s.Step != step {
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

// openSince is when the page saw the question id of step open, zero when it
// did not.
func (w *Waits) openSince(id, step string) time.Time {
	if i, ok := w.open[id+"\x00"+step]; ok {
		return w.spans[i].From
	}
	return time.Time{}
}

// anyOpen says a question waits now.
func (w *Waits) anyOpen() bool { return len(w.open) > 0 }

// itemEnd is when the page saw an item settle, and whether it saw that
// happen rather than replay it.
func (w *Waits) itemEnd(step string, item int) (time.Time, bool) {
	at, ok := w.items[step+"#"+strconv.Itoa(item)]
	return at, ok && at.Sub(w.since) >= replayBurst
}

// end is when the page saw the run end, and whether it saw that happen.
func (w *Waits) end() (time.Time, bool) {
	return w.ended, !w.ended.IsZero() && w.ended.Sub(w.since) >= replayBurst
}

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
