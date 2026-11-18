package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestNoTrackedFileHoldsTheRetiredName keeps the project's former name out of
// the repo, in any case. The word is built from parts so this file passes.
func TestNoTrackedFileHoldsTheRetiredName(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	args := []string{"-C", root, "grep"}
	// A staged check runs in a copy of the tree with no .git, where every file
	// is one that would be tracked.
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		args = append(args, "--no-index")
	}
	out, err := exec.Command("git", append(args, "-Iil", "nb"+"ot")...).CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 && len(out) == 0 {
		return
	}
	if err != nil {
		t.Fatalf("git grep: %v\n%s", err, out)
	}
	t.Errorf("these tracked files hold the project's former name:\n%s", out)
}
