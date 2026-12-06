package tmpdirs

import (
	"bufio"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// cache points the cache at a test folder, however long its path: steps see
// the folders through a short link.
func cache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(func() { removeAll(dir) })
	t.Setenv("XDG_CACHE_HOME", dir)
	return filepath.Join(dir, "looprails")
}

// link makes a symlink in the first link folder to target, as a run's
// link, and removes it when the test ends.
func link(t *testing.T, target string) string {
	t.Helper()
	path := filepath.Join(linkDirs()[0], linkPrefix+"t"+strings.ToLower(rand.Text()[:8]))
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(path) })
	return path
}

// checkLinked fails unless each path is a numbered folder of a short link
// in dir to a run's folder under base, with room for Chromium's socket.
func checkLinked(t *testing.T, env map[string]string, dir, base string) {
	t.Helper()
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	for name, path := range env {
		l := filepath.Dir(path)
		if filepath.Dir(l) != dir || !strings.HasPrefix(filepath.Base(l), linkPrefix) {
			t.Errorf("%s = %s, not through a short link in %s", name, path, dir)
		}
		if info, err := os.Lstat(l); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s: %s is not a symlink: %v", name, l, err)
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !strings.HasPrefix(resolved, realBase+string(filepath.Separator)) {
			t.Errorf("%s = %s leads to %s, not under %s: %v", name, path, resolved, base, err)
		}
		// The longest socket the path leaves room for, as Chromium makes one.
		l2, err := net.Listen("unix", filepath.Join(path, strings.Repeat("s", socketRoom)))
		if err != nil {
			t.Errorf("%s: a socket cannot be made in it: %v", name, err)
			continue
		}
		l2.Close()
	}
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
		entries, err := os.ReadDir(path)
		if err != nil || len(entries) != 0 {
			t.Errorf("%s: %v, %v; want an existing, empty folder", name, entries, err)
		}
	}
	checkLinked(t, env, linkDirs()[0], base)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(base); len(left) != 0 {
		t.Errorf("after Close the cache holds %v", left)
	}
	if exists(filepath.Dir(env["TMPDIR"])) {
		t.Errorf("after Close the link %s stays", filepath.Dir(env["TMPDIR"]))
	}
}

func TestLinkFallsBackToTmpWithoutRuntimeDir(t *testing.T) {
	base := cache(t)
	t.Setenv("XDG_RUNTIME_DIR", "")
	s, err := Open(nil, map[string]spec.Tmpdir{"TMPDIR": {}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	checkLinked(t, s.Env(), "/tmp", base)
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

func TestChecksOfASharedFolderMeasureAtOnce(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"A": {MaxSize: "1KB"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	entered, release := make(chan struct{}, 2), make(chan struct{})
	orig := measure
	measure = func(dir string) (int64, []file) {
		entered <- struct{}{}
		<-release
		return orig(dir)
	}
	defer func() { measure = orig }()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { s.Check() })
	}
	defer wg.Wait()
	defer close(release)
	for i := range 2 {
		select {
		case <-entered:
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d of 2 parallel checks of one folder measure at once", i)
		}
	}
}

func TestEvictKeepsAnEmptyFolderItDidNotEmpty(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{"A": {MaxSize: "50B"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := s.Env()["A"]
	fresh := filepath.Join(dir, "fresh", "sub")
	if err := os.MkdirAll(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "old")
	write(t, old, 100, time.Hour)
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if exists(old) || !exists(fresh) {
		t.Errorf("the old file goes and a step's new empty folder stays: old %v, fresh %v", exists(old), exists(fresh))
	}
}

func TestEvictDoesNotReachThroughASwappedSymlink(t *testing.T) {
	cache(t)
	outside := t.TempDir()
	keep := filepath.Join(outside, "f")
	write(t, keep, 1, 0)
	if err := os.Chmod(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(outside, 0o700)
	s, err := Open(nil, map[string]spec.Tmpdir{"A": {MaxSize: "50B"}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := s.Env()["A"]
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(sub, "f"), 100, time.Hour)
	// A step swaps sub for a symlink out of the folder once eviction has
	// listed sub/f, under the folder's lock, and before it removes it.
	f := s.visible["A"]
	orig := measure
	measure = func(d string) (int64, []file) {
		total, files := orig(d)
		if f.mu.TryLock() {
			f.mu.Unlock()
			return total, files
		}
		if err := os.RemoveAll(sub); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(outside, sub); err != nil {
			t.Error(err)
		}
		return total, files
	}
	defer func() { measure = orig }()
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o500 {
		t.Errorf("the folder outside must keep its mode: %v, %v", info, err)
	}
	if !exists(keep) {
		t.Errorf("the file outside the folder must stay")
	}
}

func TestFilesWithNoBlocksCountTheirSize(t *testing.T) {
	cache(t)
	s, err := Open(nil, map[string]spec.Tmpdir{
		"ZERO_EVICT": {MaxSize: "1KB"},
		"ZERO_FAIL":  {MaxSize: "1KB", OnFull: spec.OnFullFail},
		"SPARSE":     {MaxSize: "100KB", OnFull: spec.OnFullFail},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	env := s.Env()
	evicted, kept := filepath.Join(env["ZERO_EVICT"], "f"), filepath.Join(env["ZERO_FAIL"], "f")
	for _, path := range []string{evicted, kept} {
		write(t, path, 0, time.Hour)
		if err := os.Truncate(path, 1500); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Lstat(path); err != nil || st.Sys().(*syscall.Stat_t).Blocks != 0 {
			t.Skipf("this filesystem gives blocks to a file of holes: %v", err)
		}
	}
	sparse := filepath.Join(env["SPARSE"], "f")
	write(t, sparse, 4096, time.Hour)
	if err := os.Truncate(sparse, 1e6); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(sparse); err != nil || st.Sys().(*syscall.Stat_t).Blocks*512 >= st.Size() {
		t.Skipf("this filesystem makes no sparse files: %v", err)
	}
	err = s.Check()
	if err == nil || !strings.Contains(err.Error(), "ZERO_FAIL") || strings.Contains(err.Error(), "SPARSE") {
		t.Errorf("got %v, want only the file with no blocks over its limit", err)
	}
	if exists(evicted) || !exists(kept) || !exists(sparse) {
		t.Errorf("the evicting file with no blocks goes, and the failing and sparse files stay: %v, %v, %v", exists(evicted), exists(kept), exists(sparse))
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
	// A run killed between making its folder and its lock leaves one with
	// no lock; one still being made is young.
	unlocked := filepath.Join(base, "runlocked")
	making := filepath.Join(base, "rmaking")
	other := filepath.Join(base, "other")
	for _, dir := range []string{unlocked, making, other} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	for _, dir := range []string{dead, live.root, unlocked, other} {
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	deadLink := link(t, dead)
	dangling := link(t, filepath.Join(base, "rcrashed"))
	elsewhere := link(t, filepath.Join(t.TempDir(), "rgone"))
	sweep(base)
	if exists(dead) || exists(deadLink) {
		t.Errorf("the folder of a run that died, or its link, stays")
	}
	if exists(dangling) {
		t.Errorf("a link to a run's folder that is gone stays")
	}
	if !exists(young) || !exists(live.root) || !exists(live.link) {
		t.Errorf("a young folder, and a live run's folder and link, must stay")
	}
	if !exists(elsewhere) {
		t.Errorf("a link that does not point into the cache must stay")
	}
	if exists(unlocked) {
		t.Errorf("an old run's folder with no lock stays")
	}
	if !exists(making) || !exists(other) {
		t.Errorf("a young folder with no lock, and an old one that is not a run's, must stay")
	}
	lock, err := os.OpenFile(filepath.Join(live.root, lockName), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
		t.Errorf("locking the live run's lock again gives %v, want EWOULDBLOCK: the run must still hold it", err)
	}
}

// killedEnv makes the test binary a run that opens its temp folders, prints
// their root and waits to be killed.
const killedEnv = "LR_TEST_TMPDIRS_KILLED"

func TestMain(m *testing.M) {
	if os.Getenv(killedEnv) != "" {
		s, err := Open(nil, map[string]spec.Tmpdir{"A": {}})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(s.root, s.link)
		select {}
	}
	os.Exit(m.Run())
}

func TestTheSweepRemovesTheFoldersOfAKilledRun(t *testing.T) {
	base := cache(t)
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), killedEnv+"=1")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	cmd.Process.Kill()
	cmd.Wait()
	if err != nil {
		t.Fatalf("the run printed no folder: %v", err)
	}
	root, link, _ := strings.Cut(strings.TrimSpace(line), " ")
	if filepath.Dir(root) != base || !exists(filepath.Join(root, lockName)) {
		t.Fatalf("the run made %s, want a locked folder under %s", root, base)
	}
	old := time.Now().Add(-2 * staleAfter)
	if err := os.Chtimes(root, old, old); err != nil {
		t.Fatal(err)
	}
	sweep(base)
	if exists(root) || exists(link) {
		t.Errorf("the sweep left the folder of the killed run, or its link")
	}
}

func TestBaseIsInHomeCacheWithoutXDGCacheHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	got, err := Base()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".cache", "looprails"); got != want {
		t.Errorf("Base() = %s, want %s", got, want)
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
