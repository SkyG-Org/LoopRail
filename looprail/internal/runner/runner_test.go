package runner

import (
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

func TestResumeCommand(t *testing.T) {
	shared := t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	t.Chdir(t.TempDir())
	if got := ResumeCommand(Folder{Dir: filepath.Join(shared, "w-1a2b")}); got != "looprail runs resume w-1a2b" {
		t.Errorf("in the runs folder: %q", got)
	}
	got := ResumeCommand(Folder{Dir: "/tmp/my run", Path: "wf.toml", Static: map[string]any{"title": "it's"}})
	if want := `looprail run --continue --dir '/tmp/my run' wf.toml '{"title":"it'\''s"}'`; got != want {
		t.Errorf("outside the runs folder:\n got %s\nwant %s", got, want)
	}
}

func TestResumeCommandSharedRunDir(t *testing.T) {
	shared := t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	t.Chdir(t.TempDir())
	if got := ResumeCommand(Folder{Dir: filepath.Join(shared, "w-1a2b")}); got != "looprail runs resume w-1a2b" {
		t.Errorf("under LOOPRAIL_RUN_DIR: %q", got)
	}
	in := filepath.Join(t.TempDir(), ".looprail", "runs", "w-1a2b")
	if got, want := ResumeCommand(Folder{Dir: in, Path: "wf.toml"}), "looprail run --continue --dir "+in+" wf.toml null"; got != want {
		t.Errorf("under a project's runs folder:\n got %s\nwant %s", got, want)
	}
}
