package update

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const (
	oldBuild  = "2026.12.2+e67c989"
	latestTag = "https://github.com/SkyG-Org/LoopRail/releases/tag/looprail-2026.12.3"
)

// fakeGitHub answers every request with reply, and counts them.
type fakeGitHub struct {
	URL       string
	requests  atomic.Int32
	userAgent atomic.Value
}

func newFakeGitHub(t *testing.T, reply func(w http.ResponseWriter, r *http.Request)) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.requests.Add(1)
		f.userAgent.Store(r.UserAgent())
		reply(w, r)
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

func redirectTo(location string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", location)
		w.WriteHeader(http.StatusFound)
	}
}

// testClient is a client of version whose home is a new folder, asking
// url, with every switch that could be set outside the test cleared.
func testClient(t *testing.T, version, url string) (*client, string) {
	t.Helper()
	home := t.TempDir()
	unset(t, EnvCheck)
	unset(t, EnvDoNotTrack)
	t.Setenv(EnvURL, url)
	c := newClient(http.DefaultTransport)
	c.http.Timeout = 200 * time.Millisecond
	c.home = func() (string, error) { return home, nil }
	c.version = version
	c.terminal = func(io.Writer) bool { return true }
	t.Cleanup(c.wg.Wait)
	return c, filepath.Join(home, ".looprail", "update")
}

func unset(t *testing.T, name string) {
	t.Helper()
	t.Setenv(name, "")
	os.Unsetenv(name)
}

func TestDatesCompareAsIntegers(t *testing.T) {
	for _, tc := range []struct {
		version, latest string
		outdated, known bool
	}{
		{"2026.9.30+abc", "2026.12.2", true, true},
		{"2026.12.2+abc", "2026.12.3", true, true},
		{"2025.12.31+abc", "2026.1.1", true, true},
		{"2026.12.2+abc", "2026.12.2", false, true},
		{"2026.12.3+abc", "2026.12.2", false, true},
		{"2026.12.2", "2026.12.10", true, true},
		{"dev", "2026.12.3", false, false},
		{"2026.12.2-dev+abc", "2026.12.3", false, false},
		{"2026.12.2+abc-dirty", "2026.12.3", false, false},
		{"2026.12.2+abc", "", false, false},
		{"2026.12.2+abc", "2026.13.1", false, false},
	} {
		s := statusOf(tc.version, tc.latest)
		if s.Outdated != tc.outdated || (s.Latest != "") != tc.known {
			t.Errorf("%s against %q: %+v", tc.version, tc.latest, s)
		}
	}
}

func TestOnlyAReleaseOfThisRepositoryCounts(t *testing.T) {
	for loc, want := range map[string]string{
		latestTag: "2026.12.3",
		"https://github.com/skyg-org/looprail/releases/tag/looprail-2026.9.30":   "2026.9.30",
		"https://github.com/SkyG-Org/LoopRail/releases/tag/v2026.12.3":           "",
		"https://github.com/SkyG-Org/LoopRail/releases/tag/looprail-2026.12":     "",
		"https://github.com/SkyG-Org/LoopRail/releases/tag/looprail-latest":      "",
		"https://github.com/SkyG-Org/LoopRail/releases/tag/":                     "",
		"https://github.com/Other/LoopRail/releases/tag/looprail-2026.12.3":      "",
		"https://evil.example/SkyG-Org/LoopRail/releases/tag/looprail-2026.12.3": "",
		"http://github.com/SkyG-Org/LoopRail/releases/tag/looprail-2026.12.3":    "",
		"/SkyG-Org/LoopRail/releases/tag/looprail-2026.12.3":                     "",
		"https://github.com/SkyG-Org/LoopRail/releases":                          "",
	} {
		if got, _ := latestOf(loc); got != want {
			t.Errorf("%s: %q, want %q", loc, got, want)
		}
	}
}

func TestStartCachesAndTheNoticeShowsOnceADay(t *testing.T) {
	gh := newFakeGitHub(t, redirectTo(latestTag))
	c, dir := testClient(t, oldBuild, gh.URL)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	var before bytes.Buffer
	c.notice(&before)
	if before.Len() != 0 {
		t.Fatalf("a notice before any check: %q", before.String())
	}
	c.start()
	c.wg.Wait()
	if gh.requests.Load() != 1 || gh.userAgent.Load() != userAgent {
		t.Fatalf("%d requests, User-Agent %v", gh.requests.Load(), gh.userAgent.Load())
	}
	s := c.cached()
	if !s.Outdated || s.Latest != "2026.12.3" || s.URL() != latestTag {
		t.Fatalf("cached: %+v", s)
	}
	var out bytes.Buffer
	c.notice(&out)
	text := out.String()
	for _, want := range []string{oldBuild, "2026.12.3", latestTag, InstallCommand, "or however you installed it"} {
		if !strings.Contains(text, want) {
			t.Errorf("the notice has no %q: %q", want, text)
		}
	}
	if strings.Count(text, "\n") != 1 {
		t.Errorf("the notice is not one line: %q", text)
	}

	out.Reset()
	c.notice(&out)
	c.start()
	c.wg.Wait()
	if out.Len() != 0 || gh.requests.Load() != 1 {
		t.Fatalf("within the day: notice %q, %d requests", out.String(), gh.requests.Load())
	}

	now = now.Add(25 * time.Hour)
	c.notice(&out)
	c.start()
	c.wg.Wait()
	if out.Len() == 0 || gh.requests.Load() != 2 {
		t.Fatalf("a day later: notice %q, %d requests", out.String(), gh.requests.Load())
	}

	c.terminal = func(io.Writer) bool { return false }
	now = now.Add(25 * time.Hour)
	out.Reset()
	c.notice(&out)
	if out.Len() != 0 {
		t.Errorf("a notice to no terminal: %q", out.String())
	}
	if _, err := os.Stat(cachePath(dir)); err != nil {
		t.Error(err)
	}
}

func TestACurrentBuildShowsNothing(t *testing.T) {
	gh := newFakeGitHub(t, redirectTo(latestTag))
	c, _ := testClient(t, "2026.12.3+0000000", gh.URL)
	c.start()
	c.wg.Wait()
	var out bytes.Buffer
	c.notice(&out)
	if s := c.cached(); s.Outdated || s.Latest != "2026.12.3" || out.Len() != 0 || s.Text() != "" {
		t.Errorf("%+v, notice %q", s, out.String())
	}
}

func TestAFailureKeepsWhatWasKnownForAnHour(t *testing.T) {
	var fail atomic.Bool
	gh := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			redirectTo("https://github.com/SkyG-Org/LoopRail/releases/tag/nightly")(w, r)
			return
		}
		redirectTo(latestTag)(w, r)
	})
	c, dir := testClient(t, oldBuild, gh.URL)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	c.start()
	c.wg.Wait()

	fail.Store(true)
	now = now.Add(25 * time.Hour)
	c.start()
	c.wg.Wait()
	if e := readCache(dir); e.OK || e.Latest != "2026.12.3" {
		t.Fatalf("after a failure: %+v", e)
	}
	now = now.Add(30 * time.Minute)
	c.start()
	c.wg.Wait()
	if n := gh.requests.Load(); n != 2 {
		t.Fatalf("asked again within the hour: %d requests", n)
	}
	now = now.Add(31 * time.Minute)
	c.start()
	c.wg.Wait()
	if n := gh.requests.Load(); n != 3 {
		t.Fatalf("did not ask again after the hour: %d requests", n)
	}
}

func TestAWrongAnswerGivesNoNotice(t *testing.T) {
	for name, reply := range map[string]func(http.ResponseWriter, *http.Request){
		"other repository": redirectTo("https://github.com/Other/LoopRail/releases/tag/looprail-2026.12.3"),
		"other tag":        redirectTo("https://github.com/SkyG-Org/LoopRail/releases/tag/v2027.1.1"),
		"no redirect":      func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "looprail-2027.1.1") },
		"server error":     func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) },
	} {
		t.Run(name, func(t *testing.T) {
			gh := newFakeGitHub(t, reply)
			c, _ := testClient(t, oldBuild, gh.URL)
			c.start()
			c.wg.Wait()
			var out bytes.Buffer
			c.notice(&out)
			if s := c.cached(); s.Latest != "" || out.Len() != 0 {
				t.Errorf("%+v, notice %q", s, out.String())
			}
			if _, err := c.check(context.Background()); err == nil {
				t.Error("check found no error")
			}
		})
	}
}

func TestAHangingServerNeverBlocksStart(t *testing.T) {
	release := make(chan struct{})
	gh := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	t.Cleanup(func() { close(release) })
	c, dir := testClient(t, oldBuild, gh.URL)
	began := time.Now()
	c.start()
	var out bytes.Buffer
	c.notice(&out)
	if took := time.Since(began); took > 100*time.Millisecond || out.Len() != 0 {
		t.Fatalf("start and notice took %s, wrote %q", took, out.String())
	}
	c.wg.Wait()
	if e := readCache(dir); e.OK || e.Asking || e.Checked.IsZero() {
		t.Errorf("a timeout is not cached as a failure: %+v", e)
	}
	if _, err := c.check(context.Background()); err == nil {
		t.Error("check of a hanging server found no error")
	}
}

// A quick command such as install can exit while its check still waits.
// The runs within the next minute leave that check alone, and a run after
// it asks again, so someone who only runs quick commands gets an answer.
func TestACheckCutShortIsAskedAgainAMinuteLater(t *testing.T) {
	release := make(chan struct{})
	var answer atomic.Bool
	gh := newFakeGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if !answer.Load() {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		redirectTo(latestTag)(w, r)
	})
	first, dir := testClient(t, oldBuild, gh.URL)
	first.http.Timeout = time.Minute
	// Cleanups run last first: answer before testClient waits.
	t.Cleanup(func() { close(release) })
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	first.now = func() time.Time { return now }
	first.start()
	if e := readCache(dir); !e.Asking || e.OK || !e.Checked.Equal(now) {
		t.Fatalf("the check is not recorded as asking: %+v", e)
	}

	// The next processes, with the first one's request still unanswered as
	// if its process had exited.
	next := func(after time.Duration) {
		c := newClient(http.DefaultTransport)
		c.home, c.version = first.home, oldBuild
		c.now = func() time.Time { return now.Add(after) }
		c.start()
		c.wg.Wait()
	}
	waitfor.WaitFor(t, "the first check's request", func() bool { return gh.requests.Load() == 1 })
	next(30 * time.Second)
	if n := gh.requests.Load(); n != 1 {
		t.Fatalf("a run within the minute asked again: %d requests", n)
	}
	answer.Store(true)
	next(2 * time.Minute)
	if n := gh.requests.Load(); n != 2 {
		t.Fatalf("a run after the minute did not ask again: %d requests", n)
	}
	if e := readCache(dir); e.Asking || !e.OK || e.Latest != "2026.12.3" {
		t.Fatalf("the second check's answer is not cached: %+v", e)
	}
}

func TestEachSwitchStopsTheRequest(t *testing.T) {
	gh := newFakeGitHub(t, redirectTo(latestTag))
	for name, set := range map[string]func(t *testing.T, c *client){
		"dev":               func(t *testing.T, c *client) { c.version = "dev" },
		"-dev":              func(t *testing.T, c *client) { c.version = "2026.12.2-dev+e67c989" },
		"-dirty":            func(t *testing.T, c *client) { c.version = "2026.12.2+e67c989-dirty" },
		EnvCheck + "=off":   func(t *testing.T, c *client) { t.Setenv(EnvCheck, "off") },
		EnvCheck + "=0":     func(t *testing.T, c *client) { t.Setenv(EnvCheck, "0") },
		EnvCheck + "=false": func(t *testing.T, c *client) { t.Setenv(EnvCheck, "FALSE") },
		"DO_NOT_TRACK=1":    func(t *testing.T, c *client) { t.Setenv(EnvDoNotTrack, "1") },
		"DO_NOT_TRACK=true": func(t *testing.T, c *client) { t.Setenv(EnvDoNotTrack, "true") },
		"no home": func(t *testing.T, c *client) {
			c.home = func() (string, error) { return "", errors.New("no home") }
		},
		"home is a file": func(t *testing.T, c *client) {
			f := filepath.Join(t.TempDir(), "file")
			os.WriteFile(f, nil, 0o600)
			c.home = func() (string, error) { return f, nil }
		},
		"test binary": func(t *testing.T, c *client) { unset(t, EnvURL) },
		"config.toml check = false": func(t *testing.T, c *client) {
			writeUserConfig(t, c, "[update]\ncheck = false\n", 0o600)
		},
		"config.toml open to others": func(t *testing.T, c *client) {
			writeUserConfig(t, c, "[update]\ncheck = true\n", 0o646)
		},
		"DO_NOT_TRACK over " + EnvCheck + "=on": func(t *testing.T, c *client) {
			t.Setenv(EnvCheck, "on")
			t.Setenv(EnvDoNotTrack, "1")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := testClient(t, oldBuild, gh.URL)
			set(t, c)
			c.start()
			c.wg.Wait()
			if c.cached().Latest != "" {
				t.Error("the cache is read with the check off")
			}
		})
	}
	if n := gh.requests.Load(); n != 0 {
		t.Errorf("%d requests with a switch off", n)
	}
}

func writeUserConfig(t *testing.T, c *client, text string, mode os.FileMode) {
	t.Helper()
	home, _ := c.home()
	path := filepath.Join(home, ".looprail", "config.toml")
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, mode)
}

// TestTheVariableOutranksTheConfigFile checks that LOOPRAIL_UPDATE_CHECK=on
// asks even when the config file says check = false.
func TestTheVariableOutranksTheConfigFile(t *testing.T) {
	gh := newFakeGitHub(t, redirectTo(latestTag))
	c, _ := testClient(t, oldBuild, gh.URL)
	writeUserConfig(t, c, "[update]\ncheck = false\n", 0o600)
	t.Setenv(EnvCheck, "on")
	c.start()
	c.wg.Wait()
	if gh.requests.Load() != 1 {
		t.Errorf("%d requests, want 1", gh.requests.Load())
	}
}

func TestACorruptCacheIsMissing(t *testing.T) {
	gh := newFakeGitHub(t, redirectTo(latestTag))
	c, dir := testClient(t, oldBuild, gh.URL)
	for _, data := range []string{"{", `{"checked":"2026-12-03T10:00:00Z","ok":true,"latest":"soon"}`, "null"} {
		os.MkdirAll(dir, 0o700)
		if err := os.WriteFile(cachePath(dir), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if s := c.cached(); s.Latest != "" {
			t.Errorf("%q: %+v", data, s)
		}
	}
	os.WriteFile(cachePath(dir), []byte("{"), 0o600)
	c.start()
	c.wg.Wait()
	if gh.requests.Load() != 1 || !c.cached().Outdated {
		t.Errorf("a corrupt cache was not asked again: %d requests", gh.requests.Load())
	}
}

func TestCheckIgnoresTheSwitchesAndTheCache(t *testing.T) {
	gh := newFakeGitHub(t, redirectTo(latestTag))
	c, dir := testClient(t, oldBuild, gh.URL)
	t.Setenv(EnvCheck, "off")
	t.Setenv(EnvDoNotTrack, "1")
	os.MkdirAll(dir, 0o700)
	writeCache(dir, cacheEntry{Checked: time.Now().UTC(), OK: true, Latest: "2026.12.2"})
	s, err := c.check(context.Background())
	if err != nil || !s.Outdated || s.Latest != "2026.12.3" || gh.requests.Load() != 1 {
		t.Fatalf("%+v, %v, %d requests", s, err, gh.requests.Load())
	}
	c.version = "dev"
	if s, err := c.check(context.Background()); err != nil || s.Latest != "" || gh.requests.Load() != 1 {
		t.Errorf("a dev build: %+v, %v, %d requests", s, err, gh.requests.Load())
	}
}
