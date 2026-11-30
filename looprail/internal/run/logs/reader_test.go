package logs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func texts(recs []Record) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = r.Text
	}
	return out
}

func ptr(n int) *int { return &n }

func oneOf(values ...string) OneOf { return OneOf{Values: values} }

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
		p, err := Search(dir, Query{Filter: f, Before: before, Limit: limit}, opts...)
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
	all, err := All(dir, OnlyProducer(RunProducer))
	if err != nil {
		t.Fatal(err)
	}
	if got := texts(all); !slices.Equal(got, []string{"0", "2", "4", "6", "8", "10", "12"}) {
		t.Errorf("all of the run %v", got)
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
	for _, q := range []Query{{Before: "nonsense!"}, {After: "nonsense!"}, {Around: "bm9uc2Vuc2U"}, {Before: ID(pages[0][0]), After: ID(pages[0][1])}} {
		if _, err := Search(dir, q); !errors.Is(err, ErrCursor) {
			t.Errorf("%+v gives %v", q, err)
		}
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
	nested := open(t, filepath.Join(dir, "steps", "probes", "0", "items", "2", "run"), nil)
	nested.Step("probe", 1, ptr(2), nil).Write(Entry{Source: SourceShell, Kind: KindOutput, Text: "probe 2"})
	closeLog(t, nested)

	for _, c := range []struct {
		f    Filter
		want []string
	}{
		{Filter{Text: "failed"}, []string{"failed", "Tests FAILED here"}},
		{Filter{Source: oneOf(SourceShell)}, []string{"probe 2", "exit 1", "go test ./..."}},
		{Filter{Kind: oneOf(KindStep)}, []string{"failed", "running"}},
		{Filter{Step: "code", Source: oneOf(SourceLooprail)}, []string{"failed", "running"}},
		{Filter{Step: "cod"}, nil},
		{Filter{Step: "code", Kind: oneOf(KindThought), Text: "tests"}, []string{"Tests FAILED here"}},
		{Filter{Source: oneOf(SourceHuman, SourceAgent)}, []string{"retry", "Tests FAILED here"}},
		{Filter{Source: OneOf{Values: []string{SourceLooprail, SourceShell}, Not: true}}, []string{"retry", "Tests FAILED here"}},
		{Filter{Kind: OneOf{Values: []string{KindStep}, Not: true}}, []string{"probe 2", "retry", "Tests FAILED here", "exit 1", "go test ./..."}},
		{Filter{Kind: OneOf{Values: []string{KindStep, KindCall, KindResult}, Not: true}, Source: oneOf(SourceShell)}, []string{"probe 2"}},
		{Filter{Loop: ptr(1)}, []string{"probe 2"}},
		{Filter{Item: ptr(2)}, []string{"probe 2"}},
		{Filter{Item: ptr(0)}, nil},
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

// The loops of a looprail step each have their run folder: the readers
// give their records one step, and tell them apart by their loop paths,
// which a filter picks one loop by.
func TestReadersTellALooprailStepsLoopsApart(t *testing.T) {
	dir := t.TempDir()
	for loop := 1; loop <= 3; loop++ {
		l := open(t, filepath.Join(dir, "steps", "w", fmt.Sprint(loop), "items", "0", "run"), nil)
		l.Step("x", 1, nil, nil).Write(Entry{Source: SourceAgent, Kind: KindMessage, Text: fmt.Sprintf("loop %d", loop)})
		l.Run(nil).Write(Entry{Source: SourceLooprail, Kind: KindStep, Text: fmt.Sprintf("run %d", loop)})
		closeLog(t, l)
	}
	var got []string
	for _, r := range tail(t, dir, 100) {
		got = append(got, r.Step+" "+r.LoopPath+" "+r.Text)
	}
	slices.Sort(got)
	want := []string{"w[0] w@1[0] run 1", "w[0] w@2[0] run 2", "w[0] w@3[0] run 3", "w[0]/x w@1[0]/x loop 1", "w[0]/x w@2[0]/x loop 2", "w[0]/x w@3[0]/x loop 3"}
	if !slices.Equal(got, want) {
		t.Errorf("records %v, want %v", got, want)
	}
	if pages := search(t, dir, Filter{Step: "w@2[0]/x"}, 10); len(pages) != 1 || !slices.Equal(texts(pages[0]), []string{"loop 2"}) {
		t.Errorf("search of loop 2's x: %v", pages)
	}
	if pages := search(t, dir, Filter{Step: "w[0]/x"}, 10); len(pages) != 1 || len(pages[0]) != 3 {
		t.Errorf("search of every loop's x: %v", pages)
	}
	for _, f := range files(t, dir) {
		for _, line := range lines(t, f) {
			if strings.Contains(line, "loop_path") {
				t.Errorf("a file holds a loop path: %s", line)
			}
		}
	}
}

func TestReadersSkipBadLinesAndMissingLogs(t *testing.T) {
	dir := t.TempDir()
	if recs := tail(t, dir, 10); len(recs) != 0 {
		t.Fatalf("records %+v", recs)
	}
	if p, err := Search(filepath.Join(dir, "missing"), Query{Limit: 10}); err != nil || len(p.Records) != 0 || p.Before != "" {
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

// A scan reads each producer's files at a different instant, so it can
// miss a record one producer wrote after its file was read, yet see a
// later one of another producer. The follower holds the later one back
// until the earlier turns up, or until a scan that began after both were
// written.
func TestTheFollowerHandsOverTwoProducersRecordsInSeqOrder(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	run, code := l.Run(nil), l.Step("code", 1, nil, nil)
	run.Write(Entry{Text: "1"})
	f := newFollower(dir, readOptions(nil))
	if _, err := f.scan(true); err != nil {
		t.Fatal(err)
	}
	run.Write(Entry{Text: "2"})
	run.Write(Entry{Text: "3"})
	code.Write(Entry{Text: "4"})
	closeLog(t, l)

	// The scan reads the run's file once 2 is in it, but before 3 is.
	runFile := filepath.Join(dir, "logs", "0001", RunProducer, fileName(1))
	whole, err := os.ReadFile(runFile)
	if err != nil {
		t.Fatal(err)
	}
	cut := whole[:bytes.LastIndexByte(whole[:len(whole)-1], '\n')+1]
	if err := os.WriteFile(runFile, cut, 0o644); err != nil {
		t.Fatal(err)
	}
	poll := func() []string {
		t.Helper()
		found, err := f.poll()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range found {
			out = append(out, e.rec.Text)
		}
		return out
	}
	if got := poll(); !slices.Equal(got, []string{"2"}) {
		t.Errorf("first poll %v, want 2 alone, with 4 held until 3 is read", got)
	}
	if err := os.WriteFile(runFile, whole, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := poll(); !slices.Equal(got, []string{"3", "4"}) {
		t.Errorf("second poll %v", got)
	}
	if got := poll(); len(got) != 0 {
		t.Errorf("third poll %v", got)
	}
}

// A record whose seq follows no record read, as when a filter leaves the
// others out, waits for one scan more, and one Read still hands it over.
func TestTheFollowerHandsOverARecordAfterAGap(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	l.Step("code", 1, nil, nil).Write(Entry{Text: "step"})
	l.Run(nil).Write(Entry{Text: "run"})
	closeLog(t, l)
	f := newFollower(dir, readOptions([]ReadOption{OnlyProducer(RunProducer)}))
	if found, err := f.poll(); err != nil || len(found) != 0 {
		t.Errorf("first poll %+v %v, want the record held", found, err)
	}
	if found, err := f.poll(); err != nil || len(found) != 1 || found[0].rec.Text != "run" {
		t.Errorf("second poll %+v %v", found, err)
	}
	recs, err := NewFollower(dir, OnlyProducer(RunProducer)).Read()
	if err != nil || !slices.Equal(texts(recs), []string{"run"}) {
		t.Errorf("read %+v %v", recs, err)
	}
}

func searchPage(t *testing.T, dir string, q Query, opts ...ReadOption) Page {
	t.Helper()
	p, err := Search(dir, q, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSearchWalksBothWaysWithNoGapOrRepeat(t *testing.T) {
	dir := t.TempDir()
	twoSessions(t, dir)
	for _, f := range []Filter{{}, {Source: oneOf(SourceAgent)}} {
		all := slices.Concat(search(t, dir, f, 0)...)
		if got := texts(slices.Concat(search(t, dir, f, 3)...)); !slices.Equal(got, texts(all)) {
			t.Errorf("%+v: walked older %v, want %v", f, got, texts(all))
		}
		if first := searchPage(t, dir, Query{Filter: f, Limit: 3}); first.After != "" || first.Before != ID(first.Records[2]) {
			t.Errorf("%+v: the newest page's after %q, before %q", f, first.After, first.Before)
		}
		oldest := all[len(all)-1]
		walked := []Record{oldest}
		q := Query{Filter: f, After: ID(oldest), Limit: 3}
		for range 100 {
			p := searchPage(t, dir, q)
			if older := searchPage(t, dir, Query{Filter: f, Before: p.Before, Limit: 1}); len(older.Records) != 1 || ID(older.Records[0]) != ID(walked[0]) {
				t.Fatalf("%+v: before the page after %s is %v", f, walked[0].Text, texts(older.Records))
			}
			walked = append(p.Records, walked...)
			if p.After == "" {
				break
			}
			if p.After != ID(p.Records[0]) {
				t.Fatalf("%+v: after %q is not the newest record's id", f, p.After)
			}
			q.After = p.After
		}
		if !slices.Equal(texts(walked), texts(all)) {
			t.Errorf("%+v: walked newer %v, want %v", f, texts(walked), texts(all))
		}
	}
}

func TestSearchAroundARecord(t *testing.T) {
	dir := t.TempDir()
	twoSessions(t, dir)
	all := slices.Concat(search(t, dir, Filter{}, 0)...)
	at := func(i int) Record { return all[len(all)-1-i] }
	for _, c := range []struct {
		f             Filter
		around, limit int
		want          []string
		older, newer  bool
	}{
		{Filter{}, 7, 5, []string{"9", "8", "7", "6", "5"}, true, true},
		{Filter{}, 7, 1, []string{"7"}, true, true},
		{Filter{Source: oneOf(SourceLooprail)}, 7, 4, []string{"10", "8", "6", "4"}, true, true},
		{Filter{}, 12, 6, []string{"13", "12", "11", "10", "9", "8"}, true, false},
		{Filter{}, 1, 6, []string{"5", "4", "3", "2", "1", "0"}, false, true},
		{Filter{}, 7, 100, numbersDown(0, 14), false, false},
	} {
		p := searchPage(t, dir, Query{Filter: c.f, Around: ID(at(c.around)), Limit: c.limit})
		if got := texts(p.Records); !slices.Equal(got, c.want) {
			t.Errorf("around %d of %+v: %v, want %v", c.around, c.f, got, c.want)
			continue
		}
		if (p.Before != "") != c.older || c.older && p.Before != ID(p.Records[len(p.Records)-1]) {
			t.Errorf("around %d of %+v: before %q", c.around, c.f, p.Before)
		}
		if (p.After != "") != c.newer || c.newer && p.After != ID(p.Records[0]) {
			t.Errorf("around %d of %+v: after %q", c.around, c.f, p.After)
		}
	}
}

func numbersDown(from, to int) []string {
	out := numbers(from, to)
	slices.Reverse(out)
	return out
}

func TestSearchCountsEveryMatchUpToTheCap(t *testing.T) {
	dir := t.TempDir()
	twoSessions(t, dir)
	newest := searchPage(t, dir, Query{Limit: 1})
	agent := Filter{Source: oneOf(SourceAgent)}
	if p := searchPage(t, dir, Query{Filter: agent, Before: ID(newest.Records[0]), Limit: 2, Count: true}); p.Count != 7 || p.Capped || len(p.Records) != 2 {
		t.Errorf("count of the agent's records %d, capped %v, %d records", p.Count, p.Capped, len(p.Records))
	}
	if p := searchPage(t, dir, Query{Limit: 2, Count: true}, withCountCap(14)); p.Count != 14 || p.Capped {
		t.Errorf("count at the cap %d, capped %v", p.Count, p.Capped)
	}
	if p := searchPage(t, dir, Query{Limit: 2, Count: true}, withCountCap(5)); p.Count != 5 || !p.Capped || !slices.Equal(texts(p.Records), []string{"13", "12"}) {
		t.Errorf("count past the cap %d, capped %v, records %v", p.Count, p.Capped, texts(p.Records))
	}
	if p := searchPage(t, dir, Query{Limit: 2}); p.Count != 0 || p.Capped {
		t.Errorf("count %d without asking", p.Count)
	}
}

func TestSearchFindsNestedRecordsAgainAroundTheirID(t *testing.T) {
	dir := t.TempDir()
	write := func(sub, step string, n int) {
		l := open(t, filepath.Join(dir, filepath.FromSlash(sub)), nil)
		w := l.Step(step, 0, nil, nil)
		for i := range n {
			w.Write(Entry{Source: SourceAgent, Kind: KindMessage, Text: fmt.Sprintf("%s %s %d", sub, step, i)})
		}
		closeLog(t, l)
	}
	write("", "code", 3)
	write("steps/outer/0/items/1/run", "mid", 2)
	write("steps/outer/0/items/1/run/steps/inner/0/items/2/run", "probe", 3)
	write("steps/sub/0/run", "inner", 1)
	write("steps/sub/1/run", "inner", 1)
	write("", "code", 2)

	all := slices.Concat(search(t, dir, Filter{}, 0)...)
	if len(all) != 12 {
		t.Fatalf("records %v", texts(all))
	}
	ids := map[string]bool{}
	var deep, loops []Record
	for _, r := range all {
		if ids[ID(r)] {
			t.Errorf("%q shares its id", r.Text)
		}
		ids[ID(r)] = true
		switch r.Step {
		case "outer[1]/inner[2]/probe":
			deep = append(deep, r)
		case "sub/inner":
			loops = append(loops, r)
		}
		p := searchPage(t, dir, Query{Around: ID(r), Limit: 3})
		if !slices.ContainsFunc(p.Records, func(o Record) bool { return ID(o) == ID(r) }) {
			t.Errorf("around %q: %v", r.Text, texts(p.Records))
		}
	}
	if len(deep) != 3 {
		t.Errorf("records two levels deep %v", texts(deep))
	}
	if len(loops) != 2 || loops[0].Seq != loops[1].Seq || ID(loops[0]) == ID(loops[1]) {
		t.Errorf("the two loops' records %+v", loops)
	}
	if p := searchPage(t, dir, Query{Around: ID(deep[1]), Limit: 3}); !slices.Equal(texts(p.Records), texts(deep)) {
		t.Errorf("around the middle deep record %v, want %v", texts(p.Records), texts(deep))
	}
}

func TestOnlySessionReadsOneSessionOfAProducer(t *testing.T) {
	dir := t.TempDir()
	for _, text := range []string{"first session", "second session"} {
		l, err := Open(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		w := l.Step("code", 1, nil, nil)
		w.Write(Entry{Source: SourceAgent, Kind: KindMessage, Text: text})
		w.Close()
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for session, want := range map[int][]string{1: {"first session"}, 2: {"second session"}} {
		recs, err := Tail(dir, 10, OnlySession(session), OnlyProducer("code~1"))
		if err != nil {
			t.Fatal(err)
		}
		if got := texts(recs); !slices.Equal(got, want) {
			t.Errorf("session %d holds %q, want %q", session, got, want)
		}
	}
}
