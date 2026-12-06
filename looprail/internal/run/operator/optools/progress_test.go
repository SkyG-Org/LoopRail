package optools

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// replayFolder writes the run folder of the first lines of the recorded
// run name, which the tests of the simple page replay: its events, and the
// run log's question, closed and step records, each timed at the latest
// step event so far. It returns the folder, that time, and the snapshot of
// a page that followed the same events from the start.
func replayFolder(t *testing.T, name string, lines int) (string, time.Time, *progress.Snapshot) {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "..", "front", "web2", "testdata", name+".jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var evs, recs strings.Builder
	run := model.New()
	var live *progress.Waits
	var now time.Time
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<22)
	for n := 1; n <= lines && sc.Scan(); n++ {
		line, err := events.Decode(sc.Bytes())
		if err != nil {
			t.Fatalf("%s line %d: %v", name, n, err)
		}
		evs.Write(sc.Bytes())
		evs.WriteByte('\n')
		var rec *logs.Record
		switch v := line.Value.(type) {
		case *events.Step:
			for _, at := range []*time.Time{v.Started, v.Finished} {
				if at != nil && at.After(now) {
					now = *at
				}
			}
			rec = &logs.Record{Kind: logs.KindStep, Step: v.Step, Loop: v.Loops, Item: v.Item, Text: v.Status, Data: data(t, logs.StepData{Status: v.Status})}
		case *events.Question:
			rec = &logs.Record{Kind: logs.KindQuestion, Step: v.Step, Item: v.Item, Text: v.Ask, Data: data(t, logs.QuestionData{ID: v.ID})}
		case *events.Closed:
			if q := run.Request(v.ID); q != nil {
				rec = &logs.Record{Kind: logs.KindClosed, Step: q.Step, Item: q.Item, Data: data(t, logs.ClosedData{ID: v.ID})}
			}
		}
		if rec != nil && !now.IsZero() {
			rec.V, rec.Seq, rec.At, rec.Session, rec.Source = logs.Version, uint64(n), now, 1, logs.SourceLooprail
			b, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			recs.Write(b)
			recs.WriteByte('\n')
		}
		run.Apply(line.Value)
		if live == nil && !now.IsZero() {
			live = progress.NewWaits(now.Add(-time.Hour))
		}
		if live != nil {
			live.Observe(run, now)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, rundir.EventsFile), evs.String())
	write(t, filepath.Join(dir, "logs", "0001", logs.RunProducer, "000001.jsonl"), recs.String())
	return dir, now, progress.New(run, live, now, progress.Options{})
}

func data(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A run folder read through RunProgress gives what a page that followed
// the same run live shows: the same estimate, with the time a question
// waited for a person taken out of its samples, and the same progress.
func TestRunProgressReadsARunFolderAsThePage(t *testing.T) {
	for _, c := range []struct {
		run   string
		lines int
		kind  progress.Kind
	}{
		{"single_ticket", 1500, progress.Range},
		{"single_ticket", 1810, progress.Floor},
		{"wave_tickets", 2000, progress.Unknown},
	} {
		dir, now, page := replayFolder(t, c.run, c.lines)
		got, err := RunProgress(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		want := page.Estimate()
		if e := got.Estimate(); !reflect.DeepEqual(e, want) || e.Kind != c.kind || e.Basis.From != progress.Passes {
			t.Errorf("%s line %d: the estimate\n%+v\nwant\n%+v", c.run, c.lines, e, want)
		}
		if e, w := got.RunEstimate(), page.RunEstimate(); !reflect.DeepEqual(e, w) {
			t.Errorf("%s line %d: the run's estimate %+v, want %+v", c.run, c.lines, e, w)
		}
		if p, w := got.Progress(), page.Progress(); !reflect.DeepEqual(p, w) {
			t.Errorf("%s line %d: progress %+v, want %+v", c.run, c.lines, p, w)
		}
		if tm, w := got.Timing(), page.Timing(); !reflect.DeepEqual(tm, w) {
			t.Errorf("%s line %d: timing\n%+v\nwant\n%+v", c.run, c.lines, tm, w)
		}
		if got.Waited() != page.Waited() {
			t.Errorf("%s line %d: waited %v, want %v", c.run, c.lines, got.Waited(), page.Waited())
		}
	}
	if _, err := RunProgress(t.TempDir(), time.Now()); err == nil || !strings.Contains(err.Error(), "has no events.jsonl") {
		t.Errorf("a folder with no events: %v", err)
	}
}

// A question closes when an answer names its id, whatever step the answer
// is on, and a question still open when its session ended closes at that
// session's last record: the time the run was down is no wait.
func TestRecordedWaitsCloseAcrossSessionsAndByID(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mins := func(m int) time.Time { return at.Add(time.Duration(m) * time.Minute) }
	rec := func(session, m int, kind, step string, d any) logs.Record {
		return logs.Record{Session: session, At: mins(m), Kind: kind, Step: step, Data: data(t, d)}
	}
	recs := []logs.Record{
		rec(1, 0, logs.KindQuestion, "", logs.QuestionData{ID: "1"}),
		rec(1, 5, logs.KindAnswer, "", logs.ClosedData{ID: "1"}),
		rec(1, 6, logs.KindQuestion, "plan", logs.QuestionData{ID: "2"}),
		rec(1, 9, logs.KindAnswer, "", logs.ClosedData{ID: "2"}),
		rec(1, 10, logs.KindQuestion, "code", logs.QuestionData{ID: "3"}),
		rec(1, 12, logs.KindStep, "lint", logs.StepData{Status: model.Running}),
		rec(2, 600, logs.KindStep, "code", logs.StepData{Status: model.Running}),
	}
	spans, _ := recordedWaits(recs, mins(700), time.Time{})
	want := []progress.Span{
		{ID: "1", From: mins(0), To: mins(5)},
		{ID: "2", Step: "plan", From: mins(6), To: mins(9)},
		{ID: "3", Step: "code", From: mins(10), To: mins(12)},
	}
	if !reflect.DeepEqual(spans, want) {
		t.Errorf("spans\n%+v\nwant\n%+v", spans, want)
	}
}
