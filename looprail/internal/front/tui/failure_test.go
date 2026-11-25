package tui

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The event lines a failure of lint adds to the live run: its failed
// step with its log and output.log, then the failure's question.
const (
	lintFailed   = `{"event":"step","step":"lint","status":"failed","loops":1,"started_at":"2026-11-24T10:01:06Z","finished_at":"2026-11-24T10:01:10Z","error":"exit status 1","log":"logs/1/lint~1","output_log":"steps/lint/1/output.log"}`
	lintAsks     = `{"event":"question","id":"q2","step":"lint","ask":"Step lint failed: exit status 1. Continue, or stop?","choices":["retry","skip","stop","feedback","ask"],"failure":{"error":"run[0] (golangci-lint run) exited 1","output":"ok   pkg/a\nlogin.go:12: error: unused variable\nFAIL lint","log":"/w/.looprail/runs/change-ab12cd34/logs/1/lint~1","summary":"The linter found an unused variable in login.go.","reply":"I left x in login.go by mistake."}}`
	lintRevised  = `{"event":"question","id":"q2","step":"lint","ask":"Step lint failed: exit status 1. Continue, or stop?","choices":["retry","skip","stop","feedback","ask","fix"],"failure":{"error":"run[0] (golangci-lint run) exited 1","output":"FAIL lint","operator":{"verdict":"answer","what_happened":"golangci-lint flagged x in login.go as unused.","likely_cause":"The plan step left a debug variable behind.","confidence":"high","recommended":{"choice":"fix","evidence":"login.go:12: error: unused variable"},"fix":{"number":1,"kind":"shell","description":"Delete the unused variable.","commands":["sed -i '12d' login.go"]},"looked_at":["login.go"]}}}`
	lintWork     = `{"event":"operator_work","current":{"id":"t1","kind":"investigation","step":"lint","queued":"2026-11-24T10:01:11Z","started":"2026-11-24T10:01:12Z","dir":"operator/turns/1"}}`
	withOperator = `{"event":"run","state":"running","operator":true}`
)

// liveFailure is the program over panes on a 120 by 40 terminal, attached
// to a run folder whose runner the test is: it holds run.lock and writes
// the live run's events, then lines.
type liveFailure struct {
	t   *testing.T
	dir string
	w   *rundir.EventsWriter
	tm  *teatest.TestModel
}

func newLiveFailure(t *testing.T, lines ...string) *liveFailure {
	t.Helper()
	dir := t.TempDir()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	if err := os.MkdirAll(filepath.Join(dir, "steps", "lint", "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "steps", "lint", "1", "output.log"), []byte("ok   pkg/a\nlogin.go:12: error: unused variable\nFAIL lint\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(liveEvents)
	if err != nil {
		t.Fatal(err)
	}
	l := &liveFailure{t: t, dir: dir, w: w}
	for line := range bytes.SplitSeq(bytes.TrimSpace(b), []byte("\n")) {
		l.write(string(line))
	}
	for _, line := range lines {
		l.write(line)
	}
	l.tm = teatest.NewTestModel(t, newApp(panes, "test"), teatest.WithInitialTermSize(120, 40))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		attach.Attach(ctx, dir, attach.Adapt(viewer{send: l.tm.Send}))
	}()
	t.Cleanup(func() { cancel(); <-done })
	return l
}

func (l *liveFailure) write(line string) {
	l.t.Helper()
	if err := l.w.Write([]byte(line)); err != nil {
		l.t.Fatal(err)
	}
}

// waitShows waits until the screen draws want.
func (l *liveFailure) waitShows(want string) {
	l.t.Helper()
	teatest.WaitFor(l.t, l.tm.Output(), func(b []byte) bool { return strings.Contains(plain(string(b)), want) },
		teatest.WithDuration(30*time.Second))
}

func (l *liveFailure) press(keys ...string) {
	for _, k := range keys {
		switch k {
		case "esc":
			l.tm.Send(tea.KeyMsg{Type: tea.KeyEsc})
		default:
			l.tm.Send(press(k))
		}
	}
}

// replies are the replies appended once n are, decoded, without from.
func (l *liveFailure) replies(n int) []any {
	l.t.Helper()
	var lines [][]byte
	waitfor.WaitFor(l.t, "the replies", func() bool {
		b, _ := os.ReadFile(filepath.Join(l.dir, rundir.RepliesFile))
		lines = bytes.Split(bytes.TrimSpace(b), []byte("\n"))
		return len(b) > 0 && len(lines) >= n
	})
	var out []any
	for _, raw := range lines {
		line, err := events.Decode(raw)
		if err != nil {
			l.t.Fatalf("reply %s: %v", raw, err)
		}
		out = append(out, line.Value)
	}
	return out
}

// final leaves with q and is the program after it.
func (l *liveFailure) final() replayed {
	l.tm.Send(press("q"))
	return replayed{a: l.tm.FinalModel(l.t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
}

// failure is the failure pane of the program r.
func (r replayed) failure() *failurePane {
	for _, s := range r.a.slots {
		if p, ok := s.pane.(*failurePane); ok {
			return p
		}
	}
	return nil
}

func answerOf(t *testing.T, v any) *events.AnswerReply {
	t.Helper()
	a, ok := v.(*events.AnswerReply)
	if !ok {
		t.Fatalf("the reply is %T, want an answer", v)
	}
	if a.Answer != "q2" || !strings.HasPrefix(a.ID, "r-") {
		t.Errorf("the answer %+v names no q2 or carries no id", a)
	}
	return a
}

func TestTheFailurePaneShowsTheErrorAndTheChoicesAndRRetries(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.waitShows("What went wrong")
	l.press("tab", "R")
	if a := answerOf(t, l.replies(1)[0]); a.Action != "retry" || a.Text != "" {
		t.Errorf("R answered %+v, want retry", a)
	}
	r := l.final()
	shows := r.shows("failure")
	for _, want := range []string{
		"lint failed shell step · ran 4s · the run waits for your answer",
		"What went wrong", "run[0] (golangci-lint run) exited 1",
		"2 login.go:12: error: unused variable", " Error   Output   Log   Summary   Last reply ",
		"[R] Retry lint", "[S] Skip", "Stop the run", "[B] Feedback…", "[A] Ask the agent…",
	} {
		if !strings.Contains(shows, want) {
			t.Errorf("the failure pane shows no %q:\n%s", want, shows)
		}
	}
	if strings.Contains(shows, "[F]") {
		t.Errorf("the pane offers a fix the question does not:\n%s", shows)
	}
	if !strings.Contains(r.screenText(), "r retry") {
		t.Errorf("the help line names not the pane's keys:\n%s", r.screenText())
	}
}

func TestAKeyForAChoiceTheQuestionDoesNotOfferDoesNothing(t *testing.T) {
	asks := strings.Replace(lintAsks, `["retry","skip","stop","feedback","ask"]`, `["retry","stop"]`, 1)
	l := newLiveFailure(t, lintFailed, asks)
	l.waitShows("What went wrong")
	l.press("tab", "s", "S", "f", "b", "a", "r")
	got := l.replies(1)
	if len(got) != 1 {
		t.Fatalf("%d replies, want the retry alone: %+v", len(got), got)
	}
	if a := answerOf(t, got[0]); a.Action != "retry" {
		t.Errorf("the one reply is %+v, want retry", a)
	}
	if shows := l.final().shows("failure"); strings.Contains(shows, "[S]") || strings.Contains(shows, "text box") {
		t.Errorf("the pane offers what the question does not:\n%s", shows)
	}
}

func TestFeedbackTakesItsTextFromTheBox(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.waitShows("What went wrong")
	l.press("tab", "b")
	l.tm.Type("drop the unused x")
	l.tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	if a := answerOf(t, l.replies(1)[0]); a.Action != "feedback" || a.Text != "drop the unused x" {
		t.Errorf("the feedback sent %+v", a)
	}
	l.final()
}

func TestARevisedQuestionShowsFixAndTheOperatorsSections(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.waitShows("lint failed")
	l.write(lintRevised)
	l.waitShows("Run fix-1")
	l.press("tab", "F")
	if a := answerOf(t, l.replies(1)[0]); a.Action != "fix" {
		t.Errorf("F answered %+v, want fix", a)
	}
	r := l.final()
	shows := r.shows("failure")
	for _, want := range []string{
		"Operator · looked into it", "What happened", "golangci-lint flagged x in login.go as unused.",
		"Likely cause high confidence", "The plan step left a debug variable behind.",
		"★ Recommends Run fix-1", "Evidence: login.go:12: error: unused variable",
		"Proposed fix: fix-1 shell step", "Delete the unused variable.", "sed -i '12d' login.go",
		"What it checked: 1 looked at", "★ [F] Run fix-1",
	} {
		if !strings.Contains(shows, want) {
			t.Errorf("the failure pane shows no %q:\n%s", want, shows)
		}
	}
	// The choices and the verdict shown are the model's.
	q := r.a.st.Run.Request("q2")
	if q == nil {
		t.Fatal("the model holds no q2")
	}
	got := barChoices(q)
	if !slices.Equal(got, []string{"fix", "retry", "skip", "stop", "feedback", "ask"}) || len(got) != len(q.Choices) {
		t.Errorf("the bar draws %q of the model's %q", got, q.Choices)
	}
	for _, c := range q.Choices {
		if !strings.Contains(shows, choiceLabel(c, q)) {
			t.Errorf("the bar draws no %q:\n%s", choiceLabel(c, q), shows)
		}
	}
	if state, _, _ := operatorState(r.a.st.Run, q); state != opAnswer || q.Failure.Operator.Verdict != "answer" {
		t.Errorf("the pane shows the operator %s for the verdict %q", state, q.Failure.Operator.Verdict)
	}
}

func TestTheOperatorBlockShowsItsWorkAndXStopsIt(t *testing.T) {
	l := newLiveFailure(t, withOperator, lintFailed, lintAsks, lintWork)
	l.waitShows("Operator · investigating")
	l.press("tab", "x")
	stop, ok := l.replies(1)[0].(*events.OperatorReply)
	if !ok || stop.Operator != events.OperatorStop || stop.Turn != "t1" || stop.ID == "" {
		t.Errorf("x sent %+v, want the stop of t1", l.replies(1)[0])
	}
	shows := l.final().shows("failure")
	for _, want := range []string{"You do not have to wait", "Stopping the operator's investigation."} {
		if !strings.Contains(shows, want) {
			t.Errorf("the operator block shows no %q:\n%s", want, shows)
		}
	}
}

func TestAQuestionAnsweredElsewhereClosesThePaneAndSaysSo(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.waitShows("lint failed")
	l.write(`{"event":"closed","id":"q2","reply":"r-other"}`)
	l.waitShows("lint was answered elsewhere.")
	for range noticeTicks {
		l.tm.Send(clockMsg(time.Now()))
	}
	r := l.final()
	if p := r.failure(); p == nil || p.current(&r.a.st) != nil || p.shown(&r.a.st) {
		t.Errorf("the pane still shows a failure that closed:\n%s", r.screenText())
	}
	if _, err := os.Stat(filepath.Join(l.dir, rundir.RepliesFile)); err == nil {
		t.Error("a failure closed elsewhere got a reply")
	}
}

func TestEscLeavesThePaneAndOpeningTheStepBringsItBack(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.waitShows("What went wrong")
	l.press("tab", "esc")
	l.waitShows("j/k move")
	left := l.final()
	if left.shows("failure") != "" || left.a.st.Run.Request("q2") == nil {
		t.Errorf("Esc left the pane open, or the question closed:\n%s", left.screenText())
	}

	l = newLiveFailure(t, lintFailed, lintAsks)
	l.waitShows("What went wrong")
	l.press("tab", "esc")
	l.waitShows("j/k move")
	l.press("j", "j", "enter")
	back := l.final()
	if !strings.Contains(back.shows("failure"), "lint failed") {
		t.Errorf("opening lint did not bring its failure back:\n%s", back.screenText())
	}
	if _, err := os.Stat(filepath.Join(l.dir, rundir.RepliesFile)); err == nil {
		t.Error("leaving the pane answered the question")
	}
}

func TestTheOperatorStateFollowsItsTurnsAndVerdict(t *testing.T) {
	run := runmodel.New()
	for _, line := range []string{lintFailed, lintAsks} {
		l, err := events.Decode([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		run.Apply(l.Value)
	}
	q := run.Request("q2")
	if s, _, _ := operatorState(run, q); s != opNone {
		t.Errorf("with no operator the state is %s", s)
	}
	started := time.Now()
	run.Apply(&events.OperatorWork{Current: &events.Turn{ID: "t9", Kind: "review"}, Queue: []events.Turn{{ID: "t1", Kind: "investigation", Step: "lint"}}})
	if s, t1, ahead := operatorState(run, q); s != opQueued || t1.ID != "t1" || ahead.ID != "t9" {
		t.Errorf("a queued turn is %s", s)
	}
	run.Apply(&events.OperatorWork{Current: &events.Turn{ID: "t1", Kind: "investigation", Step: "lint"}})
	if s, _, _ := operatorState(run, q); s != opStarting {
		t.Errorf("a turn not started is %s", s)
	}
	run.Apply(&events.OperatorWork{Current: &events.Turn{ID: "t1", Kind: "investigation", Step: "lint", Started: &started}})
	if s, _, _ := operatorState(run, q); s != opWorking {
		t.Errorf("a started turn is %s", s)
	}
	// Among several running turns, the investigation of q is found, and a
	// queued one waits behind the running turn of its kind.
	note := events.Turn{ID: "t8", Kind: "note", Step: "a", Started: &started}
	inv := events.Turn{ID: "t1", Kind: "investigation", Step: "lint", Started: &started}
	run.Apply(&events.OperatorWork{Current: &note, Running: []events.Turn{note, inv}})
	if s, t1, _ := operatorState(run, q); s != opWorking || t1.ID != "t1" {
		t.Errorf("the second running turn is %s", s)
	}
	other := events.Turn{ID: "t7", Kind: "investigation", Step: "build", Started: &started}
	run.Apply(&events.OperatorWork{Current: &note, Running: []events.Turn{note, other}, Queue: []events.Turn{{ID: "t1", Kind: "investigation", Step: "lint"}}})
	if s, _, ahead := operatorState(run, q); s != opQueued || ahead == nil || ahead.ID != "t7" {
		t.Errorf("a queued investigation is %s behind %+v", s, ahead)
	}
	for verdict, want := range map[string]string{"answer": opAnswer, "give_up": opGaveUp, "stopped": opStopped} {
		q.Failure = &events.Failure{Error: "x", Operator: &events.OperatorResponse{Verdict: verdict}}
		if s, _, _ := operatorState(run, q); s != want {
			t.Errorf("the verdict %s is %s, want %s", verdict, s, want)
		}
	}
}
