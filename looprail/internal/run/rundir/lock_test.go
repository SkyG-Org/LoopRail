package rundir

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInterruptedNeedsADeadOwner(t *testing.T) {
	dir := t.TempDir()
	rec, err := Open(dir, State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, CheckpointFile), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _ := Read(dir)
	if !Owned(dir) || Interrupted(dir, st) {
		t.Fatal("a run whose record is open counts as interrupted")
	}
	if _, err := Open(dir, st, true); err == nil {
		t.Error("a second record opened the same folder")
	}
	if err := rec.Finish(1); err != nil {
		t.Fatal(err)
	}
	st, _ = Read(dir)
	if Owned(dir) || Interrupted(dir, st) {
		t.Error("a finished run counts as interrupted")
	}
	st.Finished, st.Exit = nil, nil
	if !Interrupted(dir, st) {
		t.Error("a run nobody holds, with a checkpoint and no exit, is not interrupted")
	}
	f, err := Hold(dir, ServerLock)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if Interrupted(dir, st) {
		t.Error("a run an MCP server holds counts as interrupted")
	}
}

func TestFind(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(RunsDir(project), "wf-abc")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StateFile), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"wf-abc", dir} {
		if got, err := Find(project, arg); err != nil || got != dir {
			t.Errorf("Find(%q) = %q, %v; want %q", arg, got, err, dir)
		}
	}
	if _, err := Find(project, "wf-nope"); err == nil {
		t.Error("an unknown run id was found")
	}
}
