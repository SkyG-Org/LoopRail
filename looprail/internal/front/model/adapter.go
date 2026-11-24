package model

import (
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// Viewer is a front end the model drives: it is handed the model and what
// each event changed in it.
type Viewer interface {
	// Mode names the front end in the replies it appends, as attach.Front's
	// does.
	Mode() string
	// Attached gives the front end the function that appends a reply to the
	// run's replies.jsonl, before the first event.
	Attached(reply func(reply []byte) error)
	// Changed is called after an event changed the model, under the
	// adapter's lock: the front end reads run there, or keeps a Clone,
	// and never keeps run itself.
	Changed(run *Run, change Change)
}

// Adapter makes a Viewer a front end attach.Attach feeds: it applies each
// event to its model and hands the model and the change on. A line that
// did not decode, a reply, and an event that changed nothing are not
// handed on.
type Adapter struct {
	mu    sync.Mutex
	run   *Run
	front Viewer
}

// Adapt drives front with a model of its own.
func Adapt(front Viewer) *Adapter {
	return &Adapter{run: New(), front: front}
}

func (a *Adapter) Mode() string { return a.front.Mode() }

func (a *Adapter) Attached(reply func([]byte) error) { a.front.Attached(reply) }

// Event applies one event of the run, as attach.Front takes it.
func (a *Adapter) Event(_ []byte, line events.Line, err error) {
	if err != nil || line.Direction != events.DirEvent {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.run.Apply(line.Value); !c.Empty() {
		a.front.Changed(a.run, c)
	}
}

// Read calls fn with the model, under the lock events are applied under.
func (a *Adapter) Read(fn func(run *Run)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	fn(a.run)
}
