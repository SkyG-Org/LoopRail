package attach

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

var _ Front = (*Adapter)(nil)

type viewer struct {
	replied func([]byte) error
	reader  *content.Reader
	changes []model.Change
	steps   []int
}

func (v *viewer) Mode() string { return "test" }
func (v *viewer) Attached(reply func([]byte) error, reader *content.Reader) {
	v.replied, v.reader = reply, reader
}
func (v *viewer) Changed(run *model.Run, c model.Change) {
	v.changes = append(v.changes, c)
	v.steps = append(v.steps, len(run.Steps))
}

// The adapter applies each event and hands on the model and what changed,
// and nothing for a line that did not decode or a reply.
func TestTheAdapterHandsOnEachChange(t *testing.T) {
	v := &viewer{}
	a := Adapt(v)
	reader := content.Open(t.TempDir())
	a.Attached(func([]byte) error { return nil }, reader)
	if a.Mode() != "test" || v.replied == nil || v.reader != reader {
		t.Fatal("the adapter did not pass the front end its mode, reply and reader")
	}
	for _, raw := range []string{
		`{"event":"step","step":"code","status":"running","loops":1}`,
		`{"answer":"q1","text":"go on"}`,
		`not json`,
		`{"event":"step","step":"check","status":"pending","loops":0}`,
	} {
		line, err := events.Decode([]byte(raw))
		a.Event([]byte(raw), line, err)
	}
	if len(v.changes) != 2 || v.changes[1].Steps[0] != "check" || v.steps[0] != 1 || v.steps[1] != 2 {
		t.Fatalf("handed on %+v with %v steps", v.changes, v.steps)
	}
	a.Read(func(run *model.Run) {
		if run.Step("code") == nil || run.Step("code").Status != model.Running {
			t.Errorf("the model holds %+v", run.Steps)
		}
	})
}
