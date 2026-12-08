package web2

import (
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// Waits is what the page itself saw happen, which no event times: the
// waits progress reads, and the inputs the run asked a person for, which
// the model keeps no more once they were answered. Its zero value is not
// usable: make one with NewWaits. It is not safe for concurrent use.
type Waits struct {
	*progress.Waits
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
	return &Waits{Waits: w.Waits.Clone(), asked: slices.Clone(w.asked)}
}
