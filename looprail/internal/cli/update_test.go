package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

const oldRelease = "2026.12.2+e67c989"

// updateServer is a fake GitHub whose latest release redirects to tag. The
// test runs as a release build of version with the update check on
// against it, in a home of its own. It returns how many times it was asked.
func updateServer(t *testing.T, version, tag string) *atomic.Int32 {
	t.Helper()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Location", "https://github.com/SkyG-Org/LoopRail/releases/tag/"+tag)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	updateAt(t, version, srv.URL)
	return &asked
}

func updateAt(t *testing.T, version, url string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(update.EnvURL, url)
	for _, name := range []string{update.EnvCheck, update.EnvDoNotTrack} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	SetVersion(version)
	t.Cleanup(func() {
		update.ResetForTest()
		SetVersion("dev")
	})
}

func TestVersionCheckExits(t *testing.T) {
	updateServer(t, oldRelease, "looprail-2026.12.3")
	if code, out, errOut := runCLI(t, "version"); code != 0 || out != oldRelease+" (spec "+spec.Version+")\n" || errOut != "" {
		t.Fatalf("version: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, out, _ := runCLI(t, "version", "--check")
	if code != versionOutdated || !strings.Contains(out, "looprail 2026.12.3 is out") || !strings.Contains(out, update.InstallCommand) {
		t.Fatalf("outdated: exit %d, stdout %q", code, out)
	}

	SetVersion("2026.12.3+0000000")
	if code, out, _ := runCLI(t, "version", "--check"); code != versionCurrent || !strings.Contains(out, "is current") {
		t.Errorf("current: exit %d, stdout %q", code, out)
	}
	SetVersion("2026.12.3-dev+0000000")
	if code, out, _ := runCLI(t, "version", "--check"); code != versionCurrent || !strings.Contains(out, "not a release build") {
		t.Errorf("dev: exit %d, stdout %q", code, out)
	}

	SetVersion(oldRelease)
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	t.Setenv(update.EnvURL, dead.URL)
	t.Setenv(update.EnvCheck, "off")
	if code, _, errOut := runCLI(t, "version", "--check"); code != versionUncheckable || !strings.Contains(errOut, "could not check") {
		t.Errorf("unreachable: exit %d, stderr %q", code, errOut)
	}
}

func TestDoctorAndInstallSayAnUpdateIsOut(t *testing.T) {
	fakePath(t)
	updateServer(t, oldRelease, "looprail-2026.12.3")
	runCLI(t, "doctor", "--json")
	update.WaitForTest()

	_, out, _ := runCLI(t, "doctor", "--json")
	var r map[string]any
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	checkShape(t, r)
	if r["latest"] != "2026.12.3" || r["outdated"] != true {
		t.Errorf("doctor --json: latest %v, outdated %v", r["latest"], r["outdated"])
	}
	t.Setenv("COLUMNS", "1000")
	if _, out, errOut := runCLI(t, "doctor"); !hasCheck(out, "old", "looprail", "2026.12.3 is out, and this is "+oldRelease) || !strings.Contains(out, "-> "+update.InstallCommand+" ") || strings.Contains(errOut, "is out") {
		t.Errorf("doctor: stdout %q, stderr %q", out, errOut)
	}

	var stderr bytes.Buffer
	update.SetTerminalForTest(func(w io.Writer) bool { return w == &stderr })
	doctor := func() string {
		stderr.Reset()
		Run(context.Background(), []string{"doctor"}, strings.NewReader(""), io.Discard, &stderr)
		return stderr.String()
	}
	if got := doctor(); strings.Count(got, "looprail 2026.12.3 is out") != 1 {
		t.Errorf("doctor's first notice: %q", got)
	}
	if got := doctor(); strings.Contains(got, "is out") {
		t.Errorf("doctor's notice showed twice in a day: %q", got)
	}
	os.Remove(filepath.Join(os.Getenv("HOME"), ".looprail", "update", "notice"))

	install := func() string {
		stderr.Reset()
		Run(context.Background(), []string{"install", "--project", t.TempDir()}, strings.NewReader(""), io.Discard, &stderr)
		return stderr.String()
	}
	if got := install(); strings.Count(got, "looprail 2026.12.3 is out") != 1 {
		t.Errorf("install's first notice: %q", got)
	}
	if got := install(); strings.Contains(got, "is out") {
		t.Errorf("install's notice showed twice in a day: %q", got)
	}
	if _, out, errOut := runCLI(t, "install", "--json", "--project", t.TempDir()); strings.Contains(out+errOut, "is out") {
		t.Errorf("install --json said it: %q %q", out, errOut)
	}
	if screenVersion() != oldRelease+" · update available" || updateURL() == "" {
		t.Errorf("the screens show %q and link %q", screenVersion(), updateURL())
	}
	if mcpUpdateNotice() == "" {
		t.Error("the MCP server has no line to show")
	}

	SetVersion("2026.12.3+0000000")
	if _, out, _ := runCLI(t, "doctor"); strings.Contains(out, "is out") || strings.Contains(out, "is current") {
		t.Errorf("doctor of a current build: %q", out)
	}
}

func TestAnUnreachableGitHubChangesNothing(t *testing.T) {
	fakePath(t)
	hang := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	updateAt(t, oldRelease, srv.URL)
	// Cleanups run last first: the server answers before ResetForTest waits
	// for the check, rather than after the client's 2 s timeout.
	t.Cleanup(func() { close(hang); srv.Close() })
	if code, out, errOut := runCLI(t, "doctor"); code != 0 || strings.Contains(out+errOut, "looprail:") {
		t.Errorf("doctor: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if screenVersion() != oldRelease || updateURL() != "" || mcpUpdateNotice() != "" {
		t.Error("an unanswered check shows an update")
	}
}

// knownLatest writes the update cache as a check at checked that found
// latest.
func knownLatest(t *testing.T, latest string, checked time.Time) {
	t.Helper()
	data := fmt.Sprintf(`{"checked": %q, "ok": true, "latest": %q}`, checked.UTC().Format(time.RFC3339), latest)
	writeFile(t, filepath.Join(os.Getenv("HOME"), ".looprail", "update", "latest.json"), data)
}

// The terminal UI starts a check and shows the notice and "update
// available"; the live page links the release; run --std and mcp print
// nothing of it, even to a writer that counts as a terminal.
func TestTheFrontsSayAnUpdateIsOut(t *testing.T) {
	asked := updateServer(t, oldRelease, "looprail-2026.12.3")
	knownLatest(t, "2026.12.3", time.Now().Add(-48*time.Hour))
	var stderr lockedBuffer
	update.SetTerminalForTest(func(w io.Writer) bool { return w == &stderr })
	wf := writeLooprail(t, goodLooprail)

	term := newTerminal(t)
	code := runAtTerminal(t, context.Background(), runOptions{path: wf, inputs: `{"who":"you"}`}, term, &stderr)
	term.wait("looprail " + oldRelease + " · update available")
	if c := exitOf(t, code, term, &stderr); c != 0 {
		t.Fatalf("run at a terminal: exit %d\nterminal: %s\nstderr: %s", c, term.shown(), stderr.String())
	}
	update.WaitForTest()
	if n := asked.Load(); n != 1 {
		t.Errorf("run at a terminal asked GitHub %d times, want once", n)
	}
	if got := stderr.String(); strings.Count(got, "looprail 2026.12.3 is out") != 1 {
		t.Errorf("run at a terminal's stderr: %q", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := startWeb(t, ctx, "--dir", filepath.Join(t.TempDir(), "run"), wf)
	resp, err := http.Get(r.url)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Contains(page, []byte("looprail-2026.12.3")) {
		t.Error("the live page does not link the release")
	}
	cancel()
	r.exit()

	update.SetTerminalForTest(func(io.Writer) bool { return true })
	os.Remove(filepath.Join(os.Getenv("HOME"), ".looprail", "update", "notice"))
	if code, out, errOut := runCLI(t, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, `{"who":"you"}`); code != 0 || strings.Contains(out+errOut, "is out") || strings.Contains(out+errOut, "update available") {
		t.Errorf("run --std: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if code, out, errOut := runCLI(t, "mcp", "--project", t.TempDir()); code != 0 || out != "" || strings.Contains(errOut, "is out") {
		t.Errorf("mcp: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	var shown bytes.Buffer
	update.Notice(&shown)
	if !strings.Contains(shown.String(), "is out") {
		t.Errorf("the notice was due, yet a terminal would get %q", shown.String())
	}
}

func TestHooksAndToolServersStartNoCheck(t *testing.T) {
	asked := updateServer(t, oldRelease, "looprail-2026.12.3")
	missing := filepath.Join(t.TempDir(), "missing")
	for _, args := range [][]string{
		{"hook", "post-tool-use"},
		{"statusline"},
		{operator.ToolsCommand, missing},
		{kinds.AskToolsCommand, missing},
		{kinds.StateToolsCommand, missing},
	} {
		runCLI(t, args...)
	}
	update.WaitForTest()
	cache := filepath.Join(os.Getenv("HOME"), ".looprail", "update", "latest.json")
	if _, err := os.Stat(cache); err == nil || asked.Load() != 0 {
		t.Fatalf("a quiet command started a check: %d requests, cache %v", asked.Load(), err)
	}
	runCLI(t, "mcp", "--project", t.TempDir())
	update.WaitForTest()
	if asked.Load() != 1 {
		t.Errorf("mcp started no check: %d requests", asked.Load())
	}
}

func init() {
	outputCases["version"] = []outputCase{
		{"the version", func(*testing.T) []string { return []string{"version", "--json"} }, nil},
		{"a dev build with --check", func(*testing.T) []string { return []string{"version", "--json", "--check"} }, nil},
	}
}

// TestVersionJSON checks version --json: the version and the spec version,
// and with --check the latest release and whether this build is outdated,
// with --check's exit codes.
func TestVersionJSON(t *testing.T) {
	updateServer(t, oldRelease, "looprail-2026.12.3")
	report := func(args ...string) (int, map[string]any) {
		t.Helper()
		code, out, errOut := runCLI(t, append([]string{"version", "--json"}, args...)...)
		var r map[string]any
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		return code, r
	}
	if code, r := report(); code != 0 || len(r) != 2 || r["version"] != oldRelease || r["spec"] != spec.Version {
		t.Errorf("version --json: exit %d, %v", code, r)
	}
	if code, r := report("--check"); code != versionOutdated || r["latest"] != "2026.12.3" || r["outdated"] != true {
		t.Errorf("an outdated build: exit %d, %v", code, r)
	}
	SetVersion("2026.12.3+0000000")
	if code, r := report("--check"); code != versionCurrent || r["latest"] != "2026.12.3" || r["outdated"] != false {
		t.Errorf("a current build: exit %d, %v", code, r)
	}
	SetVersion("2026.12.3-dev+0000000")
	if code, r := report("--check"); code != versionCurrent || r["latest"] != nil || r["outdated"] != false {
		t.Errorf("a dev build: exit %d, %v", code, r)
	}
}
