package operator

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestATurnsRecordIsWrittenHiddenAndReadBack(t *testing.T) {
	f := open(t)
	f.HideWith(func(s string) string { return strings.ReplaceAll(s, "s3cret", "[env.T]") })
	if turns, err := f.Turns(); err != nil || turns != nil {
		t.Fatalf("turns of a new folder %+v %v", turns, err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	var want []TurnRecord
	for _, r := range []TurnRecord{
		{ID: "t1", Kind: TurnAnswer, Ask: "is s3cret set?", Queued: now, Started: &now, Ended: &now, Outcome: OutcomeDone, Result: "s3cret is set"},
		{ID: "t2", Kind: TurnInvestigation, Step: "build", Queued: now, Started: &now},
	} {
		turn, err := f.NewTurn(r.Kind)
		if err != nil {
			t.Fatal(err)
		}
		r.N = turn.N
		if err := f.WriteTurn(r); err != nil {
			t.Fatal(err)
		}
		r.ID, r.Ask, r.Result = "", strings.ReplaceAll(r.Ask, "s3cret", "[env.T]"), strings.ReplaceAll(r.Result, "s3cret", "[env.T]")
		want = append(want, r)
	}
	if _, err := f.NewTurn(TurnNote); err != nil {
		t.Fatal(err)
	}
	got, err := f.Turns()
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("turns %+v %v, want %+v", got, err, want)
	}
	if b, err := os.ReadFile(filepath.Join(f.TurnDir(1), "turn.json")); err != nil || strings.Contains(string(b), "s3cret") {
		t.Errorf("turn.json %s %v", b, err)
	}
}

func TestATranscriptParsesIntoItsBlocks(t *testing.T) {
	text := "### thought\n\nLooking.\n### Not a kind\n\n### tool\n\ncall: log_read\n\n### message\n\nDone.\n\n"
	got := ParseTranscript(text)
	want := []TranscriptLine{{"thought", "Looking.\n### Not a kind"}, {"tool", "call: log_read"}, {"message", "Done."}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blocks %q, want %q", got, want)
	}
}
