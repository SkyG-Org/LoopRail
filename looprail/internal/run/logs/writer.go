package logs

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	fileLines = 100_000
	fileBytes = 10 << 20
	chunkSize = 4 << 10
	chunkWait = 2 * time.Second
	// chunkHold is how much of a block's text stays in memory after a
	// flush, until more text or the block's end, so that a secret split
	// across two flushes is still whole when hide runs over it. A secret
	// longer than this can show in part.
	chunkHold = 1 << 10
	readSize  = 32 << 10
)

// RunProducer is the producer folder of the run itself.
const RunProducer = "looprail"

// OperatorProducer is the producer folder of the records a run's operator
// writes once the run ended, such as an answer or a reflection. While the
// run goes, its operator's records are the run's own.
const OperatorProducer = "operator"

// Option changes how a Log writes.
type Option func(*settings)

type settings struct {
	lines int
	bytes int
	chunk int
	wait  time.Duration
	hold  int
}

func withCaps(lines, bytes int) Option {
	return func(s *settings) { s.lines, s.bytes = lines, bytes }
}

func withChunks(size int, wait time.Duration, hold int) Option {
	return func(s *settings) { s.chunk, s.wait, s.hold = size, wait, hold }
}

// Log is the logs of one run folder for one session. It owns seq and the
// session, and hands out a Writer per producer. It is safe for use by many
// goroutines.
type Log struct {
	dir     string
	session int
	observe func(Record)
	cfg     settings

	mu        sync.Mutex
	seq       uint64
	last      time.Time
	producers map[string]*producer
	err       error
	closed    bool
}

type producer struct {
	name  string
	dir   string
	refs  int
	f     *os.File
	num   int
	lines int
	size  int
	block *block
}

// block is the text of one thought, message or failed output not yet
// written.
type block struct {
	owner *Writer
	base  Record
	text  string
	lines bool
	armed bool
	timer *time.Timer
}

type flush int

const (
	flushSize flush = iota
	flushTime
	flushEnd
)

// Open opens the logs of the run folder dir for writing as its next
// session: logs/0001 when logs/ is missing or empty, else the highest
// session plus one. seq carries on from the last record written before.
// observe, when not nil, is called with each record after it is written,
// in seq order and under the Log's lock: it must not block or call the Log.
func Open(dir string, observe func(Record), opts ...Option) (*Log, error) {
	return openLog(dir, observe, true, opts)
}

// Reopen opens the logs of the run folder dir for writing into its latest
// session, logs/0001 when it has none, rather than starting the next, so a
// run that ended can take more records, such as its operator's after it, and
// still be continued as the session after. Only one Log may write a session
// at a time.
func Reopen(dir string, observe func(Record), opts ...Option) (*Log, error) {
	return openLog(dir, observe, false, opts)
}

func openLog(dir string, observe func(Record), next bool, opts []Option) (*Log, error) {
	cfg := settings{lines: fileLines, bytes: fileBytes, chunk: chunkSize, wait: chunkWait, hold: chunkHold}
	for _, o := range opts {
		o(&cfg)
	}
	root, err := filepath.Abs(filepath.Join(dir, "logs"))
	if err != nil {
		return nil, err
	}
	sessions, err := numbered(root, "")
	if err != nil {
		return nil, err
	}
	l := &Log{session: 1, observe: observe, cfg: cfg, producers: map[string]*producer{}}
	if len(sessions) > 0 {
		l.session = sessions[len(sessions)-1]
		if next {
			l.session++
		}
	}
	for i := len(sessions) - 1; i >= 0; i-- {
		r, ok, err := newestInSession(filepath.Join(root, sessionName(sessions[i])))
		if err != nil {
			return nil, err
		}
		if ok {
			l.seq, l.last = r.Seq, r.At
			break
		}
	}
	l.dir = filepath.Join(root, sessionName(l.session))
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	return l, nil
}

// Observe replaces the function Open was given to call with each record
// after it is written, as Open says. Nil calls none.
func (l *Log) Observe(observe func(Record)) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.observe = observe
}

// Session is the session this Log writes: 1, 2, …
func (l *Log) Session() int {
	if l == nil {
		return 0
	}
	return l.session
}

// Run is a writer for the run itself, the looprail producer. hide, when
// not nil, runs over every text and every string of data it writes.
func (l *Log) Run(hide func(string) string) *Writer {
	return l.writer(RunProducer, hide, false, "", 0, nil)
}

// Operator is a writer for the operator producer. hide is as for Run.
func (l *Log) Operator(hide func(string) string) *Writer {
	return l.writer(OperatorProducer, hide, false, "", 0, nil)
}

// Step is a writer for one step run, the producer <step>~<loop>, or
// <step>~<loop>~<item> for a for_each item. Its records carry the step,
// the loop and the item. hide is as for Run.
func (l *Log) Step(step string, loop int, item *int, hide func(string) string) *Writer {
	return l.writer(stepProducer(step, loop, item), hide, true, step, loop, item)
}

// StepDir is the folder a writer Step gives for the same step run keeps its
// records in, the Writer's Dir, whether or not one was made yet. It is
// empty for a nil Log.
func (l *Log) StepDir(step string, loop int, item *int) string {
	if l == nil {
		return ""
	}
	return filepath.Join(l.dir, stepProducer(step, loop, item))
}

func stepProducer(step string, loop int, item *int) string {
	name := url.PathEscape(step) + "~" + strconv.Itoa(loop)
	if item != nil {
		name += "~" + strconv.Itoa(*item)
	}
	return name
}

func (l *Log) writer(name string, hide func(string) string, fixed bool, step string, loop int, item *int) *Writer {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	p := l.producers[name]
	if p == nil {
		p = &producer{name: name, dir: filepath.Join(l.dir, name)}
		if err := os.MkdirAll(p.dir, 0o755); err != nil {
			l.fail(err)
		}
		if !l.closed {
			l.producers[name] = p
		}
	}
	p.refs++
	w := &Writer{log: l, p: p, fixed: fixed, step: step, loop: loop}
	w.Hide(hide)
	if item != nil {
		i := *item
		w.item = &i
	}
	return w
}

// Close flushes every producer, closes their files, and returns the first
// error any write met. Writes after Close do nothing.
func (l *Log) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return l.err
	}
	for _, p := range l.producers {
		l.endBlock(p)
		p.close(l)
	}
	l.closed = true
	return l.err
}

func (l *Log) fail(err error) {
	if l.err == nil {
		l.err = fmt.Errorf("logs: %w", err)
	}
}

func (l *Log) append(p *producer, r Record) {
	if l.closed {
		return
	}
	l.seq++
	now := time.Now().UTC()
	if now.Before(l.last) {
		now = l.last
	}
	l.last = now
	r.V, r.Seq, r.At, r.Session = Version, l.seq, now, l.session
	line, err := json.Marshal(r)
	if err != nil {
		l.fail(err)
		return
	}
	if err := p.write(append(line, '\n'), l.cfg); err != nil {
		l.fail(err)
		return
	}
	if l.observe != nil {
		l.observe(r)
	}
}

func (p *producer) write(line []byte, cfg settings) error {
	if p.f != nil && p.lines > 0 && (p.lines >= cfg.lines || p.size+len(line) > cfg.bytes) {
		err := p.f.Close()
		p.f, p.num, p.lines, p.size = nil, p.num+1, 0, 0
		if err != nil {
			return err
		}
	}
	if p.f == nil {
		if err := p.open(); err != nil {
			return err
		}
	}
	n, err := p.f.Write(line)
	p.size += n
	p.lines++
	return err
}

// open opens the producer's newest file, carrying on with the one a
// closed writer of the same session left.
func (p *producer) open() error {
	if p.num == 0 {
		if err := os.MkdirAll(p.dir, 0o755); err != nil {
			return err
		}
		nums, err := numbered(p.dir, ".jsonl")
		if err != nil {
			return err
		}
		p.num = 1
		if len(nums) > 0 {
			p.num = nums[len(nums)-1]
			data, err := os.ReadFile(p.path())
			if err != nil {
				return err
			}
			p.size, p.lines = len(data), bytes.Count(data, []byte{'\n'})
		}
	}
	f, err := os.OpenFile(p.path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	p.f = f
	return err
}

func (p *producer) path() string { return filepath.Join(p.dir, fileName(p.num)) }

func (p *producer) close(l *Log) {
	if p.f == nil {
		return
	}
	if err := p.f.Close(); err != nil {
		l.fail(err)
	}
	p.f = nil
}

// Writer writes the records of one producer. Every method is safe on a
// nil Writer, and does nothing.
type Writer struct {
	log   *Log
	p     *producer
	hide  atomic.Pointer[func(string) string]
	fixed bool
	step  string
	loop  int
	item  *int

	closed bool
}

// Entry is a record before the Log numbers it. Data is one of the *Data
// types, or nil. A Step writer ignores Step, Loop and Item and writes its
// own.
type Entry struct {
	Source string
	Kind   string
	Step   string
	Loop   int
	Item   *int
	Block  string
	Text   string
	Data   any
}

// Dir is the absolute path of the writer's producer folder.
func (w *Writer) Dir() string {
	if w == nil {
		return ""
	}
	return w.p.dir
}

// Session is the session of the Log the writer writes to, 0 for a nil
// writer.
func (w *Writer) Session() int {
	if w == nil {
		return 0
	}
	return w.log.Session()
}

// Write writes one record. It ends the block a Thought or Message started.
func (w *Writer) Write(e Entry) {
	if w == nil {
		return
	}
	r := w.base(e)
	r.Text = w.hideText(e.Text)
	l := w.log
	l.mu.Lock()
	defer l.mu.Unlock()
	if !w.live() {
		return
	}
	l.endBlock(w.p)
	l.append(w.p, r)
}

// Start writes a record that opens a block, such as a call, and returns
// the block, for the records that close it, as a result does. The block
// is the record's seq, as for a thought. It is "" when nothing was
// written.
func (w *Writer) Start(e Entry) string {
	if w == nil {
		return ""
	}
	r := w.base(e)
	r.Text = w.hideText(e.Text)
	l := w.log
	l.mu.Lock()
	defer l.mu.Unlock()
	if !w.live() {
		return ""
	}
	l.endBlock(w.p)
	r.Block = strconv.FormatUint(l.seq+1, 10)
	l.append(w.p, r)
	return r.Block
}

// Record is the record the writer writes for e, its text and data hidden,
// with no seq or time: what a live view shows of e. A nil writer
// hides nothing.
func (w *Writer) Record(e Entry) Record {
	if w == nil {
		r := Record{Source: e.Source, Kind: e.Kind, Step: e.Step, Loop: e.Loop, Item: e.Item, Text: e.Text}
		if e.Data != nil {
			if raw, err := json.Marshal(e.Data); err == nil && string(raw) != "null" {
				r.Data = raw
			}
		}
		return r
	}
	r := w.base(e)
	r.Text = w.hideText(e.Text)
	return r
}

// Hide sets the function that runs over every text and every string of
// data the writer writes from now on, in place of the one it was made
// with. Nil hides nothing.
func (w *Writer) Hide(hide func(string) string) {
	if w == nil {
		return
	}
	if hide == nil {
		w.hide.Store(nil)
		return
	}
	w.hide.Store(&hide)
}

// Stderr writes a line of the harness's own output.
func (w *Writer) Stderr(line string) {
	w.Write(Entry{Source: SourceHarness, Kind: KindStderr, Text: line})
}

// Thought adds a piece of an agent's thinking to the thought it is
// writing. The thought is written a record every few KiB or seconds, and
// whole when another kind of record is written on the producer or the
// writer closes. Its records share a block.
func (w *Writer) Thought(text string) { w.chunk(KindThought, text) }

// Message adds a piece of an agent's message, as Thought does.
func (w *Writer) Message(text string) { w.chunk(KindMessage, text) }

func (w *Writer) chunk(kind, text string) {
	if w == nil || text == "" {
		return
	}
	l := w.log
	l.mu.Lock()
	defer l.mu.Unlock()
	if !w.live() {
		return
	}
	p := w.p
	if b := p.block; b != nil && (b.owner != w || b.base.Kind != kind) {
		l.endBlock(p)
	}
	if p.block == nil {
		p.block = &block{owner: w, base: w.base(Entry{Source: SourceAgent, Kind: kind})}
	}
	b := p.block
	b.text += text
	l.emit(p, b, flushSize)
	if !b.armed && b.text != "" {
		b.armed = true
		if b.timer == nil {
			b.timer = time.AfterFunc(l.cfg.wait, func() { l.tick(p, b) })
		} else {
			b.timer.Reset(l.cfg.wait)
		}
	}
}

func (l *Log) tick(p *producer, b *block) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b.armed = false
	if p.block != b || l.closed {
		return
	}
	l.emit(p, b, flushTime)
	if b.text != "" {
		b.armed = true
		b.timer.Reset(l.cfg.wait)
	}
}

func (l *Log) endBlock(p *producer) {
	b := p.block
	if b == nil {
		return
	}
	p.block = nil
	if b.timer != nil {
		b.timer.Stop()
	}
	l.emit(p, b, flushEnd)
}

// emit writes the block's text that is ready: whole pieces for a size
// flush, everything but the held-back tail for a timed one, and all of it
// at the end.
func (l *Log) emit(p *producer, b *block, mode flush) {
	hold := l.cfg.hold
	if mode == flushEnd {
		hold = 0
	}
	if mode == flushSize && len(b.text) < l.cfg.chunk+hold {
		return
	}
	text := b.owner.hideText(b.text)
	for {
		avail := len(text) - hold
		if avail <= 0 || (mode == flushSize && avail < l.cfg.chunk) {
			break
		}
		n := cut(text, min(avail, l.cfg.chunk), b.lines)
		if b.base.Block == "" {
			b.base.Block = strconv.FormatUint(l.seq+1, 10)
		}
		r := b.base
		r.Text = text[:n]
		l.append(p, r)
		text = text[n:]
	}
	b.text = text
}

// cut is where a piece of at most n bytes of text ends: after its last
// line for lines, else on a rune boundary.
func cut(text string, n int, lines bool) int {
	if n >= len(text) {
		return len(text)
	}
	if lines {
		if i := strings.LastIndexByte(text[:n], '\n'); i >= 0 {
			return i + 1
		}
	}
	for i := n; i > 0; i-- {
		if utf8.RuneStart(text[i]) {
			return i
		}
	}
	return n
}

// Output writes the whole of r, the output of a failed call, as output
// records sharing one block, split on line ends into pieces of a few KiB.
// e gives the source, the data and, for the Run writer, the step.
func (w *Writer) Output(e Entry, r io.Reader) error {
	if w == nil {
		return nil
	}
	e.Kind = KindOutput
	b := &block{owner: w, base: w.base(e), lines: true}
	l := w.log
	buf := make([]byte, readSize)
	for {
		n, err := r.Read(buf)
		end := err != nil
		l.mu.Lock()
		if w.live() {
			l.endBlock(w.p)
			b.text += string(buf[:n])
			mode := flushSize
			if end {
				mode = flushEnd
			}
			l.emit(w.p, b, mode)
		}
		l.mu.Unlock()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("logs: output: %w", err)
		}
	}
}

// OutputFile writes the whole file at path as Output does.
func (w *Writer) OutputFile(e Entry, path string) error {
	if w == nil {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("logs: output: %w", err)
	}
	defer f.Close()
	return w.Output(e, f)
}

// Close writes what the writer still holds. Another writer of the same
// producer carries on.
func (w *Writer) Close() {
	if w == nil {
		return
	}
	l := w.log
	l.mu.Lock()
	defer l.mu.Unlock()
	if w.closed {
		return
	}
	w.closed = true
	p := w.p
	if p.block != nil && p.block.owner == w {
		l.endBlock(p)
	}
	p.refs--
	if p.refs == 0 && l.producers[p.name] == p {
		p.close(l)
		delete(l.producers, p.name)
	}
}

func (w *Writer) live() bool { return !w.closed && !w.log.closed }

func (w *Writer) base(e Entry) Record {
	r := Record{Source: e.Source, Kind: e.Kind, Step: e.Step, Loop: e.Loop, Block: e.Block}
	item := e.Item
	if w.fixed {
		r.Step, r.Loop, item = w.step, w.loop, w.item
	}
	if item != nil {
		i := *item
		r.Item = &i
	}
	r.Data = w.data(e.Data)
	return r
}

// HideText is s as the writer would write it, its secrets hidden: for text
// a caller must change after hiding, such as an error it cuts. A nil writer
// hides nothing.
func (w *Writer) HideText(s string) string {
	if w == nil {
		return s
	}
	return w.hideText(s)
}

func (w *Writer) hideText(s string) string {
	hide := w.hide.Load()
	if hide == nil || s == "" {
		return s
	}
	return (*hide)(s)
}

func (w *Writer) data(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		w.log.mu.Lock()
		w.log.fail(err)
		w.log.mu.Unlock()
		return nil
	}
	if string(raw) == "null" {
		return nil
	}
	hide := w.hide.Load()
	if hide == nil {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var tree any
	if dec.Decode(&tree) != nil {
		return raw
	}
	tree, changed := hideTree(*hide, tree)
	if !changed {
		return raw
	}
	if out, err := json.Marshal(tree); err == nil {
		return out
	}
	return raw
}

func hideTree(hide func(string) string, v any) (any, bool) {
	switch v := v.(type) {
	case string:
		h := hide(v)
		return h, h != v
	case map[string]any:
		out, changed := make(map[string]any, len(v)), false
		for k, e := range v {
			hk := hide(k)
			he, c := hideTree(hide, e)
			out[hk] = he
			changed = changed || c || hk != k
		}
		return out, changed
	case []any:
		out, changed := make([]any, len(v)), false
		for i, e := range v {
			he, c := hideTree(hide, e)
			out[i] = he
			changed = changed || c
		}
		return out, changed
	}
	return v, false
}

func sessionName(n int) string { return fmt.Sprintf("%04d", n) }

func fileName(n int) string { return fmt.Sprintf("%06d.jsonl", n) }

// numbered lists the numbers of dir's entries named <digits><ext>, lowest
// first. A missing dir has none.
func numbered(dir, ext string) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	var nums []int
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ext)
		if !ok || name == "" || e.IsDir() != (ext == "") || strings.Trim(name, "0123456789") != "" {
			continue
		}
		if n, err := strconv.Atoi(name); err == nil {
			nums = append(nums, n)
		}
	}
	slices.Sort(nums)
	return nums, nil
}

// newestInSession is the record with the highest seq in a session folder.
func newestInSession(dir string) (Record, bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Record{}, false, fmt.Errorf("logs: %w", err)
	}
	var best Record
	found := false
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		r, ok, err := newestInProducer(filepath.Join(dir, e.Name()))
		if err != nil {
			return Record{}, false, err
		}
		if ok && (!found || r.Seq > best.Seq) {
			best, found = r, true
		}
	}
	return best, found, nil
}

func newestInProducer(dir string) (Record, bool, error) {
	nums, err := numbered(dir, ".jsonl")
	if err != nil {
		return Record{}, false, err
	}
	for i := len(nums) - 1; i >= 0; i-- {
		r, ok, err := lastRecord(filepath.Join(dir, fileName(nums[i])))
		if err != nil || ok {
			return r, ok, err
		}
	}
	return Record{}, false, nil
}

// lastRecord is the last line of a file that decodes as a record. It reads
// the file from its end, a growing window at a time.
func lastRecord(path string) (Record, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return Record{}, false, fmt.Errorf("logs: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Record{}, false, fmt.Errorf("logs: %w", err)
	}
	size := info.Size()
	for window := int64(64 << 10); ; window *= 2 {
		start := max(size-window, 0)
		buf := make([]byte, size-start)
		if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return Record{}, false, fmt.Errorf("logs: %w", err)
		}
		lines := bytes.Split(buf, []byte{'\n'})
		if start > 0 {
			lines = lines[1:]
		}
		for i := len(lines) - 1; i >= 0; i-- {
			if r, ok := decode(lines[i]); ok {
				return r, true, nil
			}
		}
		if start == 0 {
			return Record{}, false, nil
		}
	}
}
