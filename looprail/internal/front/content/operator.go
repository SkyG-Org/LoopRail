package content

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

// ErrNoNote is the error for a step, or the run, the operator wrote no note
// on.
var ErrNoNote = errors.New("the operator wrote no note on it")

// Note is the operator's whole note on a step, or on the run when Step is
// empty: one short paragraph and the issues it saw.
type Note struct {
	Step   string
	Text   string
	Issues []string
}

// Note is the operator's latest whole note on step, or on the run for "",
// as operator/notes.md holds it. An operator event's text and a step
// event's note are cut; this is not.
func (r *Reader) Note(step string) (Note, error) {
	f, err := operator.Open(r.Dir())
	if err != nil {
		return Note{}, err
	}
	if _, err := os.Stat(f.NotesPath()); err != nil {
		return Note{}, gone(operator.Dir+"/notes.md", err)
	}
	notes, err := f.Notes()
	if err != nil {
		return Note{}, err
	}
	for _, n := range slices.Backward(notes) {
		if n.Step == step {
			return Note{Step: n.Step, Text: n.Text, Issues: n.Issues}, nil
		}
	}
	return Note{}, ErrNoNote
}

// TurnLine is one line of an operator's turn: its thinking, a message or a
// tool call. N counts the turn's lines from 0.
type TurnLine struct {
	N    int
	Kind string
	Text string
}

// turn is the operator folder and the number of the turn whose folder dir
// is, as an operator_work or operator_turn event's dir names it:
// operator/turns/<n>.
func (r *Reader) turn(dir string) (*operator.Folder, int, error) {
	p, err := r.path(dir)
	if err != nil {
		return nil, 0, err
	}
	digits, ok := strings.CutPrefix(path.Clean(filepath.ToSlash(dir)), operator.Dir+"/turns/")
	n, err := strconv.Atoi(digits)
	if !ok || err != nil || n < 1 || operator.TurnRel(n) != path.Clean(filepath.ToSlash(dir)) {
		return nil, 0, fmt.Errorf("%q is no operator turn's folder, %s", dir, operator.TurnRel(1))
	}
	if err := exists(dir, p); err != nil {
		return nil, 0, err
	}
	f, err := operator.Open(r.Dir())
	return f, n, err
}

// TurnLines are the lines of the operator's turn whose folder dir is, each
// as it was last written. A turn that wrote none yet has none.
func (r *Reader) TurnLines(dir string) ([]TurnLine, error) {
	f, n, err := r.turn(dir)
	if err != nil {
		return nil, err
	}
	lines, err := f.Lines(n)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]TurnLine, len(lines))
	for i, l := range lines {
		out[i] = TurnLine{N: l.N, Kind: l.Kind, Text: l.Text}
	}
	return out, nil
}

// Transcript is the transcript.md of the operator's turn whose folder dir
// is: what its session said and did, a block at a time.
func (r *Reader) Transcript(dir string) (string, error) {
	f, n, err := r.turn(dir)
	if err != nil {
		return "", err
	}
	text, err := f.Transcript(n)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("the operator's turn %d has no transcript", n)
	}
	return text, err
}
