package optools

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type gitLinesIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	From     int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type gitLogIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Rev      string `json:"rev,omitempty" jsonschema:"A commit, branch or tag to start from, or a range a..b or a...b; HEAD by default."`
	Path     string `json:"path,omitempty" jsonschema:"Only the commits that changed this path, relative to the working folder, or to the worktree when one is named."`
	Author   string `json:"author,omitempty" jsonschema:"Only the commits whose author matches this regular expression."`
	Since    string `json:"since,omitempty" jsonschema:"Only the commits after this date, as git reads one: 2026-11-01, or 2 weeks ago."`
	Until    string `json:"until,omitempty" jsonschema:"Only the commits before this date, as since."`
	Grep     string `json:"grep,omitempty" jsonschema:"Only the commits whose message matches this regular expression."`
	Stat     bool   `json:"stat,omitempty" jsonschema:"Add the files each commit changed, with how many lines."`
	N        int    `json:"n,omitempty" jsonschema:"How many commits: 20 by default, at most 200."`
	Skip     int    `json:"skip,omitempty" jsonschema:"How many of the newest commits to pass over, 0 by default."`
	From     int    `json:"from,omitempty" jsonschema:"The first line of the result, counted from 1; 1 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type gitDiffIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	From     string `json:"from,omitempty" jsonschema:"A commit, branch or tag to diff from; HEAD by default, against the working folder."`
	To       string `json:"to,omitempty" jsonschema:"A commit, branch or tag to diff to; the working folder by default."`
	Path     string `json:"path,omitempty" jsonschema:"Only the changes under this path, relative to the working folder, or to the worktree when one is named."`
	Staged   bool   `json:"staged,omitempty" jsonschema:"The changes staged in the index, against from, instead of those in the working folder."`
	Stat     bool   `json:"stat,omitempty" jsonschema:"Only the files changed, with how many lines."`
	NameOnly bool   `json:"name_only,omitempty" jsonschema:"Only the names of the files changed."`
	FromLine int    `json:"from_line,omitempty" jsonschema:"The first line of the diff, counted from 1; 1 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type gitShowIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Rev      string `json:"rev" jsonschema:"A commit, branch or tag."`
	Path     string `json:"path,omitempty" jsonschema:"A file or folder as it was at rev, relative to the working folder, or to the worktree when one is named; the commit itself by default."`
	Stat     bool   `json:"stat,omitempty" jsonschema:"For a commit, only the files it changed, with how many lines, not its diff."`
	From     int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type gitBlameIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Path     string `json:"path" jsonschema:"A file, relative to the working folder, or to the worktree when one is named."`
	Rev      string `json:"rev,omitempty" jsonschema:"A commit, branch or tag to blame the file as it was at; the working folder's file by default."`
	From     int    `json:"from,omitempty" jsonschema:"The first line of the file, counted from 1; 1 by default."`
	To       int    `json:"to,omitempty" jsonschema:"The last line; at most 500 lines after from, and 200 by default."`
}

type gitGrepIn struct {
	Worktree   string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Pattern    string `json:"pattern" jsonschema:"An extended regular expression, as git grep -E reads it."`
	Rev        string `json:"rev,omitempty" jsonschema:"A commit, branch or tag to search the files of; the tracked files of the working folder by default."`
	Path       string `json:"path,omitempty" jsonschema:"Only the files under this path, relative to the working folder, or to the worktree when one is named."`
	IgnoreCase bool   `json:"ignore_case,omitempty" jsonschema:"Match letters in either case."`
	Offset     int    `json:"offset,omitempty" jsonschema:"How many matches to pass over, 0 by default."`
	Max        int    `json:"max,omitempty" jsonschema:"The most matches to return: 50 by default, at most 200."`
}

type gitLsFilesIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Path     string `json:"path,omitempty" jsonschema:"Only the files under this path, relative to the working folder, or to the worktree when one is named."`
	Others   bool   `json:"others,omitempty" jsonschema:"The untracked files git does not ignore, instead of the tracked ones."`
	Ignored  bool   `json:"ignored,omitempty" jsonschema:"The untracked files git ignores, instead of the tracked ones."`
	Modified bool   `json:"modified,omitempty" jsonschema:"Only the tracked files changed in the working folder."`
	From     int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type gitBranchesIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Remote   bool   `json:"remote,omitempty" jsonschema:"List the remote-tracking branches too."`
	Contains string `json:"contains,omitempty" jsonschema:"Only the branches that hold this commit, branch or tag."`
	Offset   int    `json:"offset,omitempty" jsonschema:"How many branches to pass over, 0 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most branches to return: 50 by default, at most 200."`
}

type gitRepoIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
}

func (s *Server) gitTools() []tool {
	return []tool{
		{"git.status", typed(s.gitStatus),
			"The changed and untracked files of the working folder, a worktree or another git work tree, from git status, by lines. Runs only git status, which changes nothing; to compare files with the index git runs the clean filters the repository's config names, so it reads only the working folder and its worktrees."},
		{"git.log", typed(s.gitLog),
			"Commits, one a line: hash, date, author and subject, with the files each changed if asked, filtered by path, author, date or message. Runs only git log, which changes nothing."},
		{"git.diff", typed(s.gitDiff),
			"The diff between two commits, or from one (HEAD by default) to the working folder or the index, by lines, or only the files changed. Runs only git diff, with no external diff tool, which changes nothing; to diff the working files git runs the clean filters the repository's config names, so it does that only in the working folder and its worktrees."},
		{"git.show", typed(s.gitShow),
			"A commit with its message and diff, or a file or folder as it was at a commit, by lines. Runs only git show, which changes nothing."},
		{"git.blame", typed(s.gitBlame),
			"Who last changed each line of a file, in which commit and when, a range of lines at a time. Runs only git blame, which changes nothing; with no rev it reads the working file through the clean filters the repository's config names, so it needs rev outside the working folder and its worktrees."},
		{"git.grep", typed(s.gitGrep),
			"The lines of tracked files, or of the files at a commit, that match a regular expression, each with its file and line number. Runs only git grep, which changes nothing."},
		{"git.ls_files", typed(s.gitLsFiles),
			"The tracked files, or the untracked, ignored or changed ones, by lines. Runs only git ls-files, which changes nothing; to find the changed files git runs the clean filters the repository's config names, so modified reads only the working folder and its worktrees."},
		{"git.branches", typed(s.gitBranches),
			"The branches, with each one's commit, its upstream and how far ahead and behind it is, the current one marked. Runs only git for-each-ref, which changes nothing."},
		{"git.worktrees", typed(s.gitWorktrees),
			"The worktrees of the repository: each one's path, branch, HEAD, and whether it is locked or can be pruned. Runs only git worktree list, which changes nothing."},
		{"git.state", typed(s.gitState),
			"Where the repository stands: HEAD, its branch and upstream, how far ahead and behind, a merge, rebase, cherry-pick, revert or bisect in progress, and how many stashes. Runs only git commands that change nothing."},
	}
}

// gitOut is a git tool's lines, and the worktree the call named, as the
// tool resolved it.
type gitOut struct {
	Worktree string `json:"worktree,omitempty"`
	Lines
}

// maxWorktrees is how many worktrees the error of one that git does not
// list names.
const maxWorktrees = 20

// worktree is the folder a tool reads for its input worktree: the working
// folder for "", else a worktree of the working folder's git repository
// that git worktree list gives, named by its path or by one relative to the
// working folder, else any other git work tree. shown is the worktree as
// the result names it: relative to the working folder when inside it, ""
// for the working folder.
func (s *Server) worktree(ctx context.Context, name string) (dir, shown string, err error) {
	dir, shown, _, err = s.findWorktree(ctx, name)
	return dir, shown, err
}

// checkedOut is worktree for a call that compares a work tree's files with
// its index, which runs the clean filters (filter.<name>.clean) the
// repository's own config and .gitattributes name. It refuses a work tree
// of any repository but the working folder's, whose config the run already
// trusts, and says what to call instead.
func (s *Server) checkedOut(ctx context.Context, name, call, instead string) (dir, shown string, err error) {
	dir, shown, own, err := s.findWorktree(ctx, name)
	if err != nil {
		return "", "", err
	}
	if !own {
		return "", "", foreignTree(name, call, instead)
	}
	return dir, shown, nil
}

// foreignTree is the error of a call that compares the files of the work
// tree name, of another repository than the working folder's, with its
// index.
func foreignTree(name, call, instead string) error {
	return fmt.Errorf("%s compares the files of %q with its index, which runs the filter commands that repository's own config names, so it reads only the working folder and its worktrees there; %s", call, name, instead)
}

// findWorktree is worktree, and own says the work tree is of the working
// folder's repository: the working folder, a worktree git lists for it, or
// a folder inside one of them.
func (s *Server) findWorktree(ctx context.Context, name string) (dir, shown string, own bool, err error) {
	if name == "" {
		return s.project, "", true, nil
	}
	want := name
	if !filepath.IsAbs(want) {
		if s.project == "" {
			return "", "", false, errNoProject
		}
		want = filepath.Join(s.project, want)
	}
	var listed []string
	if s.git {
		if dir, listed, err = s.listedWorktree(ctx, want); err != nil || dir != "" {
			return dir, s.relative(dir), err == nil, err
		}
	}
	if isGitRepo(ctx, want) {
		return want, s.relative(want), s.git && sameRepo(ctx, s.project, want), nil
	}
	if len(listed) == 0 {
		return "", "", false, fmt.Errorf("%q is no git work tree", name)
	}
	if len(listed) > maxWorktrees {
		listed = append(listed[:maxWorktrees], "…")
	}
	return "", "", false, fmt.Errorf("%q is no git work tree; the working folder's worktrees are %s", name, strings.Join(listed, ", "))
}

// sameRepo says the work trees a and b share one repository, and so its
// config: git names the same common git folder for both.
func sameRepo(ctx context.Context, a, b string) bool {
	common := func(dir string) string {
		out, err := runGit(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return ""
		}
		real, err := filepath.EvalSymlinks(strings.TrimSpace(out))
		if err != nil {
			return ""
		}
		return real
	}
	ca := common(a)
	return ca != "" && ca == common(b)
}

// listedWorktree is the worktree of the working folder's repository at
// want, "" when git lists none there, and the worktrees git lists.
func (s *Server) listedWorktree(ctx context.Context, want string) (string, []string, error) {
	out, err := runGit(ctx, s.project, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return "", nil, err
	}
	want, err = filepath.EvalSymlinks(want)
	found := err == nil
	var listed []string
	for _, path := range listedWorktrees(out) {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		if found && real == want {
			return path, nil, nil
		}
		listed = append(listed, s.relative(path))
	}
	return "", listed, nil
}

// listedWorktrees are the paths of the worktrees git worktree list
// --porcelain -z gives in out, but those it marks bare or prunable.
func listedWorktrees(out string) []string {
	var paths []string
	for _, w := range parseWorktrees(out) {
		if !w.Bare && w.Prunable == nil {
			paths = append(paths, w.Path)
		}
	}
	return paths
}

// relative is path relative to the working folder when it is inside it,
// else path itself.
func (s *Server) relative(path string) string {
	if s.project == "" {
		return path
	}
	base, err1 := filepath.EvalSymlinks(s.project)
	real, err2 := filepath.EvalSymlinks(path)
	if err1 != nil || err2 != nil {
		return path
	}
	rel, err := filepath.Rel(base, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return filepath.ToSlash(rel)
}

const (
	gitTimeout = 30 * time.Second
	// maxGitBytes bounds how much of git's output a tool reads.
	maxGitBytes = 8 << 20
)

// gitFixed are the arguments every git command starts with: no pager, no
// lock or index refresh written, no fsmonitor hook run, no signature
// checked, and paths taken as written.
var gitFixed = []string{"--no-pager", "--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false",
	"-c", "core.untrackedCache=false", "-c", "log.showSignature=false", "-c", "color.ui=false"}

// runGit runs git in dir with the fixed arguments and then args, and
// returns its output, at most maxGitBytes of it.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append([]string{}, gitFixed...), args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	out, errOut := &capped{max: maxGitBytes}, &capped{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.buf.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[0], msg)
	}
	return out.buf.String(), nil
}

// capped keeps the first max bytes written to it and drops the rest.
type capped struct {
	max int
	buf bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func isGitRepo(ctx context.Context, dir string) bool {
	out, err := runGit(ctx, dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// gitLines runs git in dir, the worktree shown names, and pages its lines.
func gitLines(ctx context.Context, dir, shown, call string, from, max int, args ...string) (any, error) {
	if _, _, err := window(from, max); err != nil {
		return nil, err
	}
	out, err := runGit(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	page, err := pageLines(hideKeyBlocks(splitLines(out)), from, max, call)
	if err != nil {
		return nil, err
	}
	return gitOut{Worktree: shown, Lines: page}, nil
}

func (s *Server) gitStatus(ctx context.Context, in gitLinesIn) (any, error) {
	dir, shown, err := s.checkedOut(ctx, in.Worktree, Name("git.status"),
		fmt.Sprintf("call %s for its branch and what is in progress, %s with others for its untracked files, %s with staged for what is staged, or %s and %s for its files",
			Name("git.state"), Name("git.ls_files"), Name("git.diff"), Name("fs.stat"), Name("fs.read")))
	if err != nil {
		return nil, err
	}
	return gitLines(ctx, dir, shown, Name("git.status"), in.From, in.Max, "status", "--porcelain=v1", "--branch", "--untracked-files=normal")
}

const (
	maxCommits = 200
	// maxGitText bounds a text the operator gives git to match, such as an
	// author or a date.
	maxGitText = 200
)

// gitText checks a text the operator gives git as the value of an option,
// named so in the error.
func gitText(name, v string) error {
	if len(v) > maxGitText || strings.ContainsAny(v, "\x00\n") {
		return fmt.Errorf("%s is one line of at most %d bytes", name, maxGitText)
	}
	return nil
}

func (s *Server) gitLog(ctx context.Context, in gitLogIn) (any, error) {
	if in.N < 0 || in.N > maxCommits || in.Skip < 0 {
		return nil, fmt.Errorf("n is at most %d, and skip is not negative", maxCommits)
	}
	filters := []struct{ name, flag, v string }{
		{"author", "--author=", in.Author}, {"since", "--since=", in.Since}, {"until", "--until=", in.Until}, {"grep", "--grep=", in.Grep},
	}
	for _, f := range filters {
		if err := gitText(f.name, f.v); err != nil {
			return nil, err
		}
	}
	dir, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	n := cmp.Or(in.N, 20)
	args := []string{"log", "--no-color", "--no-decorate", "--no-ext-diff", "--no-textconv", "--date=iso-strict",
		"--format=%H %ad %an%x09%s", "-n", strconv.Itoa(n), "--skip=" + strconv.Itoa(in.Skip)}
	for _, f := range filters {
		if f.v != "" {
			args = append(args, f.flag+f.v)
		}
	}
	if in.Stat {
		args = append(args, "--stat")
	}
	if in.Rev != "" {
		rev, err := revRange(ctx, dir, in.Rev)
		if err != nil {
			return nil, err
		}
		args = append(args, "--end-of-options", rev)
	}
	args = append(args, "--")
	if in.Path != "" {
		args = append(args, in.Path)
	}
	return gitLines(ctx, dir, shown, Name("git.log"), in.From, in.Max, args...)
}

// revision is what a revision the operator names may look like: no option,
// no space and nothing a shell would read.
var revision = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./~^@{}-]*$`)

// resolve turns a revision into the commit it names in the worktree dir, so
// only a hash reaches the git command a tool runs.
func resolve(ctx context.Context, dir, rev string) (string, error) {
	if len(rev) > 200 || !revision.MatchString(rev) || strings.Contains(rev, "..") {
		return "", fmt.Errorf("%q is not a commit, branch or tag", rev)
	}
	out, err := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%q names no commit", rev)
	}
	return strings.TrimSpace(out), nil
}

// revRange resolves a revision, or a range a..b or a...b whose ends may be
// empty for HEAD, to hashes.
func revRange(ctx context.Context, dir, rev string) (string, error) {
	sep := "..."
	a, b, ok := strings.Cut(rev, sep)
	if !ok {
		sep = ".."
		a, b, ok = strings.Cut(rev, sep)
	}
	if !ok {
		return resolve(ctx, dir, rev)
	}
	var ends []string
	for _, end := range []string{a, b} {
		hash, err := resolve(ctx, dir, cmp.Or(end, "HEAD"))
		if err != nil {
			return "", err
		}
		ends = append(ends, hash)
	}
	return ends[0] + sep + ends[1], nil
}

func (s *Server) gitDiff(ctx context.Context, in gitDiffIn) (any, error) {
	if in.To != "" && in.From == "" {
		return nil, errors.New("give from with to")
	}
	if in.To != "" && in.Staged {
		return nil, errors.New("give to or staged, not both")
	}
	if _, _, err := window(in.FromLine, in.Max); err != nil {
		return nil, err
	}
	dir, shown, own, err := s.findWorktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	if !own && in.To == "" && !in.Staged {
		return nil, foreignTree(in.Worktree, Name("git.diff"), fmt.Sprintf("give to, or staged, to diff commits or the index, or call %s for its files", Name("fs.read")))
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv"}
	switch {
	case in.NameOnly:
		args = append(args, "--name-only")
	case in.Stat:
		args = append(args, "--stat")
	}
	if in.Staged {
		args = append(args, "--cached")
	}
	from := cmp.Or(in.From, "HEAD")
	hash, err := resolve(ctx, dir, from)
	switch {
	case err == nil:
		args = append(args, "--end-of-options", hash)
	case in.From != "":
		return nil, err
	}
	// With no HEAD, as in a repository with no commit yet, the diff is the
	// working folder's against the index.
	if in.To != "" {
		to, err := resolve(ctx, dir, in.To)
		if err != nil {
			return nil, err
		}
		args = append(args, to)
	}
	args = append(args, "--")
	if in.Path != "" {
		args = append(args, in.Path)
	}
	return gitLines(ctx, dir, shown, Name("git.diff"), in.FromLine, in.Max, args...)
}

func (s *Server) gitShow(ctx context.Context, in gitShowIn) (any, error) {
	if in.Rev == "" {
		return nil, errors.New("name a commit, branch or tag as rev")
	}
	dir, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	hash, err := resolve(ctx, dir, in.Rev)
	if err != nil {
		return nil, err
	}
	if in.Path == "" {
		args := []string{"show", "--no-color", "--no-ext-diff", "--no-textconv", "--format=fuller", "--date=iso-strict"}
		if in.Stat {
			args = append(args, "--stat")
		}
		return gitLines(ctx, dir, shown, Name("git.show"), in.From, in.Max, append(args, "--end-of-options", hash, "--")...)
	}
	rel, err := treePath(dir, in.Path)
	if err != nil {
		return nil, err
	}
	if _, _, err := window(in.From, in.Max); err != nil {
		return nil, err
	}
	out, err := runGit(ctx, dir, "show", "--no-color", "--no-textconv", "--end-of-options", hash+":"+rel)
	if err != nil {
		return nil, err
	}
	if binary([]byte(out)) {
		return readOut{Worktree: shown, Path: in.Path, Binary: true, Size: int64(len(out)), Lines: Lines{Lines: []Line{}}}, nil
	}
	page, err := pageLines(hideKeyBlocks(splitLines(out)), in.From, in.Max, Name("git.show"))
	if err != nil {
		return nil, err
	}
	return gitOut{Worktree: shown, Lines: page}, nil
}

// treePath is p, a path relative to the worktree dir or absolute inside
// it, as git names an object at a commit: ./ and the path relative to dir.
func treePath(dir, p string) (string, error) {
	if strings.ContainsAny(p, "\x00\n") {
		return "", fmt.Errorf("%q is no path", p)
	}
	if filepath.IsAbs(p) {
		base, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		if real, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
			p = filepath.Join(real, filepath.Base(p))
		}
		if p, err = filepath.Rel(base, p); err != nil {
			return "", err
		}
	}
	return "./" + filepath.ToSlash(filepath.Clean(p)), nil
}

func (s *Server) gitBlame(ctx context.Context, in gitBlameIn) (any, error) {
	if in.Path == "" {
		return nil, errors.New("name a file as path")
	}
	from, n, err := readWindow(in.From, in.To, 0)
	if err != nil {
		return nil, err
	}
	n = cmp.Or(n, defaultLines)
	dir, shown, own, err := s.findWorktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	if !own && in.Rev == "" {
		return nil, foreignTree(in.Worktree, Name("git.blame"), "give rev, such as HEAD, to blame the file as it was at a commit")
	}
	args := []string{"blame", "--no-textconv", "--date=short", "-L", strconv.Itoa(from) + ","}
	if in.Rev != "" {
		hash, err := resolve(ctx, dir, in.Rev)
		if err != nil {
			return nil, err
		}
		args = append(args, hash)
	}
	out, err := runGit(ctx, dir, append(args, "--", in.Path)...)
	if err != nil {
		return nil, err
	}
	lines := hideKeyBlocks(splitLines(out))
	page := Lines{Lines: []Line{}, Total: from - 1 + len(lines)}
	var size pageSize
	for i, l := range lines[:min(n, len(lines))] {
		line := Line{N: from + i, Text: text.ClipBytes(l, maxLineBytes, text.CutBytes)}
		if !size.fits(line) {
			break
		}
		page.Lines = append(page.Lines, line)
	}
	if len(page.Lines) < len(lines) {
		page.Next = from + len(page.Lines)
		page.More = fmt.Sprintf("call %s again with from = %d for the next lines", Name("git.blame"), page.Next)
	}
	return gitOut{Worktree: shown, Lines: page}, nil
}

func (s *Server) gitGrep(ctx context.Context, in gitGrepIn) (any, error) {
	if in.Pattern == "" || len(in.Pattern) > maxPattern || strings.ContainsAny(in.Pattern, "\x00\n") {
		return nil, fmt.Errorf("pattern is one line of 1 to %d bytes", maxPattern)
	}
	dir, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	args := []string{"grep", "--no-color", "--no-textconv", "-z", "-n", "-I", "-E"}
	if in.IgnoreCase {
		args = append(args, "-i")
	}
	args = append(args, "-e", in.Pattern)
	hash := ""
	if in.Rev != "" {
		if hash, err = resolve(ctx, dir, in.Rev); err != nil {
			return nil, err
		}
		args = append(args, hash)
	}
	args = append(args, "--")
	if in.Path != "" {
		args = append(args, in.Path)
	}
	out, err := runGit(ctx, dir, args...)
	if err != nil {
		// git grep fails, with nothing to say, when no line matches.
		if !strings.HasSuffix(err.Error(), "exit status 1") {
			return nil, err
		}
		out = ""
	}
	matches := gitGrepMatches(out, hash)
	page, next, more, err := pageItems(matches, in.Offset, in.Max, Name("git.grep"), "matches", func(_ int, m grepMatch) grepMatch {
		m.Text = text.ClipBytes(m.Text, maxLineBytes, text.CutBytes)
		return m
	})
	if err != nil {
		return nil, err
	}
	return gitGrepOut{Worktree: shown, Matches: page, Total: len(matches), Next: next, More: more}, nil
}

type gitGrepOut struct {
	Worktree string      `json:"worktree,omitempty"`
	Matches  []grepMatch `json:"matches"`
	Total    int         `json:"total"`
	Next     int         `json:"next_offset,omitempty"`
	More     string      `json:"more,omitempty"`
}

// gitGrepMatches reads the matches git grep -z -n gives in out, each a
// path, with hash: before it when a commit was searched, its line number
// and its text. The lines inside a private key block are hidden, file by
// file.
func gitGrepMatches(out, hash string) []grepMatch {
	var matches []grepMatch
	var texts []string
	flush := func(from int) {
		for i, block := range hideKeyBlocks(texts) {
			matches[from+i].Text = block
		}
		texts = nil
	}
	start := 0
	for _, line := range splitLines(out) {
		f := strings.SplitN(line, "\x00", 3)
		if len(f) != 3 {
			continue
		}
		n, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		p := strings.TrimPrefix(f[0], hash+":")
		if len(matches) > 0 && matches[len(matches)-1].Path != p {
			flush(start)
			start = len(matches)
		}
		matches = append(matches, grepMatch{Path: p, N: n})
		texts = append(texts, f[2])
	}
	flush(start)
	return matches
}

func (s *Server) gitLsFiles(ctx context.Context, in gitLsFilesIn) (any, error) {
	dir, shown, own, err := s.findWorktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	if !own && in.Modified {
		return nil, foreignTree(in.Worktree, Name("git.ls_files")+" with modified", fmt.Sprintf("leave modified out, or call %s with staged", Name("git.diff")))
	}
	args := []string{"ls-files"}
	switch {
	case in.Ignored:
		args = append(args, "--others", "--ignored", "--exclude-standard")
	case in.Others:
		args = append(args, "--others", "--exclude-standard")
	}
	if in.Modified {
		args = append(args, "--modified")
	}
	args = append(args, "--")
	if in.Path != "" {
		args = append(args, in.Path)
	}
	return gitLines(ctx, dir, shown, Name("git.ls_files"), in.From, in.Max, args...)
}

type branchView struct {
	Name     string `json:"name"`
	Commit   string `json:"commit"`
	Current  bool   `json:"current,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	// Gone says the upstream no longer exists.
	Gone    bool   `json:"upstream_gone,omitempty"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

type branchesOut struct {
	Worktree string       `json:"worktree,omitempty"`
	Branches []branchView `json:"branches"`
	Total    int          `json:"total"`
	Next     int          `json:"next_offset,omitempty"`
	More     string       `json:"more,omitempty"`
}

var aheadBehind = regexp.MustCompile(`(ahead|behind) (\d+)`)

func (s *Server) gitBranches(ctx context.Context, in gitBranchesIn) (any, error) {
	dir, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	args := []string{"for-each-ref", "--format=%(refname:short)%00%(objectname:short)%00%(HEAD)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(committerdate:iso-strict)%00%(subject)"}
	if in.Contains != "" {
		hash, err := resolve(ctx, dir, in.Contains)
		if err != nil {
			return nil, err
		}
		args = append(args, "--contains="+hash)
	}
	args = append(args, "refs/heads")
	if in.Remote {
		args = append(args, "refs/remotes")
	}
	out, err := runGit(ctx, dir, args...)
	if err != nil {
		return nil, err
	}
	var branches []branchView
	for _, line := range splitLines(out) {
		f := strings.Split(line, "\x00")
		if len(f) != 7 || strings.HasSuffix(f[0], "/HEAD") {
			continue
		}
		b := branchView{Name: f[0], Commit: f[1], Current: f[2] == "*", Upstream: f[3], Gone: f[4] == "gone", Date: f[5], Subject: text.ClipBytes(f[6], maxLineBytes, text.CutBytes)}
		for _, m := range aheadBehind.FindAllStringSubmatch(f[4], -1) {
			n, _ := strconv.Atoi(m[2])
			if m[1] == "ahead" {
				b.Ahead = n
			} else {
				b.Behind = n
			}
		}
		branches = append(branches, b)
	}
	page, next, more, err := pageItems(branches, in.Offset, in.Max, Name("git.branches"), "branches", func(_ int, b branchView) branchView { return b })
	if err != nil {
		return nil, err
	}
	return branchesOut{Worktree: shown, Branches: page, Total: len(branches), Next: next, More: more}, nil
}

type worktreeView struct {
	Path     string  `json:"path"`
	Head     string  `json:"head,omitempty"`
	Branch   string  `json:"branch,omitempty"`
	Detached bool    `json:"detached,omitempty"`
	Bare     bool    `json:"bare,omitempty"`
	Locked   *string `json:"locked,omitempty"`
	Prunable *string `json:"prunable,omitempty"`
}

// parseWorktrees reads the worktrees git worktree list --porcelain -z
// gives in out. Locked and Prunable hold the reason given, "" for none.
func parseWorktrees(out string) []worktreeView {
	var all []worktreeView
	var w *worktreeView
	reason := func(field, key string) *string {
		r := strings.TrimPrefix(strings.TrimPrefix(field, key), " ")
		return &r
	}
	for _, field := range strings.Split(out, "\x00") {
		switch {
		case field == "":
			w = nil
		case strings.HasPrefix(field, "worktree "):
			all = append(all, worktreeView{Path: strings.TrimPrefix(field, "worktree ")})
			w = &all[len(all)-1]
		case w == nil:
		case strings.HasPrefix(field, "HEAD "):
			w.Head = strings.TrimPrefix(field, "HEAD ")
		case strings.HasPrefix(field, "branch "):
			w.Branch = strings.TrimPrefix(strings.TrimPrefix(field, "branch "), "refs/heads/")
		case field == "detached":
			w.Detached = true
		case field == "bare":
			w.Bare = true
		case field == "locked" || strings.HasPrefix(field, "locked "):
			w.Locked = reason(field, "locked")
		case field == "prunable" || strings.HasPrefix(field, "prunable "):
			w.Prunable = reason(field, "prunable")
		}
	}
	return all
}

type worktreesOut struct {
	Worktree  string         `json:"worktree,omitempty"`
	Worktrees []worktreeView `json:"worktrees"`
	Total     int            `json:"total"`
	Next      int            `json:"next_offset,omitempty"`
	More      string         `json:"more,omitempty"`
}

type gitWorktreesIn struct {
	Worktree string `json:"worktree,omitempty" jsonschema:"A worktree of the working folder's git repository, by its path as git worktree list gives it or relative to the working folder, or any other git work tree, where a call that compares its files with its index is refused; the working folder by default."`
	Offset   int    `json:"offset,omitempty" jsonschema:"How many worktrees to pass over, 0 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most worktrees to return: 50 by default, at most 200."`
}

func (s *Server) gitWorktrees(ctx context.Context, in gitWorktreesIn) (any, error) {
	dir, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	out, err := runGit(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	all := parseWorktrees(out)
	page, next, more, err := pageItems(all, in.Offset, in.Max, Name("git.worktrees"), "worktrees", func(_ int, w worktreeView) worktreeView { return w })
	if err != nil {
		return nil, err
	}
	return worktreesOut{Worktree: shown, Worktrees: page, Total: len(all), Next: next, More: more}, nil
}

type stateOut struct {
	Worktree string `json:"worktree,omitempty"`
	Head     string `json:"head,omitempty"`
	// Branch is HEAD's branch, "" when HEAD is detached.
	Branch   string `json:"branch,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	// InProgress are the operations started and not yet ended: merge,
	// rebase, am, cherry-pick, revert and bisect.
	InProgress []string `json:"in_progress"`
	Stashes    int      `json:"stashes"`
}

// inProgress are the files in a git folder that say an operation is under
// way, and the operation.
var inProgress = []struct{ file, op string }{
	{"MERGE_HEAD", "merge"}, {"rebase-merge", "rebase"}, {"rebase-apply/rebasing", "rebase"}, {"rebase-apply/applying", "am"},
	{"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"}, {"BISECT_LOG", "bisect"},
}

func (s *Server) gitState(ctx context.Context, in gitRepoIn) (any, error) {
	dir, shown, err := s.worktree(ctx, in.Worktree)
	if err != nil {
		return nil, err
	}
	gitDir, err := runGit(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	gitDir = strings.TrimSpace(gitDir)
	out := stateOut{Worktree: shown, InProgress: []string{}}
	if head, err := runGit(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD"); err == nil {
		out.Head = strings.TrimSpace(head)
	}
	if branch, err := runGit(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		out.Branch = strings.TrimSpace(branch)
	}
	if up, err := runGit(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); err == nil {
		out.Upstream = strings.TrimSpace(up)
		if counts, err := runGit(ctx, dir, "rev-list", "--left-right", "--count", "HEAD...@{upstream}"); err == nil {
			if f := strings.Fields(counts); len(f) == 2 {
				out.Ahead, _ = strconv.Atoi(f[0])
				out.Behind, _ = strconv.Atoi(f[1])
			}
		}
	}
	for _, p := range inProgress {
		if _, err := os.Stat(filepath.Join(gitDir, p.file)); err == nil && !slices.Contains(out.InProgress, p.op) {
			out.InProgress = append(out.InProgress, p.op)
		}
	}
	if n, err := runGit(ctx, dir, "rev-list", "--walk-reflogs", "--count", "refs/stash", "--"); err == nil {
		out.Stashes, _ = strconv.Atoi(strings.TrimSpace(n))
	}
	return out, nil
}
