package live

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

func TestOfSortsEachRecordKind(t *testing.T) {
	for _, c := range []struct {
		source, kind   string
		wantKind, want string
		ok             bool
	}{
		{logs.SourceAgent, logs.KindThought, Thought, "x", true},
		{logs.SourceAgent, logs.KindMessage, Message, "x", true},
		{logs.SourceAgent, logs.KindCall, Tool, "call: x", true},
		{logs.SourceShell, logs.KindCall, Command, "x", true},
		{logs.SourceAgent, logs.KindResult, Tool, "x", true},
		{logs.SourceShell, logs.KindResult, "", "", false},
		{logs.SourceShell, logs.KindOutput, Log, "x", true},
		{logs.SourceShell, logs.KindStderr, Log, "x", true},
		{logs.SourceAgent, logs.KindFile, File, "x", true},
		{logs.SourceLooprail, logs.KindStep, "", "", false},
		{logs.SourceOperator, logs.KindOperator, "", "", false},
	} {
		kind, text, ok := Of(logs.Record{Source: c.source, Kind: c.kind, Text: "x"})
		if kind != c.wantKind || text != c.want || ok != c.ok {
			t.Errorf("%s %s is %q %q %v, want %q %q %v", c.source, c.kind, kind, text, ok, c.wantKind, c.want, c.ok)
		}
	}
}

func TestAFailedToolCallShowsItsErrorUnderItsLine(t *testing.T) {
	r := logs.Record{Source: logs.SourceAgent, Kind: logs.KindResult, Text: "failed: state_set",
		Data: []byte(`{"id":"s","added":0,"removed":0,"error":"refused\nread-only"}`)}
	if _, text, _ := Of(r); text != "failed: state_set\nrefused\nread-only" {
		t.Errorf("the live line is %q", text)
	}
	if got := Lines(r); !slices.Equal(got, []string{"failed: state_set", "refused", "read-only"}) {
		t.Errorf("the lines are %q", got)
	}
	if got := Summary(r); got != "failed: state_set: refused" {
		t.Errorf("the summary is %q", got)
	}
	r.Data = []byte(`{"id":"s","added":0,"removed":0}`)
	if got := Lines(r); !slices.Equal(got, []string{"failed: state_set"}) {
		t.Errorf("the lines of a result with no error are %q", got)
	}
}

func TestTheBoundsCutTextAndLines(t *testing.T) {
	long := strings.Repeat("a", TextBound) + "end"
	if got := Tail(long); len(got) != TextBound || !strings.HasSuffix(got, "end") {
		t.Errorf("the tail of %d bytes keeps %d, ending %q", len(long), len(got), got[len(got)-3:])
	}
	if got := Tail("short"); got != "short" {
		t.Errorf("a short text's tail is %q", got)
	}
	wide := strings.Repeat("é", SummaryWidth+5)
	if got := Summary(logs.Record{Text: "  " + wide + "\nnext"}); got != strings.Repeat("é", SummaryWidth)+"…" {
		t.Errorf("the summary is %q", got)
	}
	if got := Summary(logs.Record{Text: "first\nsecond"}); got != "first" {
		t.Errorf("the summary of two lines is %q", got)
	}
	if got := Lines(logs.Record{Text: "one\ntwo\n"}); !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("the lines are %q", got)
	}
	if got := Last([]int{1, 2, 3, 4}, 2); !slices.Equal(got, []int{3, 4}) {
		t.Errorf("the last 2 are %v", got)
	}
	if got := Last([]int{1, 2}, 0); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("a bound of 0 keeps %v", got)
	}
}
