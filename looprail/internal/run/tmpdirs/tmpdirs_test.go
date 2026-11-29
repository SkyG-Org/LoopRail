package tmpdirs

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func cache(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	// The path must be short enough to make a Unix socket in, which a test folder is not.
	dir, err := os.MkdirTemp(filepath.Join(home, ".cache"), "t")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)
	return filepath.Join(dir, "looprails")
}

func write(t *testing.T, path string, size int, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestFoldersAreDistinctEmptyAndRemoved(t *testing.T) {
	base := cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"TMPDIR": {}, "GOCACHE": {}})
	if err != nil {
		t.Fatal(err)
	}
	env := s.Env()
	if len(env) != 2 || env["TMPDIR"] == env["GOCACHE"] {
		t.Fatalf("env %v: want two folders", env)
	}
	for name, path := range env {
		if !strings.HasPrefix(path, base+string(filepath.Separator)) {
			t.Errorf("%s = %s, not under %s", name, path, base)
		}
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			t.Errorf("%s: %v, %v; want an existing, empty folder", name, entries, err)
		}
		l, err := net.Listen("unix", filepath.Join(path, "sock"))
		if err != nil {
			t.Errorf("%s: a socket cannot be made in it: %v", name, err)
			continue
		}
		l.Close()
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(base); len(left) != 0 {
		t.Errorf("after Close the cache holds %v", left)
	}
}

func TestChildSharing(t *testing.T) {
	cache(t)
	f := false
	parent, err := Open(nil, map[string]spec.Tmpdir{
		"SHARED": {MaxSize: "1KB"}, "PRIVATE": {Share: &f},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	child, err := Open(parent, map[string]spec.Tmpdir{
		"SHARED": {MaxSize: "1GB", OnFull: spec.OnFullFail}, "PRIVATE": {}, "OWN": {},
	})
	if err != nil {
		t.Fatal(err)
	}
	pe, ce := parent.Env(), child.Env()
	if ce["SHARED"] != pe["SHARED"] || child.visible["SHARED"].limit != 1000 {
		t.Errorf("the child must use the parent's SHARED folder and limit: %v", ce)
	}
	if ce["PRIVATE"] == pe["PRIVATE"] || ce["OWN"] == "" {
		t.Errorf("the child must get its own PRIVATE and OWN: %v", ce)
	}
	grand, err := Open(child, nil)
	if err != nil {
		t.Fatal(err)
	}
	ge := grand.Env()
	if len(ge) != 3 || ge["SHARED"] != pe["SHARED"] || ge["PRIVATE"] != ce["PRIVATE"] || ge["OWN"] != ce["OWN"] {
		t.Errorf("a grandchild sees what its parent shares, got %v", ge)
	}
	if grand.Close() != nil || !exists(ce["OWN"]) {
		t.Errorf("a set that made no folder removes none")
	}
	child.Close()
	if exists(ce["OWN"]) || !exists(pe["SHARED"]) || !exists(pe["PRIVATE"]) {
		t.Errorf("the child's folders go when it ends, and the parent's stay")
	}
}

func TestEvictRemovesTheLeastRecentlyChanged(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"GOCACHE": {MaxSize: "250B"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := s.Env()["GOCACHE"]
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	old, mid, fresh := filepath.Join(dir, "sub", "old"), filepath.Join(dir, "mid"), filepath.Join(dir, "fresh")
	write(t, old, 100, 3*time.Hour)
	write(t, mid, 100, 2*time.Hour)
	write(t, fresh, 100, time.Hour)
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if exists(old) || !exists(mid) || !exists(fresh) {
		t.Errorf("only the oldest file goes: old %v, mid %v, fresh %v", exists(old), exists(mid), exists(fresh))
	}
	if exists(filepath.Join(dir, "sub")) {
		t.Errorf("the folder it emptied goes too")
	}
}

func TestEvictReachesIntoReadOnlyFolders(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"GOMODCACHE": {MaxSize: "50B"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := s.Env()["GOMODCACHE"]
	ro := filepath.Join(dir, "mod")
	if err := os.Mkdir(ro, 0o700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(ro, "f")
	write(t, f, 100, time.Hour)
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if exists(f) {
		t.Errorf("a file in a read-only folder must be evicted")
	}
}

func TestEvictThatCannotReachTheLimitDoesNotFail(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"A": {MaxSize: "50B"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := s.Env()["A"]
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	write(t, a, 100, time.Hour)
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}
	// Both names are one file, counted once, and evicting one name frees
	// nothing. Evict never fails a step: only on_full = "fail" does.
	if err := s.Check(); err != nil {
		t.Errorf("an eviction that cannot reach the limit must not fail: %v", err)
	}
}

func TestFailNamesTheVariableTheSizeAndTheLimit(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"WORKDIR": {MaxSize: "1KB", OnFull: spec.OnFullFail}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join(s.Env()["WORKDIR"], "big")
	write(t, path, 1500, 0)
	err = s.Check()
	if err == nil || !strings.Contains(err.Error(), "WORKDIR") || !strings.Contains(err.Error(), "1.5KB") || !strings.Contains(err.Error(), "1KB") {
		t.Fatalf("got %v, want the variable, its size and its limit", err)
	}
	if !exists(path) {
		t.Errorf("a failing folder keeps its files")
	}
}

func TestSweepRemovesTheFoldersOfDeadRunsOnly(t *testing.T) {
	base := cache(t)
	live, err := Open(nil, map[string]spec.Tmpdir{"A": {}})
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	dead := filepath.Join(base, "rdead")
	young := filepath.Join(base, "ryoung")
	for _, dir := range []string{dead, young} {
		if err := os.MkdirAll(filepath.Join(dir, "0"), 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, lockName), 0, 0)
	}
	old := time.Now().Add(-time.Hour)
	for _, dir := range []string{dead, live.root} {
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	sweep(base)
	if exists(dead) {
		t.Errorf("the folder of a run that died stays")
	}
	if !exists(young) || !exists(live.root) {
		t.Errorf("a young folder and a live run's folder must stay")
	}
	if err := syscall.Flock(int(live.lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
}

func TestCloseDoesNotFollowSymlinksAndRemovesReadOnlyFolders(t *testing.T) {
	cache(t)
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	write(t, keep, 1, 0)
	s, err := Open(nil, map[string]spec.Tmpdir{"A": {}})
	if err != nil {
		t.Fatal(err)
	}
	dir := s.Env()["A"]
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	ro := filepath.Join(dir, "ro")
	if err := os.MkdirAll(filepath.Join(ro, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(ro, "x", "f"), 1, 0)
	if err := os.Chmod(filepath.Join(ro, "x"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if exists(dir) || !exists(keep) {
		t.Errorf("the folder must go, and what its symlink points to must stay")
	}
}

func TestNilSet(t *testing.T) {
	var s *Set
	if s.Env() != nil || s.Check() != nil || s.Close() != nil {
		t.Error("a nil set has no folders, and checks and closes nothing")
	}
}

func TestFormatSize(t *testing.T) {
	for n, want := range map[int64]string{0: "0B", 999: "999B", 1500: "1.5KB", 15e9: "15GB", 15_240_000_000: "15.2GB"} {
		if got := formatSize(n); got != want {
			t.Errorf("formatSize(%d) = %s, want %s", n, got, want)
		}
	}
}
