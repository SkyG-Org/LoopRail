package simple

import (
	"bufio"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// replay is a recorded run, trimmed from the events.jsonl of a real one,
// applied up to a point as a page that followed it live saw it: its clock
// is the time of the latest step event.
type replay struct {
	run   *model.Run
	waits *Waits
	now   time.Time
	lines int
}

// stop says, after each event applied, whether the replay stops there.
type stop func(r *replay, line events.Line) bool

func replayRun(t *testing.T, name string, until stop) *replay {
	t.Helper()
	return replayEdited(t, name, until, nil)
}

// edit gives the events a copy of a replay applies in place of the event
// at line n, v: v with events added after it, or v changed.
type edit func(n int, v any) []any

// replayEdited is replayRun of a copy of the replay name, its events as
// edit gives them.
func replayEdited(t *testing.T, name string, until stop, edit edit) *replay {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name+".jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	return replayFrom(t, name, gz, until, edit)
}

// replayParity is replayRun of the recorded run name of
// front/parity/testdata, whose events.jsonl is not compressed.
func replayParity(t *testing.T, name string, until stop) *replay {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "parity", "testdata", name, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	return replayFrom(t, name, f, until, nil)
}

// replayFrom applies the events of the recorded run name that src holds,
// as replayEdited says.
func replayFrom(t *testing.T, name string, src io.Reader, until stop, edit edit) *replay {
	t.Helper()
	r := &replay{run: model.New()}
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<22)
	for sc.Scan() {
		line, err := events.Decode(sc.Bytes())
		if err != nil {
			t.Fatalf("%s line %d: %v", name, r.lines+1, err)
		}
		r.lines++
		if s, ok := line.Value.(*events.Step); ok {
			for _, at := range []*time.Time{s.Started, s.Finished} {
				if at != nil && at.After(r.now) {
					r.now = *at
				}
			}
		}
		evs := []any{line.Value}
		if edit != nil {
			evs = edit(r.lines, line.Value)
		}
		for _, ev := range evs {
			r.run.Apply(ev)
		}
		if r.waits == nil && !r.now.IsZero() {
			r.waits = NewWaits(r.now.Add(-time.Hour))
		}
		if r.waits != nil {
			r.waits.Observe(r.run, r.now)
		}
		if until != nil && until(r, line) {
			return r
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *replay) view(in Input) View {
	in.Run, in.Now, in.Waits = r.run, r.now, r.waits
	return Build(in)
}

// atQuestion stops once the question id opened.
func atQuestion(id string) stop {
	return func(_ *replay, line events.Line) bool {
		q, ok := line.Value.(*events.Question)
		return ok && q.ID == id
	}
}

// atLine stops after line n.
func atLine(n int) stop {
	return func(r *replay, _ events.Line) bool { return r.lines >= n }
}

// atStep stops once the step named step has status.
func atStep(step, status string) stop {
	return func(_ *replay, line events.Line) bool {
		s, ok := line.Value.(*events.Step)
		return ok && s.Step == step && s.Status == status
	}
}
