package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

const oldRelease = "2026.12.2+e67c989"

// updateServer is a fake GitHub whose latest release redirects to tag. The
// test runs as a release build of version with the update check on
// against it, in a home of its own.
func updateServer(t *testing.T, version, tag string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://github.com/SkyG-Org/LoopRail/releases/tag/"+tag)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	updateAt(t, version, srv.URL)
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
	if _, out, errOut := runCLI(t, "doctor"); !strings.Contains(out, "-     looprail: looprail 2026.12.3 is out, and this is "+oldRelease) || strings.Contains(errOut, "is out") {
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
		Run(context.Background(), []string{"install", "--dir", t.TempDir()}, strings.NewReader(""), io.Discard, &stderr)
		return stderr.String()
	}
	if got := install(); strings.Count(got, "looprail 2026.12.3 is out") != 1 {
		t.Errorf("install's first notice: %q", got)
	}
	if got := install(); strings.Contains(got, "is out") {
		t.Errorf("install's notice showed twice in a day: %q", got)
	}
	if _, out, errOut := runCLI(t, "install", "--json", "--dir", t.TempDir()); strings.Contains(out+errOut, "is out") {
		t.Errorf("install --json said it: %q %q", out, errOut)
	}
	if screenVersion() != oldRelease+" · update available" || updateURL() == "" {
		t.Errorf("the screens show %q and link %q", screenVersion(), updateURL())
	}
	if mcpUpdateNotice(false) == "" {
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
	t.Cleanup(func() { close(hang); srv.Close() })
	updateAt(t, oldRelease, srv.URL)
	if code, out, errOut := runCLI(t, "doctor"); code != 0 || strings.Contains(out+errOut, "looprail:") {
		t.Errorf("doctor: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if screenVersion() != oldRelease || updateURL() != "" || mcpUpdateNotice(true) != "" {
		t.Error("an unanswered check shows an update")
	}
}
