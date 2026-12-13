package optools

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type fsReadIn struct {
	Path     string `json:"path" jsonschema:"A file: an absolute path, or one relative to the working folder, or to the worktree when one is named."`
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree; the working folder by default."`
	From     int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	To       int    `json:"to,omitempty" jsonschema:"The last line; at most 500 lines after from, and 200 by default."`
	Tail     int    `json:"tail,omitempty" jsonschema:"The last this many lines of the file instead, at most 500."`
}

type fsTreeIn struct {
	Path     string `json:"path,omitempty" jsonschema:"A folder: an absolute path, or one relative to the working folder, or to the worktree when one is named; that folder itself by default."`
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree; the working folder by default."`
	Depth    int    `json:"depth,omitempty" jsonschema:"How many folders deep to list: 1 lists the folder's own entries; 2 by default, at most 20."`
	Offset   int    `json:"offset,omitempty" jsonschema:"How many entries to pass over, 0 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most entries to return: 50 by default, at most 200."`
}

type fsGlobIn struct {
	Pattern  string `json:"pattern" jsonschema:"A glob of slash-separated parts, each as path.Match reads it, where a part ** matches any number of folders, as src/**/*_test.go. An absolute pattern searches from its first part with a wildcard."`
	Root     string `json:"root,omitempty" jsonschema:"The folder the pattern is relative to: an absolute path, or one relative to the working folder, or to the worktree when one is named; that folder itself by default."`
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree; the working folder by default."`
	Offset   int    `json:"offset,omitempty" jsonschema:"How many files to pass over, 0 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most files to return: 50 by default, at most 200."`
}

type fsGrepIn struct {
	Pattern    string `json:"pattern" jsonschema:"A regular expression (RE2 syntax, as Go reads it) a line must match."`
	Path       string `json:"path,omitempty" jsonschema:"A file or folder to search: an absolute path, or one relative to the working folder, or to the worktree when one is named; that folder itself by default."`
	Worktree   string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree; the working folder by default."`
	Glob       string `json:"glob,omitempty" jsonschema:"Only files that match this glob: against the file's name, or against its path under the folder searched when it holds a /, as fs_glob reads a pattern."`
	IgnoreCase bool   `json:"ignore_case,omitempty" jsonschema:"Match letters in either case."`
	Context    int    `json:"context,omitempty" jsonschema:"How many lines before and after each match to show, at most 10; none by default."`
	All        bool   `json:"all,omitempty" jsonschema:"Search the files git ignores too. Inside a git work tree only the files git does not ignore are searched by default."`
	Offset     int    `json:"offset,omitempty" jsonschema:"How many matches to pass over, 0 by default."`
	Max        int    `json:"max,omitempty" jsonschema:"The most matches to return: 50 by default, at most 200."`
}

type fsStatIn struct {
	Path     string `json:"path" jsonschema:"A file, folder or symlink: an absolute path, or one relative to the working folder, or to the worktree when one is named."`
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree; the working folder by default."`
}

func (s *Server) fsTools() []tool {
	return []tool{
		{"fs.glob", typed(s.fsGlob),
			"The files whose path matches a glob, ** for any number of folders, newest first, a page at a time, with their size and time. Reads any folder the user running looprail can read; .git folders are passed over. Changes nothing."},
		{"fs.grep", typed(s.fsGrep),
			"The lines of files that match a regular expression, each with its file and line number and the lines around it if asked, a page at a time. Passes over binary files and .git folders, and inside a git work tree the files git ignores, unless all is set. Reads any file the user running looprail can read. Changes nothing."},
		{"fs.tree", typed(s.fsTree),
			"The files and folders under a folder, to a depth, with each file's size and where each symlink points, folders marked with a trailing /, a page at a time. Lists a .git folder but not what is in it. Reads any folder the user running looprail can read. Changes nothing."},
		{"fs.stat", typed(s.fsStat),
			"A file's, folder's or symlink's kind, size, mode, time, owner and group, and where a symlink points. Changes nothing."},
		{"fs.read", typed(s.fsRead),
			"A file by lines, numbered from 1, at most 500 lines a call, or its last lines with tail; for a binary file, a hex dump of its start. Reads any file the user running looprail can read. Changes nothing."},
	}
}

// errNoProject is the error of a tool given a relative path when the run's
// record names no working folder.
var errNoProject = errors.New("the run's record names no working folder: give an absolute path")

// The bounds on what a file tool reads.
const (
	// maxFileBytes bounds how much of one file a tool reads.
	maxFileBytes = 16 << 20
	// maxWalk bounds how many entries a tool that walks folders visits.
	maxWalk = 100_000
	// maxGrepBytes bounds how much fs.grep reads over all files.
	maxGrepBytes = 256 << 20
	// walkTimeout bounds how long a tool that walks folders takes.
	walkTimeout = 30 * time.Second
	// hexBytes is how much of a binary file fs.read shows.
	hexBytes = 256
)

// fsPath is the path p names, and the worktree the result names: p itself
// when absolute, else p under the working folder, or under the worktree
// named.
func (s *Server) fsPath(ctx context.Context, worktree, p string) (string, string, error) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), "", nil
	}
	base, shown, err := s.worktree(ctx, worktree)
	if err != nil {
		return "", "", err
	}
	if base == "" {
		return "", "", errNoProject
	}
	return filepath.Join(base, filepath.FromSlash(p)), shown, nil
}

// shownPath is p as a result names it: as given, cleaned, "." for none.
func shownPath(p string) string {
	if p == "" {
		return "."
	}
	return filepath.ToSlash(filepath.Clean(p))
}

func pathError(p string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%q: no such file or folder", p)
	}
	if errors.Is(err, fs.ErrPermission) {
		return fmt.Errorf("%q: the user running looprail may not read it", p)
	}
	return err
}

// binary says b, the start of a file, holds a NUL byte, as no text does.
func binary(b []byte) bool { return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 }

type readOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string `json:"worktree,omitempty"`
	Path     string `json:"path"`
	Binary   bool   `json:"binary,omitempty"`
	Size     int64  `json:"size,omitempty"`
	// Hex is the start of a binary file, as hexdump -C shows it.
	Hex  []string `json:"hex,omitempty"`
	Note string   `json:"note,omitempty"`
	Lines
}

// readWindow is the first line and how many lines from, to and tail ask
// for; n is 0 for the default.
func readWindow(from, to, tail int) (int, int, error) {
	if from < 0 || to < 0 || tail < 0 {
		return 0, 0, errors.New("from, to and tail are counted from 1")
	}
	if tail > 0 {
		if from != 0 || to != 0 {
			return 0, 0, errors.New("give tail or from and to, not both")
		}
		if tail > MaxLines {
			return 0, 0, fmt.Errorf("tail is at most %d lines", MaxLines)
		}
		return 0, tail, nil
	}
	from = max(from, 1)
	if to == 0 {
		return from, 0, nil
	}
	if to < from {
		return 0, 0, fmt.Errorf("to (%d) is before from (%d)", to, from)
	}
	if to-from+1 > MaxLines {
		return 0, 0, fmt.Errorf("at most %d lines a call: to is at most %d", MaxLines, from+MaxLines-1)
	}
	return from, to - from + 1, nil
}

func (s *Server) fsRead(ctx context.Context, in fsReadIn) (any, error) {
	from, n, err := readWindow(in.From, in.To, in.Tail)
	if err != nil {
		return nil, err
	}
	file, shown, err := s.fsPath(ctx, in.Worktree, in.Path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%q is a folder: list it with %s", in.Path, Name("fs.tree"))
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is no regular file, but a %s: see it with %s", in.Path, kindOf(info.Mode()), Name("fs.stat"))
	}
	out := readOut{Worktree: shown, Path: shownPath(in.Path)}
	tailOfBig := in.Tail > 0 && info.Size() > maxFileBytes
	if tailOfBig {
		if _, err := f.Seek(-maxFileBytes, io.SeekEnd); err != nil {
			return nil, err
		}
		out.Note = fmt.Sprintf("the file holds %d bytes: its lines are counted from the start of its last %d", info.Size(), maxFileBytes)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes))
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	if binary(b) {
		out.Binary, out.Size, out.Hex, out.Lines = true, info.Size(), s.hexPreview(b), Lines{Lines: []Line{}}
		return out, nil
	}
	if !tailOfBig && info.Size() > maxFileBytes {
		out.Note = fmt.Sprintf("the file holds %d bytes: only its first %d are read; see its end with tail", info.Size(), maxFileBytes)
	}
	content := string(b)
	if tailOfBig {
		if _, rest, ok := strings.Cut(content, "\n"); ok {
			content = rest
		}
	}
	lines := hideKeyBlocks(splitLines(content))
	if in.Tail > 0 {
		from = max(len(lines)-in.Tail+1, 1)
	}
	out.Lines, err = pageLines(lines, from, n, Name("fs.read"))
	if err != nil {
		return nil, err
	}
	return out, nil
}

// hexPreview is the start of a binary file b, as hexdump -C shows it, with
// the secrets in it hidden first, so no dump line holds a piece of one.
func (s *Server) hexPreview(b []byte) []string {
	hidden := []byte(redact.Text(string(b[:min(len(b), 16*hexBytes)]), s.hide))
	return splitLines(hex.Dump(hidden[:min(len(hidden), hexBytes)]))
}

type entryView struct {
	Name string `json:"name"`
	Size int64  `json:"size,omitempty"`
	Link string `json:"symlink,omitempty"`
}

type treeOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string      `json:"worktree,omitempty"`
	Path     string      `json:"path"`
	Entries  []entryView `json:"entries"`
	Total    int         `json:"total"`
	Next     int         `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
	// Stopped says the listing stopped before its end, and why.
	Stopped string `json:"stopped,omitempty"`
}

const (
	defaultDepth = 2
	maxDepth     = 20
)

// walkDir is the folder dir, through any symlinks to it, ready to walk, or
// an error that names p when it is no folder.
func walkDir(p, dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", pathError(p, err)
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", pathError(p, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is no folder", p)
	}
	return real, nil
}

// walk calls visit for every entry under dir but dir, relative to it, in
// order, passing over what is in a .git folder and folders it cannot read,
// within maxWalk entries and walkTimeout. It returns why it stopped early,
// "" when it did not.
func walk(ctx context.Context, dir string, visit func(rel string, d fs.DirEntry) error) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, walkTimeout)
	defer cancel()
	seen := 0
	errFull := errors.New("full")
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if p == dir {
			return err
		}
		if err != nil {
			return nil
		}
		if seen++; seen > maxWalk {
			return errFull
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if err := visit(filepath.ToSlash(rel), d); err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		return nil
	})
	switch {
	case errors.Is(err, errFull):
		return fmt.Sprintf("it passed %d entries: name a smaller folder", maxWalk), nil
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("it took longer than %s: name a smaller folder", walkTimeout), nil
	}
	return "", err
}

func (s *Server) fsTree(ctx context.Context, in fsTreeIn) (any, error) {
	if in.Depth < 0 || in.Depth > maxDepth {
		return nil, fmt.Errorf("depth is 1 to %d", maxDepth)
	}
	depth := cmp.Or(in.Depth, defaultDepth)
	abs, shown, err := s.fsPath(ctx, in.Worktree, in.Path)
	if err != nil {
		return nil, err
	}
	dir, err := walkDir(in.Path, abs)
	if err != nil {
		return nil, err
	}
	var entries []entryView
	stopped, err := walk(ctx, dir, func(rel string, d fs.DirEntry) error {
		entries = append(entries, entryOf(dir, rel, d))
		if d.IsDir() && strings.Count(rel, "/")+1 >= depth {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	page, next, more, err := pageItems(entries, in.Offset, in.Max, Name("fs.tree"), "entries", func(_ int, e entryView) entryView { return e })
	if err != nil {
		return nil, err
	}
	return treeOut{Worktree: shown, Path: shownPath(in.Path), Entries: page, Total: len(entries), Next: next, More: more, Stopped: stopped}, nil
}

// entryOf is the entry d at rel under dir: a folder with a trailing /, a
// symlink with where it points, which is told, not followed, or a file
// with its size.
func entryOf(dir, rel string, d fs.DirEntry) entryView {
	v := entryView{Name: rel}
	switch {
	case d.Type()&fs.ModeSymlink != 0:
		link, _ := os.Readlink(filepath.Join(dir, filepath.FromSlash(rel)))
		v.Link = text.ClipBytes(link, maxLineBytes, text.CutBytes)
	case d.IsDir():
		v.Name += "/"
	default:
		if info, err := d.Info(); err == nil {
			v.Size = info.Size()
		}
	}
	return v
}

// glob is a pattern of slash-separated parts, each as path.Match reads it,
// where a part ** matches any number of folders.
type glob []string

// maxPatternStars bounds how many ** parts a glob holds, so matching stays
// quick.
const maxPatternStars = 4

func parseGlob(pattern string) (glob, error) {
	if pattern == "" || len(pattern) > maxPattern {
		return nil, fmt.Errorf("pattern is a glob of 1 to %d bytes", maxPattern)
	}
	var g glob
	for part := range strings.SplitSeq(strings.Trim(pattern, "/"), "/") {
		if part == "" || part == "." || (part == "**" && len(g) > 0 && g[len(g)-1] == "**") {
			continue
		}
		if _, err := path.Match(part, ""); err != nil {
			return nil, fmt.Errorf("pattern %q: %w", pattern, err)
		}
		g = append(g, part)
	}
	if len(g) == 0 {
		return nil, fmt.Errorf("pattern %q matches no file", pattern)
	}
	if strings.Count(pattern, "**") > maxPatternStars {
		return nil, fmt.Errorf("pattern holds at most %d **", maxPatternStars)
	}
	return g, nil
}

// split is the parts of g with no wildcard that start it, as a path, and
// the rest of it.
func (g glob) split() (string, glob) {
	i := slices.IndexFunc(g, func(p string) bool { return strings.ContainsAny(p, `*?[\`) })
	if i < 0 {
		i = len(g) - 1
	}
	return path.Join(g[:i]...), g[i:]
}

// deep says g matches at any depth.
func (g glob) deep() bool { return slices.Contains(g, "**") }

func (g glob) match(rel string) bool { return matchParts(g, strings.Split(rel, "/")) }

func matchParts(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := range len(name) + 1 {
				if matchParts(pat[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], name[0]); !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

type fileView struct {
	Path  string    `json:"path"`
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
}

type globOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string     `json:"worktree,omitempty"`
	Root     string     `json:"root"`
	Files    []fileView `json:"files"`
	Total    int        `json:"total"`
	Next     int        `json:"next_offset,omitempty"`
	More     string     `json:"more,omitempty"`
	// Stopped says the search stopped before its end, and why.
	Stopped string `json:"stopped,omitempty"`
}

func (s *Server) fsGlob(ctx context.Context, in fsGlobIn) (any, error) {
	g, err := parseGlob(in.Pattern)
	if err != nil {
		return nil, err
	}
	root := in.Root
	if path.IsAbs(in.Pattern) {
		if in.Root != "" {
			return nil, errors.New("give root or an absolute pattern, not both")
		}
		root = "/"
	}
	abs, shown, err := s.fsPath(ctx, in.Worktree, root)
	if err != nil {
		return nil, err
	}
	prefix, rest := g.split()
	dir, err := walkDir(path.Join(shownPath(root), prefix), filepath.Join(abs, filepath.FromSlash(prefix)))
	if err != nil {
		return nil, err
	}
	var files []fileView
	stopped, err := walk(ctx, dir, func(rel string, d fs.DirEntry) error {
		if d.IsDir() {
			if !rest.deep() && strings.Count(rel, "/")+1 >= len(rest) {
				return filepath.SkipDir
			}
			return nil
		}
		if !rest.match(rel) {
			return nil
		}
		v := fileView{Path: path.Join(prefix, rel)}
		if root == "/" {
			v.Path = "/" + v.Path
		}
		if info, err := d.Info(); err == nil {
			v.Size, v.MTime = info.Size(), info.ModTime().UTC()
		}
		files = append(files, v)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(files, func(a, b fileView) int { return cmp.Or(b.MTime.Compare(a.MTime), strings.Compare(a.Path, b.Path)) })
	page, next, more, err := pageItems(files, in.Offset, in.Max, Name("fs.glob"), "files", func(_ int, f fileView) fileView { return f })
	if err != nil {
		return nil, err
	}
	return globOut{Worktree: shown, Root: shownPath(root), Files: page, Total: len(files), Next: next, More: more, Stopped: stopped}, nil
}

type grepMatch struct {
	Path   string `json:"path"`
	N      int    `json:"n"`
	Text   string `json:"text"`
	Before []Line `json:"before,omitempty"`
	After  []Line `json:"after,omitempty"`
}

type grepOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string      `json:"worktree,omitempty"`
	Path     string      `json:"path"`
	Matches  []grepMatch `json:"matches"`
	Next     int         `json:"next_offset,omitempty"`
	More     string      `json:"more,omitempty"`
	// Stopped says the search stopped before its end, and why.
	Stopped string `json:"stopped,omitempty"`
}

const (
	maxContext = 10
	// contextLineBytes is the most of one line around a match a result
	// holds, so a match and its context fit on a page.
	contextLineBytes = 1000
)

// grepRun is one fs.grep call: what it looks for and the page it fills.
type grepRun struct {
	re      *regexp.Regexp
	filter  func(rel string) bool
	context int
	offset  int
	limit   int
	seen    int
	read    int64
	size    pageSize
	out     *grepOut
}

func (s *Server) fsGrep(ctx context.Context, in fsGrepIn) (any, error) {
	run, err := newGrepRun(in)
	if err != nil {
		return nil, err
	}
	abs, shown, err := s.fsPath(ctx, in.Worktree, in.Path)
	if err != nil {
		return nil, err
	}
	run.out.Worktree, run.out.Path = shown, shownPath(in.Path)
	info, err := os.Stat(abs)
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	if !info.IsDir() {
		run.file(abs, shownPath(in.Path))
		return run.out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, walkTimeout)
	defer cancel()
	files, stopped, err := grepFiles(ctx, abs, in.All)
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	run.out.Stopped = stopped
	for _, rel := range files {
		if ctx.Err() != nil {
			run.out.Stopped = fmt.Sprintf("it took longer than %s: name a smaller folder or a glob", walkTimeout)
			break
		}
		if run.read > maxGrepBytes {
			run.out.Stopped = fmt.Sprintf("it read %d MB: name a smaller folder or a glob", maxGrepBytes>>20)
			break
		}
		if run.filter(rel) && !run.file(filepath.Join(abs, filepath.FromSlash(rel)), rel) {
			break
		}
	}
	return run.out, nil
}

func newGrepRun(in fsGrepIn) (*grepRun, error) {
	if in.Pattern == "" || len(in.Pattern) > maxPattern {
		return nil, fmt.Errorf("pattern is a regular expression of 1 to %d bytes", maxPattern)
	}
	expr := in.Pattern
	if in.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("pattern: %w", err)
	}
	if in.Offset < 0 || in.Max < 0 || in.Max > maxItems {
		return nil, fmt.Errorf("offset is not negative, and max is at most %d", maxItems)
	}
	if in.Context < 0 || in.Context > maxContext {
		return nil, fmt.Errorf("context is 0 to %d lines", maxContext)
	}
	run := &grepRun{re: re, context: in.Context, offset: in.Offset, limit: cmp.Or(in.Max, defaultItems),
		filter: func(string) bool { return true }, out: &grepOut{Matches: []grepMatch{}}}
	if in.Glob != "" {
		g, err := parseGlob(in.Glob)
		if err != nil {
			return nil, err
		}
		named := !strings.Contains(strings.Trim(in.Glob, "/"), "/")
		run.filter = func(rel string) bool {
			if named {
				return g.match(path.Base(rel))
			}
			return g.match(rel)
		}
	}
	return run, nil
}

// grepFiles are the files under dir, relative to it, that fs.grep reads:
// inside a git work tree, unless all is set, those git lists as tracked or
// untracked and not ignored; else every file but those in a .git folder.
func grepFiles(ctx context.Context, dir string, all bool) ([]string, string, error) {
	if !all && isGitRepo(ctx, dir) {
		out, err := runGit(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
		if err == nil {
			files := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
			slices.Sort(files)
			return slices.Compact(files), "", nil
		}
	}
	var files []string
	stopped, err := walk(ctx, dir, func(rel string, d fs.DirEntry) error {
		if !d.IsDir() {
			files = append(files, rel)
		}
		return nil
	})
	return files, stopped, err
}

// file searches the file at p, named rel, and says whether the page has
// room for more.
func (r *grepRun) file(p, rel string) bool {
	if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
		return true
	}
	f, err := os.Open(p)
	if err != nil {
		return true
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFileBytes))
	f.Close()
	r.read += int64(len(b))
	if err != nil || binary(b) {
		return true
	}
	lines := hideKeyBlocks(splitLines(string(b)))
	for i, line := range lines {
		if !r.re.MatchString(line) {
			continue
		}
		if r.seen++; r.seen <= r.offset {
			continue
		}
		m := grepMatch{Path: rel, N: i + 1, Text: text.ClipBytes(line, maxLineBytes, text.CutBytes),
			Before: around(lines, i-r.context, i), After: around(lines, i+1, i+1+r.context)}
		if len(r.out.Matches) == r.limit || !r.size.fits(m) {
			r.out.Next = r.seen - 1
			r.out.More = fmt.Sprintf("call %s again with offset = %d for the next matches", Name("fs.grep"), r.out.Next)
			return false
		}
		r.out.Matches = append(r.out.Matches, m)
	}
	return true
}

// around is the lines from to to of lines, 0-based and to excluded, each
// numbered from 1, within the file.
func around(lines []string, from, to int) []Line {
	var out []Line
	for i := max(from, 0); i < min(to, len(lines)); i++ {
		out = append(out, Line{N: i + 1, Text: text.ClipBytes(lines[i], contextLineBytes, text.CutBytes)})
	}
	return out
}

type statOut struct {
	// Worktree is the worktree the call named, as the tool resolved it.
	Worktree string    `json:"worktree,omitempty"`
	Path     string    `json:"path"`
	Kind     string    `json:"kind"`
	Size     int64     `json:"size"`
	Mode     string    `json:"mode"`
	Perm     string    `json:"perm"`
	MTime    time.Time `json:"mtime"`
	Link     string    `json:"symlink,omitempty"`
	// LinkKind is what the symlink points to, "missing" when nothing is
	// there.
	LinkKind string `json:"symlink_kind,omitempty"`
	UID      *int   `json:"uid,omitempty"`
	GID      *int   `json:"gid,omitempty"`
	User     string `json:"user,omitempty"`
	Group    string `json:"group,omitempty"`
}

func (s *Server) fsStat(ctx context.Context, in fsStatIn) (any, error) {
	if in.Path == "" {
		return nil, errors.New("name a path")
	}
	abs, shown, err := s.fsPath(ctx, in.Worktree, in.Path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, pathError(in.Path, err)
	}
	out := statOut{Worktree: shown, Path: shownPath(in.Path), Kind: kindOf(info.Mode()), Size: info.Size(),
		Mode: info.Mode().String(), Perm: fmt.Sprintf("%04o", info.Mode().Perm()), MTime: info.ModTime().UTC()}
	if info.Mode()&fs.ModeSymlink != 0 {
		out.Link, _ = os.Readlink(abs)
		out.LinkKind = "missing"
		if to, err := os.Stat(abs); err == nil {
			out.LinkKind = kindOf(to.Mode())
		}
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		uid, gid := int(st.Uid), int(st.Gid)
		out.UID, out.GID = &uid, &gid
		if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
			out.User = u.Username
		}
		if g, err := user.LookupGroupId(strconv.Itoa(gid)); err == nil {
			out.Group = g.Name
		}
	}
	return out, nil
}

// kindOf names the kind of file mode is.
func kindOf(mode fs.FileMode) string {
	switch {
	case mode.IsRegular():
		return "file"
	case mode.IsDir():
		return "folder"
	case mode&fs.ModeSymlink != 0:
		return "symlink"
	case mode&fs.ModeNamedPipe != 0:
		return "named pipe"
	case mode&fs.ModeSocket != 0:
		return "socket"
	case mode&fs.ModeDevice != 0:
		return "device"
	}
	return "other"
}

var (
	keyBegin = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
	keyEnd   = regexp.MustCompile(`-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`)
)

// hideKeyBlocks hides each line inside a private key block, between its
// BEGIN and END lines. Every line is hidden on its own when a result is
// sent, which hides a block's BEGIN line but not the lines after it.
func hideKeyBlocks(lines []string) []string {
	in := false
	for i, l := range lines {
		switch {
		case keyBegin.MatchString(l):
			in = !keyEnd.MatchString(l)
		case in && keyEnd.MatchString(l):
			in = false
		case in:
			lines[i] = redact.Mark
		}
	}
	return lines
}
