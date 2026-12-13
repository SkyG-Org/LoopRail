package tui

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const opFolder = "testdata/operator"

// opScreen is the program attached to a copy of the recorded run folder
// at opFolder, which the test holds as its runner does: it can append
// events and read the replies the screen appended.
type opScreen struct {
	t      *testing.T
	dir    string
	tm     *teatest.TestModel
	events *rundir.EventsWriter
	// screen is all the program drew so far.
	screen bytes.Buffer
}

// opLive copies opFolder into a run folder the test holds, writes its
// events there, attaches the program to it on a 120 by 40 terminal and
// shows the Operator view.
func opLive(t *testing.T) *opScreen {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(opFolder)); err != nil {
		t.Fatal(err)
	}
	recorded, err := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, rundir.EventsFile)); err != nil {
		t.Fatal(err)
	}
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
	s := &opScreen{t: t, dir: dir, events: w}
	for line := range bytes.SplitSeq(bytes.TrimSpace(recorded), []byte("\n")) {
		s.event(string(line))
	}
	s.tm = teatest.NewTestModel(t, testApp(panes), teatest.WithInitialTermSize(120, 40))
	done := make(chan struct{})
	ctx := t.Context()
	go func() {
		defer close(done)
		attach.Attach(ctx, dir, attach.Adapt(viewer{send: s.tm.Send}))
	}()
	t.Cleanup(func() { <-done })
	// The Operator view is on the tab line once the run says it has an
	// operator: tab goes from the steps, past the trail, to it.
	s.waitScreen("the Operator view", " Operator ")
	s.keys("tab", "tab")
	s.waitScreen("the current turn", "checking on build")
	return s
}

// event appends an event line to the run's events.
func (s *opScreen) event(line string) {
	s.t.Helper()
	if err := s.events.Write([]byte(line)); err != nil {
		s.t.Fatal(err)
	}
}

// keys sends each key named, as press names them.
func (s *opScreen) keys(names ...string) {
	for _, n := range names {
		s.tm.Send(press(n))
	}
}

// typeText sends text a key at a time, as a person types it.
func (s *opScreen) typeText(text string) {
	for _, r := range text {
		s.tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// waitScreen waits until the screen drew each of want.
func (s *opScreen) waitScreen(what string, want ...string) {
	s.t.Helper()
	waitfor.WaitFor(s.t, what, func() bool {
		s.screen.ReadFrom(s.tm.Output())
		got := plain(s.screen.String())
		for _, w := range want {
			if !strings.Contains(got, w) {
				return false
			}
		}
		return true
	})
}

// replies waits until the screen appended n replies, and gives them.
func (s *opScreen) replies(n int) []map[string]any {
	s.t.Helper()
	var got []map[string]any
	waitfor.WaitFor(s.t, "the replies", func() bool {
		b, _ := os.ReadFile(filepath.Join(s.dir, rundir.RepliesFile))
		got = nil
		for line := range bytes.SplitSeq(bytes.TrimSpace(b), []byte("\n")) {
			var r map[string]any
			if json.Unmarshal(line, &r) == nil {
				got = append(got, r)
			}
		}
		return len(got) >= n
	})
	if len(got) != n {
		s.t.Fatalf("the screen appended %d replies, want %d: %v", len(got), n, got)
	}
	return got
}

// leave leaves with Ctrl-C and gives the program as it ended.
func (s *opScreen) leave() replayed {
	s.t.Helper()
	s.tm.Send(ctrlC)
	return replayed{a: s.tm.FinalModel(s.t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
}

// opPaneOf is the operator pane of the program.
func opPaneOf(t *testing.T, r replayed) *opPane {
	t.Helper()
	for _, s := range r.a.slots {
		if p, ok := s.pane.(*opPane); ok {
			return p
		}
	}
	t.Fatal("the program has no operator pane")
	return nil
}

// flat is s with its lines and spaces folded into single spaces.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestTheOperatorPaneListsTheCurrentTurnAndTheQueue(t *testing.T) {
	s := opLive(t)
	s.waitScreen("the queue", "investigating lint · queued", "writing a note on the run · queued")
	r := s.leave()
	shows := r.shows("operator")
	for _, want := range []string{
		"operator watches the run",
		"The run goes as planned.",
		"Now",
		"checking on build",
		"thinks: The build has run for two minutes.",
		"tool: run_status",
		"says: It still compiles; it is not stuck.",
		"Queued",
		"investigating lint · queued",
		"writing a note on the run · queued",
		"Past questions",
		"▸ Why does the login test need a fixture? · answered",
		"History",
		"▸ note on plan · done",
		"Notes",
		"▸ plan: The plan splits the change in two parts; the fixture",
	} {
		if !strings.Contains(shows, want) {
			t.Errorf("the operator pane shows no %q:\n%s", want, shows)
		}
	}
	op := r.a.st.Run.Operator
	want := append(slices.Clone(op.Running), op.Queue...)
	want = append(want, op.Turns...)
	ids := func(turns []events.Turn) []string {
		var out []string
		for _, t := range turns {
			out = append(out, t.ID)
		}
		slices.Sort(out)
		return out
	}
	if got := opPaneOf(t, r).Turns(&r.a.st); !slices.Equal(ids(got), ids(want)) || len(got) != 5 {
		t.Errorf("the pane lists the turns %v, the model holds %v", ids(got), ids(want))
	}
}

func TestNowFollowsTheCurrentTurnsLines(t *testing.T) {
	s := opLive(t)
	f, err := os.OpenFile(filepath.Join(s.dir, "operator/turns/3/lines.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"n":3,"kind":"message","text":"Done: the build is not stuck."}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	s.waitScreen("the new line of the turn", "says: Done: the build is not stuck.")
	s.leave()
}

// Every turn the operator runs at once has a row of its own, with its own
// lines and a batched note's steps, and x stops the one selected.
func TestNowShowsEveryRunningTurnAndStopsTheSelectedOne(t *testing.T) {
	s := opLive(t)
	turn := filepath.Join(s.dir, "operator/turns/4")
	if err := os.MkdirAll(turn, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(turn, "lines.jsonl"), []byte(`{"n":0,"kind":"thought","text":"Reading the plan and the code logs."}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.event(`{"event":"operator_work","current":{"id":"t3","kind":"stuck_check","step":"build","queued":"2026-11-24T10:03:00Z","started":"2026-11-24T10:03:01Z","dir":"operator/turns/3"},` +
		`"running":[{"id":"t3","kind":"stuck_check","step":"build","queued":"2026-11-24T10:03:00Z","started":"2026-11-24T10:03:01Z","dir":"operator/turns/3"},` +
		`{"id":"t6","kind":"note","step":"plan","steps":["plan","code"],"queued":"2026-11-24T10:03:30Z","started":"2026-11-24T10:03:31Z","dir":"operator/turns/4"}],` +
		`"queue":[{"id":"t4","kind":"investigation","step":"lint","queued":"2026-11-24T10:03:10Z"}]}`)
	s.waitScreen("both running turns", "checking on build", "writing a note on plan, code", "thinks: Reading the plan and the code logs.", "thinks: The build has run for two minutes.")
	s.keys("j", "x")
	r := s.replies(1)[0]
	if r["operator"] != "stop" || r["turn"] != "t6" {
		t.Fatalf("x appended %v, want a stop of t6", r)
	}
	s.waitScreen("the note stopping", "writing a note on plan, code", "stopping")
	s.leave()
}

// askBox opens the ask box through the action list, as the action has no
// key of its own.
func (s *opScreen) askBox() {
	s.keys("ctrl+p")
	s.typeText("ask the")
	s.keys("enter")
}

func TestAskingTheOperatorAppendsOneReplyAndShowsTheAnswer(t *testing.T) {
	s := opLive(t)
	s.askBox()
	s.waitScreen("the text box", "Ask the operator about the run (enter sends, esc goes back):")
	// A q typed into the box is part of the question, not a way out.
	question := "is the fixture required? quick"
	s.typeText(question)
	s.keys("enter")
	replies := s.replies(1)
	r := replies[0]
	id, _ := r["id"].(string)
	from, _ := r["from"].(map[string]any)
	if r["operator"] != "ask" || r["question"] != question || id == "" || from["mode"] != Mode {
		t.Fatalf("the screen appended %v", r)
	}
	s.waitScreen("the question waiting", "you asked: "+question, "waits for the operator")

	turn := filepath.Join(s.dir, "operator/turns/4")
	if err := os.MkdirAll(turn, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(turn, "turn.json"), []byte(`{"n":4,"kind":"answer","queued":"2026-11-24T10:04:00Z","outcome":"done","result":"**Yes**: the login test reads it."}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.event(`{"event":"operator_turn","turn":{"id":"t6","kind":"answer","ask":"` + question + `","queued":"2026-11-24T10:04:00Z","started":"2026-11-24T10:04:01Z","ended":"2026-11-24T10:04:30Z","outcome":"done","dir":"operator/turns/4","reply":"` + id + `"}}`)
	s.waitScreen("the answer", "Yes", ": the login test reads it.")
	shows := s.leave().shows("operator")
	if strings.Contains(shows, "waits for the operator") {
		t.Errorf("the answered question still waits:\n%s", shows)
	}
	if !strings.Contains(shows, "▸ "+question+" · answered") {
		t.Errorf("the past questions do not hold the answered one:\n%s", shows)
	}
	s.replies(1)
}

func TestEnterOnTheAskRowOpensTheBox(t *testing.T) {
	s := opLive(t)
	s.keys("j", "j", "j", "enter")
	s.waitScreen("the text box", "Ask the operator about the run (enter sends, esc goes back):")
	s.leave()
}

func TestEscClosesTheBoxAndSendsNothing(t *testing.T) {
	s := opLive(t)
	s.askBox()
	s.typeText("never mind")
	s.keys("esc")
	s.waitScreen("the box closed", "▸ Ask the operator about the run…")
	s.leave()
	if _, err := os.Stat(filepath.Join(s.dir, rundir.RepliesFile)); err == nil {
		b, _ := os.ReadFile(filepath.Join(s.dir, rundir.RepliesFile))
		if len(bytes.TrimSpace(b)) > 0 {
			t.Errorf("Esc appended %s", b)
		}
	}
}

func TestXAppendsAStopForTheSelectedTurn(t *testing.T) {
	s := opLive(t)
	s.keys("j", "x")
	r := s.replies(1)[0]
	if r["operator"] != "stop" || r["turn"] != "t4" || r["id"] == "" {
		t.Fatalf("x appended %v, want a stop of t4", r)
	}
	s.waitScreen("the turn stopping", "investigating lint · queued", "stopping")
	s.leave()
}

func TestEnterOnANoteShowsTheWholeNote(t *testing.T) {
	s := opLive(t)
	s.keys("j", "j", "j", "j", "j", "j", "enter")
	s.waitScreen("the whole note", "Issues seen:", "- The plan names no test for the second part.")
	shows := flat(s.leave().shows("operator"))
	if !strings.Contains(shows, "▾ plan:") || !strings.Contains(shows, "the second runs the login test against it.") {
		t.Errorf("Enter on the note shows:\n%s", shows)
	}
}

func TestEnterOnAPastQuestionShowsItsAnswerAndTranscript(t *testing.T) {
	decideColourUnder(t, map[string]string{"NO_COLOR": "1"})
	s := opLive(t)
	s.keys("j", "j", "j", "j", "enter")
	s.waitScreen("the answer and transcript", "How the operator got there:", "fs_read login_test.go")
	shows := flat(s.leave().shows("operator"))
	if !strings.Contains(shows, "The login test reads **testdata/login.json**, which only the fixture holds.") {
		t.Errorf("the opened question shows:\n%s", shows)
	}
}

func TestSelfReflectIsOfferedOnceTheRunEnded(t *testing.T) {
	s := opLive(t)
	s.event(`{"event":"operator_work"}`)
	s.event(`{"event":"run","state":"done","dir":"/w/.looprail/runs/change-op12","logs":"logs","operator":true}`)
	s.event(`{"event":"done","exit":0,"end":"passed"}`)
	s.waitScreen("Self-reflect", "Self-reflect", "Have the operator look back at the run")
	s.keys("r")
	r := s.replies(1)[0]
	if r["operator"] != "reflect" || r["id"] == "" {
		t.Fatalf("r appended %v", r)
	}
	s.waitScreen("the reflection waiting", "waits for the operator")
	s.leave()
}

func TestTheOperatorViewOfALooprailWithNoneIsLeftOffTheTabLine(t *testing.T) {
	r := replay(t, panes, liveEvents)
	if r.shows("operator") != "" || slices.Contains(r.a.views(), "Operator") {
		t.Errorf("a run with no operator has the views %q:\n%s", r.a.views(), r.screenText())
	}
}

func TestAReplyToARunNoRunnerHoldsIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), []byte(`{"event":"run","state":"starting"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := appendReply(dir, []byte(`{"operator":"reflect"}`)); err == nil {
		t.Error("a reply to a run no runner holds was appended")
	}
}

// statusRun is a run whose operator posted two status updates, the latest
// with worries and an estimate 12 to 20 minutes from now.
func statusRun(now time.Time) *runmodel.Run {
	run := runmodel.New()
	run.Apply(&events.Operator{Event: "operator", Kind: "status", Headline: "Coding the parser."})
	run.Apply(&events.Operator{Event: "operator", Kind: "status", Headline: "Review is next.",
		Detail: "The build passed and the reviewer starts.", Worries: []string{"The fixture is flaky."},
		ETA:        &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute), Basis: "two reviews took 15 min"},
		Confidence: "medium"})
	return run
}

func TestTheOperatorViewShowsTheLatestStatusUpdateAndTheEarlierOnes(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	st := &State{Run: statusRun(now), Now: now}
	got := escapes.ReplaceAllString(newOpPane().View(st, 120, 0), "")
	for _, want := range []string{
		"operator Review is next.",
		"The build passed and the reviewer starts.",
		"Worries:",
		"- The fixture is flaky.",
		"Estimate: about 12 to 20 min more (medium confidence)",
		"two reviews took 15 min",
		"Earlier updates:",
		"  Coding the parser. · unknown",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the Operator view shows no %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "Review is next.") > strings.Index(got, "Coding the parser.") {
		t.Errorf("the earlier update is above the latest:\n%s", got)
	}
}

// The operator's headline, detail, worries and basis reach the screen
// cleaned, as the status line cleans them: no control character and no
// escape of theirs is drawn, in the Operator view or in the status pane.
func TestOperatorTextIsDrawnCleaned(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	run := runmodel.New()
	run.Apply(&events.Operator{Event: "operator", Kind: "status", Headline: "Review\x1b]0;owned\x07 is\r next.",
		Detail: "Built.\x1b[2J\nTwo lines.", Worries: []string{"flaky\x1b[1A"},
		ETA:        &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute), Basis: "two\u009b2J reviews"},
		Confidence: "medium"})
	sgr := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	st := &State{Run: run, Now: now}
	for name, view := range map[string]string{
		"the Operator view": newOpPane().View(st, 120, 0),
		"the status pane":   statusPane{}.View(st, 120, 0),
	} {
		got := sgr.ReplaceAllString(view, "")
		if i := strings.IndexFunc(got, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }); i >= 0 {
			t.Errorf("%s draws the control character %q:\n%q", name, got[i:i+1], got)
		}
		if !strings.Contains(got, "Review]0;owned is next.") {
			t.Errorf("%s shows no cleaned headline:\n%s", name, got)
		}
	}
	got := sgr.ReplaceAllString(newOpPane().View(st, 120, 0), "")
	for _, want := range []string{"Built.[2J\n", "Two lines.", "- flaky[1A", "two2J reviews"} {
		if !strings.Contains(got, want) {
			t.Errorf("the Operator view shows no %q:\n%s", want, got)
		}
	}
}

// The operator's note on the run, its note on a step, the whole note with
// its issues, and its error reach the Operator view cleaned too.
func TestOperatorNotesAndErrorAreDrawnCleaned(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Operator{Event: "operator", Kind: "note", Text: "goes\x1b[2J well"})
	run.Apply(&events.Operator{Event: "operator", Kind: "note", Step: "code", Text: "code\x1b[1A passed"})
	run.Apply(&events.Operator{Event: "operator", Kind: "failed", Text: "the harness\x1b]0;owned\x07 died"})
	st := &State{Run: run, Now: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	p := newOpPane().(*opPane)
	p.unfolded["n:code"] = true
	p.read["n:code"] = &opened{note: &content.Note{Step: "code", Text: "all\x1b[H of it", Issues: []string{"one\u009b2J issue"}}}
	got := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(p.View(st, 120, 0), "")
	if i := strings.IndexFunc(got, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }); i >= 0 {
		t.Errorf("the Operator view draws the control character %q:\n%q", got[i:i+1], got)
	}
	for _, want := range []string{"failed: the harness]0;owned died", "goes[2J well", "code: code[1A passed", "all[H of it", "- one2J issue"} {
		if !strings.Contains(got, want) {
			t.Errorf("the Operator view shows no %q:\n%s", want, got)
		}
	}
}

func TestTheOperatorViewOfAnExpiredEstimateSaysUnknownWithoutItsBasis(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	st := &State{Run: statusRun(now), Now: now.Add(21 * time.Minute)}
	got := escapes.ReplaceAllString(newOpPane().View(st, 120, 0), "")
	if !strings.Contains(got, "Estimate: unknown\n") || strings.Contains(got, "two reviews took 15 min") {
		t.Errorf("the Operator view of an expired estimate:\n%s", got)
	}
}

func TestAStatusUpdateWithNoEstimateOrWorriesSaysUnknown(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Operator{Event: "operator", Kind: "status", Headline: "Coding.", Confidence: "low"})
	got := escapes.ReplaceAllString(newOpPane().View(&State{Run: run, Now: time.Now()}, 120, 0), "")
	if !strings.Contains(got, "Estimate: unknown\n") || strings.Contains(got, "Worries") || strings.Contains(got, "Earlier updates") {
		t.Errorf("the Operator view of an update with no estimate or worries:\n%s", got)
	}
}

func TestTheStatusPaneShowsTheLatestHeadlineAndEstimate(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	got := escapes.ReplaceAllString(statusPane{}.View(&State{Run: statusRun(now), Now: now}, 120, 0), "")
	if want := "operator Review is next. · about 12 to 20 min more (medium confidence)"; !strings.HasSuffix(got, "\n"+want) {
		t.Errorf("the status pane does not end with %q:\n%s", want, got)
	}
	// A run that ended has no estimate, though the update's end lies ahead.
	ended := statusRun(now)
	ended.Apply(&events.Done{Event: "done", Exit: 1})
	got = escapes.ReplaceAllString(statusPane{}.View(&State{Run: ended, Now: now}, 120, 0), "")
	if want := "operator Review is next. · finished"; !strings.HasSuffix(got, "\n"+want) {
		t.Errorf("the status pane of a run that ended does not end with %q:\n%s", want, got)
	}
	run := runmodel.New()
	run.Apply(&events.Operator{Event: "operator", Kind: "note", Text: "All good."})
	if got := escapes.ReplaceAllString(statusPane{}.View(&State{Run: run, Now: now}, 120, 0), ""); strings.Contains(got, "operator") {
		t.Errorf("the status pane of a run with no update shows one:\n%s", got)
	}
}

func TestAStatusTurnIsNamedInWords(t *testing.T) {
	turn := events.Turn{Kind: "status"}
	if got := opPurpose(turn); got != "writing a status update" {
		t.Errorf("a running status turn is %q", got)
	}
	if got := opTitle(turn); got != "status update" {
		t.Errorf("a finished status turn is %q", got)
	}
}

func TestThePrinterWritesALinePerStatusUpdate(t *testing.T) {
	var out bytes.Buffer
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	p := newPrinter(&out, func() time.Time { return now })
	run := runmodel.New()
	for _, ev := range []*events.Operator{
		{Event: "operator", Kind: "status", Headline: "Coding."},
		{Event: "operator", Kind: "note", Text: "All good."},
		{Event: "operator", Kind: "status", Headline: "Review is next.", Confidence: "medium",
			ETA: &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute)}},
	} {
		p.Changed(run, run.Apply(ev))
	}
	want := "10:00:00  operator: Coding. · unknown\n10:00:00  operator: Review is next. · about 12 to 20 min more (medium confidence)\n"
	if got := out.String(); got != want {
		t.Errorf("printed:\n%s\nwant:\n%s", got, want)
	}
}
