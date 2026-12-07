package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// oldNameFiles are the files and folders that may name a renamed command by
// its old name: this test, whose allow-lists quote them, the pi extension,
// where the answer command is pi's own slash command, and the LRPs, which
// keep the names of their time.
var oldNameFiles = []string{
	"looprail/internal/cli/oldnames_test.go",
	"looprail/internal/install/pi/index.ts",
	"docs/LRPS/",
	"looprail/internal/spec/lrp/",
}

// oldNameLines are the lines that may: the guide's table of the old names.
var oldNameLines = []string{
	"docs/guide/configuration.md:| `looprail status [--dir <run>]` | `looprail runs status <run>` | 2027-06-04 |",
	"docs/guide/configuration.md:| `looprail answer` | `looprail runs answer` | 2027-06-04 |",
	"docs/guide/configuration.md:| `looprail ask` | `looprail runs ask` | 2027-03-06 |",
	"docs/guide/configuration.md:| `looprail reflect` | `looprail runs reflect` | 2027-03-06 |",
}

// TestNoTrackedFileNamesARenamedCommandByItsOldName keeps the old names of
// the commands that moved under runs out of the docs, the site and the code.
// The pattern is built from parts so this file passes. A hyphen after the
// word is another command, such as the hidden ask-tools.
func TestNoTrackedFileNamesARenamedCommandByItsOldName(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	args := []string{"-C", root, "grep"}
	// A staged check runs in a copy of the tree with no .git, where every file
	// is one that would be tracked.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		args = append(args, "--no-index", "--exclude-standard")
	}
	pattern := "looprail" + " (ask|reflect|status|answer)" + "([^-[:alnum:]_]|$)"
	out, err := exec.Command("git", append(args, "-I", "-E", pattern)...).CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
		return
	}
	if err != nil {
		t.Fatalf("git grep: %v\n%s", err, out)
	}
	var found []string
	for line := range strings.Lines(string(out)) {
		line = strings.TrimSuffix(line, "\n")
		if !allowedOldName(line) {
			found = append(found, line)
		}
	}
	if len(found) > 0 {
		t.Errorf("these lines name a command by its old name; use runs ask, runs reflect, runs status or runs answer:\n%s", strings.Join(found, "\n"))
	}
}

// allowedOldName says whether line, a path:text line of git grep, is one the
// allow-lists keep.
func allowedOldName(line string) bool {
	for _, f := range oldNameFiles {
		if !strings.HasSuffix(f, "/") {
			f += ":"
		}
		if strings.HasPrefix(line, f) {
			return true
		}
	}
	for _, l := range oldNameLines {
		if line == l {
			return true
		}
	}
	return false
}
