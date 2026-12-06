package optools

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestOsTools(t *testing.T) {
	t.Setenv("OPTOOLS_SOME_NAME", "optools-some-value")
	f := newFixture(t)
	c := connect(t, f.runDir)

	var procs processesOut
	c.call("os.processes", map[string]any{"pattern": regexp.QuoteMeta(filepath.Base(os.Args[0])), "max": 200}, &procs)
	i := slices.IndexFunc(procs.Processes, func(p processView) bool { return p.PID == os.Getpid() })
	if i < 0 || procs.Processes[i].PPID != os.Getppid() || !strings.Contains(procs.Processes[i].Command, filepath.Base(os.Args[0])) {
		t.Errorf("os.processes holds no line for this test, %d: %+v", os.Getpid(), procs)
	}
	c.fails("os.processes", map[string]any{"pattern": "("})

	var res resourcesOut
	c.call("os.resources", nil, &res)
	var folders []string
	for _, d := range res.Disks {
		if d.Size == 0 {
			t.Errorf("os.resources: %+v has no size", d)
		}
		folders = append(folders, d.Folder)
	}
	if !slices.Equal(folders, []string{"working folder", "run folder", "temp folder"}) || res.CPUs == 0 {
		t.Errorf("os.resources = %+v", res)
	}
	if runtime.GOOS == "linux" && (res.Memory == nil || res.Memory.Total == 0 || len(res.Load) != 3) {
		t.Errorf("os.resources on Linux = %+v", res)
	}

	text, _ := c.try("os.env_names", nil)
	var env envNamesOut
	c.call("os.env_names", nil, &env)
	if !slices.Contains(env.Names, "OPTOOLS_SOME_NAME") || !slices.IsSorted(env.Names) || strings.Contains(text, "optools-some-value") {
		t.Errorf("os.env_names = %s", text)
	}

	var which whichOut
	c.call("os.which", map[string]any{"name": "git"}, &which)
	if len(which.Matches) == 0 || !strings.HasPrefix(which.Matches[0].Version, "git version") {
		t.Errorf("os.which git = %+v", which)
	}
	for _, name := range []string{"../git", "a b", "-v", ""} {
		c.fails("os.which", map[string]any{"name": name})
	}
}

// TestOsWhichRunsNoUnknownTool finds a tool on the PATH through a symlink,
// and never runs it, since it is on no list.
func TestOsWhichRunsNoUnknownTool(t *testing.T) {
	f := newFixture(t)
	bin, real := t.TempDir(), t.TempDir()
	ran := filepath.Join(t.TempDir(), "ran")
	writeFile(t, filepath.Join(real, "mytool"), "#!/bin/sh\ntouch "+ran+"\n")
	if err := os.Chmod(filepath.Join(real, "mytool"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(real, "mytool"), filepath.Join(bin, "mytool")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"relative"+string(os.PathListSeparator)+real)
	c := connect(t, f.runDir)
	var which whichOut
	c.call("os.which", map[string]any{"name": "mytool"}, &which)
	realPath, _ := filepath.EvalSymlinks(filepath.Join(real, "mytool"))
	if len(which.Matches) != 2 || which.Matches[0].Path != filepath.Join(bin, "mytool") || which.Matches[0].Resolved != realPath ||
		which.Matches[1].Path != filepath.Join(real, "mytool") || which.Matches[0].Version != "" {
		t.Errorf("os.which mytool = %+v", which)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("os.which ran a tool on no list")
	}
	c.call("os.which", map[string]any{"name": "nope"}, &which)
	if len(which.Matches) != 0 || which.Note == "" {
		t.Errorf("os.which nope = %+v", which)
	}
}

func TestHideArgsAndElapsed(t *testing.T) {
	got := hideArgs([]string{"cmd", "--token", "abc", "--api-key=x", "-v", "--password", "-x", "plain"})
	if want := []string{"cmd", "--token", "[redacted]", "--api-key=x", "-v", "--password", "-x", "plain"}; !slices.Equal(got, want) {
		t.Errorf("hideArgs = %v, want %v", got, want)
	}
	for etime, want := range map[string]int64{"05:06": 306, "02:03:04": 7384, "1-02:03:04": 93784} {
		if got := elapsed(etime); got != want {
			t.Errorf("elapsed(%q) = %d, want %d", etime, got, want)
		}
	}
}
