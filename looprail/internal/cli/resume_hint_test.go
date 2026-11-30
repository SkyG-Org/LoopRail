package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInterruptedTUIPrintsTheResumeCommand stops a run at a terminal with
// a signal, and the end says how to continue it.
func TestInterruptedTUIPrintsTheResumeCommand(t *testing.T) {
	wf := filepath.Join(t.TempDir(), "wf.toml")
	if err := os.WriteFile(wf, []byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n\n[[step.first]]\nkind = \"shell\"\ndescription = \"Passes.\"\nrun = [\"true\"]\n\n[[step.wait]]\nkind = \"shell\"\ndescription = \"Waits.\"\nneeds = [\"first\"]\nrun = [\"sleep 30\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "run")
	term := newTerminal(t)
	var stderr lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	code := runAtTerminal(t, ctx, runOptions{path: wf, inputs: "{}", dir: dir}, term, &stderr)
	term.wait("running     wait")
	cancel()
	c := exitOf(t, code, term, &stderr)
	want := "looprail: stopped; to continue, run:\n  looprail run --continue --dir " + dir + " " + wf + " '{}'\n"
	if !strings.Contains(stderr.String(), want) {
		t.Errorf("exit %d, stderr %q\nlacks %q", c, stderr.String(), want)
	}
}
