package operator

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

// TurnKind is what one turn of the operator is for.
type TurnKind string

const (
	TurnNote          TurnKind = "note"
	TurnInvestigation TurnKind = "investigation"
	TurnAnswer        TurnKind = "answer"
	TurnReflection    TurnKind = "reflection"
	TurnStuckCheck    TurnKind = "stuck_check"
	// TurnProposal proposes an answer to the question a step's agent asks,
	// which turns/<n>/question.json holds.
	TurnProposal TurnKind = "proposal"
	// TurnStatus posts a routine status update on the run.
	TurnStatus TurnKind = "status"
	// TurnReport writes the progress report of the web page's Gen view.
	TurnReport TurnKind = "report"
)

var turnKinds = []TurnKind{TurnNote, TurnInvestigation, TurnAnswer, TurnReflection, TurnStuckCheck, TurnProposal, TurnStatus, TurnReport}

func (k TurnKind) check() error {
	if slices.Contains(turnKinds, k) {
		return nil
	}
	return fmt.Errorf("%q is no kind of turn", k)
}

// Turn is one turn of the operator: its number, which names turns/<n>/, and
// its kind. WrapUp says the turn passed 3/4 of its time or token budget, so the
// tools that read close and ask it to respond. FixesTried is how many fix
// steps the failure an investigation is about already ran. RedrawSeconds,
// on a report turn, is how long after the report that last changed the
// picture report.post holds the next change back, the setting
// gen.redraw_every_minutes, zero for no limit; QuietSeconds is how long a
// live agent step may stay quiet when no report says, the setting
// gen.quiet_ok_minutes.
type Turn struct {
	N             int      `json:"n"`
	Kind          TurnKind `json:"kind"`
	WrapUp        bool     `json:"wrap_up,omitempty"`
	FixesTried    int      `json:"fixes_tried,omitempty"`
	RedrawSeconds int      `json:"redraw_seconds,omitempty"`
	QuietSeconds  int      `json:"quiet_seconds,omitempty"`
}

// currentFile marks the turn in progress of a session that names none, and
// current-<session>.json that of the session named so. The tool server
// lives across turns, so the run's process writes a session's marker before
// each prompt and a tool reads it, by the session SessionEnv names, to find
// the turn's journal. Each session has its own, so turns of several
// sessions run at once.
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

// SetCurrent marks t as the turn in progress of session.
func (f *Folder) SetCurrent(session string, t Turn) error {
	if err := t.Kind.check(); err != nil {
		return err
	}
	path, err := f.currentPath(session)
	if err != nil {
		return err
	}
	if info, err := os.Stat(f.TurnDir(t.N)); err != nil || !info.IsDir() {
		return fmt.Errorf("turn %d was never made", t.N)
	}
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return fsx.Replace(path, append(b, '\n'), fsx.Options{})
}

// Current reads the turn in progress of session.
func (f *Folder) Current(session string) (Turn, error) {
	path, err := f.currentPath(session)
	if err != nil {
		return Turn{}, err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Turn{}, ErrNoTurn
	}
	if err != nil {
		return Turn{}, err
	}
	var t Turn
	if err := json.Unmarshal(b, &t); err != nil {
		return Turn{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if err := t.Kind.check(); err != nil {
		return Turn{}, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return t, nil
}

// ClearCurrent removes the marker of session, as the session closes. A
// marker that is not there is no error.
func (f *Folder) ClearCurrent(session string) error {
	path, err := f.currentPath(session)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// sessionName is what a session's id may hold, so its marker stays in the
// turns folder.
var sessionName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// currentPath is the marker of session: current.json for "", else
// current-<session>.json.
func (f *Folder) currentPath(session string) (string, error) {
	if session == "" {
		return filepath.Join(f.root, turnsDir, currentFile), nil
	}
	if !sessionName.MatchString(session) {
		return "", fmt.Errorf("%q is no operator session's id", session)
	}
	return filepath.Join(f.root, turnsDir, "current-"+session+".json"), nil
}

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

// ToolsFile is the file of turns/<n>/ the tool server appends a line to
// for each tool call of the turn, one ToolCall a line.
const ToolsFile = "tools.jsonl"

// ToolCall is one tool call of a turn, as the tool server answered it: the
// tool's served name, the bytes it sent, the bytes of its result before the
// result was cut, and whether it failed.
type ToolCall struct {
	At        time.Time `json:"at"`
	Tool      string    `json:"tool"`
	Bytes     int       `json:"bytes"`
	FullBytes int       `json:"full_bytes"`
	Error     bool      `json:"error"`
}

// AppendToolCall appends c as one line of turns/<n>/tools.jsonl, making it.
func (f *Folder) AppendToolCall(n int, c ToolCall) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	fh, err := os.OpenFile(filepath.Join(f.TurnDir(n), ToolsFile), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := fh.Write(append(b, '\n')); err != nil {
		fh.Close()
		return err
	}
	return fh.Close()
}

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

// Once says whether turn n does what for the first time, and marks it done
// in the turn's folder, so the tool server, which outlives turns, does it
// once a turn.
func (f *Folder) Once(n int, what string) (bool, error) {
	if !sessionName.MatchString(what) {
		return false, fmt.Errorf("%q names no mark", what)
	}
	fh, err := os.OpenFile(filepath.Join(f.TurnDir(n), what+".done"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, fh.Close()
}

// questionFile is the file of a proposal turn's folder that holds the
// agent's question, so the tool server checks a proposed value against it.
const questionFile = "question.json"

// WriteQuestion writes the question a proposal turn n proposes an answer to,
// with the secrets hidden from its prompt, options, schema, default and
// attachment labels. The tool server checks a proposed value against this
// hidden form, which is all it ever sees.
func (f *Folder) WriteQuestion(n int, q askhuman.Request) error {
	q.Prompt = f.hidden(q.Prompt)
	q.Options = slices.Clone(q.Options)
	for i, o := range q.Options {
		q.Options[i] = askhuman.Option{ID: f.hidden(o.ID), Label: f.hidden(o.Label), Description: f.hidden(o.Description)}
	}
	q.Schema = f.hiddenJSON(q.Schema)
	q.Default = hideValue(f.hidden, q.Default)
	q.Attachments = slices.Clone(q.Attachments)
	for i := range q.Attachments {
		q.Attachments[i].Label = f.hidden(q.Attachments[i].Label)
	}
	b, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return fsx.Replace(filepath.Join(f.TurnDir(n), questionFile), append(b, '\n'), fsx.Options{})
}

// ReadQuestion reads the question of proposal turn n.
func (f *Folder) ReadQuestion(n int) (askhuman.Request, error) {
	var q askhuman.Request
	b, err := os.ReadFile(filepath.Join(f.TurnDir(n), questionFile))
	if err != nil {
		return q, fmt.Errorf("turn %d holds no question: %w", n, err)
	}
	if err := json.Unmarshal(b, &q); err != nil {
		return q, fmt.Errorf("%s of turn %d: %w", questionFile, n, err)
	}
	return q, nil
}
