package attach

import (
	"context"
	"io"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// modelFront applies every event it is handed to a model.
type modelFront struct {
	PassThrough
	m *model.Run
}

func (f *modelFront) Event(_ []byte, line events.Line, err error) {
	if err == nil {
		f.m.Apply(line)
	}
}

// A title a person sets on a run that ended goes into its events, so a
// front that attaches later shows it with the rest of the run as it ended,
// and one cleared there shows the operator's again.
func TestATitleSetAfterTheEndReachesAFrontThatAttachesLater(t *testing.T) {
	dir := t.TempDir()
	rec, err := rundir.Open(dir, rundir.State{Looprail: "w"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky trail test"})
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`{"event":"run","state":"running","title":"Fix flaky trail test","title_by":"operator","dir":"` + dir + `","resume":""}`,
		`{"event":"run","state":"done","title":"Fix flaky trail test","title_by":"operator","dir":"` + dir + `","resume":"looprail run --continue w.toml"}`,
		`{"event":"done","exit":1}`,
	} {
		if err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	if err := rec.Finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}
	attached := func() *model.Run {
		t.Helper()
		f := &modelFront{PassThrough: *NewPassThrough(io.Discard, "test"), m: model.New()}
		if err := Attach(context.Background(), dir, f); err != nil {
			t.Fatal(err)
		}
		return f.m
	}

	if _, err := rundir.SetPersonTitle(dir, "Ship the release"); err != nil {
		t.Fatal(err)
	}
	m := attached()
	if m.Title != "Ship the release" || m.TitleBy != events.TitleByPerson {
		t.Errorf("a later front's title %q by %q", m.Title, m.TitleBy)
	}
	if m.State != events.RunDone || m.Exit == nil || *m.Exit != 1 || m.Resume != "looprail run --continue w.toml" || m.Dir != dir {
		t.Errorf("the title changed the run as it ended: state %s, exit %v, resume %q, dir %q", m.State, m.Exit, m.Resume, m.Dir)
	}

	if _, err := rundir.SetPersonTitle(dir, ""); err != nil {
		t.Fatal(err)
	}
	if m := attached(); m.Title != "Fix flaky trail test" || m.TitleBy != events.TitleByOperator {
		t.Errorf("once cleared, a later front's title %q by %q", m.Title, m.TitleBy)
	}
}
