package tui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const liveEvents = "testdata/live/events.jsonl"

func TestAReplayedRunShowsItsStepsStatesAndCounts(t *testing.T) {
	r := replay(t, panes, liveEvents)
	steps := r.shows("steps")
	for _, want := range []string{
		"ok passed      plan",
		".. running     build",
		"?? needs input lint",
		".. running     review",
		".. running       check",
		"   waiting     ship",
	} {
		if !strings.Contains(steps, want) {
			t.Errorf("the steps show no %q:\n%s", want, steps)
		}
	}
	status := r.shows("status")
	for _, want := range []string{
		"Fix the login fixture · change",
		"looprail test",
		"run folder /w/.looprail/runs/change-ab12cd34 · checkpoint checkpoint.json",
		"[running] 3 running · 1 passed · 1 failed · 12.8k in / 3.6k out · +10 -2, 1 file edited, 4 files read · agent.claude-agent-acp 2/2, 1 waiting · the run waits for an answer",
	} {
		if !strings.Contains(status, want) {
			t.Errorf("the status shows no %q:\n%s", want, status)
		}
	}
	screen := strings.Split(r.screenText(), "\n")
	if i := slices.IndexFunc(screen, func(l string) bool { return strings.HasPrefix(l, " Steps ") }); i < 0 ||
		!strings.Contains(screen[i], " Trail ") || !strings.Contains(screen[i], " Setup ") || !strings.Contains(screen[i], "● 1 needs you") {
		t.Errorf("no tab line names the views and counts what waits:\n%s", strings.Join(screen, "\n"))
	}
	if foot := screen[len(screen)-1]; !strings.HasSuffix(strings.TrimRight(foot, " "), "? keys · ctrl+p actions") {
		t.Errorf("the footer %q does not end with how to see every key", foot)
	}
}

func TestTheStatusBarSaysHowTheRunEnded(t *testing.T) {
	b, err := os.ReadFile(liveEvents)
	if err != nil {
		t.Fatal(err)
	}
	events := filepath.Join(t.TempDir(), "events.jsonl")
	b = append(b, `{"event":"run","state":"done","resume":"looprail run --continue change-ab12cd34"}`+"\n"+`{"event":"done","exit":1,"end":"failed","changes":{"added":10,"removed":2,"files_read":4}}`+"\n"...)
	if err := os.WriteFile(events, b, 0o644); err != nil {
		t.Fatal(err)
	}
	status := replay(t, panes, events).shows("status")
	want := "[failed] The run is over: exit 1, failed. Changes: +10 -2, 1 file edited, 4 files read. To continue it, run looprail run --continue change-ab12cd34"
	if !strings.Contains(status, want) {
		t.Errorf("the status shows no %q:\n%s", want, status)
	}
}

func TestARunNoProcessRunsIsNotFollowed(t *testing.T) {
	status := replay(t, panes, liveEvents, overMsg{}).shows("status")
	if !strings.Contains(status, "[not followed]") {
		t.Errorf("the status of a run whose runner is gone:\n%s", status)
	}
}

func TestJAndKMoveTheSelectionAndEnterOpensTheStep(t *testing.T) {
	r := replay(t, panes, liveEvents, presses("esc", "j", "j", "k", "j", "o")...)
	if got := r.a.st.Opened; got != "lint" {
		t.Errorf("Enter opened %q, want lint", got)
	}
	if r.a.st.Focus != "detail" {
		t.Errorf("the focus is on %q, want the detail of the step opened", r.a.st.Focus)
	}
	back := replay(t, panes, liveEvents, presses("esc", "j", "o", "esc")...)
	if back.a.st.Opened != "" || back.a.st.Focus != "steps" {
		t.Errorf("Esc left %q open, the focus on %q", back.a.st.Opened, back.a.st.Focus)
	}
}

func TestTabCyclesTheViewsAndLeavesOutThoseWithNothingToShow(t *testing.T) {
	plainRun := writeEvents(t, `{"event":"design","looprail":"w","path":"/w/w.toml","steps":[{"step":"a","kind":"shell"}]}`, `{"event":"run","state":"running"}`)
	r := replay(t, panes, plainRun, press("tab"))
	if got := r.a.views(); !slices.Equal(got, []string{"Steps", "Trail"}) {
		t.Errorf("the views of a run with no operator nor setup are %q", got)
	}
	if r.a.view != "Trail" || !strings.Contains(r.screenText(), "Trail · the run") {
		t.Errorf("tab shows %q:\n%s", r.a.view, r.screenText())
	}
	if again := replay(t, panes, plainRun, press("tab"), press("tab")); again.a.view != "Steps" {
		t.Errorf("tab twice shows %q, want Steps", again.a.view)
	}
	if setup := replay(t, panes, liveEvents, presses("esc", "shift+tab")...); setup.a.view != "Setup" {
		t.Errorf("shift+tab on a run with limits shows %q, want Setup", setup.a.view)
	}
}

func TestStepRowsNestAStepUnderTheLooprailStepThatRunsIt(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Design{Steps: []events.DesignStep{{Step: "a"}, {Step: "b"}, {Step: "b/x"}, {Step: "c"}}})
	run.Apply(&events.Step{Step: "b[0]/y", Status: runmodel.Running})
	var got []string
	for _, r := range stepRows(run) {
		got = append(got, strings.Repeat(" ", r.depth)+r.path)
	}
	want := []string{"a", "b", " b/x", " b/y", "c"}
	if !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
}

func TestFollowShowsALiveRunAndLeavingLeavesItRunning(t *testing.T) {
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
	b, err := os.ReadFile(liveEvents)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n"))[:9] {
		if err := w.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	in, typed := io.Pipe()
	t.Cleanup(func() { typed.Close() })
	out := &syncBuffer{}
	type result struct {
		f   Followed
		err error
	}
	done := make(chan result, 1)
	go func() {
		f, err := follow(t.Context(), dir, panes, "test", func(ctx context.Context, dir string, front attach.Front) error {
			return attach.Attach(ctx, dir, front)
		}, teaIO(in, out)...)
		done <- result{f, err}
	}()
	waitfor.WaitFor(t, "the running plan step", func() bool { return out.shows("running     plan") })
	if err := w.Write([]byte(`{"event":"step","step":"plan","status":"passed","loops":1,"started_at":"2026-11-24T10:00:00Z","finished_at":"2026-11-24T10:01:05Z"}`)); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the passed plan step", func() bool { return out.shows("passed      plan") })
	if _, err := typed.Write([]byte("q")); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		if r.err != nil || !r.f.Left || r.f.Exit != nil {
			t.Errorf("follow gave %+v, %v; want a person who left a run that goes on", r.f, r.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("q did not leave the screen")
	}
	if !rundir.Running(dir) {
		t.Error("leaving the screen ended the run")
	}
}

func TestThePrinterWritesALinePerChange(t *testing.T) {
	var out bytes.Buffer
	p := newPrinter(&out, func() time.Time { return time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC) })
	run := runmodel.New()
	b, err := os.ReadFile(liveEvents)
	if err != nil {
		t.Fatal(err)
	}
	lines := append(bytes.Split(bytes.TrimSpace(b), []byte("\n")), []byte(`{"event":"done","exit":1,"end":"failed"}`))
	for _, raw := range lines {
		line, err := events.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		if c := run.Apply(line.Value); !c.Empty() {
			p.Changed(run, c)
		}
	}
	want := `10:00:00  run  starting
10:00:00  run  title: Fix the login fixture
10:00:00  run  running
10:00:00  plan  running
10:00:00  plan  passed  1m05s
10:00:00  build  running
10:00:00  lint  running
10:00:00  lint  failed  4s
10:00:00  review  running
10:00:00  review[0]/check  running
10:00:00  lint asks: lint failed. What now?
10:00:00  run over: exit 1, failed
`
	if got := out.String(); got != want {
		t.Errorf("printed:\n%s\nwant:\n%s", got, want)
	}
}

// decideColourUnder has the output package decide the screen's colour under
// env, as Run and Follow do, and puts the decision back once the test ends.
func decideColourUnder(t *testing.T, env map[string]string) {
	t.Helper()
	kept, profile := colour, lipgloss.ColorProfile()
	t.Cleanup(func() { colour = kept; lipgloss.SetColorProfile(profile) })
	for _, k := range []string{"NO_COLOR", "FORCE_COLOR"} {
		t.Setenv(k, env[k])
	}
	decideColour(io.Discard)
}

func TestMarkdownDrawsWithoutItsMarks(t *testing.T) {
	got := plain(Markdown("# Plan\n\nSome **bold** words, and more words than one line of twenty holds.", 20))
	if !strings.Contains(got, "bold") || strings.Contains(got, "**") || !strings.Contains(got, "\n") {
		t.Errorf("Markdown drew %q", got)
	}
}

// The output package decides whether the screen and its Markdown are in
// colour: FORCE_COLOR colours them off a terminal, and NO_COLOR leaves
// them plain, the Markdown with its marks.
func TestTheOutputPackageDecidesTheScreensColour(t *testing.T) {
	r := replay(t, panes, liveEvents)
	const sgr = "\x1b["
	decideColourUnder(t, map[string]string{"FORCE_COLOR": "1"})
	if screen := r.a.View(); !strings.Contains(screen, sgr) {
		t.Errorf("under FORCE_COLOR the screen holds no colour:\n%s", screen)
	}
	decideColourUnder(t, map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"})
	if screen := r.a.View(); strings.Contains(screen, sgr) {
		t.Errorf("under NO_COLOR the screen holds an escape:\n%q", screen)
	}
	got := Markdown("Some **bold** words.", 40)
	if strings.Contains(got, "\x1b") || !strings.Contains(got, "Some **bold** words.") {
		t.Errorf("Markdown drew %q", got)
	}
	failed, done := content.TurnLine{Kind: "tool", Text: "failed: go test"}, content.TurnLine{Kind: "tool", Text: "done: go vet"}
	if f, d := turnMark(failed, true), turnMark(done, true); f != ui.Fail.Plain || d != ui.Pass.Plain {
		t.Errorf("under NO_COLOR a turn's marks are %q and %q, want the plain forms", f, d)
	}
}

func TestAPaneRegisteredFromItsOwnFileIsDrawn(t *testing.T) {
	reg := NewRegistry(PaneNames...)
	for _, d := range panes.Defs() {
		if !slices.ContainsFunc(probes.Defs(), func(p PaneDef) bool { return p.Name == d.Name }) {
			reg.Register(d)
		}
	}
	for _, d := range probes.Defs() {
		reg.Register(d)
	}
	closed := replay(t, reg, liveEvents)
	if strings.Contains(closed.screenText(), "probe of") {
		t.Errorf("the probe is drawn before it opens for a step:\n%s", closed.screenText())
	}
	r := replay(t, reg, liveEvents, presses("esc", "j", "o")...)
	screen := r.screenText()
	if !strings.Contains(screen, "probe of build") || !strings.Contains(screen, "plan") {
		t.Errorf("the screen does not draw the probe beside the steps:\n%s", screen)
	}
	if !strings.Contains(screen, " Probe ") {
		t.Errorf("the tab line does not name the probe's view:\n%s", screen)
	}
	view := replay(t, reg, liveEvents, presses("esc", "shift+tab")...)
	if view.a.view != "Probe" || !strings.Contains(view.screenText(), "the probe's own view") {
		t.Errorf("shift+tab shows %q:\n%s", view.a.view, view.screenText())
	}
}

func TestRegisteringAnUnnamedOrTwicePanics(t *testing.T) {
	for name, register := range map[string]func(*Registry){
		"an unnamed pane": func(r *Registry) { r.Register(PaneDef{Name: "graph", New: func() Pane { return statusPane{} }}) },
		"twice": func(r *Registry) {
			r.Register(PaneDef{Name: "status", New: func() Pane { return statusPane{} }})
			r.Register(PaneDef{Name: "status", New: func() Pane { return statusPane{} }})
		},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("registering %s did not panic", name)
				}
			}()
			register(NewRegistry(PaneNames...))
		}()
	}
}

func TestATailFollowsAnOutputLogIntoItsViewport(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "output.log"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tail, cmd := TailOutput(t.Context(), content.Open(dir), "output.log", 2)
	t.Cleanup(tail.Stop)
	for !slices.Equal(tail.Lines(), []string{"one", "two"}) {
		cmd = tail.Update(cmd())
	}
	f, err := os.OpenFile(filepath.Join(dir, "output.log"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("three\n"); err != nil {
		t.Fatal(err)
	}
	for !slices.Equal(tail.Lines(), []string{"two", "three"}) {
		cmd = tail.Update(cmd())
	}
	if got := strings.TrimRight(tail.View(10, 1), " "); got != "three" {
		t.Errorf("a viewport one line high shows %q, want the last line", got)
	}
}

func TestATailOfALogThatIsGoneSaysSo(t *testing.T) {
	tail, cmd := TailOutput(t.Context(), content.Open(t.TempDir()), "logs/1/a~1/output.log", 10)
	if cmd != nil || !errors.Is(tail.Err, content.ErrGone) || !strings.Contains(tail.View(80, 2), "no longer kept") {
		t.Errorf("a tail of nothing: %v, %q", tail.Err, tail.View(80, 2))
	}
}

// "update available" makes the version long; a narrow screen drops it and
// keeps the title and the looprail's name whole.
func TestANarrowHeaderKeepsItsLeftSide(t *testing.T) {
	st := &State{Run: runmodel.New(), Version: "2026.12.2+e67c989 · update available"}
	st.Run.Title = "Fix the flaky test"
	st.Run.Design = &events.Design{Looprail: "code"}
	const left = "Fix the flaky test · code"
	if got := escapes.ReplaceAllString(header(st, 120), ""); !strings.HasPrefix(got, left) || !strings.HasSuffix(got, "update available") {
		t.Errorf("a wide header: %q", got)
	}
	for _, width := range []int{10, 40, 60} {
		if got := escapes.ReplaceAllString(header(st, width), ""); got != left {
			t.Errorf("at width %d the header is %q, want %q", width, got, left)
		}
	}
}

// The header's clock says a run's time as the step table does.
func TestTheRunClockSaysTimeAsTheStepTable(t *testing.T) {
	start := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	end := start.Add(3*time.Minute + 5*time.Second)
	run := &runmodel.Run{Steps: []*runmodel.Step{{Name: "plan", Started: &start, Finished: &end}}}
	if got := runClock(run, end); got != "3m05s" {
		t.Errorf("runClock = %q, want 3m05s", got)
	}
}
