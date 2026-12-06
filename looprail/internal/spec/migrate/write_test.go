package migrate

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/gittest"
)

func TestGitState(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	gittest.Isolate(t)
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	clean, changed, untracked := filepath.Join(dir, "clean.toml"), filepath.Join(dir, "changed.toml"), filepath.Join(dir, "untracked.toml")
	writeFile(t, clean, hello)
	writeFile(t, changed, hello)
	git("add", "clean.toml", "changed.toml")
	git("commit", "-q", "-m", "hello")
	writeFile(t, changed, hello+"# edited\n")
	writeFile(t, untracked, hello)

	for path, want := range map[string][2]bool{untracked: {false, false}, clean: {true, false}, changed: {true, true}} {
		if tracked, uncommitted := GitState(path); tracked != want[0] || uncommitted != want[1] {
			t.Errorf("GitState(%s) = %v, %v, want %v, %v", filepath.Base(path), tracked, uncommitted, want[0], want[1])
		}
	}
}

func TestWritable(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok.toml")
	readOnly := filepath.Join(dir, "read-only.toml")
	writeFile(t, ok, hello)
	writeFile(t, readOnly, hello)
	if err := os.Chmod(readOnly, 0o444); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "locked")
	inLocked := filepath.Join(locked, "hello.toml")
	writeFile(t, inLocked, hello)
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if f, err := os.OpenFile(readOnly, os.O_WRONLY, 0); err == nil {
		f.Close()
		t.Skip("the files can be written all the same, as root")
	}

	if err := Writable(ok); err != nil {
		t.Errorf("a writable file: %v", err)
	}
	if err := Writable(readOnly); err == nil {
		t.Error("a file of mode 0444 is writable")
	}
	if err := Writable(inLocked); err == nil {
		t.Error("a file in a folder of mode 0555 is writable")
	}
	for _, d := range []string{dir, locked} {
		entries, err := os.ReadDir(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if filepath.Ext(e.Name()) == ".tmp" {
				t.Errorf("left %s in %s", e.Name(), d)
			}
		}
	}
}

func TestStepPaths(t *testing.T) {
	for name, tc := range map[string]struct {
		files []File
		want  map[string]string
	}{
		"nested": {
			[]File{
				{Path: "main.toml"},
				{Path: "code.toml", RunBy: []RunBy{{File: "main.toml", Step: "code"}}},
				{Path: "review.toml", RunBy: []RunBy{{File: "code.toml", Step: "review"}, {File: "main.toml", Step: "check"}}},
			},
			map[string]string{"main.toml": "", "code.toml": "code", "review.toml": "code/review"},
		},
		"run each other": {
			// main runs sub, and sub runs main back, as Plan finds them.
			[]File{
				{Path: "main.toml", RunBy: []RunBy{{File: "sub.toml", Step: "back"}}},
				{Path: "sub.toml", RunBy: []RunBy{{File: "main.toml", Step: "sub"}}},
			},
			map[string]string{"main.toml": "", "sub.toml": "sub"},
		},
		"stdin": {
			[]File{
				{Path: "-"},
				{Path: "child.toml", RunBy: []RunBy{{File: "-", Step: "child"}}},
			},
			map[string]string{"-": "", "child.toml": "child"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := &Result{Files: tc.files}
			if got := r.StepPaths(); !maps.Equal(got, tc.want) {
				t.Errorf("StepPaths() = %v, want %v", got, tc.want)
			}
		})
	}
}
