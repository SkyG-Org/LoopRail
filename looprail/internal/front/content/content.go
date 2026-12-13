// Package content reads what the events of a run point to and never hold:
// a step run's log records, the run's trail, a shell step's output.log, the
// operator's notes and turns, a brief, the files a step read or edited and
// the state a step run started with.
// It reads the run folder and writes nothing. A front end reads them through
// it, so it imports none of run/logs' writers, run/rundir or run/operator.
// content itself may import run/logs, run/rundir and run/operator.
package content

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// ErrOutside is the error for a path that leaves the run folder.
var ErrOutside = errors.New("the path leaves the run folder")

// ErrGone is the error for a path an event named whose file is gone, as
// after a run started again with --fresh or a cleanup of the runs.
var ErrGone = errors.New("the content is no longer kept: the run folder was started afresh or cleaned up")

// Reader reads the content of one run folder.
type Reader struct {
	mu  sync.Mutex
	dir string
}

// Open reads the run folder dir.
func Open(dir string) *Reader {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return &Reader{dir: dir}
}

// Dir is the run folder the reader reads.
func (r *Reader) Dir() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dir
}

// Move has the reader read the run folder dir from now on: the one a
// runner that started in a folder of its own went on in.
func (r *Reader) Move(dir string) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	r.mu.Lock()
	r.dir = dir
	r.mu.Unlock()
}

// path is rel, a slash-separated path relative to the run folder as an
// event names it, in the run folder. It refuses one that leaves it.
func (r *Reader) path(rel string) (string, error) {
	clean := path.Clean(filepath.ToSlash(rel))
	if rel == "" || path.IsAbs(clean) || filepath.IsAbs(rel) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%q: %w", rel, ErrOutside)
	}
	return filepath.Join(r.Dir(), filepath.FromSlash(clean)), nil
}

// gone turns the error of reading what rel names into ErrGone when the file
// is not there.
func gone(rel string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: %w", rel, ErrGone)
	}
	return err
}

// exists fails with ErrGone when nothing is at p, which rel names.
func exists(rel, p string) error {
	_, err := os.Stat(p)
	return gone(rel, err)
}

// Project is the folder the run started in, as the run's record names it,
// which its steps' relative paths are relative to. It fails with ErrGone
// while the record is not there.
func (r *Reader) Project() (string, error) {
	st, err := rundir.Read(r.Dir())
	if err != nil {
		return "", gone(rundir.StateFile, err)
	}
	if st.Project == "" {
		return "", errors.New("the run's record names no project folder to read a step's files in")
	}
	return st.Project, nil
}
