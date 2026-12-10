package oprun

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const digestSecret = "s3cret"

var cutMarker = regexp.MustCompile(`… \(cut: (\d+) more bytes\)\n`)

func writeDigestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeDigestState(t *testing.T, dir string, steps ...engine.StepState) {
	t.Helper()
	b, err := json.Marshal(rundir.State{Looprail: "loop", Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	writeDigestFile(t, filepath.Join(dir, rundir.StateFile), string(b)+"\n")
}

// writeDigestSummary writes a failure summary at path, written at minute n
// of a fixed hour so that the order of the files is known.
func writeDigestSummary(t *testing.T, path, text string, n int) {
	t.Helper()
	writeDigestFile(t, path, text)
	at := time.Date(2026, 11, 22, 10, n, 0, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// digestOperator is an operator on a new run folder with steps, which hides
// digestSecret.
func digestOperator(t *testing.T, steps ...engine.StepState) *Operator {
	t.Helper()
	dir := t.TempDir()
	writeDigestState(t, dir, steps...)
	folder, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	o := blank(Config{})
	o.dir, o.folder = dir, folder
	o.hide = func(s string) string { return strings.ReplaceAll(s, digestSecret, "[hidden]") }
	return o
}

// writeLogs writes the run's logs with write, in one session.
func writeLogs(t *testing.T, dir string, write func(l *logs.Log, run *logs.Writer)) {
	t.Helper()
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := l.Run(nil)
	write(l, run)
	run.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

// section is the part of the digest under heading, up to the next heading.
func section(t *testing.T, digest, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(digest, "\n### "+heading+"\n")
	if !ok {
		t.Fatalf("no section %q in the digest:\n%s", heading, digest)
	}
	text, _, _ := strings.Cut(rest, "\n### ")
	return text
}

func TestDigestTitle(t *testing.T) {
	o := digestOperator(t)
	if _, err := o.folder.WriteTitle("The operator's title"); err != nil {
		t.Fatal(err)
	}
	d := o.digest(&job{kind: operator.TurnNote})
	if !strings.HasPrefix(d, headDigest+"\n") || !strings.Contains(d, "\nThe run's title: The operator's title\n") {
		t.Errorf("the digest with the operator's title:\n%s", d)
	}

	writeDigestFile(t, filepath.Join(o.dir, rundir.TitleFile), "A person's title\n")
	d = o.digest(&job{kind: operator.TurnNote})
	if !strings.Contains(d, "\nThe run's title, which a person set and notes.title cannot change: A person's title\n") ||
		strings.Contains(d, "The operator's title") {
		t.Errorf("the digest with a person's title:\n%s", d)
	}
}

func TestDigestStepsAreCut(t *testing.T) {
	var steps []engine.StepState
	for i := range 300 {
		steps = append(steps, engine.StepState{Name: fmt.Sprintf("step-%03d", i), Kind: spec.KindShell, Status: engine.Passed, Loops: 1})
	}
	steps[0] = engine.StepState{Name: "step-000", Kind: spec.KindAgent, Status: engine.Failed, Loops: 2, Retry: 1, Outcome: "fail", Error: "exit\n1"}
	d := digestOperator(t, steps...).digest(&job{kind: operator.TurnNote})
	text := section(t, d, "The steps, as run.status gives them")
	if !strings.HasPrefix(text, "\n- step-000 (agent): failed, 2 loop(s), 1 retries, outcome fail, error: exit 1\n- step-001 (shell): passed, 1 loop(s)\n") {
		t.Errorf("the step lines:\n%s", text)
	}
	if strings.Contains(text, "step-299") || len(cutMarker.FindAllString(text, -1)) != 1 || !strings.HasSuffix(text, ")\n") {
		t.Errorf("the step lines are not cut to %d bytes with the marker:\n%s", digestSteps, text)
	}
	if body := strings.TrimPrefix(text, "\n"); len(cutMarker.ReplaceAllString(body, "")) != digestSteps {
		t.Errorf("the step lines kept %d bytes, want %d", len(cutMarker.ReplaceAllString(body, "")), digestSteps)
	}
}

func TestDigestKeepsTheNewestNotes(t *testing.T) {
	o := digestOperator(t)
	const line = 128
	older := 6
	n := digestNotes/line + older
	for i := range n {
		text := fmt.Sprintf("note %03d ", i)
		// Each note's line in the digest is "- the run: <text>\n".
		text += strings.Repeat("x", line-len("- the run: \n")-len(text))
		if err := o.folder.AppendNote(operator.Note{Text: text}); err != nil {
			t.Fatal(err)
		}
	}
	text := section(t, o.digest(&job{kind: operator.TurnNote}), "Your most recent notes, newest last")
	if want := fmt.Sprintf("\n%d older notes are in operator/notes.md: read them with notes.read.\n\n", older); !strings.HasPrefix(text, want) {
		t.Errorf("the notes start %q, want %q", text[:min(len(text), 100)], want)
	}
	if strings.Contains(text, fmt.Sprintf("note %03d", older-1)) {
		t.Errorf("an older note was kept:\n%s", text)
	}
	first, last := strings.Index(text, fmt.Sprintf("- the run: note %03d", older)), strings.Index(text, fmt.Sprintf("- the run: note %03d", n-1))
	if first < 0 || last < first || !strings.HasSuffix(text, "x\n") {
		t.Errorf("the notes kept are not the newest %d, newest last:\n%s", n-older, text)
	}
}

func TestDigestOlderNotesLineOnlyWhenNotesAreLeftOut(t *testing.T) {
	o := digestOperator(t)
	for _, n := range []operator.Note{{Text: "The run started."}, {Step: "code", Text: "code failed.", Issues: []string{"a flake", "no tests"}}} {
		if err := o.folder.AppendNote(n); err != nil {
			t.Fatal(err)
		}
	}
	text := section(t, o.digest(&job{kind: operator.TurnNote}), "Your most recent notes, newest last")
	if want := "\n- the run: The run started.\n- code: code failed. Issues: a flake; no tests\n"; text != want {
		t.Errorf("the notes = %q, want %q", text, want)
	}
}

func writeTurns(t *testing.T, o *Operator, turns ...operator.TurnRecord) {
	t.Helper()
	for _, r := range turns {
		if err := os.MkdirAll(o.folder.TurnDir(r.N), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := o.folder.WriteTurn(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDigestEarlierInvestigations(t *testing.T) {
	o := digestOperator(t)
	ended := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	writeTurns(t, o,
		operator.TurnRecord{N: 1, Kind: operator.TurnInvestigation, Step: "ci", Ended: &ended, Verdict: "fixed", Result: "The fixture\nwas missing."},
		operator.TurnRecord{N: 2, Kind: operator.TurnInvestigation, Step: "ci", Ended: &ended, Outcome: operator.OutcomeDone, Result: "A flake."},
		operator.TurnRecord{N: 3, Kind: operator.TurnInvestigation, Step: "lint", Result: "Still going."},
		operator.TurnRecord{N: 4, Kind: operator.TurnNote, Step: "ci", Ended: &ended, Result: "A note."},
		operator.TurnRecord{N: 5, Kind: operator.TurnAnswer, Ended: &ended, Result: "An answer."},
	)
	want := "\nGive one response when the causes match.\n\n- Turn 1, on step ci: fixed. The fixture was missing.\n- Turn 2, on step ci: " + operator.OutcomeDone + ". A flake.\n"
	for _, kind := range []operator.TurnKind{operator.TurnInvestigation, operator.TurnAnswer} {
		if text := section(t, o.digest(&job{kind: kind}), "Earlier investigations of this run"); text != want {
			t.Errorf("%s: the earlier investigations = %q, want %q", kind, text, want)
		}
	}
	if d := o.digest(&job{kind: operator.TurnNote}); strings.Contains(d, "Earlier investigations") {
		t.Errorf("a note's digest lists the earlier investigations:\n%s", d)
	}
}

func TestDigestEarlierInvestigationsAreCut(t *testing.T) {
	o := digestOperator(t)
	ended := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	for n := 1; n <= 30; n++ {
		writeTurns(t, o, operator.TurnRecord{N: n, Kind: operator.TurnInvestigation, Step: "ci", Ended: &ended, Verdict: "fixed",
			Result: fmt.Sprintf("result %02d %s", n, strings.Repeat("y", digestLine/2))})
	}
	text := section(t, o.digest(&job{kind: operator.TurnInvestigation}), "Earlier investigations of this run")
	body := strings.TrimPrefix(text, "\nGive one response when the causes match.\n\n")
	if len(cutMarker.FindAllString(body, -1)) != 1 || len(cutMarker.ReplaceAllString(body, "")) != digestInvestigation {
		t.Errorf("the earlier investigations are not cut to %d bytes with the marker:\n%s", digestInvestigation, body)
	}
	if !strings.Contains(body, "- Turn 1, on step ci: fixed. result 01 ") || strings.Contains(body, "result 30") {
		t.Errorf("the earlier investigations do not keep the oldest first:\n%s", body)
	}
}

func TestDigestOpenQuestions(t *testing.T) {
	o := digestOperator(t)
	item := 2
	writeLogs(t, o.dir, func(_ *logs.Log, run *logs.Writer) {
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "ci", Text: "ci failed:\nwhat now?", Data: logs.QuestionData{ID: "1-1"}})
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "lint", Text: "lint failed", Data: logs.QuestionData{ID: "1-2"}})
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "each", Item: &item, Text: "each failed", Data: logs.QuestionData{ID: "1-3"}})
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindWait, Step: "devqueue", Text: "the device test", Data: logs.WaitData{ID: "1-4", Until: "file", Since: time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)}})
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindAnswer, Step: "lint", Text: "retry", Data: logs.AnswerData{ID: "1-2", Choice: "retry"}})
	})
	text := section(t, o.digest(&job{kind: operator.TurnNote}), "The open questions")
	if want := "\n- 1-1, on step ci: ci failed: what now?\n- 1-3, on step each[2]: each failed\n"; text != want {
		t.Errorf("the open questions = %q, want %q", text, want)
	}
	if text := section(t, o.digest(&job{kind: operator.TurnNote}), "The steps waiting on their condition"); !strings.HasSuffix(text, "\n- Step devqueue, waiting for: the device test, since 2026-11-22T10:00:00Z\n") {
		t.Errorf("the waiting steps = %q", text)
	}
}

func TestDigestIsCut(t *testing.T) {
	o := digestOperator(t)
	writeLogs(t, o.dir, func(_ *logs.Log, run *logs.Writer) {
		for i := range 2 * digestBytes / digestLine {
			run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "ci",
				Text: strings.Repeat("q", digestLine), Data: logs.QuestionData{ID: fmt.Sprintf("1-%d", i)}})
		}
	})
	d := o.digest(&job{kind: operator.TurnNote})
	m := cutMarker.FindStringIndex(d)
	if m == nil || m[1] != len(d) || m[0] != digestBytes {
		t.Errorf("the digest of %d bytes is not cut to %d with the marker at its end: %v", len(d), digestBytes, m)
	}
}

func stepFactsEvent() engine.Event {
	started := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	finished := started.Add(90 * time.Second)
	return engine.Event{Step: "code", Status: engine.Failed, Loops: 2, Retry: 1, Started: &started, Finished: &finished,
		Outcome: "fail", Error: "the agent\nstopped"}
}

func TestStepFacts(t *testing.T) {
	o := digestOperator(t, engine.StepState{Name: "code", Kind: spec.KindAgent, Status: engine.Failed, Loops: 2})
	steps := filepath.Join(o.dir, "steps", "code")
	writeDigestSummary(t, filepath.Join(steps, "0", engine.FailureSummaryFile), "loop 0 summary", 1)
	writeDigestSummary(t, filepath.Join(steps, "1", engine.FailureSummaryFile), "loop 1 summary", 2)
	writeDigestSummary(t, filepath.Join(steps, "2", engine.FailureSummaryFile), "loop 2 "+strings.Repeat("z", 2*factSummary), 3)
	writeLogs(t, o.dir, func(l *logs.Log, _ *logs.Writer) {
		w := l.Step("code", 2, nil, nil)
		w.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "FAIL: fixture missing"})
		w.Close()
	})
	facts := o.stepFacts(stepFactsEvent())
	if want := headStepEnded + "code\n\nStep code ended failed after 2 loop(s), on retry 1, in 1m30s. Its outcome: fail. Its error: the agent stopped\n"; !strings.HasPrefix(facts, want) {
		t.Errorf("the facts start:\n%s\nwant:\n%s", facts, want)
	}
	if strings.Count(facts, "A failure summary, as log.summary gives it:") != factSummaries || strings.Contains(facts, "loop 0 summary") {
		t.Errorf("the facts do not hold the newest %d summaries:\n%s", factSummaries, facts)
	}
	one, two := strings.Index(facts, "loop 1 summary"), strings.Index(facts, "loop 2 z")
	if one < 0 || two < one {
		t.Errorf("the summaries are not oldest first:\n%s", facts)
	}
	if long, _, _ := strings.Cut(facts[two:], "… (cut: "); len(long) != factSummary {
		t.Errorf("the long summary is not cut to %d bytes: %d", factSummary, len(long))
	}
	if !strings.Contains(facts, "\nThe last lines of its log:\n\n```\n") || !strings.Contains(facts, "agent message: FAIL: fixture missing\n```\n") {
		t.Errorf("the facts do not end with the log:\n%s", facts)
	}
}

func TestStepFactsOfAChildRunsStep(t *testing.T) {
	o := digestOperator(t, engine.StepState{Name: "child", Kind: spec.KindLooprail, Status: engine.Failed, Loops: 1})
	loop := filepath.Join(o.dir, "steps", "child", "1")
	writeDigestState(t, filepath.Join(loop, "run"), engine.StepState{Name: "inner", Kind: spec.KindAgent, Status: engine.Failed})
	writeDigestSummary(t, filepath.Join(loop, engine.FailureSummaryFile), "child's own summary", 1)
	writeDigestSummary(t, filepath.Join(loop, "run", "steps", "inner", "0", engine.FailureSummaryFile), "inner's summary", 2)
	facts := o.stepFacts(engine.Event{Step: "child/inner", Status: engine.Failed})
	if !strings.Contains(facts, "A failure summary, as log.summary gives it:\n\ninner's summary\n") || strings.Contains(facts, "child's own summary") {
		t.Errorf("the facts of child/inner:\n%s", facts)
	}
}

func TestSummaries(t *testing.T) {
	o := digestOperator(t,
		engine.StepState{Name: "code", Kind: spec.KindAgent, Status: engine.Failed, Loops: 2},
		engine.StepState{Name: "gate", Kind: spec.KindShellGate, Status: engine.Failed, Loops: 1},
		engine.StepState{Name: "child", Kind: spec.KindLooprail, Status: engine.Failed, Loops: 0},
		engine.StepState{Name: "test", Kind: spec.KindShell, Status: engine.Pending})
	writeDigestSummary(t, filepath.Join(o.dir, "steps", "code", "0", engine.FailureSummaryFile), "code 0", 1)
	writeDigestSummary(t, filepath.Join(o.dir, "steps", "code", "1", engine.FailureSummaryFile), "code 1", 2)
	writeDigestSummary(t, filepath.Join(o.dir, "steps", "code", "2", engine.FailureSummaryFile), "code 2", 3)
	writeDigestSummary(t, filepath.Join(o.dir, "steps", "gate", "0", engine.FailureSummaryFile), "gate 0", 4)
	writeDigestSummary(t, filepath.Join(o.dir, "steps", "gate", "1", engine.FailureSummaryFile), " \n", 5)
	child := filepath.Join(o.dir, "steps", "child", "0")
	writeDigestState(t, filepath.Join(child, "run"), engine.StepState{Name: "inner", Kind: spec.KindAgent, Status: engine.Failed})
	writeDigestSummary(t, filepath.Join(child, engine.FailureSummaryFile), "child 0", 6)
	writeDigestSummary(t, filepath.Join(child, "run", "steps", "inner", "0", engine.FailureSummaryFile), "inner 0", 7)

	for _, tc := range []struct {
		step string
		want []string
	}{
		{"code", []string{"code 1", "code 2"}},
		{"gate", []string{"gate 0"}},
		{"child", []string{"child 0"}},
		{"child/inner", []string{"inner 0"}},
		{"test", nil},
		{"missing", nil},
	} {
		if got := o.summaries(tc.step); !slices.Equal(got, tc.want) {
			t.Errorf("%s: summaries = %q, want %q", tc.step, got, tc.want)
		}
	}
}

func TestLogTail(t *testing.T) {
	o := digestOperator(t, engine.StepState{Name: "code", Kind: spec.KindAgent, Status: engine.Failed})
	lines := factLogLines + 10
	writeLogs(t, o.dir, func(l *logs.Log, run *logs.Writer) {
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Step: "code", Text: engine.Running, Data: logs.StepData{Status: engine.Running}})
		w := l.Step("code", 0, nil, nil)
		other := l.Step("fix", 0, nil, nil)
		for i := 1; i <= lines; i++ {
			text := fmt.Sprintf("line %d", i)
			if i == lines {
				text += " token=" + digestSecret
			}
			w.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: text})
			other.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindOutput, Text: "fix " + text})
		}
		w.Close()
		other.Close()
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Step: "code", Text: engine.Failed, Data: logs.StepData{Status: engine.Failed}})
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "code", Text: "code failed", Data: logs.QuestionData{ID: "1-1"}})
	})
	tail := o.logTail("code")
	got := strings.Split(strings.TrimSuffix(tail, "\n"), "\n")
	if len(got) != factLogLines {
		t.Fatalf("the tail has %d lines, want %d:\n%s", len(got), factLogLines, tail)
	}
	stamp := regexp.MustCompile(`^\d\d:\d\d:\d\d\.\d{3} agent message: `)
	for i, line := range got {
		want := fmt.Sprintf("line %d", lines-factLogLines+1+i)
		if i == len(got)-1 {
			want += " token=[hidden]"
		}
		if !stamp.MatchString(line) || stamp.ReplaceAllString(line, "") != want {
			t.Errorf("line %d of the tail = %q, want %q", i, line, want)
		}
	}
	if strings.Contains(tail, digestSecret) {
		t.Errorf("the tail shows the secret:\n%s", tail)
	}
}
