// Package update says when a newer looprail release is out. Start asks
// GitHub in the background and keeps the answer in a cache; Cached, Notice
// and the front ends read only that cache, so nothing here can slow a
// command, change its exit code or print anything but the notice. Check
// alone asks at once, for looprail version --check.
package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// The environment variables the check reads.
const (
	EnvCheck      = "LOOPRAIL_UPDATE_CHECK"
	EnvURL        = "LOOPRAIL_UPDATE_URL"
	EnvDoNotTrack = "DO_NOT_TRACK"
)

// LatestURL redirects to the latest release, whose tag its Location names.
// It needs no token and has no API rate limit.
const LatestURL = "https://github.com/SkyG-Org/LoopRail/releases/latest"

// InstallCommand installs the latest release.
const InstallCommand = "curl -fsSL https://looprails.skyg.ca/install.sh | sh"

const (
	releasePath = "/skyg-org/looprail/releases/tag/"
	tagURL      = "https://github.com/SkyG-Org/LoopRail/releases/tag/"
	tagPrefix   = "looprail-"
	userAgent   = "looprail-update-check"
	timeout     = 2 * time.Second
	okFor       = 24 * time.Hour
	failedFor   = time.Hour
	noticeEvery = 24 * time.Hour
)

var datePattern = regexp.MustCompile(`^(\d{4})\.(\d{1,2})\.(\d{1,2})$`)

type date struct{ year, month, day int }

func (a date) before(b date) bool {
	if a.year != b.year {
		return a.year < b.year
	}
	if a.month != b.month {
		return a.month < b.month
	}
	return a.day < b.day
}

// parseDate reads YYYY.M.D as integers, so 2026.9.30 is before 2026.12.2.
func parseDate(s string) (date, bool) {
	m := datePattern.FindStringSubmatch(s)
	if m == nil {
		return date{}, false
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return date{}, false
	}
	return date{y, mo, d}, true
}

// buildDate is the date of a release build's version, such as
// 2026.12.2+e67c989. dev, a -dev pre-release and a -dirty tree are no
// release.
func buildDate(version string) (date, bool) {
	version = strings.TrimSpace(version)
	if strings.HasSuffix(version, "-dirty") {
		return date{}, false
	}
	core, _, _ := strings.Cut(version, "+")
	return parseDate(core)
}

// Release says whether version is a release build's, the only kind the
// check compares.
func Release(version string) bool {
	_, ok := buildDate(version)
	return ok
}

// latestOf is the version of the release a Location names: only a
// looprail-YYYY.M.D tag of this repository on GitHub.
func latestOf(location string) (string, bool) {
	u, err := url.Parse(location)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") {
		return "", false
	}
	if len(u.Path) <= len(releasePath) || !strings.EqualFold(u.Path[:len(releasePath)], releasePath) {
		return "", false
	}
	tag := u.Path[len(releasePath):]
	latest, ok := strings.CutPrefix(tag, tagPrefix)
	if !ok {
		return "", false
	}
	if _, ok := parseDate(latest); !ok {
		return "", false
	}
	return latest, true
}

// ReleaseURL is the page of the release of version latest, such as
// 2026.12.3.
func ReleaseURL(latest string) string { return tagURL + tagPrefix + latest }

// Status compares this build with the latest release the cache or a check
// knows.
type Status struct {
	// Version is this build's.
	Version string
	// Latest is the latest release, such as 2026.12.3, empty when unknown.
	Latest string
	// Outdated says the build is dated before Latest.
	Outdated bool
}

func statusOf(version, latest string) Status {
	s := Status{Version: version}
	built, ok := buildDate(version)
	if !ok {
		return s
	}
	newest, ok := parseDate(latest)
	if !ok {
		return s
	}
	s.Latest = latest
	s.Outdated = built.before(newest)
	return s
}

// URL is the latest release's page, empty when it is unknown.
func (s Status) URL() string {
	if s.Latest == "" {
		return ""
	}
	return ReleaseURL(s.Latest)
}

// Text is the notice for an outdated build, one line naming both versions,
// the release and how to install it, and empty otherwise.
func (s Status) Text() string {
	if !s.Outdated {
		return ""
	}
	return fmt.Sprintf("looprail %s is out, and this is %s. Install it with %s, or however you installed it: %s", s.Latest, s.Version, InstallCommand, s.URL())
}

type client struct {
	http     *http.Client
	terminal func(io.Writer) bool
	now      func() time.Time
	// home finds the home folder; os.UserHomeDir outside tests.
	home func() (string, error)

	mu       sync.Mutex
	version  string
	checking bool
	wg       sync.WaitGroup
}

func newClient(rt http.RoundTripper) *client {
	return &client{
		http: &http.Client{
			Transport: rt,
			Timeout:   timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		terminal: isTerminal,
		now:      time.Now,
		home:     os.UserHomeDir,
		version:  "dev",
	}
}

func defaultTransport() http.RoundTripper {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return &http.Transport{Proxy: http.ProxyFromEnvironment}
}

var std = newClient(defaultTransport())

// SetVersion sets the binary's version.
func SetVersion(v string) {
	std.mu.Lock()
	std.version = v
	std.mu.Unlock()
}

// Start asks for the latest release in the background, when the check is
// on and the cache is stale, and returns at once. It drops every failure,
// and the process never waits for it: a check the process exits before
// counts as a failure, so the next one comes an hour later.
func Start() { std.start() }

// Cached is what the cache knows, with Latest empty when the check is off
// or the cache has no answer.
func Cached() Status { return std.cached() }

// Check asks for the latest release at once, whatever the switches and the
// cache say, and keeps the answer in the cache. A build that is no release
// returns its Status with no error and asks nothing.
func Check(ctx context.Context) (Status, error) { return std.check(ctx) }

// Notice writes the notice to w, at most once a day, when the cache says
// this build is outdated and w is a terminal.
func Notice(w io.Writer) { std.notice(w) }

func (c *client) getVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.version
}

// enabled is the cache's folder and the address to ask, and false when a
// switch turns the background check off.
func (c *client) enabled() (dir, endpoint string, ok bool) {
	env := os.Getenv(EnvCheck)
	if !Release(c.getVersion()) || SwitchedOff(os.Getenv) {
		return "", "", false
	}
	dir, err := c.dir()
	if err != nil {
		return "", "", false
	}
	if on, set := userconfig.ParseBool(env); !set || !on {
		// The config file's update.check, under the variable; one that
		// cannot be used keeps the check off.
		f, err := userconfig.Load(filepath.Dir(filepath.Dir(dir)))
		if err != nil {
			return "", "", false
		}
		if check, ok := f.Bool("update.check"); ok && !check {
			return "", "", false
		}
	}
	endpoint = os.Getenv(EnvURL)
	if endpoint == "" {
		if testing.Testing() {
			return "", "", false
		}
		endpoint = LatestURL
	}
	return dir, endpoint, true
}

// SwitchedOff says whether the variables getenv reads turn the checks off:
// LOOPRAIL_UPDATE_CHECK=off, 0 or false, or DO_NOT_TRACK=1 or true. They
// turn off the install check too, which unlike the release check runs in
// every build.
func SwitchedOff(getenv func(string) string) bool {
	if envOff(getenv(EnvCheck)) {
		return true
	}
	v := strings.ToLower(strings.TrimSpace(getenv(EnvDoNotTrack)))
	return v == "1" || v == "true"
}

func envOff(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "off", "0", "false":
		return true
	}
	return false
}

// start records the attempt as a failure before it asks: a quick command
// such as install can exit before the answer comes, and the entry then
// keeps the next runs from asking again for an hour. The answer, when it
// comes in time, replaces it. A home it cannot write to asks nothing, as no
// answer could be kept.
func (c *client) start() {
	defer func() { _ = recover() }()
	dir, endpoint, ok := c.enabled()
	if !ok {
		return
	}
	prev := readCache(dir)
	if prev.fresh(c.now()) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checking {
		return
	}
	if writeCache(dir, cacheEntry{Checked: c.now().UTC(), Latest: prev.Latest}) != nil {
		return
	}
	c.checking = true
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer func() {
			_ = recover()
			c.mu.Lock()
			c.checking = false
			c.mu.Unlock()
		}()
		c.ask(context.Background(), dir, endpoint)
	}()
}

// ask asks endpoint for the latest release, and replaces the cache with the
// answer. A failure keeps the latest release the cache knew. With no dir,
// for a home it cannot use, it reads and writes no cache.
func (c *client) ask(ctx context.Context, dir, endpoint string) (string, error) {
	latest, err := c.fetch(ctx, endpoint)
	if dir == "" {
		return latest, err
	}
	entry := cacheEntry{Checked: c.now().UTC(), OK: err == nil, Latest: latest}
	if err != nil {
		entry.Latest = readCache(dir).Latest
	}
	_ = writeCache(dir, entry)
	return latest, err
}

func (c *client) fetch(ctx context.Context, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return "", fmt.Errorf("%s answered %s, not a redirect to the latest release", endpoint, resp.Status)
	}
	loc := resp.Header.Get("Location")
	latest, ok := latestOf(loc)
	if !ok {
		return "", fmt.Errorf("%s redirected to %q, not a looprail release of SkyG-Org/LoopRail", endpoint, loc)
	}
	return latest, nil
}

func (c *client) cached() (s Status) {
	v := c.getVersion()
	defer func() {
		if recover() != nil {
			s = Status{Version: v}
		}
	}()
	dir, _, ok := c.enabled()
	if !ok {
		return Status{Version: v}
	}
	return statusOf(v, readCache(dir).Latest)
}

func (c *client) check(ctx context.Context) (Status, error) {
	v := c.getVersion()
	if !Release(v) {
		return Status{Version: v}, nil
	}
	endpoint := os.Getenv(EnvURL)
	if endpoint == "" {
		endpoint = LatestURL
	}
	dir, err := c.dir()
	if err != nil {
		dir = ""
	}
	latest, err := c.ask(ctx, dir, endpoint)
	if err != nil {
		return Status{Version: v}, err
	}
	return statusOf(v, latest), nil
}

// notice marks the notice as shown before it prints it, so a home it
// cannot write to never prints it on every run.
func (c *client) notice(w io.Writer) {
	defer func() { _ = recover() }()
	c.mu.Lock()
	terminal := c.terminal
	c.mu.Unlock()
	if !terminal(w) {
		return
	}
	s := c.cached()
	if !s.Outdated {
		return
	}
	dir, err := c.dir()
	if err != nil {
		return
	}
	now := c.now()
	if shown, ok := readShown(dir); ok && now.Sub(shown) >= 0 && now.Sub(shown) < noticeEvery {
		return
	}
	if writeShown(dir, now) != nil {
		return
	}
	_, _ = io.WriteString(w, "looprail: "+s.Text()+"\n")
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	// /dev/null is a character device too, and the notice must reach a person.
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(fi, null)
}

// WaitForTest waits for the background check. Only tests call it: the
// process itself never waits for it.
func WaitForTest() {
	if testing.Testing() {
		std.wg.Wait()
	}
}

// ResetForTest waits for the background check, then forgets the version
// and any SetTerminalForTest. Outside a test binary it does nothing.
func ResetForTest() {
	if testing.Testing() {
		std.wg.Wait()
		std.mu.Lock()
		std.version = "dev"
		std.terminal = isTerminal
		std.mu.Unlock()
	}
}

// SetTerminalForTest makes Notice take a writer for a terminal when f says
// so, until ResetForTest. Outside a test binary it does nothing.
func SetTerminalForTest(f func(io.Writer) bool) {
	if testing.Testing() {
		std.mu.Lock()
		std.terminal = f
		std.mu.Unlock()
	}
}
