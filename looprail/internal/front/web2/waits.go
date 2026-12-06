package web2

import (
	"reflect"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// replayed is how soon after the page began following the run something
// it saw still counts as the replay of what the run wrote before, as
// progress counts it: the page did not see it happen then.
const replayed = 2 * time.Second

// Waits is what the page itself saw happen, which no event times: the
// waits progress reads, the inputs the run asked a person for, which the
// model keeps no more once they were answered, and when each status update
// of the operator came. Its zero value is not usable: make one with
// NewWaits. It is not safe for concurrent use.
type Waits struct {
	*progress.Waits
	// asked are the inputs the confirmation or the inputs form asked for,
	// in the order they asked.
	asked []asked
	// updates are when each status update of the operator came, oldest
	// first, and last is the latest as the model holds it.
	updates []time.Time
	last    *events.Operator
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
	return &Waits{Waits: progress.NewWaits(now)}
}

// Observe takes the model as it stands at now.
func (w *Waits) Observe(run *model.Run, now time.Time) {
	w.Waits.Observe(run, now)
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
	w.observeUpdates(run.Operator, now)
}

// observeUpdates notes when each status update the model holds that was
// not there at the last look came: several may come between two looks.
func (w *Waits) observeUpdates(op *model.Operator, now time.Time) {
	if op == nil || op.Status == nil || op.Status == w.last {
		return
	}
	fresh := len(op.Statuses) + 1
	if w.last != nil {
		for i := len(op.Statuses) - 1; i >= 0; i-- {
			if reflect.DeepEqual(op.Statuses[i], *w.last) {
				fresh = len(op.Statuses) - i
				break
			}
		}
	}
	for range fresh {
		w.updates = append(w.updates, now)
	}
	w.last = op.Status
}

// Updates is how many status updates of the operator the page saw come.
func (w *Waits) Updates() int { return len(w.updates) }

// UpdateAt is when the status update back updates before the latest came,
// and whether the page saw it come rather than replayed it.
func (w *Waits) UpdateAt(back int) (time.Time, bool) {
	i := len(w.updates) - 1 - back
	if i < 0 {
		return time.Time{}, false
	}
	at := w.updates[i]
	return at, at.Sub(w.Since()) >= replayed
}

// ask keeps a, in place of what was kept of the same input.
func (w *Waits) ask(a asked) {
	if i := slices.IndexFunc(w.asked, func(x asked) bool { return x.name == a.name }); i >= 0 {
		w.asked[i] = a
		return
	}
	w.asked = append(w.asked, a)
}

// Clone is a copy that Observe on w leaves alone.
func (w *Waits) Clone() *Waits {
	return &Waits{Waits: w.Waits.Clone(), asked: slices.Clone(w.asked), updates: slices.Clone(w.updates), last: w.last}
}
