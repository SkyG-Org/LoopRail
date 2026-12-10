package engine

import "time"

// Wait is a wait step waiting on its condition (LRP-0041): its step and
// for_each item, its description, the condition, as spec.UntilFile or
// spec.UntilSignal, and
// when it began to wait. A wait asks nobody, and nothing answers it.
type Wait struct {
	Step        string
	Item        *int
	Description string
	Until       string
	Since       time.Time
}

// WaitShower is an Attention that shows a wait step's wait apart from its
// questions, as waiting and not as a question for a person: ShowWait shows
// w until the function it returns is called, which must be called once.
type WaitShower interface {
	ShowWait(w Wait) (end func())
}

// ShowWait shows w through a when a shows waits, and returns the function
// that ends it.
func ShowWait(a Attention, w Wait) (end func()) {
	if ws, ok := a.(WaitShower); ok {
		return ws.ShowWait(w)
	}
	return func() {}
}

// ShowWait passes a unit's wait on, so a unit's Attention shows waits as
// the run's does.
func (a *proposing) ShowWait(w Wait) func() {
	return ShowWait(a.Attention, w)
}
