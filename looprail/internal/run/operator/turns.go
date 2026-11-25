package operator

import (
	"bytes"
	"cmp"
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

// LinesFile is the file of turns/<n>/ that holds the turn's lines as they
// come, one TurnLine per line, so a reader follows the current turn there.
const LinesFile = "lines.jsonl"

// TurnLine is one line of a turn: its thinking, a message or a tool call.
// N counts the turn's lines from 0, and a line written again with the same
// N replaces it, as a thought grows. Text is the end of the line so far,
// with the run's secrets hidden.
type TurnLine struct {
	N    int    `json:"n"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// TurnLines is a turn's LinesFile, open for append.
type TurnLines struct {
	f *os.File
}

// OpenLines opens turns/<n>/lines.jsonl for append, making it.
func (f *Folder) OpenLines(n int) (*TurnLines, error) {
	fh, err := os.OpenFile(filepath.Join(f.TurnDir(n), LinesFile), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &TurnLines{f: fh}, nil
}

// Append writes l as one line.
func (l *TurnLines) Append(line TurnLine) error {
	b, err := json.Marshal(line)
	if err != nil {
		return err
	}
	_, err = l.f.Write(append(b, '\n'))
	return err
}

func (l *TurnLines) Close() error { return l.f.Close() }

// Lines reads turns/<n>/lines.jsonl: each line as it was last written, in
// the order of N. A last line still being written is left out.
func (f *Folder) Lines(n int) ([]TurnLine, error) {
	b, err := os.ReadFile(filepath.Join(f.TurnDir(n), LinesFile))
	if err != nil {
		return nil, err
	}
	return ParseLines(b), nil
}

// ParseLines folds the content of a LinesFile into its lines, each as it
// was last written, in the order of N.
func ParseLines(b []byte) []TurnLine {
	byN := map[int]TurnLine{}
	for raw := range bytes.Lines(b) {
		if !bytes.HasSuffix(raw, []byte{'\n'}) {
			break
		}
		var l TurnLine
		if json.Unmarshal(raw, &l) == nil {
			byN[l.N] = l
		}
	}
	out := make([]TurnLine, 0, len(byN))
	for _, l := range byN {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b TurnLine) int { return cmp.Compare(a.N, b.N) })
	return out
}
