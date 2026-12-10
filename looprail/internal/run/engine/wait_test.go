package engine

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

type lastSaved struct{ cp *Checkpoint }

func (l *lastSaved) Save(cp Checkpoint) error {
	l.cp = &cp
	return nil
}

// A wait step's loop is saved as in flight as it begins, so a run stopped
// while it waits resumes the wait in that loop rather than anew.
func TestAWaitStepIsSavedInFlightAsItBegins(t *testing.T) {
	saved := &lastSaved{}
	c := newCheckpoints(nil, saved, func(err error) { t.Fatal(err) })
	c.begin(StepState{Name: "w", Kind: spec.KindWait, Loops: 1})
	if saved.cp == nil || saved.cp.Steps["w"] == nil || !saved.cp.Steps["w"].Active || saved.cp.Steps["w"].Loops != 1 {
		t.Fatalf("saved %+v", saved.cp)
	}
	again := newCheckpoints(saved.cp, nil, nil)
	if !again.resumes("w", 1) {
		t.Error("the run continued from it does not resume the wait's loop")
	}
}
