package logs

import (
	"bytes"
	"container/heap"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const followPoll = 250 * time.Millisecond

// ReadOption narrows what a reader reads.
type ReadOption func(*reading)

type reading struct {
	producer string
	flat     bool
	poll     time.Duration
}

// OnlyProducer reads one producer folder of each run folder, such as
// RunProducer or code~0.
func OnlyProducer(name string) ReadOption {
	return func(r *reading) { r.producer = name }
}

// NoNested reads the run folder alone, not the run folders of its
// looprail steps.
func NoNested() ReadOption {
	return func(r *reading) { r.flat = true }
}

func withPoll(d time.Duration) ReadOption {
	return func(r *reading) { r.poll = d }
}

func readOptions(opts []ReadOption) reading {
	r := reading{poll: followPoll}
	for _, o := range opts {
		o(&r)
	}
	return r
}

// Filter picks records. An empty field matches every record.
type Filter struct {
	// Text is found in the record's text, whatever its case.
	Text string
	// Step is the record's step, or a step it lies within, as checks
	// within checks[1]/probe.
	Step   string
	Source string
	Kind   string
}

// Match reports whether the filter picks r.
func (f Filter) Match(r Record) bool {
	if f.Source != "" && r.Source != f.Source || f.Kind != "" && r.Kind != f.Kind {
		return false
	}
	if f.Step != "" && r.Step != f.Step && !strings.HasPrefix(r.Step, f.Step+"/") && !strings.HasPrefix(r.Step, f.Step+"[") {
		return false
	}
	return f.Text == "" || strings.Contains(strings.ToLower(r.Text), strings.ToLower(f.Text))
}

// ErrCursor is what Search fails with when before is not a cursor it gave.
var ErrCursor = errors.New("logs: bad cursor")

// Page is one page of Search: its records, newest first, and the cursor
// of the page after it, "" when there is none.
type Page struct {
	Records []Record
	Before  string
}

// Tail is the last n records of the run folder dir, oldest first.
//
// Each reader reads the run folder and, unless NoNested, the run folders
// of its looprail steps (steps/<step>/<loop>/run and
// steps/<step>/<loop>/items/<i>/run), recursively. It prefixes the step of
// their records with <step>/ or <step>[<i>]/, and names the nested run
// itself <step> or <step>[<i>]. Records are in seq order within a run
// folder and in time order across them. A line that is not a record is
// skipped, and a run folder with no logs/ has no records.
func Tail(dir string, n int, opts ...ReadOption) ([]Record, error) {
	m, err := newest(dir, readOptions(opts))
	if err != nil {
		return nil, err
	}
	var out []Record
	for len(out) < n {
		e, ok, err := m.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		out = append(out, e.record())
	}
	slices.Reverse(out)
	return out, nil
}

// Search is a page of at most limit records of the run folder dir that f
// matches, newest first; all of them for a limit of 0. before is "" for
// the first page and the Before of the page above for the next one. It
// reads as Tail does.
func Search(dir string, f Filter, before string, limit int, opts ...ReadOption) (Page, error) {
	var from *entry
	if before != "" {
		c, err := decodeCursor(before)
		if err != nil {
			return Page{}, err
		}
		from = &c
	}
	m, err := newest(dir, readOptions(opts))
	if err != nil {
		return Page{}, err
	}
	var page Page
	var last entry
	for limit <= 0 || len(page.Records) < limit {
		e, ok, err := m.next()
		if err != nil {
			return Page{}, err
		}
		if !ok {
			return page, nil
		}
		if from != nil && !e.older(*from) {
			continue
		}
		if r := e.record(); f.Match(r) {
			page.Records = append(page.Records, r)
			last = e
		}
	}
	page.Before = last.cursor()
	return page, nil
}

// Follow notes where the logs of the run folder dir end, and returns a
// channel that carries each record written after that, across file
// splits and new sessions, until ctx is done, when it closes. It polls
// the files, retries a folder it could not read at the next poll, and
// reads as Tail does.
func Follow(ctx context.Context, dir string, opts ...ReadOption) (<-chan Record, error) {
	o := readOptions(opts)
	t := &follower{dir: dir, o: o, files: map[string]*followed{}}
	if _, err := t.scan(true); err != nil {
		return nil, err
	}
	out := make(chan Record, 64)
	go func() {
		defer close(out)
		tick := time.NewTicker(o.poll)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			found, _ := t.scan(false)
			for _, e := range inOrder(found) {
				select {
				case out <- e.record():
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

// Follower reads the records of a run folder a Read at a time, as Follow
// does, but from the logs' start and with no goroutine of its own.
type Follower struct {
	t *follower
}

// NewFollower reads the run folder dir as Tail does.
func NewFollower(dir string, opts ...ReadOption) *Follower {
	return &Follower{t: &follower{dir: dir, o: readOptions(opts), files: map[string]*followed{}}}
}

// Read returns the records written since the last Read, every record so
// far for the first, in the order Tail reads them, each once, across file
// splits and new sessions. After an error, the next Read tries again.
func (f *Follower) Read() ([]Record, error) {
	found, err := f.t.scan(false)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(found))
	for _, e := range inOrder(found) {
		out = append(out, e.record())
	}
	return out, nil
}

func inOrder(found []entry) []entry {
	slices.SortFunc(found, func(a, b entry) int {
		if a.older(b) {
			return -1
		}
		return 1
	})
	return found
}

// entry is a record and the run folder it comes from.
type entry struct {
	rec    Record
	folder *runFolder
}

func (e entry) older(o entry) bool {
	if !e.rec.At.Equal(o.rec.At) {
		return e.rec.At.Before(o.rec.At)
	}
	if e.folder.rel != o.folder.rel {
		return e.folder.rel < o.folder.rel
	}
	return e.rec.Seq < o.rec.Seq
}

func (e entry) record() Record {
	r, p := e.rec, e.folder.prefix
	switch {
	case p == "":
	case r.Step == "":
		r.Step = strings.TrimSuffix(p, "/")
	default:
		r.Step = p + r.Step
	}
	return r
}

type cursor struct {
	At     time.Time `json:"at"`
	Folder string    `json:"folder"`
	Seq    uint64    `json:"seq"`
}

func (e entry) cursor() string {
	b, _ := json.Marshal(cursor{At: e.rec.At, Folder: e.folder.rel, Seq: e.rec.Seq})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (entry, error) {
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		return entry{}, fmt.Errorf("%w %q", ErrCursor, s)
	}
	return entry{rec: Record{At: c.At, Seq: c.Seq}, folder: &runFolder{rel: c.Folder}}, nil
}

type runFolder struct {
	dir    string
	rel    string
	prefix string
}

// runFolders is dir and, unless flat, the run folders of its looprail
// steps, recursively.
func runFolders(dir string, flat bool) ([]*runFolder, error) {
	out := []*runFolder{{dir: dir}}
	if flat {
		return out, nil
	}
	for i := 0; i < len(out); i++ {
		nested, err := nestedRuns(out[i])
		if err != nil {
			return nil, err
		}
		out = append(out, nested...)
	}
	return out, nil
}

func nestedRuns(parent *runFolder) ([]*runFolder, error) {
	var out []*runFolder
	add := func(rel, prefix string) {
		d := filepath.Join(parent.dir, filepath.FromSlash(rel))
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			out = append(out, &runFolder{dir: d, rel: path.Join(parent.rel, rel), prefix: parent.prefix + prefix})
		}
	}
	steps, err := dirs(filepath.Join(parent.dir, "steps"))
	if err != nil {
		return nil, err
	}
	for _, s := range steps {
		name, err := url.PathUnescape(s)
		if err != nil {
			name = s
		}
		loops, err := dirs(filepath.Join(parent.dir, "steps", s))
		if err != nil {
			return nil, err
		}
		for _, l := range loops {
			add(path.Join("steps", s, l, "run"), name+"/")
			items, err := dirs(filepath.Join(parent.dir, "steps", s, l, "items"))
			if err != nil {
				return nil, err
			}
			for _, i := range items {
				add(path.Join("steps", s, l, "items", i, "run"), name+"["+i+"]/")
			}
		}
	}
	return out, nil
}

// dirs lists the folders in dir, none for a missing dir.
func dirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrInvalid) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// stream is the files of one producer in one session, oldest first. Its
// records rise in seq.
type stream struct {
	folder *runFolder
	files  []string
}

func folderStreams(f *runFolder, o reading) ([]stream, error) {
	root := filepath.Join(f.dir, "logs")
	sessions, err := numbered(root, "")
	if err != nil {
		return nil, err
	}
	var out []stream
	for _, s := range sessions {
		producers, err := dirs(filepath.Join(root, sessionName(s)))
		if err != nil {
			return nil, err
		}
		for _, p := range producers {
			if o.producer != "" && p != o.producer {
				continue
			}
			dir := filepath.Join(root, sessionName(s), p)
			nums, err := numbered(dir, ".jsonl")
			if err != nil {
				return nil, err
			}
			st := stream{folder: f}
			for _, n := range nums {
				st.files = append(st.files, filepath.Join(dir, fileName(n)))
			}
			if len(st.files) > 0 {
				out = append(out, st)
			}
		}
	}
	return out, nil
}

func allStreams(dir string, o reading) ([]stream, error) {
	folders, err := runFolders(dir, o.flat)
	if err != nil {
		return nil, err
	}
	var out []stream
	for _, f := range folders {
		s, err := folderStreams(f, o)
		if err != nil {
			return nil, err
		}
		out = append(out, s...)
	}
	return out, nil
}

func decode(line []byte) (Record, bool) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return Record{}, false
	}
	var r Record
	if json.Unmarshal(line, &r) != nil || r.V == 0 {
		return Record{}, false
	}
	return r, true
}

func decodeLines(data []byte) []Record {
	var out []Record
	for line := range bytes.Lines(data) {
		if r, ok := decode(line); ok {
			out = append(out, r)
		}
	}
	return out
}

// backward reads a stream newest first, a file at a time.
type backward struct {
	s    stream
	file int
	recs []Record
	head entry
}

func (b *backward) advance() (bool, error) {
	for len(b.recs) == 0 {
		if b.file == 0 {
			return false, nil
		}
		b.file--
		data, err := os.ReadFile(b.s.files[b.file])
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("logs: %w", err)
		}
		b.recs = decodeLines(data)
	}
	b.head = entry{rec: b.recs[len(b.recs)-1], folder: b.s.folder}
	b.recs = b.recs[:len(b.recs)-1]
	return true, nil
}

// merged reads many streams newest first.
type merged []*backward

func (m merged) Len() int           { return len(m) }
func (m merged) Less(i, j int) bool { return m[j].head.older(m[i].head) }
func (m merged) Swap(i, j int)      { m[i], m[j] = m[j], m[i] }
func (m *merged) Push(x any)        { *m = append(*m, x.(*backward)) }
func (m *merged) Pop() any {
	old := *m
	x := old[len(old)-1]
	*m = old[:len(old)-1]
	return x
}

func newest(dir string, o reading) (*merged, error) {
	all, err := allStreams(dir, o)
	if err != nil {
		return nil, err
	}
	m := &merged{}
	for _, s := range all {
		b := &backward{s: s, file: len(s.files)}
		ok, err := b.advance()
		if err != nil {
			return nil, err
		}
		if ok {
			*m = append(*m, b)
		}
	}
	heap.Init(m)
	return m, nil
}

func (m *merged) next() (entry, bool, error) {
	if m.Len() == 0 {
		return entry{}, false, nil
	}
	top := (*m)[0]
	e := top.head
	ok, err := top.advance()
	if err != nil {
		return entry{}, false, err
	}
	if ok {
		heap.Fix(m, 0)
	} else {
		heap.Pop(m)
	}
	return e, true, nil
}

type follower struct {
	dir   string
	o     reading
	files map[string]*followed
}

type followed struct {
	offset int64
	done   bool
}

// scan reads what was added to the files since the last scan. The first
// scan only notes where each file ends. Only the newest file of a stream
// grows, so an older one is done once read to its end.
func (t *follower) scan(first bool) ([]entry, error) {
	all, err := allStreams(t.dir, t.o)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, s := range all {
		for i, file := range s.files {
			f := t.files[file]
			if f == nil {
				f = &followed{}
				t.files[file] = f
				if first {
					off, err := lineEnd(file)
					if err != nil {
						return nil, err
					}
					f.offset = off
					continue
				}
			}
			if f.done {
				continue
			}
			data, err := readFrom(file, f.offset)
			if err != nil {
				continue
			}
			end := bytes.LastIndexByte(data, '\n') + 1
			for _, r := range decodeLines(data[:end]) {
				out = append(out, entry{rec: r, folder: s.folder})
			}
			f.offset += int64(end)
			f.done = i < len(s.files)-1 && end == len(data)
		}
	}
	return out, nil
}

func readFrom(file string, offset int64) ([]byte, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("logs: %w", err)
	}
	return data, nil
}

// lineEnd is the offset just after the last complete line of file.
func lineEnd(file string) (int64, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("logs: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("logs: %w", err)
	}
	start := max(info.Size()-64<<10, 0)
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return 0, fmt.Errorf("logs: %w", err)
	}
	if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
		return start + int64(i) + 1, nil
	}
	if start == 0 {
		return 0, nil
	}
	return info.Size(), nil
}
