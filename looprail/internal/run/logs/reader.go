package logs

import (
	"bytes"
	"container/heap"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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
	session  int
	flat     bool
	poll     time.Duration
	countCap int
}

// OnlyProducer reads one producer folder of each run folder, such as
// RunProducer or code~1.
func OnlyProducer(name string) ReadOption {
	return func(r *reading) { r.producer = name }
}

// OnlySession reads one session of each run folder, as 1 for logs/0001.
func OnlySession(n int) ReadOption {
	return func(r *reading) { r.session = n }
}

// NoNested reads the run folder alone, not the run folders of its
// looprail steps.
func NoNested() ReadOption {
	return func(r *reading) { r.flat = true }
}

func withPoll(d time.Duration) ReadOption {
	return func(r *reading) { r.poll = d }
}

func withCountCap(n int) ReadOption {
	return func(r *reading) { r.countCap = n }
}

func readOptions(opts []ReadOption) reading {
	r := reading{poll: followPoll, countCap: CountCap}
	for _, o := range opts {
		o(&r)
	}
	return r
}

// Tail is the last n records of the run folder dir, oldest first.
//
// Each reader reads the run folder and, unless NoNested, the run folders
// of its looprail steps (steps/<step>/<loop>/run and
// steps/<step>/<loop>/items/<i>/run), recursively. It prefixes the step of
// their records with <step>/ or <step>[<i>]/, and names the nested run
// itself <step> or <step>[<i>]. Each such record's LoopPath is its step
// with the loop of each looprail step in it, as <step>@<loop>[<i>]/, so
// the records of two loops of a looprail step stay apart. Records are in seq order within a run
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

// All is every record of the run folder dir, over every session, oldest
// first, read as Tail reads them.
func All(dir string, opts ...ReadOption) ([]Record, error) {
	return Tail(dir, math.MaxInt, opts...)
}

// Follow notes where the logs of the run folder dir end, and returns a
// channel that carries each record written after that, across file
// splits and new sessions, until ctx is done, when it closes. It polls
// the files, retries a folder it could not read at the next poll, and
// reads as Tail does. The records of a run folder come in seq order,
// across its producers: one that may yet be preceded by a record written
// while the poll read the other files waits for the next poll.
func Follow(ctx context.Context, dir string, opts ...ReadOption) (<-chan Record, error) {
	o := readOptions(opts)
	t := newFollower(dir, o)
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
			found, _ := t.poll()
			for _, e := range found {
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
	return &Follower{t: newFollower(dir, readOptions(opts))}
}

// Read returns the records written since the last Read, every record so
// far for the first, in the order Tail reads them, each once, across file
// splits and new sessions. A record written while Read read the files
// may wait for the next Read, so the records of a run folder come in seq
// order. After an error, the next Read tries again.
func (f *Follower) Read() ([]Record, error) {
	found, err := f.t.poll()
	if err != nil {
		return nil, err
	}
	if len(f.t.held) > 0 {
		// A second look hands over every record the first one saw.
		more, err := f.t.poll()
		if err != nil {
			return nil, err
		}
		found = append(found, more...)
	}
	out := make([]Record, 0, len(found))
	for _, e := range found {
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

// entry is a record, its step prefixed, and the run folder it comes from.
type entry struct {
	rec    Record
	folder *runFolder
}

func newEntry(r Record, f *runFolder) entry {
	switch p := f.prefix; {
	case p == "":
	case r.Step == "":
		r.Step = strings.TrimSuffix(p, "/")
		r.LoopPath = strings.TrimSuffix(f.looped, "/")
	default:
		r.LoopPath = f.looped + r.Step
		r.Step = p + r.Step
	}
	return entry{rec: r, folder: f}
}

func (e entry) record() Record { return e.rec }

func (e entry) key() key { return keyOf(e.rec) }

func (e entry) older(o entry) bool {
	if c := e.key().compare(o.key()); c != 0 {
		return c < 0
	}
	return e.folder.rel < o.folder.rel
}

// runFolder is a run folder the reader reads: the run folder itself, or a
// looprail step's, with the prefix its steps show under and that prefix
// with the loop of each looprail step in it, as w@2[0]/.
type runFolder struct {
	dir    string
	rel    string
	prefix string
	looped string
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
	add := func(rel, prefix, looped string) {
		d := filepath.Join(parent.dir, filepath.FromSlash(rel))
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			out = append(out, &runFolder{dir: d, rel: path.Join(parent.rel, rel), prefix: parent.prefix + prefix, looped: parent.looped + looped})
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
			at := name + "@" + l
			add(path.Join("steps", s, l, "run"), name+"/", at+"/")
			items, err := dirs(filepath.Join(parent.dir, "steps", s, l, "items"))
			if err != nil {
				return nil, err
			}
			for _, i := range items {
				add(path.Join("steps", s, l, "items", i, "run"), name+"["+i+"]/", at+"["+i+"]/")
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
		if o.session != 0 && s != o.session {
			continue
		}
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
	b.head = newEntry(b.recs[len(b.recs)-1], b.s.folder)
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
	// seqs is where the records of each run folder stand, by its rel, and
	// held the records read but not handed over yet.
	seqs map[string]*seqMark
	held []entry
}

func newFollower(dir string, o reading) *follower {
	return &follower{dir: dir, o: o, files: map[string]*followed{}, seqs: map[string]*seqMark{}}
}

type followed struct {
	offset int64
	done   bool
}

// seqMark is where the records of one run folder stand. One Log writes
// every producer of a run folder under one lock, a seq at a time, but a
// scan reads each producer's files at a different instant, so a record
// can turn up a scan after one with a higher seq. last is the highest seq
// handed over or skipped, seen the highest read so far, and mark the
// highest read by the end of the scan before this one: every record up
// to it was written before this scan began, so this scan read it.
type seqMark struct {
	last, seen, mark uint64
}

func (t *follower) seqOf(f *runFolder) *seqMark {
	s := t.seqs[f.rel]
	if s == nil {
		s = &seqMark{}
		t.seqs[f.rel] = s
	}
	return s
}

// poll scans the files, and returns the records it may hand over, in
// order: the longest run of held records each of which has the seq after
// its run folder's last, or one no higher than its mark. The rest wait.
func (t *follower) poll() ([]entry, error) {
	found, err := t.scan(false)
	if err != nil {
		return nil, err
	}
	for _, e := range found {
		s := t.seqOf(e.folder)
		s.seen = max(s.seen, e.rec.Seq)
	}
	t.held = inOrder(append(t.held, found...))
	n := 0
	for _, e := range t.held {
		s := t.seqOf(e.folder)
		if e.rec.Seq > s.last+1 && e.rec.Seq > s.mark {
			break
		}
		s.last = max(s.last, e.rec.Seq)
		n++
	}
	out := slices.Clone(t.held[:n])
	t.held = slices.Delete(t.held, 0, n)
	for _, s := range t.seqs {
		s.mark = s.seen
	}
	return out, nil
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
					off, seq, err := lineEnd(file)
					if err != nil {
						return nil, err
					}
					f.offset = off
					sm := t.seqOf(s.folder)
					sm.last, sm.seen, sm.mark = max(sm.last, seq), max(sm.seen, seq), max(sm.mark, seq)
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
				out = append(out, newEntry(r, s.folder))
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

// lineEnd is the offset just after the last complete line of file, and
// the seq of the record that line holds, 0 when it holds none.
func lineEnd(file string) (int64, uint64, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("logs: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, 0, fmt.Errorf("logs: %w", err)
	}
	start := max(info.Size()-64<<10, 0)
	buf := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, fmt.Errorf("logs: %w", err)
	}
	if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
		var seq uint64
		if j := bytes.LastIndexByte(buf[:i], '\n'); j >= 0 || start == 0 {
			if r, ok := decode(buf[j+1 : i]); ok {
				seq = r.Seq
			}
		}
		return start + int64(i) + 1, seq, nil
	}
	if start == 0 {
		return 0, 0, nil
	}
	return info.Size(), 0, nil
}
