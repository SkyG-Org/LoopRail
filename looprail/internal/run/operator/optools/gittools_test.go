package optools

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// gitFixture is the fixture's working folder as a git repository with two
// commits, the second by Ada, a branch feature at the first that main
// tracks, a change in the working folder and a new file staged.
func gitFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	gitInit(t, f.project)
	writeFile(t, filepath.Join(f.project, "src", "main.go"), "package main\n\nfunc main() { panic(1) }\n")
	gitRun(t, f.project, "commit", "-q", "-a", "-m", "second: panic", "--author", "Ada <ada@example.com>")
	gitRun(t, f.project, "branch", "feature", "HEAD~1")
	gitRun(t, f.project, "branch", "-q", "-u", "feature", "main")
	writeFile(t, filepath.Join(f.project, "src", "main.go"), "package main\n\nfunc main() { panic(2) }\n")
	writeFile(t, filepath.Join(f.project, "src", "new.go"), "package main\n")
	gitRun(t, f.project, "add", "src/new.go")
	return f
}

func TestGitLineTools(t *testing.T) {
	f := gitFixture(t)
	c := connect(t, f.runDir)
	for _, tc := range []struct {
		tool  string
		args  map[string]any
		lines int
		has   []string
		lacks []string
	}{
		{"git.status", nil, -1, []string{"## main...feature [ahead 1]", " M src/main.go", "A  src/new.go"}, nil},
		{"git.log", nil, 2, []string{"\tsecond: panic\n", "\tfirst\n"}, nil},
		{"git.log", map[string]any{"author": "Ada"}, 1, []string{"Ada\tsecond: panic"}, nil},
		{"git.log", map[string]any{"grep": "^fir"}, 1, []string{"\tfirst"}, nil},
		{"git.log", map[string]any{"path": fixtureFile}, 1, []string{"\tfirst"}, nil},
		{"git.log", map[string]any{"rev": "feature..main"}, 1, []string{"\tsecond: panic"}, nil},
		{"git.log", map[string]any{"rev": "feature"}, 1, []string{"\tfirst"}, nil},
		{"git.log", map[string]any{"stat": true, "n": 1}, -1, []string{"src/main.go | 2 +-"}, nil},
		{"git.diff", map[string]any{"path": "src"}, -1, []string{"+func main() { panic(2) }", "+++ b/src/new.go"}, nil},
		{"git.diff", map[string]any{"path": fixtureFile}, 0, nil, nil},
		{"git.diff", map[string]any{"staged": true}, -1, []string{"+++ b/src/new.go"}, []string{"panic"}},
		{"git.diff", map[string]any{"from": "feature", "to": "main", "name_only": true}, 1, []string{"src/main.go"}, nil},
		{"git.diff", map[string]any{"stat": true}, -1, []string{"src/main.go | 2 +-"}, []string{"+func"}},
		{"git.show", map[string]any{"rev": "HEAD"}, -1, []string{"    second: panic", "+func main() { panic(1) }"}, nil},
		{"git.show", map[string]any{"rev": "HEAD", "stat": true}, -1, []string{"src/main.go | 2 +-"}, []string{"+func"}},
		{"git.show", map[string]any{"rev": "feature", "path": "src/main.go"}, 3, []string{"func main() {}"}, nil},
		{"git.show", map[string]any{"rev": "main", "path": "src"}, -1, []string{"main.go"}, nil},
		{"git.blame", map[string]any{"path": "src/main.go", "rev": "HEAD", "from": 3}, 1, []string{"Ada", "panic(1)"}, nil},
		{"git.ls_files", nil, 3, []string{fixtureFile, "src/main.go", "src/new.go"}, nil},
		{"git.ls_files", map[string]any{"others": true}, -1, []string{"briefs/code.md"}, []string{"src/main.go"}},
		{"git.ls_files", map[string]any{"modified": true}, 1, []string{"src/main.go"}, nil},
	} {
		var out gitOut
		c.call(tc.tool, tc.args, &out)
		text := joinText(out.Lines)
		if tc.lines >= 0 && len(out.Lines.Lines) != tc.lines {
			t.Errorf("%s %v: %d lines, want %d:\n%s", tc.tool, tc.args, len(out.Lines.Lines), tc.lines, text)
		}
		for _, s := range tc.has {
			if !strings.Contains(text, s) {
				t.Errorf("%s %v lacks %q:\n%s", tc.tool, tc.args, s, text)
			}
		}
		for _, s := range tc.lacks {
			if strings.Contains(text, s) {
				t.Errorf("%s %v holds %q:\n%s", tc.tool, tc.args, s, text)
			}
		}
	}

	for _, tc := range []struct {
		args map[string]any
		want []grepMatch
	}{
		{map[string]any{"pattern": `panic\([0-9]\)`}, []grepMatch{{Path: "src/main.go", N: 3, Text: "func main() { panic(2) }"}}},
		{map[string]any{"pattern": "PANIC", "ignore_case": true, "rev": "main"}, []grepMatch{{Path: "src/main.go", N: 3, Text: "func main() { panic(1) }"}}},
		{map[string]any{"pattern": "panic", "rev": "feature"}, []grepMatch{}},
		{map[string]any{"pattern": "package", "path": "src", "max": 1}, []grepMatch{{Path: "src/main.go", N: 1, Text: "package main"}}},
	} {
		var out gitGrepOut
		c.call("git.grep", tc.args, &out)
		if !reflect.DeepEqual(out.Matches, tc.want) {
			t.Errorf("git.grep %v = %+v, want %+v", tc.args, out, tc.want)
		}
	}

	var blame gitOut
	c.call("git.blame", map[string]any{"path": "src/main.go", "from": 2, "to": 2}, &blame)
	if len(blame.Lines.Lines) != 1 || blame.Lines.Lines[0].N != 2 || blame.Total != 3 || blame.Next != 3 {
		t.Errorf("git.blame from 2 to 2 = %+v", blame)
	}

	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"git.diff", map[string]any{"from": "--output=/tmp/x"}}, {"git.diff", map[string]any{"from": "HEAD --stat"}},
		{"git.diff", map[string]any{"from": "a..b"}}, {"git.diff", map[string]any{"from": "nope"}},
		{"git.diff", map[string]any{"from": "HEAD", "to": "main", "staged": true}},
		{"git.log", map[string]any{"rev": "-n1"}}, {"git.log", map[string]any{"author": "a\nb"}},
		{"git.show", nil}, {"git.show", map[string]any{"rev": "--all"}},
		{"git.blame", map[string]any{"path": "src/main.go", "from": 3, "to": 2}}, {"git.blame", map[string]any{"path": "src/main.go", "from": 9}},
		{"git.grep", map[string]any{"pattern": ""}}, {"git.branches", map[string]any{"contains": "--all"}},
	} {
		c.fails(tc.tool, tc.args)
	}
}

// TestGitToolsRunNoFilterOfAnotherRepo names a git work tree outside the
// working folder's repository whose config has a clean filter that writes a
// marker, edits its file so git must read it to compare it with the index,
// and finds every call that would compare refused, the others answered, and
// the filter never run. The working folder's own folder src is not refused.
func TestGitToolsRunNoFilterOfAnotherRepo(t *testing.T) {
	f := gitFixture(t)
	base := t.TempDir()
	other, marker := filepath.Join(base, "other"), filepath.Join(base, "filter-ran")
	writeFile(t, filepath.Join(other, ".gitattributes"), "*.txt filter=mark\n")
	writeFile(t, filepath.Join(other, "a.txt"), "hi\n")
	gitRun(t, other, "init", "-q", "-b", "main")
	gitRun(t, other, "add", "-A")
	gitRun(t, other, "commit", "-q", "-m", "one")
	gitRun(t, other, "config", "filter.mark.clean", "sh -c 'echo ran >> "+marker+"; cat'")
	writeFile(t, filepath.Join(other, "a.txt"), "ho\n")
	later := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(filepath.Join(other, "a.txt"), later, later); err != nil {
		t.Fatal(err)
	}
	c := connect(t, f.runDir)

	for _, args := range []struct {
		tool string
		args map[string]any
	}{
		{"git.status", nil}, {"git.diff", nil}, {"git.diff", map[string]any{"stat": true}},
		{"git.ls_files", map[string]any{"modified": true}}, {"git.blame", map[string]any{"path": "a.txt"}},
	} {
		in := map[string]any{"worktree": other}
		maps.Copy(in, args.args)
		if msg := c.fails(args.tool, in); !strings.Contains(msg, "filter commands") {
			t.Errorf("%s %v fails with %q, not the filter's reason", args.tool, in, msg)
		}
	}
	for _, args := range []struct {
		tool string
		args map[string]any
	}{
		{"git.diff", map[string]any{"staged": true}}, {"git.diff", map[string]any{"from": "HEAD", "to": "HEAD"}},
		{"git.ls_files", nil}, {"git.ls_files", map[string]any{"others": true}},
		{"git.blame", map[string]any{"path": "a.txt", "rev": "HEAD"}}, {"git.grep", map[string]any{"pattern": "h"}},
		{"git.log", map[string]any{"stat": true}}, {"git.show", map[string]any{"rev": "HEAD"}},
		{"git.show", map[string]any{"rev": "HEAD", "path": "a.txt"}}, {"git.branches", nil}, {"git.worktrees", nil}, {"git.state", nil},
	} {
		in := map[string]any{"worktree": other}
		maps.Copy(in, args.args)
		c.text(args.tool, in)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a git tool ran the other repository's clean filter")
	}
	c.text("git.status", map[string]any{"worktree": "src"})
}

func TestGitRepoTools(t *testing.T) {
	f := gitFixture(t)
	head, err := runGit(t.Context(), f.project, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.project, ".git", "REVERT_HEAD"), head)
	c := connect(t, f.runDir)

	var branches branchesOut
	c.call("git.branches", nil, &branches)
	want := []branchView{{Name: "feature"}, {Name: "main", Current: true, Upstream: "feature", Ahead: 1}}
	if len(branches.Branches) != 2 || branches.Total != 2 {
		t.Fatalf("git.branches = %+v", branches)
	}
	for i, b := range branches.Branches {
		w := want[i]
		if b.Name != w.Name || b.Current != w.Current || b.Upstream != w.Upstream || b.Ahead != w.Ahead || b.Behind != 0 || b.Commit == "" || b.Subject == "" {
			t.Errorf("git.branches[%d] = %+v, want %+v", i, b, w)
		}
	}
	c.call("git.branches", map[string]any{"contains": "main"}, &branches)
	if len(branches.Branches) != 1 || branches.Branches[0].Name != "main" {
		t.Errorf("git.branches contains main = %+v", branches)
	}

	var wts worktreesOut
	c.call("git.worktrees", nil, &wts)
	if len(wts.Worktrees) != 1 || wts.Worktrees[0].Branch != "main" || wts.Worktrees[0].Head != strings.TrimSpace(string(head)) {
		t.Errorf("git.worktrees = %+v", wts)
	}

	var state stateOut
	c.call("git.state", nil, &state)
	if state.Head != strings.TrimSpace(string(head)) || state.Branch != "main" || state.Upstream != "feature" || state.Ahead != 1 ||
		!slices.Equal(state.InProgress, []string{"revert"}) || state.Stashes != 0 {
		t.Errorf("git.state = %+v", state)
	}
}

func TestParseWorktrees(t *testing.T) {
	out := "worktree /a\x00HEAD 1\x00branch refs/heads/main\x00\x00worktree /b\x00HEAD 2\x00detached\x00locked moving\x00prunable\x00\x00worktree /c\x00bare\x00\x00"
	got := parseWorktrees(out)
	if len(got) != 3 || got[0].Branch != "main" || got[0].Locked != nil || !got[1].Detached || got[1].Locked == nil || *got[1].Locked != "moving" ||
		got[1].Prunable == nil || *got[1].Prunable != "" || !got[2].Bare {
		t.Errorf("parseWorktrees = %+v", got)
	}
	if paths := listedWorktrees(out); !slices.Equal(paths, []string{"/a"}) {
		t.Errorf("listedWorktrees = %v", paths)
	}
}
