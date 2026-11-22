package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

func TestResumeCommand(t *testing.T) {
	shared := t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	t.Chdir(t.TempDir())
	if got := resumeCommand(runFolder{dir: filepath.Join(shared, "w-1a2b")}); got != "looprail runs resume w-1a2b" {
		t.Errorf("in the runs folder: %q", got)
	}
	got := resumeCommand(runFolder{dir: "/tmp/my run", path: "wf.toml", static: map[string]any{"title": "it's"}})
	if want := `looprail run --continue --dir '/tmp/my run' wf.toml '{"title":"it'\''s"}'`; got != want {
		t.Errorf("outside the runs folder:\n got %s\nwant %s", got, want)
	}
}

func TestResumeCommandSharedRunDir(t *testing.T) {
	shared := t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	t.Chdir(t.TempDir())
	if got := resumeCommand(runFolder{dir: filepath.Join(shared, "w-1a2b")}); got != "looprail runs resume w-1a2b" {
		t.Errorf("under LOOPRAIL_RUN_DIR: %q", got)
	}
	in := filepath.Join(t.TempDir(), ".looprail", "runs", "w-1a2b")
	if got, want := resumeCommand(runFolder{dir: in, path: "wf.toml"}), "looprail run --continue --dir "+in+" wf.toml null"; got != want {
		t.Errorf("under a project's runs folder:\n got %s\nwant %s", got, want)
	}
}

func TestInterruptedTUIPrintsTheResumeCommand(t *testing.T) {
	wf := filepath.Join(t.TempDir(), "wf.toml")
	if err := os.WriteFile(wf, []byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"w\"\n\n[[step.first]]\nkind = \"shell\"\ndescription = \"Passes.\"\nrun = [\"true\"]\n\n[[step.wait]]\nkind = \"shell\"\ndescription = \"Waits.\"\nneeds = [\"first\"]\nrun = [\"sleep 30\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "run")
	inR, inW := io.Pipe()
	t.Cleanup(func() { inW.Close() })
	term := &terminal{t: t, changed: make(chan struct{}, 1)}
	var stderr lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	code := make(chan int, 1)
	go func() {
		code <- runFront(ctx, runOptions{path: wf, inputs: "{}", dir: dir}, tui.New(inR, term, wf, version), &stderr)
	}()
	term.wait("ok passed   first")
	term.wait(".. running")
	cancel()
	c := <-code
	want := "looprail: stopped; to continue, run:\n  looprail run --continue --dir " + dir + " " + wf + " '{}'\n"
	if !strings.Contains(stderr.String(), want) {
		t.Errorf("exit %d, stderr %q\nlacks %q", c, stderr.String(), want)
	}
}
