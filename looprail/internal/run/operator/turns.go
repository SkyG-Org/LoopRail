package operator

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// TurnKind is what one turn of the operator is for.
type TurnKind string

const (
	TurnNote          TurnKind = "note"
	TurnInvestigation TurnKind = "investigation"
	TurnAnswer        TurnKind = "answer"
	TurnReflection    TurnKind = "reflection"
	TurnStuckCheck    TurnKind = "stuck_check"
)

var turnKinds = []TurnKind{TurnNote, TurnInvestigation, TurnAnswer, TurnReflection, TurnStuckCheck}

func (k TurnKind) check() error {
	if slices.Contains(turnKinds, k) {
		return nil
	}
	return fmt.Errorf("%q is no kind of turn", k)
}

// Turn is one turn of the operator: its number, which names turns/<n>/, and
// its kind.
type Turn struct {
	N    int      `json:"n"`
	Kind TurnKind `json:"kind"`
}

// currentFile marks the turn in progress. The tool server lives across
// turns, so the run's process writes it before each prompt and a tool reads
// it to find the turn's journal.
const currentFile = "current.json"

// ErrNoTurn is the error Current returns before any turn was marked.
var ErrNoTurn = errors.New("no operator turn is in progress")

// NewTurn makes the next turns/<n>/ for a turn of kind.
func (f *Folder) NewTurn(kind TurnKind) (Turn, error) {
	if err := kind.check(); err != nil {
		return Turn{}, err
	}
	dir, err := f.mkdir(turnsDir)
	if err != nil {
		return Turn{}, err
	}
	n, err := allocate(dir, numbered{}, func(path string) error { return os.Mkdir(path, 0o755) })
	if err != nil {
		return Turn{}, fmt.Errorf("turn: %w", err)
	}
	return Turn{N: n, Kind: kind}, nil
}

// SetCurrent marks t as the turn in progress.
func (f *Folder) SetCurrent(t Turn) error {
	if err := t.Kind.check(); err != nil {
		return err
	}
	if info, err := os.Stat(f.TurnDir(t.N)); err != nil || !info.IsDir() {
		return fmt.Errorf("turn %d was never made", t.N)
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return writeAtomic(f.currentPath(), append(b, '\n'))
}

// Current reads the turn in progress.
func (f *Folder) Current() (Turn, error) {
	b, err := os.ReadFile(f.currentPath())
	if errors.Is(err, os.ErrNotExist) {
		return Turn{}, ErrNoTurn
	}
	if err != nil {
		return Turn{}, err
	}
	var t Turn
	if err := json.Unmarshal(b, &t); err != nil {
		return Turn{}, fmt.Errorf("%s: %w", currentFile, err)
	}
	if err := t.Kind.check(); err != nil {
		return Turn{}, fmt.Errorf("%s: %w", currentFile, err)
	}
	return t, nil
}

func (f *Folder) currentPath() string { return filepath.Join(f.root, turnsDir, currentFile) }
