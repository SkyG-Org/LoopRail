package logs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func open(t *testing.T, dir string, observe func(Record), opts ...Option) *Log {
	t.Helper()
	l, err := Open(dir, observe, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func closeLog(t *testing.T, l *Log) {
	t.Helper()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
}

// files lists every log file under the run folder, in session, producer
// and number order.
func files(t *testing.T, dir string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "logs", "*", "*", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	return found
}

func lines(t *testing.T, file string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func written(t *testing.T, dir string) []Record {
	t.Helper()
	var out []Record
	for _, f := range files(t, dir) {
		for _, line := range lines(t, f) {
			var r Record
			if err := json.Unmarshal([]byte(line), &r); err != nil {
				t.Fatalf("%s: %q: %v", f, line, err)
			}
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Record) int { return int(a.Seq) - int(b.Seq) })
	return out
}

func ofKind(recs []Record, kind string) []Record {
	var out []Record
	for _, r := range recs {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

func joined(recs []Record) string {
	var b strings.Builder
	for _, r := range recs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func oneBlock(t *testing.T, recs []Record) {
	t.Helper()
	if len(recs) == 0 {
		t.Fatal("no records")
	}
	for _, r := range recs {
		if r.Block == "" || r.Block != recs[0].Block {
			t.Fatalf("blocks %q and %q differ", recs[0].Block, r.Block)
		}
	}
}

func TestEveryLineHoldsEveryKey(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	l.Run(nil).Write(Entry{})
	item := 2
	w := l.Step("review", 1, &item, nil)
	w.Write(Entry{Source: SourceShell, Kind: KindResult, Text: "exit 1", Data: ShellResultData{Index: 0, Exit: 1}})
	w.Write(Entry{Source: SourceAgent, Kind: KindTask, Data: TaskData(bgtask.Update{Kind: bgtask.KindSpawned, ID: "t1"})})
	w.Thought("hmm")
	w.Stderr("warning")
	closeLog(t, l)

	keys := []string{"v", "seq", "at", "session", "source", "kind", "step", "loop", "item", "block", "text", "data"}
	n := 0
	for _, f := range files(t, dir) {
		for _, line := range lines(t, f) {
			var m map[string]json.RawMessage
			if err := json.Unmarshal([]byte(line), &m); err != nil {
				t.Fatal(err)
			}
			for _, k := range keys {
				if _, ok := m[k]; !ok {
					t.Errorf("%s lacks %q", line, k)
				}
			}
			if len(m) != len(keys) || string(m["v"]) != "1" {
				t.Errorf("line %s", line)
			}
			n++
		}
	}
	if n != 5 {
		t.Fatalf("%d lines, want 5", n)
	}
	recs := written(t, dir)
	if r := recs[0]; r.Item != nil || string(r.Data) != "null" || r.Session != 1 || r.At.Location() != time.UTC {
		t.Errorf("empty record %+v", r)
	}
	if r := recs[1]; r.Step != "review" || r.Loop != 1 || r.Item == nil || *r.Item != 2 || string(r.Data) != `{"index":0,"exit":1}` {
		t.Errorf("step record %+v", r)
	}
	if got := filepath.Base(filepath.Dir(files(t, dir)[1])); got != "review~1~2" {
		t.Errorf("producer folder %q", got)
	}
}

func TestSeqRisesAcrossProducersAndSessions(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	run, code := l.Run(nil), l.Step("code", 0, nil, nil)
	for i := range 5 {
		run.Write(Entry{Source: SourceLooprail, Kind: KindStep, Text: fmt.Sprint(i)})
		code.Write(Entry{Source: SourceAgent, Kind: KindMessage, Text: fmt.Sprint(i)})
	}
	closeLog(t, l)

	l = open(t, dir, nil)
	if l.Session() != 2 {
		t.Fatalf("session %d", l.Session())
	}
	l.Step("code", 0, nil, nil).Write(Entry{Source: SourceAgent, Kind: KindMessage})
	closeLog(t, l)

	if _, err := os.Stat(filepath.Join(dir, "logs", "0002", "code~0", "000001.jsonl")); err != nil {
		t.Fatal(err)
	}
	recs := written(t, dir)
	if len(recs) != 11 {
		t.Fatalf("%d records", len(recs))
	}
	for i, r := range recs {
		if r.Seq != uint64(i+1) {
			t.Fatalf("record %d has seq %d", i, r.Seq)
		}
		if i > 0 && r.At.Before(recs[i-1].At) {
			t.Fatalf("record %d is older than the one before", i)
		}
	}
	if recs[10].Session != 2 {
		t.Errorf("last record in session %d", recs[10].Session)
	}
}

func TestTwoWritersOfOneProducerShareItsFolder(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	a, b := l.Step("code", 0, nil, nil), l.Step("code", 0, nil, nil)
	if a.Dir() != b.Dir() || !filepath.IsAbs(a.Dir()) {
		t.Fatalf("dirs %q and %q", a.Dir(), b.Dir())
	}
	a.Write(Entry{Text: "a"})
	a.Close()
	b.Write(Entry{Text: "b"})
	c := l.Step("code", 0, nil, nil)
	b.Close()
	c.Write(Entry{Text: "c"})
	closeLog(t, l)
	if f := files(t, dir); len(f) != 1 || len(lines(t, f[0])) != 3 {
		t.Fatalf("files %v", f)
	}
}

func TestFilesSplitAtTheLineCap(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil, withCaps(3, 1<<20))
	w := l.Run(nil)
	for i := range 7 {
		w.Write(Entry{Text: fmt.Sprint(i)})
	}
	closeLog(t, l)
	f := files(t, dir)
	if len(f) != 3 || filepath.Base(f[2]) != "000003.jsonl" {
		t.Fatalf("files %v", f)
	}
	for i, want := range []int{3, 3, 1} {
		if n := len(lines(t, f[i])); n != want {
			t.Errorf("%s has %d lines, want %d", f[i], n, want)
		}
	}
}

func TestFilesSplitAtTheByteCap(t *testing.T) {
	dir := t.TempDir()
	const limit = 600
	l := open(t, dir, nil, withCaps(1000, limit))
	w := l.Run(nil)
	for range 10 {
		w.Write(Entry{Text: strings.Repeat("x", 100)})
	}
	closeLog(t, l)
	f := files(t, dir)
	if len(f) < 3 {
		t.Fatalf("files %v", f)
	}
	total := 0
	for i, file := range f {
		if filepath.Base(file) != fileName(i+1) {
			t.Errorf("file %d is %s", i, file)
		}
		info, _ := os.Stat(file)
		if info.Size() > limit {
			t.Errorf("%s holds %d bytes", file, info.Size())
		}
		if i < len(f)-1 && info.Size()+int64(len(lines(t, file)[0]))+1 <= limit {
			t.Errorf("%s closed with room for another line", file)
		}
		total += len(lines(t, file))
	}
	if total != 10 {
		t.Errorf("%d lines", total)
	}
}

type observed struct {
	mu   sync.Mutex
	recs []Record
}

func (o *observed) add(r Record) {
	o.mu.Lock()
	o.recs = append(o.recs, r)
	o.mu.Unlock()
}

func (o *observed) all() []Record {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.recs)
}

func TestThoughtChunksFlushBySize(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil, withChunks(32, time.Hour, 8))
	w := l.Step("code", 0, nil, nil)
	var want strings.Builder
	for i := range 200 {
		word := fmt.Sprintf("wörd%d ", i)
		want.WriteString(word)
		w.Thought(word)
	}
	w.Message("done")
	closeLog(t, l)

	recs := written(t, dir)
	thoughts := ofKind(recs, KindThought)
	oneBlock(t, thoughts)
	if len(thoughts) > 80 || len(thoughts) < 2 {
		t.Errorf("%d thought records", len(thoughts))
	}
	for _, r := range thoughts[:len(thoughts)-1] {
		if len(r.Text) > 32 || len(r.Text) < 28 {
			t.Errorf("piece of %d bytes: %q", len(r.Text), r.Text)
		}
	}
	if got := joined(thoughts); got != want.String() {
		t.Errorf("thought %q, want %q", got, want.String())
	}
	if msgs := ofKind(recs, KindMessage); len(msgs) != 1 || msgs[0].Text != "done" || msgs[0].Block == thoughts[0].Block {
		t.Errorf("messages %+v", msgs)
	}
}

func TestThoughtChunksFlushByTimeAndAtTheEnd(t *testing.T) {
	dir := t.TempDir()
	var seen observed
	l := open(t, dir, seen.add, withChunks(1<<10, 20*time.Millisecond, 4))
	w := l.Step("code", 0, nil, nil)
	w.Thought("thinking about it")
	waitfor.WaitFor(t, "a timed flush", func() bool { return len(seen.all()) == 1 })
	if got := seen.all()[0].Text; got != "thinking abou" {
		t.Errorf("timed piece %q", got)
	}
	w.Thought(" more")
	w.Write(Entry{Source: SourceAgent, Kind: KindCall, Text: "edit"})
	closeLog(t, l)

	recs := written(t, dir)
	thoughts := ofKind(recs, KindThought)
	oneBlock(t, thoughts)
	if got := joined(thoughts); got != "thinking about it more" {
		t.Errorf("thought %q", got)
	}
	if last := recs[len(recs)-1]; last.Kind != KindCall {
		t.Errorf("last record %+v", last)
	}
}

func TestClosingAWriterEndsItsBlock(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil, withChunks(1<<10, time.Hour, 4))
	w := l.Step("code", 0, nil, nil)
	w.Message("all of it")
	w.Close()
	w.Message("after close")
	recs := written(t, dir)
	if len(recs) != 1 || recs[0].Text != "all of it" {
		t.Fatalf("records %+v", recs)
	}
}

func TestFailedOutputIsWrittenWhole(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	for i := 0; out.Len() < 3<<20; i++ {
		fmt.Fprintf(&out, "line %d of the output that failed\n", i)
	}
	out.WriteString(strings.Repeat("y", 10<<10))
	want := out.String()
	l := open(t, dir, nil)
	w := l.Step("checks", 0, nil, nil)
	w.Thought("before")
	if err := w.Output(Entry{Source: SourceShell, Data: ShellOutputData{Index: 2}}, &out); err != nil {
		t.Fatal(err)
	}
	closeLog(t, l)

	recs := written(t, dir)
	if recs[0].Kind != KindThought || recs[0].Text != "before" {
		t.Errorf("first record %+v", recs[0])
	}
	pieces := ofKind(recs, KindOutput)
	oneBlock(t, pieces)
	if got := joined(pieces); got != want {
		t.Fatalf("output of %d bytes, want %d", len(got), len(want))
	}
	if len(pieces) < 500 {
		t.Errorf("%d pieces", len(pieces))
	}
	for _, p := range pieces[:len(pieces)-4] {
		if !strings.HasSuffix(p.Text, "\n") || len(p.Text) > chunkSize || p.Source != SourceShell || string(p.Data) != `{"index":2}` {
			t.Fatalf("piece %q", p.Text)
		}
	}
}

func TestOutputFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(t.TempDir(), "out.log")
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := open(t, dir, nil)
	if err := l.Run(nil).OutputFile(Entry{Source: SourceAPI, Step: "fetch"}, path); err != nil {
		t.Fatal(err)
	}
	closeLog(t, l)
	recs := written(t, dir)
	if len(recs) != 1 || recs[0].Text != "one\ntwo\n" || recs[0].Step != "fetch" || recs[0].Kind != KindOutput {
		t.Fatalf("records %+v", recs)
	}
}

func TestStartOpensABlockItsResultCloses(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	w := l.Step("code", 0, nil, nil)
	w.Message("looking")
	block := w.Start(Entry{Source: SourceAgent, Kind: KindCall, Text: "Edit main.go", Data: AgentCallData{ID: "e-1", Name: "edit"}})
	w.Write(Entry{Source: SourceAgent, Kind: KindResult, Block: block, Text: "done: Edit main.go (+2 -1)", Data: AgentResultData{ID: "e-1", Added: 2, Removed: 1}})
	closeLog(t, l)
	if got := w.Start(Entry{Kind: KindCall}); got != "" {
		t.Errorf("a closed log gave the block %q", got)
	}

	recs := written(t, dir)
	if len(recs) != 3 || recs[0].Kind != KindMessage {
		t.Fatalf("records %+v", recs)
	}
	call, result := recs[1], recs[2]
	if block != fmt.Sprint(call.Seq) || call.Block != block || result.Block != block {
		t.Errorf("block %q, call %+v, result %+v", block, call, result)
	}
}

func TestHideHidesWhatAWriterWritesFromThenOn(t *testing.T) {
	const secret = "s3cr3t-v4lue"
	dir := t.TempDir()
	l := open(t, dir, nil)
	w := l.Step("code", 0, nil, nil)
	w.Stderr("before " + secret)
	w.Hide(strings.NewReplacer(secret, "[env.TOKEN]").Replace)
	w.Thought("the key is " + secret)
	w.Write(Entry{Source: SourceAgent, Kind: KindFile, Text: secret, Data: map[string]any{"k": secret}})
	w.Hide(nil)
	w.Stderr("after " + secret)
	closeLog(t, l)

	var got []string
	for _, r := range written(t, dir) {
		got = append(got, r.Text+" "+string(r.Data))
	}
	want := []string{"before " + secret + " null", "the key is [env.TOKEN] null", `[env.TOKEN] {"k":"[env.TOKEN]"}`, "after " + secret + " null"}
	if !slices.Equal(got, want) {
		t.Errorf("records %q", got)
	}
}

func TestSecretsAreHiddenEverywhere(t *testing.T) {
	const secret = "s3cr3t-v4lue"
	hide := strings.NewReplacer(secret, "[env.TOKEN]").Replace
	dir := t.TempDir()
	l := open(t, dir, nil, withChunks(8, time.Hour, len(secret)))
	run, w := l.Run(hide), l.Step("call", 0, nil, hide)
	run.Write(Entry{Source: SourceLooprail, Kind: KindStep, Step: "call", Text: "failed " + secret,
		Data: StepData{Status: "failed", Error: "auth " + secret, Tokens: &Tokens{In: 3}}})
	for _, part := range []string{"the key ", "is s3c", "r3t-v", "4lue and ", "again s3cr3t", "-v4lue"} {
		w.Thought(part)
	}
	w.Message("s3cr3t-")
	w.Message("v4lue")
	w.Write(Entry{Source: SourceAPI, Kind: KindCall, Text: "GET https://x/?k=" + secret, Data: map[string]any{"header": []any{secret}}})
	if err := w.Output(Entry{Source: SourceAPI}, strings.NewReader(strings.Repeat("a", 5)+secret+"\n")); err != nil {
		t.Fatal(err)
	}
	closeLog(t, l)

	for _, f := range files(t, dir) {
		data, _ := os.ReadFile(f)
		if strings.Contains(string(data), secret) || strings.Contains(string(data), "s3cr3t") {
			t.Errorf("%s shows the secret:\n%s", f, data)
		}
	}
	recs := written(t, dir)
	if got := joined(ofKind(recs, KindThought)); got != "the key is [env.TOKEN] and again [env.TOKEN]" {
		t.Errorf("thought %q", got)
	}
	if got := joined(ofKind(recs, KindMessage)); got != "[env.TOKEN]" {
		t.Errorf("message %q", got)
	}
	if got := string(recs[0].Data); !strings.Contains(got, `"error":"auth [env.TOKEN]"`) || !strings.Contains(got, `"tokens":{"in":3,"out":0}`) {
		t.Errorf("step data %s", got)
	}
}

func TestHideReplacesTheHideTheWriterWasTakenWith(t *testing.T) {
	const secret = "s3cr3t-v4lue"
	dir := t.TempDir()
	l := open(t, dir, nil)
	w := l.Step("call", 0, nil, nil)
	w.Write(Entry{Source: SourceAPI, Kind: KindStep, Text: "before"})
	w.Hide(strings.NewReplacer(secret, "[env.TOKEN]").Replace)
	w.Write(Entry{Source: SourceAPI, Kind: KindCall, Text: "GET https://x/" + secret, Data: map[string]any{"h": secret}})
	closeLog(t, l)
	recs := written(t, dir)
	if len(recs) != 2 || recs[1].Text != "GET https://x/[env.TOKEN]" || string(recs[1].Data) != `{"h":"[env.TOKEN]"}` {
		t.Errorf("records %+v", recs)
	}
}

func TestNilWritersDoNothing(t *testing.T) {
	var l *Log
	w := l.Run(nil)
	if w != nil || l.Step("x", 0, nil, nil) != nil || l.Close() != nil || l.Session() != 0 {
		t.Fatal("nil log")
	}
	w.Write(Entry{Text: "x"})
	w.Thought("x")
	w.Message("x")
	w.Stderr("x")
	w.Hide(strings.ToUpper)
	if w.Output(Entry{}, strings.NewReader("x")) != nil || w.OutputFile(Entry{}, "/nowhere") != nil || w.Dir() != "" {
		t.Fatal("nil writer")
	}
	w.Close()
}

func TestWritesAfterCloseDoNothing(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	w := l.Run(nil)
	closeLog(t, l)
	w.Write(Entry{Text: "late"})
	w.Thought("late")
	l.Step("late", 0, nil, nil).Write(Entry{Text: "late"})
	if f := files(t, dir); len(f) != 0 {
		t.Fatalf("files %v", f)
	}
}

func TestOpenCarriesSeqOnPastBadLines(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, nil)
	l.Run(nil).Write(Entry{Text: "one"})
	l.Run(nil).Write(Entry{Text: "two"})
	closeLog(t, l)
	f, err := os.OpenFile(files(t, dir)[0], os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("not json\n{\"v\":1,\"seq\":")
	f.Close()
	if err := os.MkdirAll(filepath.Join(dir, "logs", "0002", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	l = open(t, dir, nil)
	if l.Session() != 3 {
		t.Fatalf("session %d", l.Session())
	}
	l.Run(nil).Write(Entry{Text: "three"})
	closeLog(t, l)
	recs, err := Tail(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || recs[2].Seq != 3 || recs[2].Session != 3 {
		t.Fatalf("records %+v", recs)
	}
}

func TestManyGoroutinesWrite(t *testing.T) {
	dir := t.TempDir()
	var seen observed
	l := open(t, dir, seen.add, withCaps(50, 1<<20), withChunks(16, time.Millisecond, 4))
	run := l.Run(nil)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			w := l.Step("work", 0, &g, nil)
			defer w.Close()
			for i := range 40 {
				w.Thought(fmt.Sprintf("t%d ", i))
				if i%5 == 0 {
					w.Write(Entry{Source: SourceShell, Kind: KindCall, Text: "go test"})
					run.Write(Entry{Source: SourceLooprail, Kind: KindStep, Step: "work", Item: &g})
					_ = w.Output(Entry{Source: SourceShell}, strings.NewReader("out\n"))
				}
			}
		})
	}
	wg.Wait()
	closeLog(t, l)

	recs := written(t, dir)
	for i, r := range recs {
		if r.Seq != uint64(i+1) {
			t.Fatalf("record %d has seq %d", i, r.Seq)
		}
	}
	if got := seen.all(); len(got) != len(recs) || !slices.IsSortedFunc(got, func(a, b Record) int { return int(a.Seq) - int(b.Seq) }) {
		t.Fatalf("observed %d records out of order, wrote %d", len(got), len(recs))
	}
	for g := range 8 {
		var mine []Record
		for _, r := range ofKind(recs, KindThought) {
			if *r.Item == g {
				mine = append(mine, r)
			}
		}
		var want strings.Builder
		for i := range 40 {
			fmt.Fprintf(&want, "t%d ", i)
		}
		if got := joined(mine); got != want.String() {
			t.Errorf("goroutine %d thought %q", g, got)
		}
	}
}

func TestObserveHooksAnOpenLog(t *testing.T) {
	l := open(t, t.TempDir(), nil)
	w := l.Run(nil)
	w.Write(Entry{Source: SourceLooprail, Kind: KindStep, Text: "unheard"})
	var seen observed
	l.Observe(seen.add)
	w.Write(Entry{Source: SourceLooprail, Kind: KindStep, Text: "heard"})
	l.Observe(nil)
	w.Write(Entry{Source: SourceLooprail, Kind: KindStep, Text: "unheard again"})
	if got := seen.all(); len(got) != 1 || got[0].Text != "heard" || got[0].Seq != 2 {
		t.Errorf("observed %+v", got)
	}
}
