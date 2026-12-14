package optools

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// replayFolder is replayLines of the first lines of the recorded run name,
// which the tests of the simple page replay.
func replayFolder(t *testing.T, name string, lines int) (string, time.Time, *progress.Snapshot) {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "..", "front", "web", "simple", "testdata", name+".jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var raws [][]byte
	sc := bufio.NewScanner(gz)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<22)
	for n := 1; n <= lines && sc.Scan(); n++ {
		raws = append(raws, slices.Clone(sc.Bytes()))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return replayLines(t, raws)
}

// replayLines writes the run folder of the event lines raws: its events,
// and the run logs' question, answer and step records, each timed at the
// latest step event so far. A step of a looprail step's run has its
// records in that run's folder, found from its loop path, as the runner
// writes them, with its items' step records. Each question of the recorded
// runs was answered, so it closes with an answer record. It returns the
// folder, that time, and the snapshot of a page that followed the same
// events from the start.
func replayLines(t *testing.T, raws [][]byte) (string, time.Time, *progress.Snapshot) {
	t.Helper()
	dir := t.TempDir()
	var evs strings.Builder
	run := model.New()
	// recs are the run log of each run folder, by its path in dir.
	recs := map[string]*strings.Builder{}
	var live *progress.Waits
	var now time.Time
	for i, raw := range raws {
		n := i + 1
		line, err := events.Decode(raw)
		if err != nil {
			t.Fatalf("line %d: %v", n, err)
		}
		evs.Write(raw)
		evs.WriteByte('\n')
		var rec *logs.Record
		var loop string
		switch v := line.Value.(type) {
		case *events.Step:
			for _, at := range []*time.Time{v.Started, v.Finished} {
				if at != nil && at.After(now) {
					now = *at
				}
			}
			rec, loop = &logs.Record{Kind: logs.KindStep, Step: v.Step, Loop: v.Loops, Item: v.Item, Text: v.Status, Data: data(t, logs.StepData{Status: v.Status})}, v.LoopPath
		case *events.Question:
			rec, loop = &logs.Record{Kind: logs.KindQuestion, Step: v.Step, Item: v.Item, Text: v.Ask, Data: data(t, logs.QuestionData{ID: v.ID})}, loopPathOf(run, v.Step)
		case *events.Closed:
			if q := run.Request(v.ID); q != nil {
				rec, loop = &logs.Record{Kind: logs.KindAnswer, Step: q.Step, Item: q.Item, Data: data(t, logs.AnswerData{ID: v.ID})}, loopPathOf(run, q.Step)
			}
		}
		if rec != nil && !now.IsZero() {
			var folder string
			folder, rec.Step = runFolderOf(t, loop, rec.Step)
			rec.V, rec.Seq, rec.At, rec.Session, rec.Source = logs.Version, uint64(n), now, 1, logs.SourceLooprail
			b, err := json.Marshal(rec)
			if err != nil {
				t.Fatal(err)
			}
			if recs[folder] == nil {
				recs[folder] = &strings.Builder{}
			}
			recs[folder].Write(b)
			recs[folder].WriteByte('\n')
		}
		run.Apply(line.Value)
		if live == nil && !now.IsZero() {
			live = progress.NewWaits(now.Add(-time.Hour))
		}
		if live != nil {
			live.Observe(run, now)
		}
	}
	write(t, filepath.Join(dir, rundir.EventsFile), evs.String())
	for folder, b := range recs {
		at := filepath.Join(dir, filepath.FromSlash(folder))
		if folder != "." {
			write(t, filepath.Join(at, rundir.StateFile), "{}")
		}
		write(t, filepath.Join(at, "logs", "0001", logs.RunProducer, "000001.jsonl"), b.String())
	}
	return dir, now, progress.New(run, live, now, progress.Options{})
}

// loopPathOf is the loop path of the step named step in the events of run,
// empty for a step of the run itself.
func loopPathOf(run *model.Run, step string) string {
	if s := run.Step(step); s != nil {
		return s.LoopPath
	}
	return ""
}

// loopSeg is the run of one looprail step in a loop path: its name, its
// loop and its item, as code@2[0].
var loopSeg = regexp.MustCompile(`^(.+)@(\d+)(?:\[(\d+)\])?$`)

// runFolderOf is the path of the run folder that the step whose loop path
// is loop writes its records to, and the step's name there: the run's own
// folder and step, for a step of the run itself, whose loop path is empty.
func runFolderOf(t *testing.T, loop, step string) (string, string) {
	t.Helper()
	if loop == "" {
		return ".", step
	}
	segs := strings.Split(loop, "/")
	folder := "."
	for _, seg := range segs[:len(segs)-1] {
		m := loopSeg.FindStringSubmatch(seg)
		if m == nil {
			t.Fatalf("the loop path %s has no loop in %s", loop, seg)
		}
		folder = path.Join(folder, "steps", url.PathEscape(m[1]), m[2])
		if m[3] != "" {
			folder = path.Join(folder, "items", m[3])
		}
		folder = path.Join(folder, "run")
	}
	return folder, segs[len(segs)-1]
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

// secondLoop is the events of a run whose looprail step w runs its
// for_each step fan in two loops: three items in the first, then two of
// three in the second, each item's event timed at its end.
func secondLoop() [][]byte {
	at := func(m int) string {
		return `"` + time.Date(2026, 1, 1, 0, m, 0, 0, time.UTC).Format(time.RFC3339) + `"`
	}
	lines := []string{
		`{"event":"design","looprail":"demo","path":"","limits":null,"steps":[{"step":"w","kind":"looprail"},{"step":"w/fan","kind":"agent","for_each":"{{ inputs.items }}"}]}`,
		`{"event":"run","state":"running"}`,
	}
	for loop, items := range []int{3, 2} {
		n, b := strconv.Itoa(loop+1), 10*loop
		fan := `{"event":"step","step":"w/fan","loop_path":"w@` + n + `/fan","loops":1,"started_at":` + at(b+1)
		lines = append(lines, `{"event":"step","step":"w","status":"running","loops":`+n+`,"started_at":`+at(b)+`}`, fan+`,"status":"running"}`)
		for i := range items {
			lines = append(lines, fan+`,"item":`+strconv.Itoa(i)+`,"status":"passed","finished_at":`+at(b+3+i)+`}`)
		}
		if loop == 0 {
			lines = append(lines, fan+`,"status":"passed","finished_at":`+at(b+5)+`}`,
				`{"event":"step","step":"w","status":"passed","loops":1,"started_at":`+at(b)+`,"finished_at":`+at(b+6)+`}`,
				`{"event":"step","step":"w","status":"pending","loops":1}`)
		} else {
			lines = append(lines, fan+`,"item":2,"status":"running"}`)
		}
	}
	raws := make([][]byte, len(lines))
	for i, l := range lines {
		raws[i] = []byte(l)
	}
	return raws
}

// A run folder read through RunProgress gives what a page that followed
// the same run live shows: the same estimate, with the time a question
// waited for a person taken out of its samples, and the same progress. A
// for_each step in the second loop of the looprail step above it is timed
// from that loop's items, whose settles the reader names as the tree does.
func TestRunProgressReadsARunFolderAsThePage(t *testing.T) {
	recorded := func(run string, lines int) func(*testing.T) (string, time.Time, *progress.Snapshot) {
		return func(t *testing.T) (string, time.Time, *progress.Snapshot) { return replayFolder(t, run, lines) }
	}
	for _, c := range []struct {
		name   string
		replay func(*testing.T) (string, time.Time, *progress.Snapshot)
		kind   progress.Kind
		from   progress.Source
	}{
		{"single_ticket line 1500", recorded("single_ticket", 1500), progress.Range, progress.Passes},
		{"single_ticket line 1810", recorded("single_ticket", 1810), progress.Floor, progress.Passes},
		{"wave_tickets line 2000", recorded("wave_tickets", 2000), progress.Unknown, progress.Passes},
		{"a second loop's items", func(t *testing.T) (string, time.Time, *progress.Snapshot) { return replayLines(t, secondLoop()) }, progress.Unknown, progress.Items},
	} {
		dir, now, page := c.replay(t)
		got, err := RunProgress(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		want := page.Estimate()
		if e := got.Estimate(); !reflect.DeepEqual(e, want) || e.Kind != c.kind || e.Basis.From != c.from {
			t.Errorf("%s: the estimate\n%+v\nwant\n%+v", c.name, e, want)
		}
		if e, w := got.RunEstimate(), page.RunEstimate(); !reflect.DeepEqual(e, w) {
			t.Errorf("%s: the run's estimate %+v, want %+v", c.name, e, w)
		}
		if p, w := got.Progress(), page.Progress(); !reflect.DeepEqual(p, w) {
			t.Errorf("%s: progress %+v, want %+v", c.name, p, w)
		}
		if tm, w := got.Timing(), page.Timing(); !reflect.DeepEqual(tm, w) {
			t.Errorf("%s: timing\n%+v\nwant\n%+v", c.name, tm, w)
		}
		if got.Waited() != page.Waited() {
			t.Errorf("%s: waited %v, want %v", c.name, got.Waited(), page.Waited())
		}
		if c.from != progress.Items {
			continue
		}
		n := got.EachStep()
		if n == nil || n.Loop != "w@2/fan" {
			t.Fatalf("%s: the for_each step is %+v, want w@2/fan", c.name, n)
		}
		for _, it := range n.Items {
			at, _ := got.Waits.ItemEnd(n.Loop, it.Index)
			if (it.St == progress.Passed) == at.IsZero() || it.St == progress.Passed && at.Before(progress.Started(n)) {
				t.Errorf("%s: item %d, %s, settled at %v", c.name, it.Index, it.St, at)
			}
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
