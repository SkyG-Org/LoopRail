package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// trailRun is a recorded run folder: the events of testdata/live, and the
// logs its plan, build and lint steps wrote, fourteen records in all.
const trailRun = "testdata/trail"

// trailReplay is a replay of the recorded run folder, as replay does, and
// the reader of its copy.
type trailReplay struct {
	replayed
	reader *content.Reader
}

// replayTrail runs the program over reg on a copy of the recorded run
// folder, then hands it msgs, then leaves with q.
func replayTrail(t *testing.T, reg *Registry, msgs ...tea.Msg) trailReplay {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(trailRun)); err != nil {
		t.Fatal(err)
	}
	tm := teatest.NewTestModel(t, newApp(reg, "test"), teatest.WithInitialTermSize(120, 40))
	if err := attach.Attach(t.Context(), dir, attach.Adapt(viewer{send: tm.Send})); err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		tm.Send(m)
	}
	tm.Send(press("q"))
	a := tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second)).(*app)
	return trailReplay{replayed{a: a}, content.Open(dir)}
}

// trailPanes are the panes of the screen with a trail that holds window
// records and reads page at a time.
func trailPanes(window, page int) *Registry {
	reg := NewRegistry(PaneNames...)
	for _, d := range panes.Defs() {
		if d.Name == "trail" {
			d.New = func() Pane { return newTrailPane(window, page) }
		}
		reg.Register(d)
	}
	return reg
}

func (r trailReplay) trail(t *testing.T) *trailPane {
	t.Helper()
	for _, s := range r.a.slots {
		if p, ok := s.pane.(*trailPane); ok {
			return p
		}
	}
	t.Fatal("the program has no trail pane")
	return nil
}

// records are the records the reader gives for the step, oldest first.
func (r trailReplay) records(t *testing.T, step string) []content.Record {
	t.Helper()
	page, err := r.reader.Trail(content.TrailQuery{Filter: content.TrailFilter{Step: step}})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(page.Records)
	return page.Records
}

func ids(recs []content.Record) []string {
	var out []string
	for _, r := range recs {
		out = append(out, content.RecordID(r))
	}
	return out
}

// shown are the IDs of the records of the pane's rows, in order.
func (p *trailPane) shown() []string {
	var out []string
	for _, r := range p.rows() {
		if r.rec >= 0 {
			out = append(out, p.recs[r.rec].id)
		}
	}
	return out
}

// in says each of want is in s, in that order.
func inOrder(s string, want ...string) bool {
	for _, w := range want {
		i := strings.Index(s, w)
		if i < 0 {
			return false
		}
		s = s[i+len(w):]
	}
	return true
}

func texts(recs []content.Record) []string {
	var out []string
	for _, r := range recs {
		out = append(out, oneLine(r.Text))
	}
	return out
}

func TestTheFlatTrailListsTheRecordsInOrder(t *testing.T) {
	r := replayTrail(t, panes, press("tab"), press("v"))
	all := r.records(t, "")
	if len(all) != 14 {
		t.Fatalf("the recorded folder holds %d records", len(all))
	}
	if got := r.trail(t).shown(); !slices.Equal(got, ids(all)) {
		t.Errorf("the rows hold %d records, not the %d the reader gives in its order", len(got), len(all))
	}
	trail := r.shows("trail")
	if !inOrder(trail, texts(all)...) {
		t.Errorf("the flat trail does not list the records in order:\n%s", trail)
	}
	if !strings.Contains(trail, "Trail · the run · flat · following") {
		t.Errorf("the trail's head:\n%s", trail)
	}
	for _, want := range []string{"plan           agent    thought  Reading the login fixture.", "lint           shell    output   login_test.go:12"} {
		if !strings.Contains(trail, want) {
			t.Errorf("the flat trail has no line with %q:\n%s", want, trail)
		}
	}
}

func TestTheEpisodesViewGroupsAndFoldsAStepRun(t *testing.T) {
	open := replayTrail(t, panes, press("tab")).shows("trail")
	if !inOrder(open, "▾ plan  run 1  passed  6 records", "Reading the login fixture.", "▾ build  run 1", "▾ lint  run 1  failed  6 records", "unused variable fixture") {
		t.Errorf("the episodes view does not group the records by step run:\n%s", open)
	}
	r := replayTrail(t, panes, press("tab"), press("g"), press("g"), press("z"), press("a"))
	folded := r.shows("trail")
	if !strings.Contains(folded, "▸ plan  run 1") || strings.Contains(folded, "Reading the login fixture.") {
		t.Errorf("za did not fold the plan step's run:\n%s", folded)
	}
	if !strings.Contains(folded, "golangci-lint run") {
		t.Errorf("folding plan folded the other episodes too:\n%s", folded)
	}
}

func TestOpeningAStepScopesTheTrailAndWWidensIt(t *testing.T) {
	r := replayTrail(t, panes, press("j"), press("j"), press("enter"))
	lint := r.records(t, "lint")
	if len(lint) != 6 {
		t.Fatalf("the reader gives %d records of lint", len(lint))
	}
	if got := r.trail(t).shown(); !slices.Equal(got, ids(lint)) {
		t.Errorf("the trail of lint holds %d records, not the reader's %d of lint", len(got), len(lint))
	}
	trail := r.shows("trail")
	if !strings.Contains(trail, "Trail · lint · episodes") || strings.Contains(trail, "plan") {
		t.Errorf("the trail is not scoped to lint:\n%s", trail)
	}
	wide := replayTrail(t, panes, press("j"), press("j"), press("enter"), press("tab"), press("tab"), press("v"), press("w"))
	if got := wide.trail(t).shown(); !slices.Equal(got, ids(wide.records(t, ""))) {
		t.Errorf("w left the trail with %q, not the run's %q", texts(recsOf(wide.trail(t))), texts(wide.records(t, "")))
	}
}

func TestSlashFindsAHitAndNMovesToTheNext(t *testing.T) {
	r := replayTrail(t, panes, press("tab"), press("/"), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("FIXTURE")}, press("enter"), press("n"))
	all := r.records(t, "")
	var hits []content.Record
	for _, rec := range slices.Backward(all) {
		if strings.Contains(strings.ToLower(rec.Text), "fixture") {
			hits = append(hits, rec)
		}
	}
	if len(hits) != 3 {
		t.Fatalf("the recorded folder holds %d hits", len(hits))
	}
	p := r.trail(t)
	if p.sel != recRow(content.RecordID(hits[1])) {
		t.Errorf("n selected %q, want the second newest hit, %q", p.sel, hits[1].Text)
	}
	if head := p.head(); !strings.Contains(head, "/FIXTURE: 2 of 3") {
		t.Errorf("the head says %q", head)
	}
	first := replayTrail(t, panes, press("tab"), press("/"), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("fixture")}, press("enter"))
	if p := first.trail(t); p.sel != recRow(content.RecordID(hits[0])) || p.follow {
		t.Errorf("the search selected %q, following %v; want the newest hit", p.sel, p.follow)
	}
}

func TestAHitOutsideTheWindowIsReadAroundIt(t *testing.T) {
	r := replayTrail(t, trailPanes(4, 2), press("tab"), press("/"), tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("fixture")}, press("enter"), press("n"))
	p := r.trail(t)
	all := r.records(t, "")
	if !strings.Contains(oneLine(p.recs[slices.IndexFunc(p.recs, func(x trailRec) bool { return recRow(x.id) == p.sel })].rec.Text), "The fixture needs") {
		t.Errorf("n selected %q", p.sel)
	}
	if p.before == "" || p.after == "" || len(p.recs) > 4 || slices.Equal(p.shown(), ids(all[len(all)-4:])) {
		t.Errorf("the window around the hit holds %d records, before %q, after %q", len(p.recs), p.before, p.after)
	}
}

func TestPagingBackPastTheWindowReadsOlderRecords(t *testing.T) {
	keys := []tea.Msg{press("tab"), press("v")}
	for range 5 {
		keys = append(keys, press("k"))
	}
	r := replayTrail(t, trailPanes(5, 3), keys...)
	all := r.records(t, "")
	p := r.trail(t)
	if got, want := p.shown(), ids(all[6:11]); !slices.Equal(got, want) {
		t.Errorf("after paging back the window holds %q, want %q", texts(recsOf(p)), texts(all[6:11]))
	}
	if p.sel != recRow(content.RecordID(all[8])) || p.follow {
		t.Errorf("the selection is %q, following %v; want the record before the window's old first", p.sel, p.follow)
	}
	trail := r.shows("trail")
	if !strings.Contains(trail, "older records are in the logs") || !strings.Contains(trail, "newer records are in the logs") {
		t.Errorf("the trail does not say the folder holds more at both ends:\n%s", trail)
	}

	ends := replayTrail(t, trailPanes(5, 3), press("tab"), press("v"), press("g"), press("g"))
	if p := ends.trail(t); !slices.Equal(p.shown(), ids(all[:5])) || p.before != "" || p.sel != recRow(content.RecordID(all[0])) {
		t.Errorf("gg left the window at %q", texts(recsOf(p)))
	}
	back := replayTrail(t, trailPanes(5, 3), press("tab"), press("v"), press("g"), press("g"), press("G"))
	if p := back.trail(t); !slices.Equal(p.shown(), ids(all[9:])) || !p.follow || p.after != "" {
		t.Errorf("G left the window at %q, following %v", texts(recsOf(p)), p.follow)
	}
}

func recsOf(p *trailPane) []content.Record {
	var out []content.Record
	for _, r := range p.recs {
		out = append(out, r.rec)
	}
	return out
}

func TestOOpensARecordWhole(t *testing.T) {
	keys := []tea.Msg{press("tab"), press("v")}
	for range 9 {
		keys = append(keys, press("k"))
	}
	r := replayTrail(t, panes, append(keys, press("o"))...)
	whole := r.shows("trail")
	if !strings.Contains(whole, "\nThe fixture needs a new user.\nAdd it to users.json.") || !strings.Contains(whole, "Esc goes back") {
		t.Errorf("o did not open the message whole:\n%s", whole)
	}
	back := replayTrail(t, panes, append(keys, press("o"), tea.KeyMsg{Type: tea.KeyEsc})...)
	if strings.Contains(back.shows("trail"), "Esc goes back") {
		t.Errorf("Esc left the record open:\n%s", back.shows("trail"))
	}
}

func TestTFoldsTheTrailToItsHead(t *testing.T) {
	trail := replayTrail(t, panes, press("tab"), press("t")).shows("trail")
	if !strings.Contains(trail, "folded, t opens it") || strings.Contains(trail, "golangci-lint") {
		t.Errorf("t did not fold the trail:\n%s", trail)
	}
}

func TestAFollowingTrailTakesTheRecordsWrittenAfterIt(t *testing.T) {
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(trailRun)); err != nil {
		t.Fatal(err)
	}
	st := &State{Run: runmodel.New(), Reader: content.Open(dir)}
	p := newTrailPane(14, 5)
	p.Update(tea.WindowSizeMsg{}, st)
	if len(p.recs) != 14 || !p.follow {
		t.Fatalf("the trail holds %d records, following %v", len(p.recs), p.follow)
	}
	f, err := os.OpenFile(filepath.Join(dir, "logs", "0001", "lint~1", "000001.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"v":1,"seq":15,"at":"2026-11-24T10:01:12Z","session":1,"source":"shell","kind":"call","step":"lint","loop":1,"item":null,"block":"","text":"golangci-lint run --fix","data":null}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	cmd := p.Update(clockMsg{}, st)
	if cmd == nil {
		t.Fatal("a following trail did not poll on the clock")
	}
	p.Update(cmd(), st)
	if len(p.recs) != 14 || p.recs[13].rec.Text != "golangci-lint run --fix" || p.before != p.recs[0].id {
		t.Errorf("after the poll the trail holds %q, before %q", texts(recsOf(p)), p.before)
	}
	rows := p.rows()
	if i := p.index(rows); rows[i].id != recRow(p.recs[13].id) {
		t.Errorf("the following trail selects %q, not the newest record", rows[i].id)
	}
}
