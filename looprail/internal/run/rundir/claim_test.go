package rundir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAClaimHoldsTheRunPastFinish(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	c, err := ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	if pid, err := Owner(dir); err != nil || pid != os.Getpid() {
		t.Fatalf("owner %d, %v; want this process", pid, err)
	}
	rec, err := Open(dir, State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatalf("Open in a claimed folder: %v", err)
	}
	if err := rec.Finish(0, EndPassed); err != nil {
		t.Fatal(err)
	}
	if !Running(dir) {
		t.Fatal("Finish gave back the claim's lock")
	}
	if err := c.Release(); err != nil {
		t.Fatal(err)
	}
	if Running(dir) {
		t.Fatal("the lock is still held after Release")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, RunLock)); len(b) != 0 {
		t.Errorf("run.lock still holds %q", b)
	}
	again, err := ClaimRun(dir)
	if err != nil {
		t.Fatalf("claiming again: %v", err)
	}
	again.Release()
}

func TestAClaimedFolderCannotBeClaimedTwice(t *testing.T) {
	dir := t.TempDir()
	c, err := ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Release() })
	if _, err := ClaimRun(dir); err == nil || !strings.Contains(err.Error(), "another looprail process") {
		t.Errorf("second claim: %v", err)
	}
}

func TestKeep(t *testing.T) {
	dir := t.TempDir()
	if Kept(dir) {
		t.Fatal("a new folder is kept")
	}
	if err := Keep(dir); err != nil {
		t.Fatal(err)
	}
	if !Kept(dir) {
		t.Error("Keep left no marker")
	}
}

// TestMoveGoesOnInTheRunFolder writes lines in a starting folder, moves to
// a run folder that holds an earlier session's lines, and checks a reader
// of both sees one stream, the run folder the session's lines in order.
func TestMoveGoesOnInTheRunFolder(t *testing.T) {
	start, run := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(run, EventsFile), []byte("{\"earlier\":1}\n{\"earlier\":2}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := OpenEvents(start)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, line := range []string{`{"n":1}`, `{"n":2}`} {
		if err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := ReadMoved(start); ok || err != nil {
		t.Fatalf("moved before Move: %v %v", ok, err)
	}
	if err := w.Move(run); err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]byte(`{"n":3}`)); err != nil {
		t.Fatal(err)
	}
	m, ok, err := ReadMoved(start)
	if err != nil || !ok {
		t.Fatalf("ReadMoved: %v %v", ok, err)
	}
	if want := (Moved{Dir: run, Skip: 4}); m != want {
		t.Errorf("moved %+v, want %+v", m, want)
	}
	b, err := os.ReadFile(filepath.Join(start, EventsFile))
	if err != nil || string(b) != "{\"n\":1}\n{\"n\":2}\n" {
		t.Errorf("starting folder %q, %v", b, err)
	}
	b, err = os.ReadFile(filepath.Join(run, EventsFile))
	if want := "{\"earlier\":1}\n{\"earlier\":2}\n{\"n\":1}\n{\"n\":2}\n{\"n\":3}\n"; err != nil || string(b) != want {
		t.Errorf("run folder %q, %v; want %q", b, err, want)
	}
}
