package rundir

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestDefaultDir(t *testing.T) {
	t.Setenv(RunDirEnv, "")
	a := DefaultDir("looprails/demo-change.toml", "demo-change", map[string]any{"issue": int64(1)})
	if a != DefaultDir("looprails/demo-change.toml", "x", map[string]any{"issue": int64(1)}) {
		t.Error("the same invocation found another folder")
	}
	if a == DefaultDir("looprails/demo-change.toml", "x", map[string]any{"issue": int64(2)}) {
		t.Error("other inputs found the same folder")
	}
	runs, err := filepath.Abs(DefaultRunDir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(a) != runs || !strings.HasPrefix(filepath.Base(a), "demo-change-") {
		t.Errorf("dir %s, want under %s", a, runs)
	}
	if b := DefaultDir("", "piped", nil); filepath.Dir(b) != runs || !strings.HasPrefix(filepath.Base(b), "piped-") {
		t.Errorf("stdin dir %s", b)
	}
}

// A project reached through a symlink finds the run folder its real path
// finds, and a project with no symlink on its path the one it always did.
func TestDefaultDirThroughASymlink(t *testing.T) {
	shared := t.TempDir()
	t.Setenv(RunDirEnv, shared)
	real := spec.Resolved(t.TempDir())
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	inputs := map[string]any{"issue": int64(12)}
	t.Chdir(link)
	viaLink := DefaultDir("looprails/x.toml", "x", inputs)
	t.Chdir(real)
	viaReal := DefaultDir("looprails/x.toml", "x", inputs)
	if viaLink != viaReal {
		t.Errorf("through the symlink %s, through the real path %s", viaLink, viaReal)
	}
	b, _ := json.Marshal(inputs)
	sum := sha256.Sum256([]byte(real + "\x00looprails/x.toml\x00" + string(b)))
	if want := filepath.Join(shared, "x-"+hex.EncodeToString(sum[:])[:12]); viaReal != want {
		t.Errorf("a project with no symlink: %s, want the folder it had before, %s", viaReal, want)
	}
}

func TestRunsDirEnv(t *testing.T) {
	project := t.TempDir()
	t.Setenv(RunDirEnv, "")
	want, err := filepath.Abs(DefaultRunDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := RunsDir(project); got != want {
		t.Errorf("unset: %s, want %s", got, want)
	}
	if got := SharedRunsDir(); got != want {
		t.Errorf("unset: shared %q, want %q", got, want)
	}

	shared := filepath.Join(t.TempDir(), "all-runs")
	t.Setenv(RunDirEnv, shared)
	if got := RunsDir(project); got != shared {
		t.Errorf("set: %s, want %s", got, shared)
	}
	if d := DefaultDir("looprails/x.toml", "x", nil); filepath.Dir(d) != shared || !strings.HasPrefix(filepath.Base(d), "x-") {
		t.Errorf("default dir %s is not directly under %s", d, shared)
	}
	t.Chdir(project)
	inA := DefaultDir("looprails/x.toml", "x", map[string]any{"issue": int64(12)})
	t.Chdir(t.TempDir())
	if inB := DefaultDir("looprails/x.toml", "x", map[string]any{"issue": int64(12)}); inA == inB {
		t.Errorf("two projects running the same relative looprail with the same inputs share %s", inA)
	}
	run := filepath.Join(shared, "x-abc")
	if err := os.MkdirAll(run, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run, StateFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Find(project, "x-abc"); err != nil || got != run {
		t.Errorf("Find: %s, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(project, ".looprail")); err == nil {
		t.Error("the project got a .looprail folder")
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := SharedRunsDirIn("rel/runs", ""), filepath.Join(wd, "rel", "runs"); got != want {
		t.Errorf("relative: %s, want %s", got, want)
	}
	if got, want := SharedRunsDirIn("rel/runs", project), filepath.Join(project, "rel", "runs"); got != want {
		t.Errorf("relative to a given folder: %s, want %s", got, want)
	}
	if got, want := SharedRunsDirIn("", project), filepath.Join(project, DefaultRunDir); got != want {
		t.Errorf("unset: %s, want %s", got, want)
	}
}

func TestFinishRecordsHowTheRunEnded(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Finish(130, EndCancelled); err != nil {
		t.Fatal(err)
	}
	st, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.End != EndCancelled || st.Exit == nil || *st.Exit != 130 || st.Finished == nil {
		t.Errorf("record %+v", st)
	}
}

// A record abandoned while its run goes says how the run ended, and a
// step's change after that writes nothing over it; one that already
// recorded its end keeps it, and answers it.
func TestAbandonEndsTheRecordForGood(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Finish(1, EndInterrupted)
	if exit, end, err := rec.Abandon(1, EndCancelled); err != nil || exit != 1 || end != EndCancelled {
		t.Fatalf("Abandon answered %d %q, %v", exit, end, err)
	}
	rec.Changed(engine.Event{Step: "a"}, []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Running}})
	if st, err := Read(dir); err != nil || st.End != EndCancelled || st.Exit == nil || *st.Exit != 1 || st.Finished == nil || len(st.Steps) != 0 {
		t.Errorf("abandoned record %+v, %v", st, err)
	}

	ended := t.TempDir()
	other, err := Open(ended, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Finish(0, EndPassed)
	other.Ended(0, EndPassed)
	if exit, end, err := other.Abandon(1, EndInterrupted); err != nil || exit != 0 || end != EndPassed {
		t.Errorf("Abandon of an ended record answered %d %q, %v", exit, end, err)
	}
	if st, err := Read(ended); err != nil || st.End != EndPassed || st.Exit == nil || *st.Exit != 0 {
		t.Errorf("a record that had its end, abandoned: %+v, %v", st, err)
	}
}

func TestOpenKeepsThePreviousRecord(t *testing.T) {
	dir := t.TempDir()
	first := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rec, err := Open(dir, State{Looprail: "w", Started: first, Steps: []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Pending}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "steps", "a", "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec.Changed(engine.Event{Step: "a", Kind: "shell", Status: engine.Failed, Loops: 1, Error: "boom"}, []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Failed, Loops: 1, Error: "boom"}})
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}

	rec, err = Open(dir, State{Looprail: "w", Started: first.Add(time.Hour)}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Finish(0, EndPassed)
	old, err := Read(filepath.Join(dir, "previous", "20261107T100000Z"))
	if err != nil || *old.Exit != 1 || old.Steps[0].Error != "boom" {
		t.Fatalf("previous record %+v %v", old, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "previous", "20261107T100000Z", "steps", "a", "1")); err != nil {
		t.Error("the previous logs were not kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "steps")); err == nil {
		t.Error("the new run sees the old logs")
	}
	if stray, _ := filepath.Glob(filepath.Join(dir, "*.jsonl")); len(stray) > 0 {
		t.Errorf("the run wrote %v beside its state", stray)
	}
	prev, err := logs.Tail(filepath.Join(dir, "previous", "20261107T100000Z"), 10)
	if err != nil || len(prev) != 1 {
		t.Fatalf("previous log %+v %v", prev, err)
	}
	var d logs.StepData
	if r := prev[0]; r.Kind != logs.KindStep || r.Source != logs.SourceLooprail || r.Step != "a" || r.Loop != 1 || r.Text != "failed" ||
		json.Unmarshal(r.Data, &d) != nil || d.Error != "boom" || d.Status != "failed" {
		t.Errorf("previous step record %+v %s", r, r.Data)
	}
	if recs, _ := logs.Tail(dir, 10); len(recs) != 0 {
		t.Errorf("the new run sees the old records: %+v", recs)
	}
	if _, err := os.Stat(filepath.Join(dir, "logs", "0001")); err != nil {
		t.Errorf("the new run did not start session 0001: %v", err)
	}
}

func TestFreshKeepsTheStreams(t *testing.T) {
	dir := t.TempDir()
	first := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rec, err := Open(dir, State{Looprail: "w", Started: first}, false)
	if err != nil {
		t.Fatal(err)
	}
	w, err := OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	w.maxLines = 1
	for _, ev := range []string{`{"event":"run"}`, `{"event":"done"}`} {
		if err := w.Write([]byte(ev)); err != nil {
			t.Fatal(err)
		}
	}
	w.Close()
	if err := AppendReply(dir, "test", []byte(`{"control":"kill"}`)); err != nil {
		t.Fatal(err)
	}
	rec.Finish(0, EndPassed)

	rec, err = Open(dir, State{Looprail: "w", Started: first.Add(time.Hour)}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Finish(0, EndPassed)
	prev := filepath.Join(dir, "previous", "20261107T100000Z")
	for _, name := range []string{EventsFile, "events-0002.jsonl", RepliesFile} {
		if _, err := os.Stat(filepath.Join(prev, name)); err != nil {
			t.Errorf("%s is not under previous/: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("the new run sees the old %s", name)
		}
	}
}

func TestQuestionsAndAnswersAreRecords(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	item := 1
	first := rec.Question(engine.Question{Step: "ci", Ask: "Step ci failed. Continue, or stop?", Choices: engine.FailureChoices,
		Failure: &engine.Failure{Error: "exit 1", Output: "FAIL TestLogin", Log: "/logs/0001/ci~1", Summary: "The login test failed.",
			Reply: "It needs a token.", SessionError: "the session timed out"}})
	second := rec.Question(engine.Question{Step: "review", Item: &item, Ask: "Ship it?"})
	if first == second {
		t.Fatalf("two questions share the id %q", first)
	}
	rec.Answer(first, engine.Question{Step: "ci"}, engine.Answer{Action: engine.ActionSkip})
	act, err := ReadActivity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(act.Open) != 1 || act.Open[0].Step != "review" || *act.Open[0].Item != 1 || act.Open[0].Ask != "Ship it?" || act.Last.IsZero() {
		t.Errorf("activity %+v", act)
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
	recs, err := logs.Tail(dir, 10)
	if err != nil || len(recs) != 3 {
		t.Fatalf("records %+v %v", recs, err)
	}
	var q logs.QuestionData
	if r := recs[0]; r.Kind != logs.KindQuestion || r.Source != logs.SourceLooprail || r.Step != "ci" || json.Unmarshal(r.Data, &q) != nil ||
		q.ID != first || q.Failure != "exit 1" || len(q.Choices) != 3 || q.Output != "FAIL TestLogin" || q.Log != "/logs/0001/ci~1" ||
		q.Summary != "The login test failed." || q.Reply != "It needs a token." || q.SessionError != "the session timed out" {
		t.Errorf("question %+v %s", r, r.Data)
	}
	var a logs.AnswerData
	if r := recs[2]; r.Kind != logs.KindAnswer || r.Source != logs.SourceHuman || r.Text != "skip" || json.Unmarshal(r.Data, &a) != nil ||
		a.ID != first || a.Choice != "skip" {
		t.Errorf("answer %+v %s", r, r.Data)
	}

	rec, err = Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, true)
	if err != nil {
		t.Fatal(err)
	}
	if id := rec.Question(engine.Question{Step: "review", Item: &item, Ask: "Ship it now?"}); id == second {
		t.Errorf("a continued run reused the id %q", id)
	}
	rec.Changed(engine.Event{Step: "review", Status: engine.Running, Loops: 1}, nil)
	act, err = ReadActivity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(act.Open) != 1 || act.Open[0].Ask != "Ship it now?" {
		t.Errorf("a continued run's activity %+v", act)
	}
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}
	recs, err = logs.Tail(dir, 10)
	if err != nil || len(recs) != 5 {
		t.Fatalf("records after a continue %+v %v", recs, err)
	}
	if r := recs[3]; r.Session != 2 || r.Seq <= recs[2].Seq {
		t.Errorf("the continue's first record %+v after %+v", r, recs[2])
	}
}

func TestAQuestionRecordsItsLogFolderInsideTheRunFolder(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(dir, "logs", "0001", "ci~1")
	rec.Question(engine.Question{Step: "ci", Ask: "Step ci failed. Continue, or stop?", Choices: engine.FailureChoices,
		Failure: &engine.Failure{Error: "exit 1", Log: logDir}})
	recs, err := logs.Tail(dir, 10)
	if err != nil || len(recs) != 1 {
		t.Fatalf("records %+v %v", recs, err)
	}
	var q logs.QuestionData
	if json.Unmarshal(recs[0].Data, &q) != nil || q.Log != "logs/0001/ci~1" {
		t.Errorf("question %s, want the log folder relative to the run folder", recs[0].Data)
	}
	act, err := ReadActivity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(act.Open) != 1 || act.Open[0].Failure == nil || act.Open[0].Failure.Log != logDir {
		t.Errorf("activity %+v, want the log %s", act.Open, logDir)
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
}

// A question read back from the log is QuestionOf the question asked, with
// its id, every field of it.
func TestAQuestionReadsBackAsItWasAsked(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	item := 2
	q := engine.Question{Step: "code", Item: &item, Ask: "Which?", Choices: []string{"a", "b"}, Source: engine.SourceAgent, Kind: engine.QuestionChoice,
		Failure: &engine.Failure{Error: "exit 1", Output: "FAIL", Log: filepath.Join(dir, "logs", "0001", "code~1"), Summary: "It failed.",
			Reply: "A token.", SessionError: "timed out", Operator: &engine.OperatorResponse{Verdict: "fixable", WhatHappened: "The test broke."}},
		Options:     []engine.Option{{ID: "a", Label: "A", Description: "The first."}, {ID: "b"}},
		Schema:      json.RawMessage(`{"type":"object"}`),
		Default:     "a",
		Attachments: []engine.Attachment{{Path: "/w/plan.md", Label: "plan", Size: 12, Type: "text/markdown"}},
		Proposal:    &engine.Proposal{Value: "b", Text: "b is safer", Evidence: "the plan"}}
	id := rec.Question(q)
	act, err := ReadActivity(dir)
	if err != nil || len(act.Open) != 1 {
		t.Fatalf("activity %+v %v", act, err)
	}
	want := QuestionOf(q)
	want.ID = id
	if !reflect.DeepEqual(act.Open[0], want) {
		t.Errorf("read back\n%+v\nasked\n%+v", act.Open[0], want)
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
}

// A question closed with no answer is no longer open, and Revise leaves it
// alone.
func TestAClosedQuestionIsNotOpen(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	q := engine.Question{Step: "approve", Ask: "Go on?"}
	id := rec.Question(q)
	rec.Closed(id, q, context.Canceled)
	if got, ok := rec.Revise(q); ok {
		t.Errorf("revise of a closed question %q", got)
	}
	act, err := ReadActivity(dir)
	if err != nil || len(act.Open) != 0 {
		t.Errorf("activity %+v %v", act, err)
	}
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
}

func TestReadActivityWithoutALog(t *testing.T) {
	act, err := ReadActivity(t.TempDir())
	if err != nil || !act.Last.IsZero() || act.Open != nil {
		t.Errorf("activity %+v %v", act, err)
	}
}

func TestFormatUnfinished(t *testing.T) {
	var b bytes.Buffer
	Format(&b, State{Looprail: "w", Steps: []engine.StepState{
		{Name: "a", Kind: "shell", Status: engine.Running, Loops: 2},
		{Name: "g", Kind: "agent-gate", Status: engine.Failed, Loops: 1, Error: "verdict blockers\nmore", Failover: "x", Session: "a new r session: why"},
		{Name: "q", Kind: "wait", Status: engine.Running, Loops: 1},
	}})
	for _, want := range []string{"w: not finished", "a     shell       running  2      -", "g     agent-gate  FAILED   1      no", "q     wait        waiting  1      -", "    error: verdict blockers\n", "    failover: x", "    session: a new r session: why", "1 failed (g), 1 running (a), 1 waiting (q)"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
}

func TestFormatShowsTheOperatorsNotes(t *testing.T) {
	steps := []engine.StepState{
		{Name: "a", Kind: "shell", Status: engine.Passed, Loops: 1},
		{Name: "b", Kind: "shell", Status: engine.Failed, Loops: 1, Error: "exited 1"},
	}
	var plain, quiet, noted bytes.Buffer
	Format(&plain, State{Looprail: "w", Steps: steps})
	Format(&quiet, State{Looprail: "w", Steps: steps, Operator: &OperatorState{State: OperatorRunning}})
	if plain.String() != quiet.String() {
		t.Errorf("an operator with no notes changed the output:\n%s\nwas:\n%s", quiet.String(), plain.String())
	}
	Format(&noted, State{Looprail: "w", Steps: steps, Operator: &OperatorState{State: OperatorFailed, Error: "the harness crashed\nmore",
		Notes: map[string]string{"b": "the fixture is gone\nsince the last commit"}}})
	want := "    error: exited 1\n    operator's note: the fixture is gone\n                     since the last commit\n"
	if !strings.Contains(noted.String(), want) {
		t.Errorf("no note under b in:\n%s", noted.String())
	}
	if !strings.Contains(noted.String(), "the operator failed: the harness crashed\n") {
		t.Errorf("the failed operator is not named in:\n%s", noted.String())
	}
}

// The record keeps the first question an unattended run stopped at, whole,
// and Format shows it with the command that continues the run.
func TestTheQuestionAnUnattendedRunStoppedAtIsRecordedAndShown(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	item := 1
	rec.NeededPerson(engine.Question{Step: "w/probe", Item: &item, Ask: "Step probe failed: exit 3. Continue, or stop?", Choices: engine.FinalChoices,
		Failure: &engine.Failure{Error: "exit 3", Summary: "the fixture\nis gone"}}, "looprail runs resume w-1")
	rec.NeededPerson(engine.Question{Step: "later", Ask: "Go on?"}, "looprail runs resume w-1")
	if err := rec.Finish(1, EndFailed); err != nil {
		t.Fatal(err)
	}
	st, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := st.NeedsPerson
	if n == nil || n.Question.Step != "w/probe" || *n.Question.Item != 1 || n.Question.Failure.Summary != "the fixture\nis gone" || n.Resume != "looprail runs resume w-1" {
		t.Fatalf("the record keeps %+v", n)
	}
	var b bytes.Buffer
	Format(&b, st)
	want := "\nStopped for a person: the run was unattended, and step w/probe (item 1) asked\n" +
		"    ask: Step probe failed: exit 3. Continue, or stop?\n" +
		"    choices: " + strings.Join(engine.FinalChoices, ", ") + "\n" +
		"    error: exit 3\n" +
		"    summary: the fixture\n" +
		"             is gone\n" +
		"    continue it attended: looprail runs resume w-1\n"
	if !strings.Contains(b.String(), want) {
		t.Errorf("no\n%s\nin:\n%s", want, b.String())
	}
}

func TestFormatPutsTheRunsTitleAboveItsName(t *testing.T) {
	steps := []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Passed, Loops: 1}}
	var b bytes.Buffer
	Format(&b, State{Looprail: "w", Steps: steps, Operator: (&OperatorState{}).apply(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky trail test"})})
	if !strings.HasPrefix(b.String(), "Fix flaky trail test\nw: not finished") {
		t.Errorf("no title above the name in:\n%s", b.String())
	}
}

// A person's title wins over the operator's in state.json and in Format,
// stays while the operator sets another, gives way to the operator's last
// one once cleared, and moves into previous/ with the record a new run
// replaces.
func TestAPersonsTitleWinsOverTheOperators(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w"}, false)
	if err != nil {
		t.Fatal(err)
	}
	read := func() (string, string) {
		t.Helper()
		st, err := Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		return st.ShownTitle()
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky trail test"})
	if title, by := read(); title != "Fix flaky trail test" || by != TitleByOperator {
		t.Errorf("the operator's title = %q by %q", title, by)
	}
	if err := rec.PersonTitle("Ship the release"); err != nil {
		t.Fatal(err)
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Another title"})
	if title, by := read(); title != "Ship the release" || by != TitleByPerson {
		t.Errorf("the person's title = %q by %q", title, by)
	}
	if title, err := PersonTitle(dir); err != nil || title != "Ship the release" {
		t.Errorf("title.txt = %q, %v", title, err)
	}
	st, _ := Read(dir)
	var b bytes.Buffer
	Format(&b, st)
	if !strings.HasPrefix(b.String(), "Ship the release\nw:") {
		t.Errorf("no person's title above the name in:\n%s", b.String())
	}
	if err := rec.PersonTitle(""); err != nil {
		t.Fatal(err)
	}
	if title, by := read(); title != "Another title" || by != TitleByOperator {
		t.Errorf("once cleared, the title = %q by %q", title, by)
	}
	if title, err := PersonTitle(dir); err != nil || title != "" {
		t.Errorf("a cleared title.txt = %q, %v", title, err)
	}
	rec.PersonTitle("Ship the release")
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}
	if err := rec.PersonTitle("Too late"); err == nil {
		t.Error("a finished record took a title")
	}
	rec, err = Open(dir, State{Looprail: "w"}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Finish(0, EndPassed)
	if title, err := PersonTitle(dir); err != nil || title != "" {
		t.Errorf("a new run kept the person's title: %q, %v", title, err)
	}
}

// SetPersonTitle sets and clears the title of a run that ended, and is
// refused while the run goes.
func TestSetPersonTitleTitlesARunThatEnded(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w"}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky trail test"})
	if _, err := SetPersonTitle(dir, "Ship the release"); err == nil {
		t.Error("a run that goes took a title from outside it")
	}
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}
	st, err := SetPersonTitle(dir, "Ship the release")
	if title, by := st.ShownTitle(); err != nil || title != "Ship the release" || by != TitleByPerson {
		t.Errorf("an ended run's title = %q by %q, %v", title, by, err)
	}
	if again, _ := Read(dir); again.Title != "Ship the release" || again.Exit == nil {
		t.Errorf("state.json = %+v", again)
	}
	st, err = SetPersonTitle(dir, "")
	if title, by := st.ShownTitle(); err != nil || title != "Fix flaky trail test" || by != TitleByOperator {
		t.Errorf("an ended run's cleared title = %q by %q, %v", title, by, err)
	}
}

func TestWaitingListsEachOpenQuestion(t *testing.T) {
	var none bytes.Buffer
	Waiting(&none, "run", nil)
	if none.Len() != 0 {
		t.Errorf("no open question wrote %q", none.String())
	}
	item := 2
	var b bytes.Buffer
	Waiting(&b, "/runs/my run", []Question{
		{ID: "1-1", Step: "ci", Ask: "ci failed.\nContinue, or stop?", Choices: []string{"retry", "skip", "stop", "fix"}, Failure: &engine.Failure{
			Error: "exited 1", Summary: "The login test fails.",
			Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "TestLogin failed.", LikelyCause: "a missing fixture", Confidence: "high",
				Recommended: &engine.Recommendation{Choice: "fix", Evidence: "the log"},
				Fix:         &engine.FixProposal{Number: 1, Kind: "shell", Description: "Restore the fixture.", Commands: []string{"git checkout testdata/login.json"}}},
		}},
		{ID: "1-2", Step: "tag", Item: &item, Ask: "Name it"},
		{ID: "q3", Step: "code", Ask: "Which?", Source: engine.SourceAgent, Kind: engine.QuestionMultiChoice,
			Options:     []engine.Option{{ID: "api", Label: "The API", Description: "server side"}, {ID: "ui"}},
			Attachments: []engine.Attachment{{Path: "/w/plan.md", Size: 12, Type: "text/markdown", Label: "the plan"}},
			Proposal:    &engine.Proposal{Value: []any{"api"}, Evidence: "the plan names it"}},
		{ID: "q4", Step: "code", Ask: "Ship?", Source: engine.SourceAgent, Kind: engine.QuestionConfirm, Choices: []string{"yes", "no"}},
		{ID: "q5", Step: "code", Ask: "Fill", Source: engine.SourceAgent, Kind: engine.QuestionForm,
			Schema: json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer","title":"How many"}},"required":["n"]}`)},
	})
	for _, want := range []string{
		"Waiting on you:\n",
		"  question 1-1, step ci\n    ask: ci failed.\n         Continue, or stop?\n    choices: retry, skip, stop, fix\n",
		"    error: exited 1\n    summary: The login test fails.\n",
		"      what happened: TestLogin failed.\n      likely cause: a missing fixture (confidence high)\n      recommended: fix\n",
		"      fix (step fix-1, shell): Restore the fixture.\n        $ git checkout testdata/login.json\n",
		"      access I did not have:\n        - none\n",
		"    answer: looprail runs answer '/runs/my run' --id 1-1 <retry | skip | stop | fix> [text]\n",
		"  question 1-2, step tag (item 2)\n",
		"    answer: looprail runs answer '/runs/my run' --id 1-2 --text <answer>\n",
		"    kind: multi_choice (answer with a JSON list of option ids, or decline)\n    options:\n      - api: The API (server side)\n      - ui\n",
		"    attachments:\n      - /w/plan.md (12 bytes, text/markdown): the plan\n",
		"    the operator proposes: [\"api\"] (it proposes; a person decides)\n      evidence: the plan names it\n",
		"    answer: looprail runs answer '/runs/my run' --id q3 --value '[\"<option id>\", ...]'\n    or decline: looprail runs answer '/runs/my run' --id q3 decline\n",
		"    the operator's proposal, only if you take it: looprail runs answer '/runs/my run' --id q3 --value '[\"api\"]'\n",
		"    kind: confirm (answer yes or no, or decline)\n",
		"    answer: looprail runs answer '/runs/my run' --id q4 <yes | no> [text]\n",
		"    fields:\n      - n (integer, required): How many\n",
		"    answer: looprail runs answer '/runs/my run' --id q5 --value '{\"<field>\": <value>, ...}'\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
}

func TestWaitingSaysAStoppedInvestigationWasStopped(t *testing.T) {
	var b bytes.Buffer
	Waiting(&b, "run", []Question{{ID: "1-1", Step: "ci", Ask: "ci failed.", Choices: []string{"retry", "stop"}, Failure: &engine.Failure{Error: "exited 1",
		Operator: &engine.OperatorResponse{Verdict: engine.VerdictStopped, WhatHappened: "A person stopped the operator before it answered."}}}})
	if got := b.String(); !strings.Contains(got, "    the operator was stopped before it answered: answer as with no operator\n") || strings.Contains(got, "what happened") || strings.Contains(got, "response") {
		t.Errorf("the stopped investigation shows as:\n%s", got)
	}
}

// A fix step shows whole wherever looprail runs status shows it: its script as
// one, the verify commands it runs after it, how to revert it and what the
// operator checked.
func TestWaitingShowsAllOfAFixStep(t *testing.T) {
	var b bytes.Buffer
	Waiting(&b, "run", []Question{{ID: "1-1", Step: "ci", Ask: "ci failed.", Choices: []string{"retry", "stop", "fix"}, Failure: &engine.Failure{Error: "exited 1",
		Operator: &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "The cache is stale.",
			Fix: &engine.FixProposal{Number: 2, Kind: "shell", Description: "Clear the cache.", Commands: []string{"set -e\nrm -rf .cache\nmkdir .cache"}, Script: true,
				Verify: []string{"test -d .cache"}, Reverts: "Nothing to revert: the cache is rebuilt.", Checked: []string{".cache is not tracked"}}}}}})
	want := "      fix (step fix-2, shell): Clear the cache.\n" +
		"        one script, run as one command:\n          set -e\n          rm -rf .cache\n          mkdir .cache\n" +
		"        then verifies, in the same step:\n        $ test -d .cache\n" +
		"        to revert it: Nothing to revert: the cache is rebuilt.\n" +
		"        what it checked:\n          - .cache is not tracked\n"
	if got := b.String(); !strings.Contains(got, want) {
		t.Errorf("no %q in:\n%s", want, got)
	}
}

// The operator's operator_command question keeps what it is about in the
// run's log, and looprail runs status shows the command in full with an answer
// command for each choice, run_edited with the command it needs as text.
func TestWaitingShowsTheOperatorsCommandAndHowToAnswerIt(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "w", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Finish(0, EndPassed)
	id := rec.Question(engine.Question{About: engine.AboutOperatorCommand, Ask: "The operator asks you to run a command, which it cannot run itself, in /w:\n\n```sh\ngo test ./...\n```\n\nWhy: to see the failure.",
		Choices: []string{engine.CommandRun, engine.CommandRunEdited, engine.CommandDecline}, Command: &engine.CommandAsk{Run: "go test ./...", Cwd: "/w", Why: "to see the failure."}})
	act, err := ReadActivity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(act.Open) != 1 || act.Open[0].About != engine.AboutOperatorCommand {
		t.Fatalf("open %+v", act.Open)
	}
	var b bytes.Buffer
	Waiting(&b, "run", act.Open)
	for _, want := range []string{
		"  question " + id + ", from the run's operator\n",
		"in /w:\n", "         go test ./...\n", "Why: to see the failure.\n",
		"    choices: run, run_edited, decline\n",
		"    run it as written: looprail runs answer run --id " + id + " run\n",
		"    or run your own command in its place, given as the text: looprail runs answer run --id " + id + " run_edited --text '<your command>'\n",
		"    or run nothing: looprail runs answer run --id " + id + " decline\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "    answer: ") {
		t.Errorf("the command's question has the generic answer hint:\n%s", b.String())
	}
}

// nestedRuns writes the records of a run whose for_each looprail step
// batch runs run-waves, whose single-ticket runs a ticket per item: its
// second loop's items 0 and 1, and its first loop's item 2, which is no
// longer current. It returns the run folder and the item runs' folders by
// name.
func nestedRuns(t *testing.T) (string, map[string]string) {
	t.Helper()
	write := func(dir string, st State) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, StateFile), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	item := func(dir, step string, loop, i int) string {
		return filepath.Join(dir, "steps", step, strconv.Itoa(loop), "items", strconv.Itoa(i), "run")
	}
	top := t.TempDir()
	write(top, State{Looprail: "ticket-batch", Steps: []engine.StepState{{Name: "plan", Kind: spec.KindShell, Status: engine.Passed, Loops: 1},
		{Name: "batch", Kind: spec.KindLooprail, Status: engine.Running, Loops: 1, Items: []engine.ItemState{{Index: 0, Status: engine.Running}}}}})
	batch := item(top, "batch", 1, 0)
	write(batch, State{Looprail: "ticket-batch-inner", Steps: []engine.StepState{
		{Name: "run-waves", Kind: spec.KindLooprail, Status: engine.Running, Loops: 1, Items: []engine.ItemState{{Index: 0, Status: engine.Running}}}}})
	waves := item(batch, "run-waves", 1, 0)
	write(waves, State{Looprail: "ticket-waves", Inputs: map[string]any{"waves": []any{[]any{1561}, []any{1563, 1570}}}, Steps: []engine.StepState{
		{Name: "single-ticket", Kind: spec.KindLooprail, Status: engine.Running, Loops: 2,
			Items: []engine.ItemState{{Index: 0, Status: engine.Passed}, {Index: 1, Status: engine.Running}}}}})
	runs := map[string]string{"batch[0]": batch, "batch[0]/run-waves[0]": waves}
	for i, issue := range []int{1563, 1570} {
		dir := item(waves, "single-ticket", 2, i)
		write(dir, State{Looprail: "ticket-single", Inputs: map[string]any{"issue": issue}})
		runs["batch[0]/run-waves[0]/single-ticket["+strconv.Itoa(i)+"]"] = dir
	}
	write(item(waves, "single-ticket", 1, 2), State{Looprail: "ticket-single", Inputs: map[string]any{"issue": 1561}})
	return top, runs
}

func TestANestedRunIsShownByItsTitleOnceItHasOne(t *testing.T) {
	top, runs := nestedRuns(t)
	var names []string
	for _, r := range ItemRuns(top) {
		if r.Shown != r.Name || r.Title != "" {
			t.Errorf("%s before any title shows as %q, titled %q", r.Name, r.Shown, r.Title)
		}
		names = append(names, r.Name+" "+r.Status)
	}
	want := []string{"batch[0] running", "batch[0]/run-waves[0] running", "batch[0]/run-waves[0]/single-ticket[0] passed", "batch[0]/run-waves[0]/single-ticket[1] running"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("the item runs are %q, want %q: the first loop's single-ticket[2] is no longer current", names, want)
	}
	if got := TitledRuns(top); len(got) != 0 {
		t.Errorf("with no title, the titled runs are %+v", got)
	}
	waiting := func() string {
		var b bytes.Buffer
		Waiting(&b, top, []Question{{ID: "1-1", Step: "batch[0]/run-waves[0]/single-ticket[1]/code", Ask: "code failed.", Choices: []string{"retry", "stop"}}})
		return b.String()
	}
	if got := waiting(); !strings.Contains(got, "step batch[0]/run-waves[0]/single-ticket[1]/code\n") {
		t.Errorf("before any title, runs status names the step by its slots:\n%s", got)
	}

	for name, title := range map[string]string{"batch[0]/run-waves[0]": "wave 3", "batch[0]/run-waves[0]/single-ticket[1]": "#1570"} {
		dir, err := NestedRun(top, name)
		if err != nil || dir != runs[name] {
			t.Fatalf("NestedRun(%s) = %s, %v, want %s", name, dir, err, runs[name])
		}
		if err := os.MkdirAll(Operator(dir).Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(Operator(dir).Title(), []byte(title+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var shown []string
	for _, r := range TitledRuns(top) {
		shown = append(shown, r.Shown)
	}
	want = []string{"batch[0]/run-waves[wave 3]", "batch[0]/run-waves[wave 3]/single-ticket[#1570]"}
	if !reflect.DeepEqual(shown, want) {
		t.Errorf("the titled runs show as %q, want %q", shown, want)
	}
	if got := waiting(); !strings.Contains(got, "step batch[0]/run-waves[wave 3]/single-ticket[#1570]/code\n") {
		t.Errorf("runs status names the step by its runs' titles nowhere in:\n%s", got)
	}

	for _, bad := range []string{"plan[0]", "batch[0]/run-waves", "batch[0]/run-waves[0]/single-ticket[5]", "nope[0]"} {
		if dir, err := NestedRun(top, bad); err == nil {
			t.Errorf("NestedRun(%s) = %s, want an error", bad, dir)
		}
	}
}

func TestAPersonsTitleWinsOverTheOperatorsInANestedName(t *testing.T) {
	top, runs := nestedRuns(t)
	dir := runs["batch[0]/run-waves[0]/single-ticket[0]"]
	if err := os.MkdirAll(Operator(dir).Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Operator(dir).Title(), []byte("#1563\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writePersonTitle(dir, "the login fix"); err != nil {
		t.Fatal(err)
	}
	got := TitledRuns(top)
	if len(got) != 1 || got[0].Shown != "batch[0]/run-waves[0]/single-ticket[the login fix]" || got[0].Title != "the login fix" {
		t.Errorf("with a person's title over the operator's, the titled runs are %+v", got)
	}
}
