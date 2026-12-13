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
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The event lines a failure of lint adds to the live run: its failed
// step with its log and output.log, then the failure's question.
const (
	lintFailed   = `{"event":"step","step":"lint","status":"failed","loops":1,"started_at":"2026-11-24T10:01:06Z","finished_at":"2026-11-24T10:01:10Z","error":"exit status 1","log":"logs/1/lint~1","output_log":"steps/lint/1/output.log"}`
	lintAsks     = `{"event":"question","id":"q2","step":"lint","ask":"Step lint failed: exit status 1. Continue, or stop?","choices":["retry","skip","stop","feedback","ask"],"failure":{"error":"run[0] (golangci-lint run) exited 1","output":"ok   pkg/a\nlogin.go:12: error: unused variable\nFAIL lint","log":"/w/.looprail/runs/change-ab12cd34/logs/1/lint~1","summary":"The linter found an unused variable in login.go.","reply":"I left x in login.go by mistake."}}`
	lintRevised  = `{"event":"question","id":"q2","step":"lint","ask":"Step lint failed: exit status 1. Continue, or stop?","choices":["retry","skip","stop","feedback","ask","fix"],"failure":{"error":"run[0] (golangci-lint run) exited 1","output":"FAIL lint","operator":{"verdict":"answer","what_happened":"golangci-lint flagged x in login.go as unused.","likely_cause":"The plan step left a debug variable behind.","confidence":"high","recommended":{"choice":"fix","evidence":"login.go:12: error: unused variable"},"fix":{"number":1,"kind":"shell","description":"Delete the unused variable.","commands":["sed -i '12d' login.go"],"verify":["go vet ./..."],"reverts":"git checkout login.go","checked":["x is used nowhere"]},"looked_at":["login.go"]}}}`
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
	l.tm = teatest.NewTestModel(t, testApp(panes), teatest.WithInitialTermSize(120, 40))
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

// toFailure waits until the box draws the failure's choices.
func (l *liveFailure) toFailure() {
	l.t.Helper()
	l.waitShows("1  Retry lint")
}

// waitShows waits until the screen draws want.
func (l *liveFailure) waitShows(want string) {
	l.t.Helper()
	teatest.WaitFor(l.t, l.tm.Output(), func(b []byte) bool { return strings.Contains(plain(string(b)), want) },
		teatest.WithDuration(30*time.Second))
}

func (l *liveFailure) press(keys ...string) {
	for _, k := range keys {
		l.tm.Send(press(k))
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

// final leaves with Ctrl-C and is the program after it.
func (l *liveFailure) final() replayed {
	l.tm.Send(ctrlC)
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

func TestTheFailurePaneShowsTheErrorAndTheChoicesAndOneRetries(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.toFailure()
	l.press("1")
	if a := answerOf(t, l.replies(1)[0]); a.Action != "retry" || a.Text != "" {
		t.Errorf("1 answered %+v, want retry", a)
	}
	r := l.final()
	shows := r.shows("failure")
	for _, want := range []string{
		"lint failed shell step · ran 4s · the run waits for your answer",
		"What went wrong", "run[0] (golangci-lint run) exited 1",
		"2 login.go:12: error: unused variable", " Error   Output   Log   Summary   Last reply ",
		"1  Retry lint", "2  Skip", "3  Stop the run", "4  Feedback…", "5  Ask the agent…",
	} {
		if !strings.Contains(shows, want) {
			t.Errorf("the failure pane shows no %q:\n%s", want, shows)
		}
	}
	if strings.Contains(shows, "Run fix") {
		t.Errorf("the pane offers a fix the question does not:\n%s", shows)
	}
	if screen := r.screenText(); !strings.Contains(screen, "←/→ evidence") {
		t.Errorf("the footer names not the failure's keys:\n%s", screen)
	}
}

func TestTheArrowsChangeTheEvidenceTab(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.toFailure()
	l.press("right", "right", "right")
	l.waitShows("The linter found an unused variable")
	r := l.final()
	q := r.a.st.Run.Request("q2")
	if got := r.failure().tabOf(&r.a.st, q); got != tabSummary {
		t.Errorf("three → show the %s tab, want the summary", got)
	}
}

func TestANumberForAChoiceTheQuestionDoesNotOfferDoesNothing(t *testing.T) {
	asks := strings.Replace(lintAsks, `["retry","skip","stop","feedback","ask"]`, `["retry","stop"]`, 1)
	l := newLiveFailure(t, lintFailed, asks)
	l.toFailure()
	l.press("3", "4", "5", "1")
	got := l.replies(1)
	if len(got) != 1 {
		t.Fatalf("%d replies, want the retry alone: %+v", len(got), got)
	}
	if a := answerOf(t, got[0]); a.Action != "retry" {
		t.Errorf("the one reply is %+v, want retry", a)
	}
	if shows := l.final().shows("failure"); strings.Contains(shows, "Skip") || strings.Contains(shows, "Feedback") {
		t.Errorf("the pane offers what the question does not:\n%s", shows)
	}
}

func TestAFailureWithNoChoiceNamesTheCommandThatAnswersIt(t *testing.T) {
	asks := strings.Replace(lintAsks, `"choices":["retry","skip","stop","feedback","ask"],`, ``, 1)
	l := newLiveFailure(t, lintFailed, asks)
	l.waitShows("answer it with looprail runs answer.")
	if shows := l.final().shows("failure"); !strings.Contains(shows, "The question offers no choice: answer it with looprail runs answer.") {
		t.Errorf("the pane names not the command that answers it:\n%s", shows)
	}
}

func TestFeedbackTakesItsTextFromTheLine(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.toFailure()
	l.press("4")
	l.waitShows("Feedback to the agent that did the work")
	l.tm.Type("drop the unused x")
	l.tm.Send(tea.KeyMsg{Type: tea.KeyEnter})
	if a := answerOf(t, l.replies(1)[0]); a.Action != "feedback" || a.Text != "drop the unused x" {
		t.Errorf("the feedback sent %+v", a)
	}
	l.final()
}

func TestARevisedQuestionShowsFixAndTheOperatorsSections(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.toFailure()
	l.write(lintRevised)
	l.waitShows("Run fix-1")
	l.press("enter")
	if a := answerOf(t, l.replies(1)[0]); a.Action != "fix" {
		t.Errorf("Enter on the recommended choice answered %+v, want fix", a)
	}
	r := l.final()
	shows := r.shows("failure")
	for _, want := range []string{
		"Operator · looked into it", "What happened", "golangci-lint flagged x in login.go as unused.",
		"Likely cause high confidence", "The plan step left a debug variable behind.",
		"★ Recommends Run fix-1", "Evidence: login.go:12: error: unused variable",
		"Proposed fix: fix-1 shell step", "Delete the unused variable.", "sed -i '12d' login.go",
		"go vet ./... (verify)", "To revert it: git checkout login.go",
		"It checked first: x is used nowhere",
		"What it checked: 1 looked at", "▸ 1  ★ Run fix-1",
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

func TestARevisedQuestionKeepsTheChoiceAndTheLineAPersonIsOn(t *testing.T) {
	d := drive(t, 120, designed, controlled, ciFailed, ciAsks)
	d.after(time.Second)
	d.press("down")
	revised := strings.Replace(ciAsks, `"choices":["retry","skip","stop","feedback","ask"]`, `"choices":["retry","skip","stop","feedback","ask","fix"]`, 1)
	revised = strings.Replace(revised, `"failure":{`, `"failure":{"operator":{"verdict":"answer","recommended":{"choice":"fix"},"fix":{"number":1,"commands":["true"]}},`, 1)
	d.feed(revised)
	f := d.a.failure()
	l := f.list(d.run.Request("q9"))
	if got := l.choices[l.at].label; got != "Skip" || l.choices[0].label != "Run fix-1" {
		t.Fatalf("after the operator's answer the cursor is on %q of %q, want Skip", got, l.choices[0].label)
	}
	d.press("down", "down", "enter", "f", "i", "x")
	d.feed(strings.Replace(revised, `"commands":["true"]`, `"commands":["true","true"]`, 1))
	if l := f.list(d.run.Request("q9")); !l.typing || l.input.Value() != "fix" || l.choices[l.at].label != "Feedback…" {
		t.Errorf("a revision lost the feedback being typed: typing %v, %q on %q", l.typing, l.input.Value(), l.choices[l.at].label)
	}
	if f.sent["q9"] != "" {
		t.Error("a revision answered the question")
	}
}

func TestTheOperatorBlockShowsItsWorkAndXStopsIt(t *testing.T) {
	l := newLiveFailure(t, withOperator, lintFailed, lintAsks, lintWork)
	l.waitShows("Operator · investigating")
	l.press("x")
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
	l.toFailure()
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

func TestEscAnswersTheFailureLaterAndABringsItBack(t *testing.T) {
	l := newLiveFailure(t, lintFailed, lintAsks)
	l.toFailure()
	l.press("esc")
	l.waitShows("● Step lint failed")
	l.press("a")
	l.waitShows("▸ 1  Retry lint")
	back := l.final()
	if !back.a.boxed || back.a.st.Asking != "q2" || back.a.st.Focus != "failure" {
		t.Errorf("a brought back %q, boxed %v, the focus on %q", back.a.st.Asking, back.a.boxed, back.a.st.Focus)
	}
	if _, err := os.Stat(filepath.Join(l.dir, rundir.RepliesFile)); err == nil {
		t.Error("leaving the box answered the question")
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
