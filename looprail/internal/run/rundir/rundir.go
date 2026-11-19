// Package rundir keeps the record of a run in its run folder: state.json
// with every step's state, events.jsonl with every change, and each unit's
// logs under steps/.
package rundir

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

const (
	StateFile  = "state.json"
	EventsFile = "events.jsonl"
	stepsDir   = "steps"
	previous   = "previous"
)

type State struct {
	Looprail string `json:"loop"`
	File     string `json:"file,omitempty"`
	// Project is the absolute folder the run started in, which File and
	// the looprail steps' paths are relative to.
	Project  string             `json:"project,omitempty"`
	Hash     string             `json:"hash"`
	Inputs   map[string]any     `json:"inputs"`
	Started  time.Time          `json:"started"`
	Finished *time.Time         `json:"finished,omitempty"`
	Exit     *int               `json:"exit,omitempty"`
	Steps    []engine.StepState `json:"steps"`
	// Changes is what the run's agents changed and read, those of its
	// looprail steps included.
	Changes *engine.Changes `json:"changes,omitempty"`
}

// Record writes a run's record as it happens.
type Record struct {
	dir    string
	lock   *os.File
	mu     sync.Mutex
	st     State
	events *os.File
	err    error
}

// DefaultDir is the run folder for a looprail and its inputs, so the same
// invocation finds the same folder. The runs folder RunDirEnv names holds
// every project's runs, so there the working directory is part of the key.
func DefaultDir(looprailPath, name string, inputs map[string]any) string {
	base := name
	if looprailPath != "" {
		base = strings.TrimSuffix(filepath.Base(looprailPath), filepath.Ext(looprailPath))
	}
	key := looprailPath
	if SharedRunsDir() != "" {
		wd, _ := filepath.Abs(".")
		key = wd + "\x00" + looprailPath
	}
	b, _ := json.Marshal(inputs)
	sum := sha256.Sum256(append([]byte(key+"\x00"), b...))
	return filepath.Join(RunsDir("."), base+"-"+hex.EncodeToString(sum[:])[:12])
}

// Open starts a new record in dir. A record already there, and its
// checkpoint, are moved into previous/, so a run that stops is never picked
// up again. When cont is set the run continues from its checkpoint, so the
// record already there continues too. The record holds RunLock until
// Finish, so a reader can tell a live run from a dead one.
func Open(dir string, st State, cont bool) (*Record, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	lock, err := Hold(dir, RunLock)
	if err != nil {
		return nil, err
	}
	if err := recordPID(lock); err != nil {
		lock.Close()
		return nil, err
	}
	r, err := open(dir, st, cont)
	if err != nil {
		lock.Close()
		return nil, err
	}
	r.lock = lock
	return r, nil
}

func open(dir string, st State, cont bool) (*Record, error) {
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if !cont {
		flags |= os.O_TRUNC
		if err := archive(dir); err != nil {
			return nil, fmt.Errorf("keeping the previous record: %w", err)
		}
	}
	events, err := os.OpenFile(filepath.Join(dir, EventsFile), flags, 0o644)
	if err != nil {
		return nil, err
	}
	r := &Record{dir: dir, st: st, events: events}
	if err := r.write(); err != nil {
		events.Close()
		return nil, err
	}
	return r, nil
}

func archive(dir string) error {
	old, err := Read(dir)
	if errors.Is(err, fs.ErrNotExist) && !HasCheckpoint(dir) {
		return nil
	}
	stamp := time.Now().UTC()
	if err == nil {
		stamp = old.Started.UTC()
	}
	dest := filepath.Join(dir, previous, stamp.Format("20060102T150405Z"))
	for n := 2; exists(dest); n++ {
		dest = filepath.Join(dir, previous, fmt.Sprintf("%s-%d", stamp.Format("20060102T150405Z"), n))
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for _, name := range []string{StateFile, EventsFile, stepsDir, CheckpointFile} {
		if err := os.Rename(filepath.Join(dir, name), filepath.Join(dest, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Changed records a step's change. It makes Record an engine.Observer.
func (r *Record) Changed(ev engine.Event, steps []engine.StepState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.st.Steps = steps
	if ev.Run != nil {
		r.st.Changes = ev.Run
	}
	// The state goes first: a reader that sees the event line then also sees
	// the steps it brought, such as their outputs.
	r.keep(r.write())
	r.line(ev)
}

// Note records an event that is not a step change, such as a question or
// an answer.
func (r *Record) Note(event any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.line(event)
}

func (r *Record) line(event any) {
	b, err := json.Marshal(event)
	if err != nil {
		r.keep(err)
		return
	}
	if len(b) > 2 && b[0] == '{' {
		b = append([]byte(`{"time":"`+time.Now().UTC().Format(time.RFC3339Nano)+`",`), b[1:]...)
	}
	_, err = r.events.Write(append(b, '\n'))
	r.keep(err)
}

func (r *Record) keep(err error) {
	if err != nil && r.err == nil {
		r.err = err
	}
}

// SetChanges records the run's changes as its tally has them: a looprail
// step's steps change them without an event of the run's own.
func (r *Record) SetChanges(c *engine.Changes) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c == nil || r.st.Changes != nil && *r.st.Changes == *c {
		return
	}
	r.st.Changes = c
	if r.st.Finished == nil {
		r.keep(r.write())
	}
}

// Finish records the exit code and closes the record. It returns the first
// error writing the record met.
func (r *Record) Finish(exit int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	r.st.Finished, r.st.Exit = &now, &exit
	r.keep(r.write())
	r.keep(r.events.Close())
	r.lock.Truncate(0)
	r.lock.Close()
	return r.err
}

func (r *Record) write() error {
	b, err := json.MarshalIndent(r.st, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(r.dir, StateFile), append(b, '\n'))
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Read reads the record in a run folder.
func Read(dir string) (State, error) {
	var st State
	b, err := os.ReadFile(filepath.Join(dir, StateFile))
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("%s: %w", filepath.Join(dir, StateFile), err)
	}
	return st, nil
}
