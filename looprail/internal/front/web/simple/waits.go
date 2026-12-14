package simple

import (
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// Waits is what the page itself saw happen, which no event times: the
// waits progress reads. The inputs the run asked a person for are the
// model's, which keeps them once they were answered, so a page that
// attaches late marks them as one that followed the run from its start.
// Its zero value is not usable: make one with NewWaits. It is not safe for
// concurrent use.
type Waits struct {
	*progress.Waits
}

// NewWaits starts watching at now.
func NewWaits(now time.Time) *Waits {
	return &Waits{Waits: progress.NewWaits(now)}
}

// Observe takes the model as it stands at now.
func (w *Waits) Observe(run *model.Run, now time.Time) {
	w.Waits.Observe(run, now)
}

// Clone is a copy that Observe on w leaves alone.
func (w *Waits) Clone() *Waits {
	return &Waits{Waits: w.Waits.Clone()}
}
