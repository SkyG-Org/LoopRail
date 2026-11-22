package optools

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type gitLinesIn struct {
	From int `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max  int `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type gitLogIn struct {
	N    int `json:"n,omitempty" jsonschema:"How many commits: 20 by default, at most 200."`
	Skip int `json:"skip,omitempty" jsonschema:"How many of the newest commits to pass over, 0 by default."`
}

type gitDiffIn struct {
	From     string `json:"from,omitempty" jsonschema:"A commit, branch or tag to diff from; HEAD by default, against the working folder."`
	To       string `json:"to,omitempty" jsonschema:"A commit, branch or tag to diff to; the working folder by default."`
	Path     string `json:"path,omitempty" jsonschema:"Only the changes under this path, relative to the working folder."`
	FromLine int    `json:"from_line,omitempty" jsonschema:"The first line of the diff, counted from 1; 1 by default."`
	Max      int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

func (s *Server) gitTools() []tool {
	return []tool{
		{"repo.git_status", typed(s.gitStatus),
			"The working folder's changed and untracked files, from git status, by lines. Runs only git status, which changes nothing."},
		{"repo.git_log", typed(s.gitLog),
			"The working folder's latest commits, one a line: hash, date, author and subject. Runs only git log."},
		{"repo.git_diff", typed(s.gitDiff),
			"The diff between two commits, or from one (HEAD by default) to the working folder, by lines. Runs only git diff, with no external diff tool."},
	}
}

const (
	gitTimeout = 30 * time.Second
	// maxGitBytes bounds how much of git's output a tool reads.
	maxGitBytes = 8 << 20
)

// gitFixed are the arguments every git command starts with: no pager, no
// lock or index refresh written, no fsmonitor hook run, and paths taken as
// written.
var gitFixed = []string{"--no-pager", "--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false"}

// runGit runs git in dir with the fixed arguments and then args, and
// returns its output, at most maxGitBytes of it.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append([]string{}, gitFixed...), args...)...)
	cmd.Dir = dir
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

func (s *Server) gitLines(ctx context.Context, call string, from, max int, args ...string) (any, error) {
	if _, _, err := window(from, max); err != nil {
		return nil, err
	}
	out, err := runGit(ctx, s.project, args...)
	if err != nil {
		return nil, err
	}
	return pageLines(splitLines(out), from, max, call)
}

func (s *Server) gitStatus(ctx context.Context, in gitLinesIn) (any, error) {
	return s.gitLines(ctx, Name("repo.git_status"), in.From, in.Max, "status", "--porcelain=v1", "--branch", "--untracked-files=normal")
}

const maxCommits = 200

func (s *Server) gitLog(ctx context.Context, in gitLogIn) (any, error) {
	if in.N < 0 || in.N > maxCommits || in.Skip < 0 {
		return nil, fmt.Errorf("n is at most %d, and skip is not negative", maxCommits)
	}
	n := cmp.Or(in.N, 20)
	out, err := runGit(ctx, s.project, "log", "--no-color", "--no-decorate", "--date=iso-strict",
		"--format=%H %ad %an%x09%s", "-n", strconv.Itoa(n), "--skip="+strconv.Itoa(in.Skip))
	if err != nil {
		return nil, err
	}
	return pageLines(splitLines(out), 1, n, Name("repo.git_log"))
}

// revision is what a revision the operator names may look like: no option,
// no space and nothing a shell would read.
var revision = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./~^@{}-]*$`)

// resolve turns a revision into the commit it names, so only a hash reaches
// git diff.
func (s *Server) resolve(ctx context.Context, rev string) (string, error) {
	if len(rev) > 200 || !revision.MatchString(rev) || strings.Contains(rev, "..") {
		return "", fmt.Errorf("%q is not a commit, branch or tag", rev)
	}
	out, err := runGit(ctx, s.project, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%q names no commit", rev)
	}
	return strings.TrimSpace(out), nil
}

func (s *Server) gitDiff(ctx context.Context, in gitDiffIn) (any, error) {
	if in.To != "" && in.From == "" {
		return nil, errors.New("give from with to")
	}
	if _, _, err := window(in.FromLine, in.Max); err != nil {
		return nil, err
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv"}
	from := cmp.Or(in.From, "HEAD")
	hash, err := s.resolve(ctx, from)
	switch {
	case err == nil:
		args = append(args, hash)
	case in.From != "":
		return nil, err
	}
	// With no HEAD, as in a repository with no commit yet, the diff is the
	// working folder's against the index.
	if in.To != "" {
		to, err := s.resolve(ctx, in.To)
		if err != nil {
			return nil, err
		}
		args = append(args, to)
	}
	args = append(args, "--")
	if in.Path != "" {
		rel, err := repoPath(in.Path)
		if err != nil {
			return nil, err
		}
		args = append(args, rel)
	}
	return s.gitLines(ctx, Name("repo.git_diff"), in.FromLine, in.Max, args...)
}
