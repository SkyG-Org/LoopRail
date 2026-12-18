package oprun

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// looprailLines is the texts of the looprail lines of turn n's lines.jsonl,
// and its transcript.md.
func (r *fakeRun) looprailLines(n int) ([]string, string) {
	r.t.Helper()
	f, err := operator.Open(r.dir)
	if err != nil {
		r.t.Fatal(err)
	}
	lines, err := f.Lines(n)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, l := range lines {
		if l.Kind == "looprail" {
			out = append(out, l.Text)
		}
	}
	b, err := os.ReadFile(filepath.Join(f.TurnDir(n), "transcript.md"))
	if err != nil {
		r.t.Fatal(err)
	}
	return out, string(b)
}

// endedWell checks every turn of the run ended done, and that the
// operator emitted no failed and no replaced event.
func (r *fakeRun) endedWell() {
	r.t.Helper()
	for _, turn := range r.turns() {
		if turn.Outcome != operator.OutcomeDone {
			r.t.Errorf("turn %d ended %q: %s", turn.N, turn.Outcome, turn.Error)
		}
	}
	for _, kind := range []string{engine.OperatorFailed, engine.OperatorReplaced} {
		if evs := r.kinds(kind); len(evs) > 0 {
			r.t.Errorf("the operator emitted %s: %+v", kind, evs)
		}
	}
}

// TestACompactionCallIsALineOfItsTurn runs an operator whose fake agent
// makes a compaction call in each turn, in claude's shape and in codex's,
// and finds its line among the turn's looprail lines and in its transcript,
// and in harness.log, with the run's secret hidden in each.
func TestACompactionCallIsALineOfItsTurn(t *testing.T) {
	for _, shape := range []string{"claude", "codex"} {
		t.Run(shape, func(t *testing.T) {
			t.Setenv("LOOPRAIL_TEST_COMPACT_SECRET", "s3cret-trigger")
			r := newFakeRun(t)
			r.steps = "\n[[step.call]]\nkind = \"api\"\ndescription = \"Calls.\"\nurl = \"https://example.com/{{ env.LOOPRAIL_TEST_COMPACT_SECRET }}\"\n"
			before := acptest.Script("compact:"+shape+":c1",
				`compacted:c1:completed:{"trigger":"s3cret-trigger","preTokens":182000,"postTokens":41000,"durationMs":12300}`)
			o := r.startFake(Config{}, "-reply", "Done.", "-before", before)
			o.End(context.Background(), 0)
			want := "compaction completed ([env.LOOPRAIL_TEST_COMPACT_SECRET]): 182000 to 41000 tokens in 12.3s"
			turns := r.turns()
			if len(turns) == 0 {
				t.Fatal("no turn")
			}
			for _, turn := range turns {
				got, tr := r.looprailLines(turn.N)
				if !slices.Contains(got, want) {
					t.Errorf("turn %d's looprail lines = %q, want %q", turn.N, got, want)
				}
				if !strings.Contains(tr, "### looprail\n\n"+want+"\n") {
					t.Errorf("turn %d's transcript = %q", turn.N, tr)
				}
			}
			b, err := os.ReadFile(filepath.Join(r.dir, operator.Dir, "harness.log"))
			if err != nil || !strings.Contains(string(b), "looprail: "+want) || strings.Contains(string(b), "s3cret-trigger") {
				t.Errorf("harness.log = %q, %v", b, err)
			}
			r.endedWell()
		})
	}
}

// TestACompactionsLateFiguresAreOneLineOfItsTurn runs an operator whose
// fake agent, as claude-agent-acp does for AIR, ends a compaction with no
// figures and sends them after, in each turn, and finds one compaction line
// that carries them among the turn's looprail lines and in its transcript,
// and in harness.log one completed line and one figures line for each.
func TestACompactionsLateFiguresAreOneLineOfItsTurn(t *testing.T) {
	air := func(kind, status, figures string) string {
		u := `{"sessionUpdate":"` + kind + `","toolCallId":"c1"`
		if kind == "tool_call" {
			u += `,"title":"Compact conversation","kind":"think"`
		}
		if status != "" {
			u += `,"status":"` + status + `"`
		}
		return "raw:" + u + `,"_meta":{"jetbrains":{"air":{"version":1,"contextCompaction":{"version":1` + figures + `}}}}}`
	}
	r := newFakeRun(t)
	before := acptest.Script(air("tool_call", "in_progress", ""), "compacted:c1:completed",
		air("tool_call_update", "", `,"trigger":"auto","preTokens":182000,"postTokens":41000,"durationMs":12300`))
	o := r.startFake(Config{}, "-reply", "Done.", "-before", before)
	o.End(context.Background(), 0)
	want := "compaction completed (auto): 182000 to 41000 tokens in 12.3s"
	turns := r.turns()
	if len(turns) == 0 {
		t.Fatal("no turn")
	}
	for _, turn := range turns {
		got, tr := r.looprailLines(turn.N)
		var ends []string
		for _, l := range got {
			if strings.HasPrefix(l, "compaction ") && !strings.HasPrefix(l, "compaction started") {
				ends = append(ends, l)
			}
		}
		if !slices.Equal(ends, []string{want}) {
			t.Errorf("turn %d's looprail lines = %q, want one %q", turn.N, got, want)
		}
		if strings.Count(tr, "### looprail\n\ncompaction completed") != 1 || !strings.Contains(tr, "### looprail\n\n"+want+"\n") {
			t.Errorf("turn %d's transcript = %q", turn.N, tr)
		}
	}
	b, err := os.ReadFile(filepath.Join(r.dir, operator.Dir, "harness.log"))
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	if n := strings.Count(log, "looprail: compaction completed\n"); n != len(turns) || strings.Count(log, "looprail: compaction completed") != n {
		t.Errorf("harness.log has %d bare completed lines and others, want %d alone: %q", n, len(turns), log)
	}
	if n := strings.Count(log, "looprail: compaction figures (auto): 182000 to 41000 tokens in 12.3s\n"); n != len(turns) {
		t.Errorf("harness.log has %d figures lines, want %d: %q", n, len(turns), log)
	}
	r.endedWell()
}

// TestAFallingContextIsALineOfItsTurn runs a notes session whose context
// falls from 50000 tokens in its first turn to 10000 in its second, and
// finds the compaction inferred from it among the second turn's lines.
func TestAFallingContextIsALineOfItsTurn(t *testing.T) {
	r := newFakeRun(t)
	r.play(
		acptest.Play{When: "## Run started", Context: 50000, Window: 200000, Calls: []acptest.PlayCall{r.note("", "The run started.")}},
		acptest.Play{When: "## Run ended", Context: 10000, Window: 200000, Calls: []acptest.PlayCall{r.note("", "The run ended.")}},
	)
	o := r.start(Config{})
	// The run's end waits for the start's worker to wait for a job, so that
	// worker, and not a second one of the notes lane in a session of its
	// own, takes the final note.
	waitfor.WaitFor(t, "the run's start to end and its worker to wait", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		return o.lanes[laneNotes].idle == 1
	})
	o.End(context.Background(), 0)
	turns := r.turns()
	if len(turns) != 2 || turns[0].Session != turns[1].Session {
		t.Fatalf("turns = %+v, want two of one session", turns)
	}
	want := "compaction seen: the context fell from 50000 to 10000 tokens"
	if got, _ := r.looprailLines(turns[0].N); len(got) > 0 {
		t.Errorf("the first turn's looprail lines = %q", got)
	}
	got, tr := r.looprailLines(turns[1].N)
	if !slices.Equal(got, []string{want}) || !strings.Contains(tr, "### looprail\n\n"+want+"\n") {
		t.Errorf("the second turn's looprail lines = %q, transcript %q", got, tr)
	}
	r.endedWell()
}

// TestACompactionBetweenTurnsStartsTheNextTurn reports two compactions to
// a session with no turn in progress, and finds them the first lines of
// its next turn, before the lines its turn hears, and in no later turn.
func TestACompactionBetweenTurnsStartsTheNextTurn(t *testing.T) {
	dir := t.TempDir()
	newTurn := func(name string) (*turnState, *[]operator.TurnLine) {
		tr, err := newTranscript(filepath.Join(dir, name), func(s string) string { return s }, 0)
		if err != nil {
			t.Fatal(err)
		}
		var lines []operator.TurnLine
		tr.live = func(n int, kind, text string) { lines = append(lines, operator.TurnLine{N: n, Kind: kind, Text: text}) }
		return &turnState{tr: tr}, &lines
	}
	s := &session{}
	first := harness.Compaction{Status: harness.CompactionStarted, Trigger: "auto"}
	second := harness.Compaction{Status: harness.CompactionCompleted, Trigger: "auto", Before: 182000, After: 41000}
	s.compacted(first)
	s.compacted(second)
	t1, lines1 := newTurn("1.md")
	s.setCurrent(t1)
	s.hear("message", "Done.", true)
	s.setCurrent(nil)
	t1.tr.close()
	want := []operator.TurnLine{{N: 0, Kind: "looprail", Text: first.Line()}, {N: 1, Kind: "looprail", Text: second.Line()}, {N: 2, Kind: "message", Text: "Done."}}
	if !slices.Equal(*lines1, want) {
		t.Errorf("the next turn's lines = %+v, want %+v", *lines1, want)
	}
	b, err := os.ReadFile(filepath.Join(dir, "1.md"))
	if err != nil || !strings.HasPrefix(string(b), "### looprail\n\n"+first.Line()+"\n\n### looprail\n\n"+second.Line()+"\n\n### message") {
		t.Errorf("its transcript = %q, %v", b, err)
	}
	t2, lines2 := newTurn("2.md")
	s.setCurrent(t2)
	s.setCurrent(nil)
	t2.tr.close()
	if len(*lines2) > 0 {
		t.Errorf("the turn after has lines %+v", *lines2)
	}
}

// TestACompactionsFiguresReplaceItsEnd reports a compaction's end with no
// figures, then the update that gives them, around the turns of a session,
// and finds one line for it that gains them while the turn that shows it
// is in progress, and none added once that turn ended.
func TestACompactionsFiguresReplaceItsEnd(t *testing.T) {
	bare := harness.Compaction{ID: "c-1", Status: harness.CompactionCompleted}
	update := harness.Compaction{ID: "c-1", Status: harness.CompactionCompleted, Trigger: "manual", Before: 15, After: 2903, Update: true}
	type turn struct {
		lines []string
		tr    string
	}
	block := func(kind, text string) string { return "### " + kind + "\n\n" + text + "\n\n" }
	for _, tt := range []struct {
		name string
		// before, during and after are what the session hears before its
		// first turn, during it and between it and the second.
		before, during, after []harness.Compaction
		want                  []turn
	}{
		{"in one turn", nil, []harness.Compaction{bare, update}, nil, []turn{
			{[]string{"looprail:" + update.Line(), "message:Done."}, block("looprail", update.Line()) + block("message", "Done.")},
			{nil, ""},
		}},
		{"both before a turn", []harness.Compaction{bare, update}, nil, nil, []turn{
			{[]string{"looprail:" + update.Line(), "message:Done."}, block("looprail", update.Line()) + block("message", "Done.")},
			{nil, ""},
		}},
		{"the end before a turn and the update in it", []harness.Compaction{bare}, []harness.Compaction{update}, nil, []turn{
			{[]string{"looprail:" + update.Line(), "message:Done."}, block("looprail", update.Line()) + block("message", "Done.")},
			{nil, ""},
		}},
		{"the update after its turn", nil, []harness.Compaction{bare}, []harness.Compaction{update}, []turn{
			{[]string{"looprail:" + bare.Line(), "message:Done."}, block("looprail", bare.Line()) + block("message", "Done.")},
			{nil, ""},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			s := &session{}
			var got []turn
			run := func(name string, during []harness.Compaction, last bool) {
				tr, err := newTranscript(filepath.Join(dir, name), func(s string) string { return s }, 0)
				if err != nil {
					t.Fatal(err)
				}
				var lines []operator.TurnLine
				tr.live = func(n int, kind, text string) { lines = append(lines, operator.TurnLine{N: n, Kind: kind, Text: text}) }
				ts := &turnState{tr: tr}
				s.setCurrent(ts)
				for _, c := range during {
					s.compacted(c)
				}
				if !last {
					s.hear("message", "Done.", true)
				}
				s.setCurrent(nil)
				tr.close()
				b, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				var texts []string
				for _, l := range operator.ParseLines(linesJSON(t, lines)) {
					texts = append(texts, l.Kind+":"+l.Text)
				}
				got = append(got, turn{texts, string(b)})
			}
			for _, c := range tt.before {
				s.compacted(c)
			}
			run("1.md", tt.during, false)
			for _, c := range tt.after {
				s.compacted(c)
			}
			run("2.md", nil, true)
			if len(got) != len(tt.want) {
				t.Fatalf("turns %+v, want %+v", got, tt.want)
			}
			for i := range got {
				if !slices.Equal(got[i].lines, tt.want[i].lines) || got[i].tr != tt.want[i].tr {
					t.Errorf("turn %d: lines %q, transcript %q; want %q, %q", i+1, got[i].lines, got[i].tr, tt.want[i].lines, tt.want[i].tr)
				}
			}
		})
	}
}

// TestReplacingABlockKeepsTheOnesAfterIt replaces a line between other
// blocks with a shorter one, then a longer one with a secret, and finds the transcript
// holds each block once, in order, hidden.
func TestReplacingABlockKeepsTheOnesAfterIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.md")
	tr, err := newTranscript(path, func(s string) string { return strings.ReplaceAll(s, "s3cret", "[hidden]") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	tr.add("message", "Before.", true)
	n := tr.add("looprail", "compaction completed", false)
	tr.add("message", "After", true)
	tr.add("message", ".", true)
	tr.add("tool", "read f.txt", false)
	tr.replace(n, "looprail", "compaction failed")
	tr.add("thought", "Then.", true)
	tr.replace(n, "looprail", "compaction completed (s3cret): 15 to 2903 tokens in 0.1s")
	tr.close()
	tr.replace(n, "looprail", "after the close")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "### message\n\nBefore.\n\n### looprail\n\ncompaction completed ([hidden]): 15 to 2903 tokens in 0.1s\n\n### message\n\nAfter.\n\n### tool\n\nread f.txt\n\n### thought\n\nThen.\n\n"
	if string(b) != want {
		t.Errorf("transcript %q, want %q", b, want)
	}
}

// TestATranscriptWhoseWriteFailsStopsWritingIt replaces a block once the
// transcript's file is read-only: the failure is told once, the file and
// where its blocks are stay as they were, and live still hears every line,
// the replaced one under its own number.
func TestATranscriptWhoseWriteFailsStopsWritingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.md")
	tr, err := newTranscript(path, func(s string) string { return s }, 0)
	if err != nil {
		t.Fatal(err)
	}
	var heard []string
	tr.live = func(n int, kind, text string) { heard = append(heard, fmt.Sprintf("%d %s", n, text)) }
	var failures []error
	tr.failed = func(err error) { failures = append(failures, err) }
	tr.add("message", "Before.", false)
	n := tr.add("looprail", "compaction completed", false)
	tr.add("tool", "read f.txt", false)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	blocks, size := slices.Clone(tr.blocks), tr.size
	writable := tr.f
	defer writable.Close()
	if tr.f, err = os.Open(path); err != nil {
		t.Fatal(err)
	}
	tr.replace(n, "looprail", "compaction failed")
	tr.add("thought", "Then.", false)
	tr.replace(0, "message", "Instead.")
	tr.close()
	if len(failures) != 1 {
		t.Errorf("failures told %v, want one", failures)
	}
	if !slices.Equal(tr.blocks, blocks) || tr.size != size {
		t.Errorf("blocks %v of %d bytes, want %v of %d", tr.blocks, tr.size, blocks, size)
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Errorf("transcript %q, %v; want %q", after, err, before)
	}
	want := []string{"0 Before.", "1 compaction completed", "2 read f.txt", "1 compaction failed", "3 Then.", "0 Instead."}
	if !slices.Equal(heard, want) {
		t.Errorf("live heard %q, want %q", heard, want)
	}
}

// linesJSON is lines as lines.jsonl holds them.
func linesJSON(t *testing.T, lines []operator.TurnLine) []byte {
	t.Helper()
	var b []byte
	for _, l := range lines {
		j, err := json.Marshal(l)
		if err != nil {
			t.Fatal(err)
		}
		b = append(append(b, j...), '\n')
	}
	return b
}
