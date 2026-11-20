package logs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

func texts(recs []Record) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.Text
	}
	return out
}

func numbers(from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprint(i))
	}
	return out
}

// twoSessions writes records 0 to 9 into split files in session 1 and 10
// to 13 in session 2, alternating between the run and a step.
func twoSessions(t *testing.T, dir string) {
	t.Helper()
	write := func(from, to int) {
		l := open(t, dir, nil, withCaps(3, 1<<20))
		run, code := l.Run(nil), l.Step("code", 0, nil, nil)
		for i := from; i < to; i++ {
			w, src := run, SourceLooprail
			if i%2 == 1 {
				w, src = code, SourceAgent
			}
			w.Write(Entry{Source: src, Kind: KindCall, Text: fmt.Sprint(i)})
		}
		closeLog(t, l)
	}
	write(0, 10)
	write(10, 14)
	if n := len(files(t, dir)); n < 6 {
		t.Fatalf("%d files", n)
	}
}

func tail(t *testing.T, dir string, n int, opts ...ReadOption) []Record {
	t.Helper()
	recs, err := Tail(dir, n, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func search(t *testing.T, dir string, f Filter, limit int, opts ...ReadOption) [][]Record {
	t.Helper()
	var pages [][]Record
	before := ""
	for range 100 {
		p, err := Search(dir, f, before, limit, opts...)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Records) > 0 {
			pages = append(pages, p.Records)
		}
		if p.Before == "" {
			return pages
		}
		before = p.Before
	}
	t.Fatal("search never ends")
	return nil
}

func TestTailReadsAcrossSplitsAndSessions(t *testing.T) {
	dir := t.TempDir()
	twoSessions(t, dir)
	if got := texts(tail(t, dir, 100)); !slices.Equal(got, numbers(0, 14)) {
		t.Errorf("tail %v", got)
	}
	if got := texts(tail(t, dir, 3)); !slices.Equal(got, numbers(11, 14)) {
		t.Errorf("tail 3 %v", got)
	}
	if got := texts(tail(t, dir, 3, OnlyProducer(RunProducer))); !slices.Equal(got, []string{"8", "10", "12"}) {
		t.Errorf("tail of the run %v", got)
	}
}

func TestSearchPagesNewestFirst(t *testing.T) {
	dir := t.TempDir()
	twoSessions(t, dir)
	pages := search(t, dir, Filter{}, 4)
	if len(pages) != 4 || len(pages[0]) != 4 || len(pages[3]) != 2 {
		t.Fatalf("pages %v", pages)
	}
	got := texts(slices.Concat(pages...))
	want := numbers(0, 14)
	slices.Reverse(want)
	if !slices.Equal(got, want) {
		t.Errorf("search %v", got)
	}
	if _, err := Search(dir, Filter{}, "nonsense!", 4); !errors.Is(err, ErrCursor) {
		t.Errorf("a bad cursor gives %v", err)
	}
}

func TestSearchFilters(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	run, code := l.Run(nil), l.Step("code", 0, nil, nil)
	run.Write(Entry{Source: SourceLooprail, Kind: KindStep, Step: "code", Text: "running"})
	code.Write(Entry{Source: SourceShell, Kind: KindCall, Text: "go test ./..."})
	code.Write(Entry{Source: SourceShell, Kind: KindResult, Text: "exit 1"})
	code.Thought("Tests FAILED here")
	code.Close()
	run.Write(Entry{Source: SourceLooprail, Kind: KindStep, Step: "code", Text: "failed"})
	run.Write(Entry{Source: SourceHuman, Kind: KindAnswer, Text: "retry"})
	closeLog(t, l)

	for _, c := range []struct {
		f    Filter
		want []string
	}{
		{Filter{Text: "failed"}, []string{"failed", "Tests FAILED here"}},
		{Filter{Source: SourceShell}, []string{"exit 1", "go test ./..."}},
		{Filter{Kind: KindStep}, []string{"failed", "running"}},
		{Filter{Step: "code", Source: SourceLooprail}, []string{"failed", "running"}},
		{Filter{Step: "cod"}, nil},
		{Filter{Step: "code", Kind: KindThought, Text: "tests"}, []string{"Tests FAILED here"}},
	} {
		if got := texts(slices.Concat(search(t, dir, c.f, 1)...)); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.f, got, c.want)
		}
	}
}

func TestFilterMatchesNestedSteps(t *testing.T) {
	f := Filter{Step: "checks"}
	for step, want := range map[string]bool{"checks": true, "checks[1]/probe": true, "checks/probe": true, "checksum": false, "": false} {
		if got := f.Match(Record{Step: step}); got != want {
			t.Errorf("%q: %v", step, got)
		}
	}
}

func TestReadersPrefixNestedRunFolders(t *testing.T) {
	dir := t.TempDir()
	write := func(sub string, steps ...string) {
		l := open(t, filepath.Join(dir, filepath.FromSlash(sub)), nil)
		for _, s := range steps {
			if s == "" {
				l.Run(nil).Write(Entry{Source: SourceLooprail, Kind: KindStep, Text: sub})
			} else {
				l.Step(s, 0, nil, nil).Write(Entry{Source: SourceAgent, Kind: KindMessage, Text: sub})
			}
		}
		closeLog(t, l)
	}
	write("", "code")
	write("steps/checks/0/items/1/run", "probe")
	write("steps/checks/0/items/1/run/steps/deep/2/run", "")
	write("steps/sub%2Fflow/0/run", "", "inner")
	if err := os.MkdirAll(filepath.Join(dir, "steps", "plain", "0"), 0o755); err != nil {
		t.Fatal(err)
	}

	var got []string
	for _, r := range tail(t, dir, 100) {
		got = append(got, r.Step)
	}
	slices.Sort(got)
	want := []string{"checks[1]/deep", "checks[1]/probe", "code", "sub/flow", "sub/flow/inner"}
	if !slices.Equal(got, want) {
		t.Errorf("steps %v, want %v", got, want)
	}
	if recs := tail(t, dir, 100, NoNested()); len(recs) != 1 || recs[0].Step != "code" {
		t.Errorf("no nested %+v", recs)
	}
	run := tail(t, dir, 100, OnlyProducer(RunProducer))
	if len(run) != 2 || run[0].Step != "checks[1]/deep" || run[1].Step != "sub/flow" {
		t.Errorf("run producers %+v", run)
	}
	pages := search(t, dir, Filter{Step: "checks[1]"}, 1)
	if len(pages) != 2 {
		t.Errorf("search of checks[1]: %v", pages)
	}
}

func TestReadersSkipBadLinesAndMissingLogs(t *testing.T) {
	dir := t.TempDir()
	if recs := tail(t, dir, 10); len(recs) != 0 {
		t.Fatalf("records %+v", recs)
	}
	if p, err := Search(filepath.Join(dir, "missing"), Filter{}, "", 10); err != nil || len(p.Records) != 0 || p.Before != "" {
		t.Fatalf("page %+v, %v", p, err)
	}
	l := open(t, dir, nil)
	l.Run(nil).Write(Entry{Text: "good"})
	closeLog(t, l)
	f, err := os.OpenFile(files(t, dir)[0], os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("garbage\nnull\n[1]\n\n")
	f.Close()
	if got := texts(tail(t, dir, 10)); !slices.Equal(got, []string{"good"}) {
		t.Errorf("tail %v", got)
	}
}

func follow(t *testing.T, dir string, opts ...ReadOption) *observed {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := Follow(ctx, dir, append(opts, withPoll(5*time.Millisecond))...)
	if err != nil {
		t.Fatal(err)
	}
	seen := &observed{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for r := range ch {
			seen.add(r)
		}
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("follow never stopped")
		}
	})
	return seen
}

func TestFollowReadsAcrossSplitsAndSessions(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil, withCaps(3, 1<<20))
	l.Run(nil).Write(Entry{Text: "before"})
	seen := follow(t, dir)
	w := l.Step("code", 0, nil, nil)
	for i := range 7 {
		w.Write(Entry{Text: fmt.Sprint(i)})
	}
	waitfor.WaitFor(t, "the first session", func() bool { return len(seen.all()) == 7 })
	closeLog(t, l)

	l = open(t, dir, nil, withCaps(3, 1<<20))
	run := l.Run(nil)
	for i := 7; i < 12; i++ {
		run.Write(Entry{Text: fmt.Sprint(i)})
	}
	nested := open(t, filepath.Join(dir, "steps", "sub", "0", "run"), nil)
	nested.Step("inner", 0, nil, nil).Write(Entry{Text: "12"})
	closeLog(t, nested)
	closeLog(t, l)

	waitfor.WaitFor(t, "every record", func() bool { return len(seen.all()) == 13 })
	got := seen.all()
	if !slices.Equal(texts(got[:12]), numbers(0, 12)) {
		t.Errorf("followed %v", texts(got))
	}
	if got[12].Step != "sub/inner" {
		t.Errorf("nested record %+v", got[12])
	}
}

func TestFollowNarrowsToOneProducer(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	seen := follow(t, dir, OnlyProducer(RunProducer), NoNested())
	l.Step("code", 0, nil, nil).Write(Entry{Text: "step"})
	l.Run(nil).Write(Entry{Text: "run"})
	nested := open(t, filepath.Join(dir, "steps", "sub", "0", "run"), nil)
	nested.Run(nil).Write(Entry{Text: "nested"})
	closeLog(t, nested)
	l.Run(nil).Write(Entry{Text: "last"})
	waitfor.WaitFor(t, "the run's records", func() bool { return len(seen.all()) == 2 })
	closeLog(t, l)
	if got := strings.Join(texts(seen.all()), ","); got != "run,last" {
		t.Errorf("followed %s", got)
	}
}

func TestFollowerReadsFromTheStartEachRecordOnce(t *testing.T) {
	dir := t.TempDir()
	f := NewFollower(dir)
	read := func() []string {
		t.Helper()
		recs, err := f.Read()
		if err != nil {
			t.Fatal(err)
		}
		return texts(recs)
	}
	if got := read(); len(got) != 0 {
		t.Fatalf("read %v before any log", got)
	}
	twoSessions(t, dir)
	if got := read(); !slices.Equal(got, numbers(0, 14)) {
		t.Errorf("first read %v", got)
	}
	l := open(t, dir, nil, withCaps(3, 1<<20))
	w := l.Step("code", 0, nil, nil)
	for i := 14; i < 18; i++ {
		w.Write(Entry{Text: fmt.Sprint(i)})
	}
	if got := read(); !slices.Equal(got, numbers(14, 18)) {
		t.Errorf("read in the new session %v", got)
	}
	w.Write(Entry{Text: "18"})
	closeLog(t, l)
	if got := read(); !slices.Equal(got, []string{"18"}) {
		t.Errorf("read after a split %v", got)
	}
	if got := read(); len(got) != 0 {
		t.Errorf("read %v with nothing new", got)
	}
}
