package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// itemsEvents are the event lines of a run whose test step runs over 20
// items: 3 and 12 failed, 7 runs and the others passed; and whose check
// gate rejected the first run of code and sent it back.
func itemsEvents(t *testing.T) string {
	t.Helper()
	at := func(s int) string { return fmt.Sprintf(`"2026-11-24T10:00:%02dZ"`, s) }
	lines := []string{
		`{"event":"design","looprail":"change","path":"/w/change.toml","steps":[{"step":"code","kind":"agent"},{"step":"check","kind":"agent-gate","needs":["code"],"on_fail":"code"},{"step":"test","kind":"shell","needs":["check"],"for_each":"{{ inputs.parts }}"}]}`,
		`{"event":"run","state":"running","title":"Twenty parts"}`,
		`{"event":"step","step":"code","status":"running","loops":1,"started_at":` + at(0) + `}`,
		`{"event":"step","step":"code","status":"passed","loops":1,"started_at":` + at(0) + `,"finished_at":` + at(1) + `}`,
		`{"event":"step","step":"check","status":"running","loops":1,"started_at":` + at(1) + `}`,
		`{"event":"step","step":"check","status":"failed","loops":1,"accepted":false,"outcome":"rejected","error":"tests fail","started_at":` + at(1) + `,"finished_at":` + at(2) + `}`,
		`{"event":"step","step":"code","status":"pending","loops":1}`,
		`{"event":"step","step":"check","status":"pending","loops":1}`,
		`{"event":"step","step":"code","status":"running","loops":2,"started_at":` + at(3) + `}`,
		`{"event":"step","step":"code","status":"passed","loops":2,"started_at":` + at(3) + `,"finished_at":` + at(4) + `}`,
		`{"event":"step","step":"check","status":"running","loops":2,"started_at":` + at(4) + `}`,
		`{"event":"step","step":"check","status":"passed","loops":2,"accepted":true,"started_at":` + at(4) + `,"finished_at":` + at(5) + `}`,
		`{"event":"step","step":"test","status":"running","loops":1,"started_at":` + at(6) + `}`,
	}
	for i := range 20 {
		label := fmt.Sprintf(`"\"part-%02d\""`, i)
		status, end := "passed", `,"finished_at":`+at(9)
		switch i {
		case 3, 12:
			status, end = "failed", `,"finished_at":`+at(8)+`,"error":"exit status 1"`
		case 7:
			status, end = "running", ""
		}
		lines = append(lines,
			`{"event":"step","step":"test","item":`+fmt.Sprint(i)+`,"status":"running","loops":1,"label":`+label+`,"started_at":`+at(6)+`}`,
			`{"event":"step","step":"test","item":`+fmt.Sprint(i)+`,"status":"`+status+`","loops":1,"started_at":`+at(6)+end+`}`)
	}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// stepsShown are the lines of the steps pane, each without the spaces
// at its end.
func stepsShown(r replayed) []string {
	var out []string
	for l := range strings.SplitSeq(r.shows("steps"), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

func TestALongForEachStepShowsItsFailedAndRunningItemsFirstAndFoldsThePassed(t *testing.T) {
	r := replay(t, panes, itemsEvents(t))
	lines := stepsShown(r)
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "running     test") })
	if at < 0 || at+4 >= len(lines) {
		t.Fatalf("no rows under the test step:\n%s", strings.Join(lines, "\n"))
	}
	want := []string{
		"!! failed        part-03",
		"!! failed        part-12",
		".. running       part-07",
		"                 + 17 passed",
	}
	for n, w := range want {
		if got := lines[at+1+n]; !strings.HasPrefix(got, w) {
			t.Errorf("row %d under test is %q, want %q", n+1, got, w)
		}
	}
	if len(lines) > at+5 {
		t.Errorf("rows after the fold:\n%s", strings.Join(lines[at+5:], "\n"))
	}
	if !strings.Contains(lines[at+1], "› exit status 1") {
		t.Errorf("the failed item shows no error: %q", lines[at+1])
	}
}

func TestEnterOnAFoldShowsTheItemsItFolds(t *testing.T) {
	keys := slices.Repeat([]tea.Msg{press("j")}, 6)
	r := replay(t, panes, itemsEvents(t), append(keys, press("enter"))...)
	shown := r.shows("steps")
	if !strings.Contains(shown, "- 17 passed") || strings.Count(shown, "ok passed        part-") != 17 {
		t.Errorf("the opened fold shows:\n%s", shown)
	}
	if r.a.st.Opened != "" {
		t.Errorf("Enter on a fold opened %q", r.a.st.Opened)
	}
}

func TestAGateThatSentBackShowsTheNote(t *testing.T) {
	lines := stepsShown(replay(t, panes, itemsEvents(t)))
	i := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "passed      check") })
	if i < 0 {
		t.Fatalf("no check row:\n%s", strings.Join(lines, "\n"))
	}
	if want := "on fail → code  sent back ×1: run 1 rejected"; !strings.Contains(lines[i], want) {
		t.Errorf("the check row %q has no %q", lines[i], want)
	}
	code := lines[slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "passed      code") })]
	if strings.Contains(code, "on fail") || !strings.Contains(code, "run 2") {
		t.Errorf("the code row is %q", code)
	}
}

func TestSlashNarrowsTheRowsAndEscClearsThem(t *testing.T) {
	typed := []tea.Msg{press("/"), press("1"), press("2")}
	r := replay(t, panes, itemsEvents(t), typed...)
	lines := stepsShown(r)
	want := []string{"/12▏  esc clears", ".. running     test", "!! failed        part-12"}
	if len(lines) != len(want) || slices.ContainsFunc(lines, func(l string) bool { return !strings.HasPrefix(l, want[slices.Index(lines, l)]) }) {
		t.Errorf("filtering by 12 shows:\n%s", strings.Join(lines, "\n"))
	}
	r = replay(t, panes, itemsEvents(t), append(typed, press("enter"), tea.KeyMsg{Type: tea.KeyEsc})...)
	if shown := r.shows("steps"); strings.Contains(shown, "esc clears") || !strings.Contains(shown, "code") || !strings.Contains(shown, "+ 17 passed") {
		t.Errorf("Esc left the rows:\n%s", shown)
	}
	none := replay(t, panes, itemsEvents(t), press("/"), press("z"), press("z"))
	if shown := none.shows("steps"); !strings.Contains(shown, "No step or item matches.") {
		t.Errorf("a filter nothing matches shows:\n%s", shown)
	}
}

func TestTheItemRowsHoldTheModelsLabelsAndStates(t *testing.T) {
	run := runmodel.New()
	b, err := os.ReadFile(itemsEvents(t))
	if err != nil {
		t.Fatal(err)
	}
	for raw := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		line, err := events.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		run.Apply(line.Value)
	}
	s := run.Step("test")
	rows := itemRows(run, s, false)
	if len(rows) != len(s.Items) {
		t.Fatalf("%d rows for %d items", len(rows), len(s.Items))
	}
	for n, it := range s.Items {
		if rows[n].Index != it.Index || rows[n].Label != run.ItemLabel(s, it.Index) || rows[n].Status != it.Status {
			t.Errorf("row %d is %+v, the model's item %d is %q %s", n, rows[n], it.Index, run.ItemLabel(s, it.Index), it.Status)
		}
	}
}

// selections is a pane that keeps each SelectedMsg it is handed.
type selections struct{ got []SelectedMsg }

func (p *selections) Update(msg tea.Msg, _ *State) tea.Cmd {
	if m, ok := msg.(SelectedMsg); ok {
		p.got = append(p.got, m)
	}
	return nil
}

func (p *selections) View(*State, int, int) string { return "" }

func TestSelectingARowTellsTheOtherPanes(t *testing.T) {
	reg := NewRegistry(PaneNames...)
	// A stand-in takes the detail pane's place, to keep what it is handed.
	for _, d := range panes.Defs() {
		if d.Name != "detail" {
			reg.Register(d)
		}
	}
	reg.Register(PaneDef{Name: "detail", Place: PlaceDetail, New: func() Pane { return &selections{} }})
	// The program runs each command in a goroutine of its own; here each
	// runs in turn, its message handed back before the next, so none is
	// lost to the end of the program.
	a := testApp(reg)
	var do func(tea.Cmd)
	do = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				do(c)
			}
		default:
			_, next := a.Update(msg)
			do(next)
		}
	}
	run := runmodel.New()
	b, err := os.ReadFile(itemsEvents(t))
	if err != nil {
		t.Fatal(err)
	}
	for raw := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		line, err := events.Decode([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		c := run.Apply(line.Value)
		_, cmd := a.Update(changedMsg{run: run.Clone(), change: c})
		do(cmd)
	}
	for range 3 {
		_, cmd := a.Update(press("j"))
		do(cmd)
	}
	var got []string
	for _, s := range a.slots {
		if p, ok := s.pane.(*selections); ok {
			slices.SortFunc(p.got, func(x, y SelectedMsg) int { return x.Seq - y.Seq })
			for _, m := range p.got {
				item := ""
				if m.Item != nil {
					item = fmt.Sprintf(" item %d", *m.Item)
				}
				got = append(got, m.Step+item)
			}
		}
	}
	if want := []string{"code", "check", "test", "test item 3"}; !slices.Equal(got, want) {
		t.Errorf("the other panes were told %q, want %q", got, want)
	}
}

func TestTheLastLineFollowsOnlyTheRunningRowsOnScreen(t *testing.T) {
	dir := t.TempDir()
	log, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "d"} {
		w := log.Step(name, 1, nil, nil)
		w.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "make " + name + "\nmore"})
		w.Close()
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	run := runmodel.New()
	run.Apply(&events.Design{Steps: []events.DesignStep{{Step: "a"}, {Step: "b"}, {Step: "c"}, {Step: "d"}}})
	run.Apply(&events.Step{Step: "a", Status: runmodel.Running, Log: "logs/0001/a~1"})
	run.Apply(&events.Step{Step: "d", Status: runmodel.Running, Log: "logs/0001/d~1"})
	st := &State{Run: run, Reader: content.Open(dir)}
	p := panes.Defs()[slices.IndexFunc(panes.Defs(), func(d PaneDef) bool { return d.Name == "steps" })].New().(*stepsPane)
	p.Update(nil, st)
	p.View(st, 120, 2)
	p.Update(nil, st)
	if got := slices.Sorted(func(yield func(string) bool) {
		for k := range p.follows {
			if !yield(k) {
				return
			}
		}
	}); !slices.Equal(got, []string{"logs/0001/a~1"}) {
		t.Errorf("following %q, want only the running row on screen", got)
	}
	if shown := plain(p.View(st, 120, 2)); !strings.Contains(shown, "a  › make a") {
		t.Errorf("the row shows no last line:\n%s", shown)
	}
	for _, f := range p.follows {
		f.stop()
	}
}

// A looprail step that ran more than once says which loop it is on, and a
// retry a person asked for says so over it.
func TestALooprailStepThatLoopedSaysItsLoopAndARetryWinsOverIt(t *testing.T) {
	rounds := []runmodel.Round{{N: 1, Status: runmodel.Passed}, {N: 2, Status: runmodel.Passed}, {N: 3, Status: runmodel.Running}}
	for _, c := range []struct {
		step      runmodel.Step
		want, not string
	}{
		{runmodel.Step{Name: "w", Loops: 3, Rounds: rounds}, "loop 3", "run 3"},
		{runmodel.Step{Name: "w", Loops: 3, Rounds: rounds, Retry: 1}, "retry 1", "loop 3"},
		{runmodel.Step{Name: "w", Loops: 1, Rounds: rounds[:1]}, "", "loop 1"},
	} {
		got := stepNotes([]*runmodel.Step{&c.step}, &State{})
		if c.want != "" && !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("a step with %d rounds and retry %d notes %q", len(c.step.Rounds), c.step.Retry, got)
		}
	}
}

// A wait step waiting on its condition shows what it waits for, apart
// from the steps at work, and a run that only waits shows as waiting.
func TestAWaitStepShowsWhatItWaitsFor(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Design{Event: "design", Looprail: "w", Steps: []events.DesignStep{{Step: "ready", Kind: "wait"}}})
	run.Apply(&events.Run{Event: "run", State: events.RunRunning})
	run.Apply(&events.Step{Event: "step", Step: "ready", Status: runmodel.Running, Loops: 1})
	run.Apply(&events.Question{Event: "question", ID: "q1", Step: "ready", WaitingOn: events.WaitingOnWait, Description: "the build is out", Until: "file"})
	st := &State{Run: run}
	if line := stepLine(st, stepRow{kind: stepKind, path: "ready"}); !strings.Contains(line, "~~ waits") || !strings.Contains(line, "waiting for: the build is out") {
		t.Errorf("the step line is %q", line)
	}
	if state, pill, text := runBar(st); state != runmodel.Waiting || pill != runmodel.Waiting || !strings.HasPrefix(text, "1 waiting") || strings.Contains(text, "answer") {
		t.Errorf("the bar is [%s] %s: %q", state, pill, text)
	}
}

// A wait on until.api shows, beside the steps, how long it waited and the
// time left in its row, its last status and unanswered requests in the
// detail, with its settings as the file writes them, apart from the
// requests in the box, and once it times out says so.
func TestAWaitingAPIStepShowsItsLastStatusAndUnansweredRequests(t *testing.T) {
	d := drive(t, 160,
		`{"event":"design","looprail":"pr","steps":[{"step":"build","kind":"wait","description":"The CI build","wait":{"until":"api","timeout":"90m","api":{"url":"https://ci.example/builds/{{ env.CI_TOKEN }}","method":"GET","poll":"30s","wait_status":[404,503],"max_unanswered":5}}}]}`,
		`{"event":"run","state":"running"}`,
		`{"event":"step","step":"build","status":"running","loops":1,"started_at":"2026-11-24T09:59:00Z"}`,
		`{"event":"question","id":"q1","step":"build","waiting_on":"wait","description":"The CI build","until":"api","since":"2026-11-24T09:59:00Z","attempt":1,"attempts":1,"timeout":"90m","timeout_at":"2026-11-24T11:29:00Z","api":{"requests":5,"status":503,"unanswered":2,"max_unanswered":5}}`)
	d.a.Update(clockMsg(d.clock))
	if line := stepLine(&d.a.st, stepRow{kind: stepKind, path: "build"}); !strings.Contains(line, "~~ waits on api build  waiting for: The CI build  waited 1m  1h29m left") {
		t.Errorf("the step's row is %q", line)
	}
	screen := d.screen()
	wantAll(t, "the screen", screen,
		"waits on api  build  1m 0s  waiting for: The CI build (since",
		"Condition    until.api", "Waited       1m, since",
		"· 1h29m left of its timeout of 90m", "· 5 requests sent", "· last status 503", "· 2 of 5 unanswered in a row",
		"api.url            https://ci.example/builds/{{ env.CI_TOKEN }}", "api.wait_status    404, 503", "api.max_unanswered 5",
		"1 step waits on its condition · no answer ends a wait", "until.api · since")
	if strings.Contains(screen, "R release") || strings.Contains(screen, "R releases it") {
		t.Errorf("a wait on until.api offers a release:\n%s", screen)
	}

	d.feed(`{"event":"closed","id":"q1"}`,
		`{"event":"step","step":"build","status":"failed","outcome":"timed_out","error":"timed out after 90m","loops":1,"started_at":"2026-11-24T09:59:00Z","finished_at":"2026-11-24T11:29:00Z"}`)
	screen = d.screen()
	wantAll(t, "the screen once it timed out", screen, "Waited for   The CI build", "Ended        it timed out")
	if strings.Contains(screen, "on its condition") {
		t.Errorf("the box still lists the wait:\n%s", screen)
	}
}

func TestAFailedToolCallsLineHoldsItsError(t *testing.T) {
	r := logs.Record{Source: logs.SourceAgent, Kind: logs.KindResult, Text: "failed: looprail-state: state_set",
		Data: []byte(`{"id":"s","added":0,"removed":0,"error":"no step of this session is running\nmore"}`)}
	if got := recordLine(r); got != "failed: looprail-state: state_set: no step of this session is running" {
		t.Errorf("the step pane's line is %q", got)
	}
	if got := oneLine(recordText(r)); got != "failed: looprail-state: state_set ⏎ no step of this session is running ⏎ more" {
		t.Errorf("the trail's line is %q", got)
	}
	r.Data = []byte(`{"id":"s","added":0,"removed":0}`)
	if got := recordLine(r); got != "failed: looprail-state: state_set" {
		t.Errorf("the line of a failed call with no error is %q", got)
	}
}
