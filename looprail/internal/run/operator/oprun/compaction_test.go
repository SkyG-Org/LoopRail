package oprun

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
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
