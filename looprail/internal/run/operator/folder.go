// Package operator owns the operator folder, <run folder>/operator/: the
// layout docs/guide/run-folder.md gives it, its typed files, the journal through which the
// operator's tool server tells the run's process what a tool call did, and
// the handle a front end holds on the run's operator.
package operator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Dir is the operator folder's name inside a run folder.
const Dir = "operator"

const (
	notesFile      = "notes.md"
	reflectionFile = "reflection.md"
	titleFile      = "title.txt"
	answersDir     = "answers"
	proposalsDir   = "proposals"
	scriptsDir     = "scripts"
	turnsDir       = "turns"
)

// ErrEscapes is the error for a path that leaves the operator folder.
var ErrEscapes = errors.New("the path leaves the operator folder")

// Folder is the operator folder of one run. It writes nowhere else.
type Folder struct {
	root string
	// hide is applied to the text of what the folder writes; nil hides
	// nothing.
	hide func(string) string
}

// HideWith has the folder hide what it writes with hide: the run's
// secrets, as LRP-0025 has them hidden from everything the run
// writes. It covers notes.md, title.txt, the answers, reflection.md, the
// proposals, the scripts and their runs, a proposal turn's question.json
// and the journal entries.
func (f *Folder) HideWith(hide func(string) string) { f.hide = hide }

// hidden is s with the folder's secrets hidden.
func (f *Folder) hidden(s string) string {
	if f.hide == nil {
		return s
	}
	return f.hide(s)
}

// Open opens the operator folder of the run folder runDir, which must exist.
// The operator folder itself is made on the first write.
func Open(runDir string) (*Folder, error) {
	abs, err := filepath.Abs(runDir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("run folder: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("run folder %s is not a folder", abs)
	}
	return &Folder{root: filepath.Join(abs, Dir)}, nil
}

// Root is the operator folder's absolute path.
func (f *Folder) Root() string { return f.root }

// Path resolves rel, a slash-separated path relative to the operator folder,
// and refuses one that leaves it.
func (f *Folder) Path(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("%q: %w", rel, ErrEscapes)
	}
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	inside, err := filepath.Rel(f.root, p)
	if err != nil || inside == "." || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%q: %w", rel, ErrEscapes)
	}
	return p, nil
}

// NotesPath is the path of notes.md.
func (f *Folder) NotesPath() string { return filepath.Join(f.root, notesFile) }

// TitlePath is the path of title.txt.
func (f *Folder) TitlePath() string { return filepath.Join(f.root, titleFile) }

// ReflectionPath is the path of reflection.md.
func (f *Folder) ReflectionPath() string { return filepath.Join(f.root, reflectionFile) }

// AnswerPath is the path of answers/<n>.md.
func (f *Folder) AnswerPath(n int) string {
	return filepath.Join(f.root, answersDir, strconv.Itoa(n)+".md")
}

// ProposalPath is the path of proposals/<n>.toml.
func (f *Folder) ProposalPath(n int) string {
	return filepath.Join(f.root, proposalsDir, strconv.Itoa(n)+".toml")
}

// TurnDir is the path of turns/<n>/.
func (f *Folder) TurnDir(n int) string {
	return filepath.Join(f.root, turnsDir, strconv.Itoa(n))
}

// TurnRel is turns/<n>/ relative to the run folder, slash-separated, as
// operator/turns/3.
func TurnRel(n int) string {
	return Dir + "/" + turnsDir + "/" + strconv.Itoa(n)
}

func (f *Folder) mkdir(rel string) (string, error) {
	p, err := f.Path(rel)
	if err != nil {
		return "", err
	}
	return p, os.MkdirAll(p, 0o755)
}

// numbered is the pattern of the names in a folder that hold a number:
// prefix, the number, then suffix.
type numbered struct{ prefix, suffix string }

func (p numbered) name(n int) string { return p.prefix + strconv.Itoa(n) + p.suffix }

func (p numbered) number(name string) (int, bool) {
	rest, ok := strings.CutPrefix(name, p.prefix)
	if !ok {
		return 0, false
	}
	digits, ok := strings.CutSuffix(rest, p.suffix)
	if !ok || digits == "" || digits[0] == '0' {
		return 0, false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(digits)
	return n, err == nil
}

// numbers lists, in order, the numbers of the names in dir that match p.
func numbers(dir string, p numbered) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []int
	for _, e := range entries {
		if n, ok := p.number(e.Name()); ok {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out, nil
}

// maxTries bounds how many numbers a writer tries when other writers keep
// taking them first.
const maxTries = 1000

// allocate takes the first free number in dir above the highest in use,
// calling claim with each candidate path until one succeeds. claim must fail
// with os.ErrExist when another writer holds the path, so two processes
// writing at once get different numbers.
func allocate(dir string, p numbered, claim func(path string) error) (int, error) {
	ns, err := numbers(dir, p)
	if err != nil {
		return 0, err
	}
	n := 1
	if len(ns) > 0 {
		n = ns[len(ns)-1] + 1
	}
	for range maxTries {
		err := claim(filepath.Join(dir, p.name(n)))
		if err == nil {
			return n, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return 0, err
		}
		n++
	}
	return 0, fmt.Errorf("no free number in %s after %d tries", dir, maxTries)
}

// createNumbered writes data to the first free name of p in dir. The file
// appears whole: it is written aside and linked into place, which fails when
// the name is taken.
func createNumbered(dir string, p numbered, data []byte) (int, error) {
	tmp, err := writeTemp(dir, data)
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp)
	return allocate(dir, p, func(path string) error { return os.Link(tmp, path) })
}

func writeTemp(dir string, data []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, ".write-*")
	if err != nil {
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// writeAtomic replaces path with data, so a reader sees the old file or the
// new one, never part of it.
func writeAtomic(path string, data []byte) error {
	tmp, err := writeTemp(filepath.Dir(path), data)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
