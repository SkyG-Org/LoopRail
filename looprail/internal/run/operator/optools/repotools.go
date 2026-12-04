package optools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type repoListIn struct {
	Path     string `json:"path,omitempty" jsonschema:"A folder relative to the working folder, or to the worktree when one is named; that folder itself by default."`
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder; the working folder by default."`
	Offset   int    `json:"offset,omitempty" jsonschema:"How many entries to pass over, 0 by default."`
	Limit    int    `json:"limit,omitempty" jsonschema:"The most entries to return: 50 by default, at most 200."`
}

type repoReadIn struct {
	Path     string `json:"path" jsonschema:"A file relative to the working folder, or to the worktree when one is named."`
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder; the working folder by default."`
	From     int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	To       int    `json:"to,omitempty" jsonschema:"The last line; at most 500 lines after from, and 200 by default."`
}

func (s *Server) repoTools() []tool {
	return []tool{
		{"repo.list", typed(s.repoList),
			"The files and folders in a folder of the run's working folder, or of a worktree of its git repository, a page at a time, folders marked with a trailing /. A path that leaves that folder, by .. or a symlink, is refused."},
		{"repo.read", typed(s.repoRead),
			"A file of the run's working folder, or of a worktree of its git repository, by lines, numbered from 1, at most 500 lines a call. A path that leaves that folder, by .. or a symlink, is refused."},
	}
}

// errNoProject is the error of a repo tool when the run's record names no
// working folder.
var errNoProject = errors.New("the run's record names no working folder")

// maxFileBytes bounds how much of a file repo.read reads.
const maxFileBytes = 16 << 20

// repoPath cleans rel, a slash-separated path relative to the working
// folder, and refuses one that leaves it. Symlinks are refused by os.Root
// when the path is opened.
func repoPath(rel string) (string, error) {
	if rel == "" || rel == "." {
		return ".", nil
	}
	if path.IsAbs(rel) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%q: give a path relative to the working folder", rel)
	}
	clean := path.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%q leaves the working folder", rel)
	}
	return clean, nil
}

// openRoot opens dir, the working folder or one of its worktrees, so that
// nothing opened through it can leave it, by .. or by a symlink.
func openRoot(dir string) (*os.Root, error) {
	if dir == "" {
		return nil, errNoProject
	}
	return os.OpenRoot(dir)
}

// escapes says err is os.Root's refusal of a path that leaves it, which has
// no error value of its own.
func escapes(err error) bool { return err != nil && strings.Contains(err.Error(), "escapes") }

func refusal(rel string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%q: no such file or folder in the working folder", rel)
	}
	if escapes(err) {
		return fmt.Errorf("%q leaves the working folder", rel)
	}
	return err
}

// open opens rel in root, which opened dir. os.Root refuses every absolute
// symlink, so one that names a path inside dir is followed here, and opened
// by that path.
func open(root *os.Root, dir, rel string) (*os.File, error) {
	f, err := root.Open(rel)
	if !escapes(err) {
		return f, err
	}
	base, err1 := filepath.EvalSymlinks(dir)
	real, err2 := filepath.EvalSymlinks(filepath.Join(dir, filepath.FromSlash(rel)))
	if err1 != nil || err2 != nil {
		return nil, err
	}
	inside, ierr := filepath.Rel(base, real)
	if ierr != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return nil, err
	}
	return root.Open(inside)
}

type entryView struct {
	Name string `json:"name"`
	Size int64  `json:"size,omitempty"`
	Link string `json:"symlink,omitempty"`
}

type listOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string      `json:"worktree,omitempty"`
	Path     string      `json:"path"`
	Entries  []entryView `json:"entries"`
	Total    int         `json:"total"`
	Next     int         `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

func (s *Server) repoList(ctx context.Context, in repoListIn) (any, error) {
	rel, err := repoPath(in.Path)
	if err != nil {
		return nil, err
	}
	base, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	root, err := openRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := open(root, base, rel)
	if err != nil {
		return nil, refusal(in.Path, err)
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, refusal(in.Path, err)
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	page, next, more, err := pageItems(entries, in.Offset, in.Limit, Name("repo.list"), "entries", func(_ int, e os.DirEntry) entryView {
		v := entryView{Name: e.Name()}
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			// Where it points is told, not followed.
			link, _ := root.Readlink(path.Join(rel, e.Name()))
			v.Link = cut(link, maxLineBytes)
		case e.IsDir():
			v.Name += "/"
		default:
			if info, err := e.Info(); err == nil {
				v.Size = info.Size()
			}
		}
		return v
	})
	if err != nil {
		return nil, err
	}
	return listOut{Worktree: shown, Path: rel, Entries: page, Total: len(entries), Next: next, More: more}, nil
}

type readOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string `json:"worktree,omitempty"`
	Path     string `json:"path"`
	Binary   bool   `json:"binary,omitempty"`
	Lines
}

func (s *Server) repoRead(ctx context.Context, in repoReadIn) (any, error) {
	rel, err := repoPath(in.Path)
	if err != nil {
		return nil, err
	}
	base, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	from := max(in.From, 1)
	n := 0
	if in.To != 0 {
		if in.To < from {
			return nil, fmt.Errorf("to (%d) is before from (%d)", in.To, from)
		}
		n = in.To - from + 1
		if n > MaxLines {
			return nil, fmt.Errorf("at most %d lines a call: to is at most %d", MaxLines, from+MaxLines-1)
		}
	}
	root, err := openRoot(base)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := open(root, base, rel)
	if err != nil {
		return nil, refusal(in.Path, err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if info.IsDir() {
		return nil, fmt.Errorf("%q is a folder: list it with %s", in.Path, Name("repo.list"))
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes))
	if err != nil {
		return nil, refusal(in.Path, err)
	}
	if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
		return readOut{Worktree: shown, Path: rel, Binary: true, Lines: Lines{Lines: []Line{}}}, nil
	}
	page, err := pageLines(splitLines(string(b)), from, n, Name("repo.read"))
	if err != nil {
		return nil, err
	}
	return readOut{Worktree: shown, Path: rel, Lines: page}, nil
}
