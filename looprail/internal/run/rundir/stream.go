package rundir

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
	"github.com/SkyG-Org/Looprail/looprail/internal/harnessauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// EventsFile is the first file of a run's events, the runner's stdout, one
// JSON object per line. EventsWriter goes on in events-0002.jsonl and on
// once a file is full, and EventsReader reads them in order.
const EventsFile = "events.jsonl"

// RepliesFile is a run's replies, the runner's stdin, one JSON object per
// line: AppendReply appends to it, and the runner takes each line with
// FollowReplies.
const RepliesFile = "replies.jsonl"

// An events file is closed once it holds this many lines or bytes.
const (
	eventsMaxLines = 100_000
	eventsMaxBytes = 10 << 20
)

// eventsName is the name of the nth events file, counted from 1.
func eventsName(n int) string {
	if n == 1 {
		return EventsFile
	}
	return fmt.Sprintf("events-%04d.jsonl", n)
}

// EventsWriter appends the events of a run, one line per Write. A run has one.
type EventsWriter struct {
	dir      string
	mu       sync.Mutex
	f        *os.File
	n        int
	lines    int
	size     int64
	maxLines int
	maxBytes int64
}

// OpenEvents opens the events of the run in dir for append, at the last
// file a run before left when the run continues. A line a writer that died
// left half written is cut off, so the next line starts a line of its own.
func OpenEvents(dir string) (*EventsWriter, error) {
	w := &EventsWriter{dir: dir, n: 1, maxLines: eventsMaxLines, maxBytes: eventsMaxBytes}
	for exists(filepath.Join(dir, eventsName(w.n+1))) {
		w.n++
	}
	b, err := os.ReadFile(filepath.Join(dir, eventsName(w.n)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	whole := b[:bytes.LastIndexByte(b, '\n')+1]
	if err := w.open(0); err != nil {
		return nil, err
	}
	if len(whole) < len(b) {
		if err := w.f.Truncate(int64(len(whole))); err != nil {
			w.f.Close()
			return nil, err
		}
	}
	w.lines, w.size = bytes.Count(whole, []byte{'\n'}), int64(len(whole))
	return w, nil
}

func (w *EventsWriter) open(flag int) error {
	f, err := os.OpenFile(filepath.Join(w.dir, eventsName(w.n)), os.O_CREATE|os.O_WRONLY|os.O_APPEND|flag, 0o644)
	if err != nil {
		return err
	}
	w.f, w.lines, w.size = f, 0, 0
	return nil
}

// Write appends line, one JSON object, as one line. It first goes on to
// the next file when this one is full.
func (w *EventsWriter) Write(line []byte) error {
	line = bytes.TrimSuffix(line, []byte{'\n'})
	if !json.Valid(line) || bytes.IndexByte(line, '\n') >= 0 {
		return fmt.Errorf("an event is one JSON value on one line: %.80q", line)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return errors.New("the events file is closed")
	}
	if w.lines > 0 && (w.lines >= w.maxLines || w.size+int64(len(line))+1 > w.maxBytes) {
		if err := w.f.Close(); err != nil {
			return err
		}
		w.n++
		if err := w.open(os.O_EXCL); err != nil {
			w.f = nil
			return err
		}
	}
	n, err := w.f.Write(append(line[:len(line):len(line)], '\n'))
	w.lines++
	w.size += int64(n)
	return err
}

// Close closes the events file.
func (w *EventsWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// MovedFile, in the folder a runner started in, names the run folder it
// went on in, so a reader goes on there.
const MovedFile = "moved.json"

// Moved is what MovedFile holds: the run folder, and how many of its event
// lines a reader of the first folder has read already, as the lines of the
// sessions before and the first folder's own.
type Moved struct {
	Dir  string `json:"dir"`
	Skip int    `json:"skip"`
}

// Move goes on writing in the run folder dir: it appends the lines written
// so far to dir's events, writes MovedFile into the folder it wrote them in,
// and writes every later line to dir. No line reaches the first folder
// after MovedFile does.
func (w *EventsWriter) Move(dir string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return errors.New("the events file is closed")
	}
	before, err := eventLines(dir)
	if err != nil {
		return err
	}
	next, err := OpenEvents(dir)
	if err != nil {
		return err
	}
	copied := 0
	for n := 1; n <= w.n; n++ {
		b, err := os.ReadFile(filepath.Join(w.dir, eventsName(n)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			next.Close()
			return err
		}
		for line := range bytes.Lines(b) {
			if err := next.Write(line); err != nil {
				next.Close()
				return err
			}
			copied++
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		next.Close()
		return err
	}
	b, err := json.Marshal(Moved{Dir: abs, Skip: before + copied})
	if err != nil {
		next.Close()
		return err
	}
	if err := fsx.Replace(filepath.Join(w.dir, MovedFile), b, fsx.Options{Mode: 0o644}); err != nil {
		next.Close()
		return err
	}
	w.f.Close()
	next.mu.Lock()
	w.dir, w.f, w.n, w.lines, w.size = next.dir, next.f, next.n, next.lines, next.size
	next.f = nil
	next.mu.Unlock()
	return nil
}

// RunnerRuns says a runner runs the run in dir, so it takes its replies
// from RepliesFile: the folder has its events, and a process holds RunLock.
func RunnerRuns(dir string) bool {
	return exists(filepath.Join(dir, EventsFile)) && Running(dir)
}

// StartedHere is why another process can ask nothing of the run in dir,
// which runs but writes no EventsFile, so no runner takes replies for it:
// an older looprail runs it in the process that started it. done says
// what was asked, such as "answered", which has to be done there.
func StartedHere(dir, done string) error {
	return fmt.Errorf("the run in %s is run by an older looprail, which takes nothing from another process: it has to be %s where it was started", dir, done)
}

// eventLines counts the event lines of the run in dir.
func eventLines(dir string) (int, error) {
	total := 0
	for n := 1; ; n++ {
		b, err := os.ReadFile(filepath.Join(dir, eventsName(n)))
		if errors.Is(err, fs.ErrNotExist) {
			return total, nil
		}
		if err != nil {
			return 0, err
		}
		total += bytes.Count(b, []byte{'\n'})
	}
}

// ReadMoved is the run folder the runner that started in dir went on in,
// and false when it went on in none.
func ReadMoved(dir string) (Moved, bool, error) {
	b, err := os.ReadFile(filepath.Join(dir, MovedFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Moved{}, false, nil
	}
	if err != nil {
		return Moved{}, false, err
	}
	var m Moved
	if err := json.Unmarshal(b, &m); err != nil || m.Dir == "" {
		return Moved{}, false, fmt.Errorf("%s in %s names no run folder", MovedFile, dir)
	}
	return m, true, nil
}

// lines reads the whole lines of a file that is still being written,
// keeping a line not yet ended for the next read.
type lines struct {
	f       *os.File
	pending []byte
	chunk   []byte
}

func newLines(f *os.File) *lines {
	return &lines{f: f, chunk: make([]byte, 64<<10)}
}

// next is the next whole line, without its newline, and false at the end of
// what the file holds now.
func (l *lines) next() ([]byte, bool, error) {
	for {
		if i := bytes.IndexByte(l.pending, '\n'); i >= 0 {
			line := bytes.Clone(l.pending[:i])
			l.pending = l.pending[i+1:]
			if len(l.pending) == 0 {
				l.pending = nil
			}
			return line, true, nil
		}
		n, err := l.f.Read(l.chunk)
		l.pending = append(l.pending, l.chunk[:n]...)
		if n > 0 {
			continue
		}
		if err == nil || errors.Is(err, io.EOF) {
			return nil, false, nil
		}
		return nil, false, err
	}
}

// EventsReader reads the events of a run from its first line, then follows
// them while the runner lives.
type EventsReader struct {
	dir   string
	alive func() bool
	wake  *waker
	n     int
	cur   *lines
	// sealed says the next file exists, so the writer is done with this one,
	// and final that the runner is gone, so every file is complete.
	sealed, final, ended bool
	// Idle, unless it is nil, is called each time Next read every line
	// written so far and waits for the runner's next.
	Idle func()
}

// ReadEvents reads the events of the run in dir. alive says whether a
// runner still writes them.
func ReadEvents(dir string, alive func() bool) *EventsReader {
	return &EventsReader{dir: dir, alive: alive, wake: newWaker(dir), n: 1}
}

// Next is the next event line, without its newline. It waits for one while
// the runner lives, and is io.EOF once the runner is gone and every line is
// read. A line the runner left half written is never returned.
func (r *EventsReader) Next(ctx context.Context) ([]byte, error) {
	for {
		if r.ended {
			return nil, io.EOF
		}
		line, ok, err := r.read()
		if err != nil || ok {
			return line, err
		}
		switch {
		case r.sealed:
			if r.cur != nil {
				r.cur.f.Close()
			}
			r.cur, r.sealed = nil, false
			r.n++
		case exists(filepath.Join(r.dir, eventsName(r.n+1))):
			r.sealed = true
		case r.final:
			r.ended = true
		case !r.alive():
			// What the runner wrote before it went is read once more.
			r.final = true
		default:
			if r.Idle != nil {
				r.Idle()
			}
			if err := r.wake.wait(ctx); err != nil {
				return nil, err
			}
		}
	}
}

func (r *EventsReader) read() ([]byte, bool, error) {
	if r.cur == nil {
		f, err := os.Open(filepath.Join(r.dir, eventsName(r.n)))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		r.cur = newLines(f)
	}
	return r.cur.next()
}

// Close stops reading.
func (r *EventsReader) Close() error {
	if r.cur != nil {
		r.cur.f.Close()
	}
	return r.wake.close()
}

// From is who appended a reply: the process and the mode it runs in.
type From struct {
	PID  int    `json:"pid"`
	Mode string `json:"mode"`
}

// AppendReply appends reply, one JSON object, to the replies of the run in
// dir, with From naming this process and mode. It refuses unless a runner
// holds RunLock, since no process would take the reply. An authorize reply
// that pastes an address goes to the sign-in's redirect address in its
// place, as deliverPasted says.
func AppendReply(dir, mode string, reply []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(reply, &fields); err != nil || fields == nil {
		return fmt.Errorf("a reply is one JSON object: %.80q", reply)
	}
	if _, ok := fields["from"]; ok {
		return errors.New("a reply names no from of its own: AppendReply adds it")
	}
	if _, err := Owner(dir); err != nil {
		return err
	}
	if delivered, err := deliverPasted(dir, fields); err != nil || delivered {
		return err
	}
	from, err := json.Marshal(From{PID: os.Getpid(), Mode: mode})
	if err != nil {
		return err
	}
	var line bytes.Buffer
	if err := json.Compact(&line, reply); err != nil {
		return err
	}
	line.Truncate(line.Len() - 1)
	if len(fields) > 0 {
		line.WriteByte(',')
	}
	line.WriteString(`"from":`)
	line.Write(from)
	line.WriteString("}\n")
	return appendLocked(filepath.Join(dir, RepliesFile), line.Bytes())
}

// appendLocked appends line to the file at path under its lock. A file
// renamed away meanwhile is not the one at path any more, and the line goes
// to a new one, so no line is lost.
func appendLocked(path string, line []byte) error {
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			f.Close()
			return err
		}
		if !samePath(f, path) {
			f.Close()
			continue
		}
		_, err = f.Write(line)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return err
	}
}

// samePath says whether f is still the file at path.
func samePath(f *os.File, path string) bool {
	held, err := f.Stat()
	if err != nil {
		return false
	}
	now, err := os.Stat(path)
	return err == nil && os.SameFile(held, now)
}

// RepliesFollower gives the runner each reply appended to a run once, in
// order.
type RepliesFollower struct {
	path string
	wake *waker
	cur  *lines
}

// FollowReplies follows the replies of the run in dir from the end of the
// file as it is now, so a continued run does not take an earlier session's
// replies again.
func FollowReplies(dir string) (*RepliesFollower, error) {
	wake := newWaker(dir)
	r := &RepliesFollower{path: filepath.Join(dir, RepliesFile), wake: wake}
	f, err := os.Open(r.path)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		wake.close()
		return nil, err
	}
	// Under the appenders' lock the end of the file is the end of a line.
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		f.Close()
		wake.close()
		return nil, err
	}
	_, err = f.Seek(0, io.SeekEnd)
	syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if err != nil {
		f.Close()
		wake.close()
		return nil, err
	}
	r.cur = newLines(f)
	return r, nil
}

// Next is the next reply line, without its newline, waiting for one until
// ctx ends.
func (r *RepliesFollower) Next(ctx context.Context) ([]byte, error) {
	for {
		line, ok, err := r.read()
		if err != nil || ok {
			return line, err
		}
		if err := r.wake.wait(ctx); err != nil {
			return nil, err
		}
	}
}

func (r *RepliesFollower) read() ([]byte, bool, error) {
	if r.cur == nil {
		f, err := os.Open(r.path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		r.cur = newLines(f)
	}
	return r.cur.next()
}

// Close stops following.
func (r *RepliesFollower) Close() error {
	if r.cur != nil {
		r.cur.f.Close()
	}
	return r.wake.close()
}

// A reader with no inotify looks at the files every pollEvery. One with it
// still asks every aliveEvery whether the runner lives, since a runner can
// go without a change to the folder.
const (
	pollEvery  = 50 * time.Millisecond
	aliveEvery = 250 * time.Millisecond
)

// waker waits for a change to a run folder, or for its next look.
type waker struct {
	every   time.Duration
	changed <-chan struct{}
	stop    func() error
}

func pollWaker() *waker { return &waker{every: pollEvery} }

func (w *waker) wait(ctx context.Context) error {
	t := time.NewTimer(w.every)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.changed:
	case <-t.C:
	}
	return nil
}

func (w *waker) close() error {
	if w.stop == nil {
		return nil
	}
	return w.stop()
}

// deliverPasted hands the address a browser ended on, which an authorize
// reply pastes, to the redirect address of the form it answers, where the
// run's sign-in waits for it (LRP-0046); or, on a form of harnesses, a
// paste or an input to the form's intake. delivered says it was such a
// reply, which then goes no further: the address holds a code, and an
// input what a harness asked for, which the run folder never keeps, and
// the form it ended has no answer to take. Only a paste delivers an
// address and only an input a text: another action that carries one is
// refused, so it is neither taken for one nor kept with it.
func deliverPasted(dir string, fields map[string]json.RawMessage) (delivered bool, err error) {
	raw, ok := fields["authorize"]
	if !ok {
		return false, nil
	}
	var c events.AuthorizeChoice
	if json.Unmarshal(raw, &c) != nil || c.URL == "" && c.Text == "" {
		return false, nil
	}
	if c.URL != "" && c.Action != events.AuthorizePaste {
		return false, fmt.Errorf("authorize.url goes only with the action %s, not %q", events.AuthorizePaste, c.Action)
	}
	if c.Text != "" && c.Action != events.AuthorizeInput {
		return false, fmt.Errorf("authorize.text goes only with the action %s, not %q", events.AuthorizeInput, c.Action)
	}
	if r := c.Check(); r != nil {
		return false, r
	}
	form, err := openForm(dir, c.Form)
	if err != nil {
		return false, err
	}
	if form.Intake != "" {
		return true, harnessauth.Deliver(context.Background(), form.Intake, c)
	}
	if c.Action != events.AuthorizePaste {
		return false, errors.New("authorize.text goes only to a form of harnesses")
	}
	return true, mcpauth.Deliver(context.Background(), form.Redirect, c.URL)
}

// openForm is the authorize form id that the run in dir shows, the newest
// of that id.
func openForm(dir, id string) (events.Authorize, error) {
	r := ReadEvents(dir, func() bool { return false })
	defer r.Close()
	var found events.Authorize
	for {
		line, err := r.Next(context.Background())
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return found, err
		}
		if !bytes.Contains(line, []byte(`"authorize"`)) {
			continue
		}
		var form events.Authorize
		if json.Unmarshal(line, &form) == nil && form.Event == "authorize" && form.ID == id {
			found = form
		}
	}
	if found.Redirect == "" && found.Intake == "" {
		return found, errors.New("the run shows no sign-in form " + id)
	}
	return found, nil
}
