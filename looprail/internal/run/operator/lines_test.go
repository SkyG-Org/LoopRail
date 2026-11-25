package operator

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A turn's lines are read as each was last written, in order, and a line
// still being written is left out.
func TestATurnsLinesAreReadAsLastWritten(t *testing.T) {
	f, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(TurnAnswer)
	if err != nil {
		t.Fatal(err)
	}
	l, err := f.OpenLines(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []TurnLine{{0, "thought", "Read"}, {1, "tool", "call: log_read"}, {0, "thought", "Reading the log."}} {
		if err := l.Append(line); err != nil {
			t.Fatal(err)
		}
	}
	l.Close()
	path := filepath.Join(f.TurnDir(turn.N), LinesFile)
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(`{"n":2,"kind":"mess`)
	w.Close()
	got, err := f.Lines(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	want := []TurnLine{{0, "thought", "Reading the log."}, {1, "tool", "call: log_read"}}
	if !slices.Equal(got, want) {
		t.Errorf("lines %+v, want %+v", got, want)
	}
	if TurnRel(turn.N) != "operator/turns/1" {
		t.Errorf("TurnRel %q", TurnRel(turn.N))
	}
}

// A turn's reply id goes with it through a context, and turn.json keeps
// neither it nor the turn's id.
func TestTurnJSONKeepsNoReply(t *testing.T) {
	if got := ReplyOf(WithReply(context.Background(), "r1")); got != "r1" {
		t.Errorf("ReplyOf %q", got)
	}
	if got := ReplyOf(context.Background()); got != "" {
		t.Errorf("ReplyOf with none %q", got)
	}
	f, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.NewTurn(TurnAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.WriteTurn(TurnRecord{ID: "t1", N: turn.N, Kind: TurnAnswer, Reply: "r1"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(f.TurnDir(turn.N), turnFile))
	if err != nil || strings.Contains(string(b), "r1") || strings.Contains(string(b), "t1") {
		t.Errorf("turn.json %s %v", b, err)
	}
}
