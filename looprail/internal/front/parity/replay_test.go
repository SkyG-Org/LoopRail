package parity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// factNames are the facts the replay reads off an element and its pane,
// as parity.toml names them.
var factNames = []string{"run", "steps", "counts", "items", "requests", "asks", "migrate", "choices", "trail"}

// The recorded runs are the folders of testdata that hold an events.jsonl;
// the page's side of the replay is the live prelude of front/render's
// browser tests and live-parity.js.
const (
	fixtures   = "testdata"
	prelude    = "../render/testdata/live-prelude.js"
	pageReader = "../render/testdata/live-parity.js"
)

// The size the TUI is drawn at: high enough that no pane cuts a row.
const tuiWidth, tuiHeight = 160, 400

// shown is what one front end shows: by data-el, each fact, one line a row.
type shown map[string]map[string][]string

// cut is a point of a recorded run the replay stops at: its first lines
// events, said as name, and the records its logs held then, up to the
// record of its asked-th question, or all of them when asked is 0.
// designed says the design came by then, offer that the offer to update
// the files waits, taken that the confirmation came after the offer, or
// the run ran, which closed it, and form that a sign-in form waits.
type cut struct {
	name                         string
	lines, asked                 int
	designed, offer, taken, form bool
}

// fixtureNames are the recorded runs.
func fixtureNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(fixtures, e.Name(), rundir.EventsFile)); e.IsDir() && err == nil {
			out = append(out, e.Name())
		}
	}
	return out
}

// eventLines are the lines of the recorded run's events.jsonl.
func eventLines(t *testing.T, fixture string) [][]byte {
	t.Helper()
	return fileLines(t, filepath.Join(fixtures, fixture, rundir.EventsFile))
}

// cuts are where the replay of the lines stops: while the offer to update
// the files waits, as its last revision has it, where it was taken, while
// each question waits, as its last revision before it closed has it, while
// a sign-in form waits, at each of its revisions, as its harnesses and
// servers change state, and at the end, unless a cut before stops there.
func cuts(t *testing.T, lines [][]byte) []cut {
	t.Helper()
	type waits struct {
		id           string
		lines, asked int
		closed       bool
	}
	var open []*waits
	var forms []cut
	asked := 0
	// design is the line of the first design, offer that of the offer's
	// last revision, and taken the first line after it that answers it:
	// the confirmation, which comes after the design, or the run running.
	design, offer, taken := 0, 0, 0
	for i, raw := range lines {
		l, err := events.Decode(raw)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		switch ev := l.Value.(type) {
		case *events.Design:
			if design == 0 {
				design = i + 1
			}
		case *events.Migrate:
			offer = i + 1
		case *events.Confirm:
			if offer > 0 && taken == 0 {
				taken = i + 1
			}
		case *events.Run:
			if offer > 0 && taken == 0 && ev.State != events.RunStarting {
				taken = i + 1
			}
		case *events.Question:
			asked++
			j := slices.IndexFunc(open, func(w *waits) bool { return w.id == ev.ID })
			if j < 0 {
				open = append(open, &waits{id: ev.ID})
				j = len(open) - 1
			}
			if w := open[j]; !w.closed {
				w.lines, w.asked = i+1, asked
			}
		case *events.Authorize:
			forms = append(forms, cut{name: "while " + ev.ID + " waits, revision " + strconv.Itoa(len(forms)+1), lines: i + 1, asked: asked, form: true})
		case *events.Closed:
			for _, w := range open {
				if w.id == ev.ID {
					w.closed = true
				}
			}
		}
	}
	at := func(c cut) cut {
		c.designed = design > 0 && c.lines >= design
		c.taken = taken > 0 && c.lines >= taken
		return c
	}
	var out []cut
	if offer > 0 {
		out = append(out, at(cut{name: "while the offer waits", lines: offer, offer: true}))
	}
	if taken > 0 && taken < len(lines) {
		out = append(out, at(cut{name: "once the offer was taken", lines: taken}))
	}
	for _, w := range open {
		out = append(out, at(cut{name: "while " + w.id + " waits", lines: w.lines, asked: w.asked}))
	}
	for _, f := range forms {
		out = append(out, at(f))
	}
	if slices.ContainsFunc(out, func(c cut) bool { return c.lines == len(lines) }) {
		return out
	}
	return append(out, at(cut{name: "at the end", lines: len(lines)}))
}

// runFolder is a run folder no runner holds, as the recorded run's was at
// c: the first lines of its events, and the records its logs held then.
func runFolder(t *testing.T, fixture string, lines [][]byte, c cut) string {
	t.Helper()
	dir := t.TempDir()
	var b bytes.Buffer
	for _, l := range lines[:c.lines] {
		b.Write(l)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(fixtures, fixture, "logs")
	if !exists(logs) {
		return dir
	}
	files, err := filepath.Glob(filepath.Join(logs, "*", "*", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	type record struct {
		Seq  int    `json:"seq"`
		Kind string `json:"kind"`
	}
	kept := map[string][][]byte{}
	var questions []int
	for _, f := range files {
		for _, l := range fileLines(t, f) {
			var r record
			if err := json.Unmarshal(l, &r); err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			if r.Kind == "question" {
				questions = append(questions, r.Seq)
			}
			kept[f] = append(kept[f], l)
		}
	}
	slices.Sort(questions)
	limit := -1
	if c.asked > 0 && c.asked <= len(questions) {
		limit = questions[c.asked-1]
	}
	for f, ls := range kept {
		var out bytes.Buffer
		for _, l := range ls {
			var r record
			json.Unmarshal(l, &r)
			if limit < 0 || r.Seq <= limit {
				out.Write(l)
				out.WriteByte('\n')
			}
		}
		if out.Len() == 0 {
			continue
		}
		rel, err := filepath.Rel(fixtures+"/"+fixture, f)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// fileLines are the lines of the file, without their newlines.
func fileLines(t *testing.T, path string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for line := range bytes.Lines(b) {
		if line = bytes.TrimSpace(line); len(line) > 0 {
			out = append(out, line)
		}
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// compared are the elements whose facts the replay compares.
func compared(t *testing.T) []element {
	t.Helper()
	var out []element
	for _, e := range readElements(t).Element {
		if len(e.Facts) > 0 {
			out = append(out, e)
		}
	}
	return out
}

// differences says, for each element and fact, where the page and the TUI
// show it differently: the first row they differ at, and both lists.
func differences(els []element, page, screen shown) []string {
	var out []string
	for _, e := range els {
		for _, f := range e.Facts {
			p, s := page[e.Web][f], screen[e.Pane][f]
			if slices.Equal(p, s) {
				continue
			}
			i := 0
			for i < len(p) && i < len(s) && p[i] == s[i] {
				i++
			}
			at := func(l []string) string {
				if i < len(l) {
					return fmt.Sprintf("%q", l[i])
				}
				return "nothing"
			}
			out = append(out, fmt.Sprintf("data-el=%q and the TUI's %s pane differ on %s at row %d: the page shows %s, the TUI %s\n  the page: %q\n  the TUI:  %q",
				e.Web, e.Pane, f, i+1, at(p), at(s), p, s))
		}
	}
	return out
}

// Each recorded run, replayed into the page and into the TUI, shows the
// same facts in each element and its pane: while its offer to update the
// files waits, once it was taken, while each of its questions waits, at
// each revision of a sign-in form, which shows as a request, and at its
// end. The offer shows in both while it waits, and in neither once
// the design came and the confirmation, or the run, answered it.
func TestTheSameRunShowsTheSameFacts(t *testing.T) {
	browsertest.Chromium(t)
	els := compared(t)
	names := fixtureNames(t)
	if len(names) < 3 {
		t.Fatalf("testdata holds %d recorded runs, want at least 3", len(names))
	}
	for _, fixture := range names {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			lines := eventLines(t, fixture)
			for _, c := range cuts(t, lines) {
				t.Run(c.name, func(t *testing.T) {
					dir := runFolder(t, fixture, lines, c)
					screen := screenFacts(t, dir, els)
					page := pageFacts(t, dir, els)
					if c.designed && (len(page["line"]["steps"]) == 0 || len(screen["steps"]["steps"]) == 0) {
						t.Fatalf("no step shows: the page %q, the TUI %q", page["line"]["steps"], screen["steps"]["steps"])
					}
					offered := [][]string{page["requests"]["migrate"], screen["requests"]["migrate"]}
					if c.offer && (len(offered[0]) == 0 || len(offered[1]) == 0) {
						t.Fatalf("the offer to update the files does not show: the page %q, the TUI %q", offered[0], offered[1])
					}
					if c.taken && (len(offered[0]) > 0 || len(offered[1]) > 0) {
						t.Errorf("the offer to update the files still shows once it was taken: the page %q, the TUI %q", offered[0], offered[1])
					}
					if c.form && !slices.Contains(screen["requests"]["requests"], model.KindAuthorize) {
						t.Errorf("the sign-in form shows as no request: the TUI %q", screen["requests"]["requests"])
					}
					for _, d := range differences(els, page, screen) {
						t.Error(d)
					}
				})
			}
		})
	}
}

// The comparison names the element, the pane and the fact that differ.
func TestDifferencesNameTheElementAndTheFact(t *testing.T) {
	els := []element{{Web: "line", Pane: "steps", Facts: []string{"steps", "counts"}}}
	page := shown{"line": {"steps": {"build passed", "test failed"}, "counts": {"test retry 1"}}}
	screen := shown{"steps": {"steps": {"build passed", "test passed"}, "counts": {"test retry 1"}}}
	got := differences(els, page, screen)
	want := `data-el="line" and the TUI's steps pane differ on steps at row 2: the page shows "test failed", the TUI "test passed"`
	if len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Errorf("differences %q, want one that starts %q", got, want)
	}
	if got := differences(els, page, shown{"steps": page["line"]}); len(got) != 0 {
		t.Errorf("the same facts differ: %q", got)
	}
}

// A human step's typed question shows its kind and every option, past the
// ninth and under each group's heading, on the page and in the TUI alike.
func TestAStepsTypedQuestionShowsEveryOption(t *testing.T) {
	browsertest.Chromium(t)
	els := compared(t)
	lines := eventLines(t, "human-input")
	c := cuts(t, lines)[0]
	dir := runFolder(t, "human-input", lines, c)
	want := []string{"multi_choice 1401 1402 1403 1404 1405 1406 1407 1408 1409 1410 1411 1412"}
	if got := screenFacts(t, dir, els)["requests"]["asks"]; !slices.Equal(got, want) {
		t.Errorf("%s the TUI's asks are %q, want %q", c.name, got, want)
	}
	if got := pageFacts(t, dir, els)["requests"]["asks"]; !slices.Equal(got, want) {
		t.Errorf("%s the page's asks are %q, want %q", c.name, got, want)
	}
}

func TestCutsStopWhileEachQuestionWaitsAndAtTheEnd(t *testing.T) {
	lines := eventLines(t, "failure")
	got := cuts(t, lines)
	if len(got) != 2 || got[0].name != "while q1 waits" || got[0].asked != 2 || got[1].lines != len(lines) || got[1].asked != 0 {
		t.Fatalf("cuts %+v", got)
	}
	last := string(lines[got[0].lines-1])
	if !strings.Contains(last, `"event":"question"`) || !strings.Contains(last, `"what_happened"`) {
		t.Errorf("the cut while q1 waits ends at %s, want its revision with the operator's response", last)
	}
}

// An offer left waiting is cut once, where the run stops; an offer taken
// is cut where it waits, at the confirmation that follows the design, and
// at the end.
func TestCutsStopWhileTheOfferWaits(t *testing.T) {
	lines := eventLines(t, "migrate")
	if got := cuts(t, lines); len(got) != 1 || got[0].name != "while the offer waits" || got[0].lines != len(lines) || !got[0].offer || got[0].designed {
		t.Errorf("cuts of the offer left waiting %+v", got)
	}
	lines = eventLines(t, "migrate-automatic")
	got := cuts(t, lines)
	if len(got) != 3 || !got[0].offer || got[0].designed || got[0].taken ||
		got[1].offer || !got[1].designed || !got[1].taken ||
		got[2].offer || !got[2].designed || !got[2].taken || got[2].lines != len(lines) {
		t.Fatalf("cuts of the offer taken %+v", got)
	}
	for i, want := range []string{`"event":"migrate"`, `"event":"confirm"`} {
		if last := string(lines[got[i].lines-1]); !strings.Contains(last, want) {
			t.Errorf("the cut %s ends at %s, want %s", got[i].name, last, want)
		}
	}
}

// ---- the TUI's side

// screenFacts replays the run folder dir into the TUI with teatest and
// reads each fact off the pane that shows it.
func screenFacts(t *testing.T, dir string, els []element) shown {
	t.Helper()
	tm := teatest.NewTestModel(t, tui.Program(tui.Panes(), "test"), teatest.WithInitialTermSize(tuiWidth, tuiHeight))
	if err := attach.Attach(t.Context(), dir, attach.Adapt(tui.Viewer(tm.Send))); err != nil {
		t.Fatal(err)
	}
	// The trail reads the records itself once the reader comes, which is
	// handed to the program before Ctrl-C, as every event is. Ctrl-C
	// leaves wherever the keys are, as a form's field takes q.
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	final := tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second))
	out := shown{}
	for _, e := range els {
		view, _ := tui.Draws(final, e.Pane, tuiWidth, tuiHeight)
		rows := strings.Split(plain(view), "\n")
		if out[e.Pane] == nil {
			out[e.Pane] = map[string][]string{}
		}
		for _, f := range e.Facts {
			out[e.Pane][f] = screenReaders[f](rows)
		}
	}
	return out
}

var escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func plain(s string) string { return escapes.ReplaceAllString(s, "") }

// screenRow is one row of the steps pane: the words of its state, how deep
// it sits, its text up to its notes, and its notes.
type screenRow struct {
	word, text string
	depth      int
	notes      []string
}

// The steps pane draws each row as its mark, the words of its state in 11
// columns, or a wait's waits on <condition>, which runs past them, then its
// name or label indented two columns a level, then its notes two spaces
// apart.
var rowShape = regexp.MustCompile(`^(\S\S|  ) (waits on \S+|.{11}) ( *)(\S.*)$`)

func stepRows(rows []string) []screenRow {
	var out []screenRow
	for _, r := range rows {
		m := rowShape.FindStringSubmatch(strings.TrimRight(r, " "))
		if m == nil {
			continue
		}
		parts := strings.Split(m[4], "  ")
		var notes []string
		for _, n := range parts[1:] {
			if n = strings.TrimSpace(n); n != "" && !strings.HasPrefix(n, "› ") {
				notes = append(notes, n)
			}
		}
		out = append(out, screenRow{word: strings.TrimSpace(m[2]), text: parts[0], depth: len(m[3]) / 2, notes: notes})
	}
	return out
}

// steps are the rows that are steps: those with a state at the depth of
// their path. An item's row sits under its step, and a fold has no state.
func screenSteps(rows []string) (steps []screenRow, items map[int][]screenRow) {
	items = map[int][]screenRow{}
	for _, r := range stepRows(rows) {
		if r.depth == 0 || len(steps) > 0 && r.depth <= steps[len(steps)-1].depth {
			if r.word != "" {
				steps = append(steps, r)
			}
			continue
		}
		if len(steps) > 0 {
			items[len(steps)-1] = append(items[len(steps)-1], r)
		}
	}
	return steps, items
}

var (
	pillShape  = regexp.MustCompile(`^\[([^\]]+)\]`)
	countShape = regexp.MustCompile(`^(retry|run) \d+$`)
	runsShape  = regexp.MustCompile(`^(\d+) runs$`)
	foldShape  = regexp.MustCompile(`^[+-] (\d+ .+)$`)
	tryShape   = regexp.MustCompile(`^try \d+$`)
	titleShape = regexp.MustCompile(`^(?:> |  )?(?:Step (\S+) (failed|asks)|(The run needs its inputs)|(Continue from the checkpoint\?)|(The checkpoint does not match the looprail)|(The run ended: finish the operator's queued turns\?)|(Review the run before it starts)|(Sign in to the (?:MCP servers|agent harnesses)\b.*))$`)
	// choiceShape is a row of a choice list: its number, then its label,
	// the operator's recommendation starred.
	choiceShape = regexp.MustCompile(`^(?:▸| ) (\d)  (?:★ )?(.+?)…?$`)
	// optionShape is an option of a typed question: its number, or none
	// past the ninth, a box for multi_choice, its label, and its id when the
	// label is not it. A group's heading, two columns in, is none.
	optionShape = regexp.MustCompile(`^(?:▸| ) (?:\d| )  (?:\[[ x]\] )?(.+?)(?:  · (\S+))?$`)
	// kindHeads are the line above a typed question's control, by kind.
	kindHeads = map[string]string{"Yes or no": "confirm", "Pick one": "choice", "Pick any": "multi_choice", "Fill in the form": "form", "Your answer": "text"}
	episode   = regexp.MustCompile(`^[▾▸] (.+?)(?:  run (\d+))?(?:  .*)?$`)
	// offerFileShape is a file of the offer to update the files: its path,
	// padded, its counts and what runs it.
	offerFileShape = regexp.MustCompile(`^  (\S+) +(\d+ automatic, \d+ by hand)  (the looprail|run by step \S+)$`)
	// placeShape is a place left by hand, its lines joined: where it is,
	// its text and its guide step.
	placeShape = regexp.MustCompile(`^(?:(line \d+(?:, \S+)?|\S+): )?.* \(guide step (\S+)\)$`)
	// offerChoiceShape is a choice of the offer's last line, which sets
	// them choiceGap apart: its key and its label.
	offerChoiceShape = regexp.MustCompile(`^\[\w\] (.+)$`)
	choiceGap        = regexp.MustCompile(` {3,}`)
)

// screenReaders read each fact off the rows of a pane, in the words the
// page's reader, live-parity.js, says it in.
var screenReaders = map[string]func(rows []string) []string{
	"run": func(rows []string) []string {
		for _, r := range rows {
			if m := pillShape.FindStringSubmatch(r); m != nil {
				return []string{m[1]}
			}
		}
		return nil
	},
	"steps": func(rows []string) []string {
		steps, _ := screenSteps(rows)
		var out []string
		for _, s := range steps {
			out = append(out, s.text+" "+s.word)
		}
		return out
	},
	"counts": func(rows []string) []string {
		steps, _ := screenSteps(rows)
		var out []string
		for _, s := range steps {
			for _, n := range s.notes {
				if countShape.MatchString(n) {
					out = append(out, s.text+" "+n)
				} else if m := runsShape.FindStringSubmatch(n); m != nil {
					out = append(out, s.text+" "+m[1]+" executions")
				}
			}
		}
		return out
	},
	"items": func(rows []string) []string {
		steps, items := screenSteps(rows)
		var out []string
		for i, s := range steps {
			for _, it := range items[i] {
				if m := foldShape.FindStringSubmatch(it.text); m != nil && it.word == "" {
					out = append(out, s.text+" folded "+m[1])
					continue
				}
				word := it.word
				for _, n := range it.notes {
					if tryShape.MatchString(n) {
						word += ", " + n
					}
				}
				out = append(out, s.text+" "+it.text+" "+word)
			}
		}
		return out
	},
	"requests": func(rows []string) []string {
		var out []string
		for _, r := range rows {
			m := titleShape.FindStringSubmatch(r)
			switch {
			case m == nil:
			case m[2] == "failed":
				out = append(out, "failure "+m[1])
			case m[2] == "asks":
				out = append(out, "question "+m[1])
			case m[3] != "":
				out = append(out, "inputs")
			case m[4] != "":
				out = append(out, "checkpoint")
			case m[5] != "":
				out = append(out, "proceed")
			case m[6] != "":
				out = append(out, "operator")
			case m[7] != "":
				out = append(out, "confirm")
			case m[8] != "":
				out = append(out, "authorize")
			}
		}
		return out
	},
	// The typed question the box shows is its kind, from the line above
	// its control, the ids of the options under that line, in the order
	// they show, and proposal when the operator's proposal shows.
	"asks": func(rows []string) []string {
		var words []string
		proposal := false
		for i, r := range rows {
			r = strings.TrimRight(r, " ")
			proposal = proposal || strings.Contains(r, "The run's operator proposes")
			kind, ok := kindHeads[r]
			if !ok || words != nil {
				continue
			}
			words = []string{kind}
			for _, o := range rows[i+1:] {
				o = strings.TrimRight(o, " ")
				if o == "" {
					break
				}
				if m := optionShape.FindStringSubmatch(o); m != nil && (kind == "choice" || kind == "multi_choice") {
					words = append(words, cmpOr(m[2], m[1]))
				}
			}
		}
		if words == nil {
			return nil
		}
		if proposal {
			words = append(words, "proposal")
		}
		return []string{strings.Join(words, " ")}
	},
	// The offer to update the files is each file it lists, with its counts
	// and what runs it, each place left by hand under a file, its lines
	// joined, with where it is and its guide step, and each choice of its
	// last line, sorted: the page draws show the diff on each file.
	"migrate": func(rows []string) []string {
		var files, places, choices []string
		file, under, place := "", false, ""
		for _, r := range rows {
			r = strings.TrimRight(r, " ")
			if m := offerFileShape.FindStringSubmatch(r); m != nil {
				file, under, place = m[1], false, ""
				files = append(files, "file "+m[1]+": "+m[2]+", "+m[3])
				continue
			}
			if file != "" && r == "    left by hand:" {
				under = true
				continue
			}
			if under && strings.HasPrefix(r, "      ") {
				place = strings.TrimSpace(place + " " + strings.TrimSpace(r))
				if m := placeShape.FindStringSubmatch(place); m != nil {
					places = append(places, "place "+file+" "+cmpOr(m[1], "anywhere")+": guide step "+m[2])
					place = ""
				}
				continue
			}
			under = false
			for _, c := range choiceGap.Split(r, -1) {
				if m := offerChoiceShape.FindStringSubmatch(c); m != nil && file != "" {
					choices = append(choices, "choice "+m[1])
				}
			}
		}
		slices.Sort(choices)
		return slices.Concat(files, places, choices)
	},
	// The choices are the rows of the failure's choice list, numbered from
	// 1 in turn: a row that breaks the count starts the list again.
	"choices": func(rows []string) []string {
		var out []string
		for _, r := range rows {
			m := choiceShape.FindStringSubmatch(strings.TrimRight(r, " "))
			switch {
			case m == nil:
			case m[1] == strconv.Itoa(len(out)+1):
				out = append(out, m[2])
			case m[1] == "1":
				out = []string{m[2]}
			}
		}
		return out
	},
	// The trail's episodes are its runs of steps: the run's own records,
	// and those of no run of a step, as a question's, are none.
	"trail": func(rows []string) []string {
		var out []string
		for _, r := range rows {
			m := episode.FindStringSubmatch(strings.TrimSpace(r))
			if m == nil || m[2] == "" || m[2] == "0" {
				continue
			}
			if s := m[1] + " run " + m[2]; !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		slices.Sort(out)
		return out
	},
}

// ---- the page's side

// pageFacts serves the run folder dir with the web front end, takes the
// snapshot a page that connects gets and every record of the run, feeds
// them to the live page in headless Chromium through the live prelude, and
// has live-parity.js read each fact off the element that shows it.
func pageFacts(t *testing.T, dir string, els []element) shown {
	t.Helper()
	snapshot, records := served(t, dir)
	page, err := render.Live("")
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Design json.RawMessage `json:"design"`
	}
	if err := json.Unmarshal(snapshot, &snap); err != nil {
		t.Fatal(err)
	}
	type wanted struct {
		Web   string   `json:"web"`
		Facts []string `json:"facts"`
	}
	var want []wanted
	for _, e := range els {
		want = append(want, wanted{Web: e.Web, Facts: e.Facts})
	}
	elsJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var head strings.Builder
	head.WriteString("<script>window.testDesign = " + string(cmpOr(string(snap.Design), "null")) + "; window.testSnapshot = " + string(snapshot) +
		"; window.testRecords = " + string(records) + "; window.testElements = " + string(elsJSON) + ";</script>")
	for _, name := range []string{prelude, pageReader} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		head.WriteString("<script>")
		head.Write(b)
		head.WriteString("</script>")
	}
	tmp := t.TempDir()
	file := filepath.Join(tmp, "live.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+head.String(), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	dump := browsertest.Browse(t, 20*time.Second, "1440,1000", "file://"+file)
	m := regexp.MustCompile(`data-facts="([^"]*)"`).FindStringSubmatch(regexp.MustCompile(`<body[^>]*>`).FindString(dump))
	if m == nil {
		t.Fatal("the page put no facts on its body")
	}
	var out shown
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// served is what the web front end serves for the run in dir once it read
// all of it: the snapshot
// a page gets when it connects, and every record of the run, oldest
// first, as JSON.
func served(t *testing.T, dir string) (snapshot, records []byte) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := web.New(l.Addr().String(), "parity", nil)
	srv := &http.Server{Handler: w.Handler()}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	if err := attach.Attach(t.Context(), dir, w); err != nil {
		t.Fatal(err)
	}
	w.Sync()
	if err := w.Begin(web.Page{}); err != nil {
		t.Fatal(err)
	}
	// A run whose end came ends the page, as it does when the command that
	// serves it sees the end; before it, the page follows the run as it
	// goes, as the TUI does.
	if exit, ok := w.Exit(); ok {
		w.Done(exit)
	}
	resp, err := http.Get(w.URL() + "events")
	if err != nil {
		t.Fatal(err)
	}
	sc := events.NewScanner(resp.Body)
	for sc.Scan() {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			snapshot = []byte(data)
			break
		}
	}
	resp.Body.Close()
	if snapshot == nil {
		t.Fatalf("the server sent no snapshot: %v", sc.Err())
	}
	resp, err = http.Get(w.URL() + "content?of=search&limit=1000")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("search: %d %v %s", resp.StatusCode, err, b)
	}
	var page struct {
		Records []json.RawMessage `json:"records"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(page.Records)
	if records, err = json.Marshal(page.Records); err != nil {
		t.Fatal(err)
	}
	return snapshot, records
}
