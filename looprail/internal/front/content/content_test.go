package content

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// recorded is a run folder as a run writes it, with the record still open:
// an agent step code that thought and read a file, a shell step test whose
// command wrote to its output.log, the operator's note on code and a turn
// with its lines and transcript.
type recorded struct {
	dir     string
	project string
	rec     *rundir.Record
	code    *logs.Writer
}

const longNote = "The coder read the login fixture before it changed the test, and the test passed on the first try. " +
	"Nothing in the run looked off, and the step's changes stay inside internal/check, where the brief asked for them, " +
	"so the reviewer has a small diff to read and no generated file to check again before the merge goes ahead today."

func record(t *testing.T) recorded {
	t.Helper()
	dir, project := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "brief.md"), []byte("Fix the login test.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "testdata", "login.json"), []byte(`{"user":"a"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := rundir.Open(dir, rundir.State{Looprail: "demo", Project: project, Inputs: map[string]any{}, Started: time.Now()}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Finish(0, rundir.EndPassed) })
	log := rec.Log()
	code := log.Step("code", 1, nil, nil)
	code.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindThought, Text: "I will read the login fixture first."})
	code.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindCall, Text: "read testdata/login.json"})
	test := log.Step("test", 1, nil, nil)
	test.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "go test ./internal/check"})
	test.Close()
	unit := filepath.Join(dir, "steps", "test", "1")
	if err := os.MkdirAll(unit, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(unit, engine.OutputLog), []byte("ok  \tinternal/check\t0.2s\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	steps := []engine.StepState{{Name: "code", Kind: "agent", Status: engine.Passed, Loops: 1}, {Name: "test", Kind: "shell", Status: engine.Passed, Loops: 1}}
	rec.Changed(engine.Event{Step: "code", Status: engine.Passed, Loops: 1}, steps)
	rec.Changed(engine.Event{Step: "test", Status: engine.Passed, Loops: 1}, steps)

	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.AppendNote(operator.Note{Step: "code", Text: longNote, Issues: []string{"none worth a fix"}}); err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(operator.TurnNote)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := f.OpenLines(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range []operator.TurnLine{{N: 0, Kind: "thought", Text: "Reading"}, {N: 0, Kind: "thought", Text: "Reading the code step."}, {N: 1, Kind: "tool", Text: "notes.write"}} {
		if err := lines.Append(l); err != nil {
			t.Fatal(err)
		}
	}
	lines.Close()
	transcript := "### thought\n\nReading the code step.\n\n### tool\n\nnotes.write\n\n"
	if err := os.WriteFile(filepath.Join(f.TurnDir(turn.N), "transcript.md"), []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}
	return recorded{dir: dir, project: project, rec: rec, code: code}
}

func texts(recs []logs.Record) []string {
	var out []string
	for _, r := range recs {
		out = append(out, r.Kind+": "+r.Text)
	}
	return out
}

func TestTheReaderReadsWhatTheEventsPointTo(t *testing.T) {
	run := record(t)
	r := Open(run.dir)

	recs, err := r.StepRecords("logs/0001/code~1", 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"thought: I will read the login fixture first.", "call: read testdata/login.json"}
	if got := texts(recs); !slices.Equal(got, want) {
		t.Errorf("the code step's records are %q, want %q", got, want)
	}

	out, err := r.Output("steps/test/1/output.log")
	if err != nil || !strings.Contains(string(out), "internal/check") {
		t.Errorf("the test step's output is %q, %v", out, err)
	}

	page, err := r.Trail(logs.Query{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 2 || page.Before == "" {
		t.Errorf("the trail's first page is %q, before %q", texts(page.Records), page.Before)
	}
	hit, err := r.Trail(logs.Query{Filter: logs.Filter{Text: "LOGIN FIXTURE"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(hit.Records); !slices.Equal(got, want[:1]) {
		t.Errorf("a search of the trail found %q", got)
	}

	note, err := r.Note("code")
	if err != nil {
		t.Fatal(err)
	}
	if note.Text != longNote || !slices.Equal(note.Issues, []string{"none worth a fix"}) {
		t.Errorf("the operator's note on code is %+v", note)
	}
	if _, err := r.Note(""); !errors.Is(err, ErrNoNote) {
		t.Errorf("the note on the run, which has none: %v", err)
	}

	turnLines, err := r.TurnLines("operator/turns/1")
	if err != nil {
		t.Fatal(err)
	}
	if len(turnLines) != 2 || turnLines[0].Text != "Reading the code step." || turnLines[1].Kind != "tool" {
		t.Errorf("the turn's lines are %+v", turnLines)
	}
	text, err := r.Transcript("operator/turns/1")
	if err != nil || !strings.Contains(text, "### tool\n\nnotes.write") {
		t.Errorf("the turn's transcript is %q, %v", text, err)
	}

	step := events.Step{Step: "code", Brief: filepath.Join(run.project, "brief.md"), Files: &events.Files{Read: []string{"testdata/login.json"}}}
	if b, err := r.Brief(step); err != nil || string(b) != "Fix the login test.\n" {
		t.Errorf("the brief is %q, %v", b, err)
	}
	if b, err := r.StepFile(step, "testdata/login.json"); err != nil || string(b) != `{"user":"a"}` {
		t.Errorf("the file code read is %q, %v", b, err)
	}
	if _, err := r.StepFile(step, filepath.Join(run.project, "testdata", "login.json")); err == nil {
		t.Error("StepFile read a file under a name the step did not give")
	}
	design := &events.Design{Steps: []events.DesignStep{{Step: "code", Brief: step.Brief}}}
	if b, err := r.DesignBrief(design, step.Brief); err != nil || string(b) != "Fix the login test.\n" {
		t.Errorf("the design's brief is %q, %v", b, err)
	}
	if _, err := r.DesignBrief(design, filepath.Join(run.project, "testdata", "login.json")); err == nil {
		t.Error("DesignBrief read a file the design names as no brief")
	}
}

func TestAFollowOfAStepsLogSeesALaterRecord(t *testing.T) {
	run := record(t)
	ctx := t.Context()
	last, more, err := Open(run.dir).FollowStep(ctx, "logs/0001/code~1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(last); !slices.Equal(got, []string{"call: read testdata/login.json"}) {
		t.Errorf("the follow began with %q", got)
	}
	run.code.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "The test passes now."})
	select {
	case rec := <-more:
		if rec.Text != "The test passes now." {
			t.Errorf("the follow carried %q first", rec.Text)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the follow did not see the record written after it began")
	}
}

func TestAFollowOfTheRunSeesALaterRecordOfAnyStep(t *testing.T) {
	run := record(t)
	r := Open(run.dir)
	last, more, err := r.FollowRun(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	all, err := r.RunRecords(100)
	if err != nil {
		t.Fatal(err)
	}
	if len(last) != 2 || !slices.Equal(texts(last), texts(all[len(all)-2:])) {
		t.Errorf("the follow began with %q, want the run's last two of %q", texts(last), texts(all))
	}
	run.code.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "The test passes now."})
	select {
	case rec := <-more:
		if rec.Text != "The test passes now." || rec.Step != "code" {
			t.Errorf("the follow carried %+v first", rec)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the follow did not see the record written after it began")
	}
}

func TestTrailNewerReadsTheRecordsAfterOneAPageAtATime(t *testing.T) {
	run := record(t)
	r := Open(run.dir)
	all, err := r.RunRecords(100)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 3 {
		t.Fatalf("the run holds %d records", len(all))
	}
	newest, more, err := r.TrailNewer(TrailFilter{}, "", 2)
	if err != nil || more || !slices.Equal(texts(newest), texts(all[len(all)-2:])) {
		t.Errorf("the newest two are %q, %v, %v; want %q", texts(newest), more, err, texts(all[len(all)-2:]))
	}
	next, more, err := r.TrailNewer(TrailFilter{}, RecordID(all[0]), 1)
	if err != nil || !more || !slices.Equal(texts(next), texts(all[1:2])) {
		t.Errorf("the one after the first is %q, %v, %v; want %q and more", texts(next), more, err, texts(all[1:2]))
	}
	first, after, err := r.TrailOldest(TrailFilter{}, 2)
	if err != nil || after != RecordID(all[1]) || !slices.Equal(texts(first), texts(all[:2])) {
		t.Errorf("the oldest two are %q, after %q, %v; want %q", texts(first), after, err, texts(all[:2]))
	}
	run.code.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "The test passes now."})
	later, more, err := r.TrailNewer(TrailFilter{}, RecordID(all[len(all)-1]), 10)
	if err != nil || more || !slices.Equal(texts(later), []string{"message: The test passes now."}) {
		t.Errorf("the records after the last are %q, %v, %v", texts(later), more, err)
	}
}

func TestAFollowOfAnOutputLogSeesWhatIsAppended(t *testing.T) {
	run := record(t)
	ctx := t.Context()
	r := Open(run.dir)
	had, err := r.Output("steps/test/1/output.log")
	if err != nil {
		t.Fatal(err)
	}
	more, err := r.FollowOutput(ctx, "steps/test/1/output.log", int64(len(had)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(run.dir, "steps", "test", "1", engine.OutputLog), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("PASS\n")
	f.Close()
	select {
	case b := <-more:
		if string(b) != "PASS\n" {
			t.Errorf("the follow carried %q", b)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the follow did not see what was appended")
	}
}

func TestTheTailOfAnOutputLogIsItsLastBytes(t *testing.T) {
	run := record(t)
	r := Open(run.dir)
	whole, err := r.Output("steps/test/1/output.log")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int64{4, int64(len(whole)), int64(len(whole)) + 10} {
		tail, size, err := r.OutputTail("steps/test/1/output.log", n)
		want := whole[max(int64(len(whole))-n, 0):]
		if err != nil || string(tail) != string(want) || size != int64(len(whole)) {
			t.Errorf("the last %d bytes are %q of %d, %v; want %q of %d", n, tail, size, err, want, len(whole))
		}
	}
}

func TestAPathOutsideTheRunFolderIsRefused(t *testing.T) {
	run := record(t)
	r := Open(run.dir)
	outside := filepath.Join(run.project, "brief.md")
	for name, read := range map[string]func() error{
		"a file above it":     func() error { _, err := r.File("../" + filepath.Base(run.project) + "/brief.md"); return err },
		"an absolute file":    func() error { _, err := r.File(outside); return err },
		"an output.log":       func() error { _, err := r.Output("steps/../../x/output.log"); return err },
		"a step's log":        func() error { _, err := r.StepRecords("../logs/0001/code~1", 1); return err },
		"an operator's turn":  func() error { _, err := r.Transcript("operator/turns/../../../x"); return err },
		"a nested run's logs": func() error { _, err := r.StepRecords("../../logs/0001/code~1", 1); return err },
	} {
		if err := read(); !errors.Is(err, ErrOutside) {
			t.Errorf("%s: %v, want it refused", name, err)
		}
	}
}

func TestAPointerWhoseFileIsGoneSaysSo(t *testing.T) {
	run := record(t)
	r := Open(run.dir)
	if err := os.RemoveAll(filepath.Join(run.dir, "steps")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(run.dir, "operator")); err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]func() error{
		"an output.log":       func() error { _, err := r.Output("steps/test/1/output.log"); return err },
		"a step's log":        func() error { _, err := r.StepRecords("logs/0009/code~1", 1); return err },
		"the operator's note": func() error { _, err := r.Note("code"); return err },
		"a turn's lines":      func() error { _, err := r.TurnLines("operator/turns/1"); return err },
	} {
		err := read()
		if !errors.Is(err, ErrGone) || !strings.Contains(err.Error(), "no longer kept") {
			t.Errorf("%s: %v, want it said to be no longer kept", name, err)
		}
	}
}
