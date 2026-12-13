// Package browsertest runs page tests in one headless Chromium per test
// binary: a page passes when its checks mark the body data-test="passed",
// and fails with its data-failure text. Only tests import it. Headless
// Chromium for every page's tests goes through it.
//
// A test binary starts its Chromium on the first page a test opens and
// drives it with chromedp. The TestMain of each package that opens pages
// calls Run, which stops it when the tests end.
//
// Each page opens in a tab of a browser context of its own, so pages share
// no storage unless a test opens them in one NewProfile, as a reload does.
// Dark mode and reduced motion are emulated per tab with Dark and
// ReducedMotion, never set as browser flags.
//
// A page test that shares no files, server or global state calls
// t.Parallel(). At most half of GOMAXPROCS tabs, and at least two, run at
// once. Under -race or with CI set, at most a quarter of GOMAXPROCS tabs,
// and at least two, run at once, and a tab gets 8 times its virtual time
// budget in real time rather than 4.5.
package browsertest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	cdpruntime "github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

func Chromium(t testing.TB) {
	t.Helper()
	if _, err := exec.LookPath("chromium"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
}

type Option func(*tab)

func Dark(c *tab) {
	c.media = append(c.media, &emulation.MediaFeature{Name: "prefers-color-scheme", Value: "dark"})
}

func ReducedMotion(c *tab) {
	c.media = append(c.media, &emulation.MediaFeature{Name: "prefers-reduced-motion", Value: "reduce"})
}

type tab struct {
	media []*emulation.MediaFeature
}

var (
	bodyTag = regexp.MustCompile(`<body[^>]*>`)
	failure = regexp.MustCompile(`data-failure="([^"]*)"`)
)

// Profile is a browser context: its tabs share storage, so a test can
// reload a page and see what it stored.
type Profile struct {
	id cdp.BrowserContextID
}

func NewProfile(t testing.TB) *Profile {
	t.Helper()
	b := start(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res, err := cdp.Call(ctx, b.browser(), target.CreateBrowserContext, target.CreateBrowserContextParams{})
	if err != nil {
		t.Fatalf("browser context: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = cdp.Call(ctx, b.browser(), target.DisposeBrowserContext, target.DisposeBrowserContextParams(res))
	})
	return &Profile{id: res.BrowserContextID}
}

func Browse(t testing.TB, budget time.Duration, size, url string, opts ...Option) string {
	t.Helper()
	return NewProfile(t).Browse(t, budget, size, url, opts...)
}

// The page's checks run in virtual time, which a loaded machine can take
// far longer than the budget to spend, so the wall-clock deadline in open
// only catches a tab that hangs.
func (p *Profile) Browse(t testing.TB, budget time.Duration, size, url string, opts ...Option) string {
	t.Helper()
	var c tab
	for _, o := range opts {
		o(&c)
	}
	w, h, ok := strings.Cut(size, ",")
	width, err1 := strconv.ParseInt(w, 10, 64)
	height, err2 := strconv.ParseInt(h, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		t.Fatalf("window size %q is not width,height", size)
	}
	b := start(t)
	b.slots <- struct{}{}
	defer func() { <-b.slots }()
	out, err := b.open(p.id, width, height, budget, url, c)
	if err != nil {
		t.Fatalf("browser: %s: %v", url, err)
	}
	tag := bodyTag.FindString(out)
	if strings.Contains(tag, `data-test="passed"`) {
		return out
	}
	if m := failure.FindStringSubmatch(tag); m != nil {
		t.Fatalf("%s: %s", url, html.UnescapeString(m[1]))
	}
	t.Fatalf("%s: the browser did not finish the checks: %.2000s", url, out)
	return ""
}

// A race build runs code many times slower, and a CI runner runs every
// package's tests side by side, so each tab gets less of the machine.
func slow() bool {
	return raceBuild || os.Getenv("CI") != ""
}

// Tests in parallel would otherwise swamp the machine with tabs. A slow
// machine gets half as many, not two: Chromium is not race-instrumented, so a
// tab costs about as much under -race, and two slots left the tests queueing.
func slots() int {
	if slow() {
		return max(2, runtime.GOMAXPROCS(0)/4)
	}
	return max(2, runtime.GOMAXPROCS(0)/2)
}

type shared struct {
	ctx    context.Context
	cancel context.CancelFunc
	alloc  context.CancelFunc
	proc   *os.Process
	tmp    string
	slots  chan struct{}
}

var (
	once      sync.Once
	the       *shared
	launchErr error
	closed    bool
	mu        sync.Mutex
)

func start(t testing.TB) *shared {
	t.Helper()
	Chromium(t)
	once.Do(func() { the, launchErr = launch() })
	if launchErr != nil {
		t.Fatalf("browser: %v", launchErr)
	}
	mu.Lock()
	defer mu.Unlock()
	if closed {
		t.Fatal("browser: the browser of the test binary is closed")
	}
	return the
}

const (
	// maxSocketPath is the longest path a Unix socket can be bound at on
	// Linux: sun_path holds 108 bytes, with the NUL.
	maxSocketPath = 107
	// chromiumAdds is what launch and Chromium add to the base folder to
	// make Chromium's socket path:
	// "/lr-chromium-" (13) + up to 10 digits from os.MkdirTemp (10) +
	// "/org.chromium.Chromium." (23) + "XXXXXX" (6) + "/SingletonSocket" (16)
	// = 68.
	chromiumAdds = 68
)

// chromiumBase is the folder launch makes Chromium's TMPDIR in:
// os.TempDir() when it leaves room for Chromium's socket path, else
// $XDG_RUNTIME_DIR when it does, else /tmp.
func chromiumBase() string {
	for _, dir := range []string{os.TempDir(), os.Getenv("XDG_RUNTIME_DIR")} {
		if filepath.IsAbs(dir) && len(dir)+chromiumAdds <= maxSocketPath {
			return dir
		}
	}
	return "/tmp"
}

// --no-zygote lets Chromium start on the CI runner, and nix develop's
// LD_LIBRARY_PATH points a system Chromium at the wrong glibc.
// --disable-extensions keeps out extensions a machine's policy forces into
// every profile, whose background pages can keep the browser busy past the
// timeout. Chromium leaves files in its TMPDIR, so it gets a folder of its
// own, in a base chromiumBase picks short enough for its socket path.
func launch() (*shared, error) {
	path, err := exec.LookPath("chromium")
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(chromiumBase(), "lr-chromium-")
	if err != nil {
		return nil, err
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") || strings.HasPrefix(kv, "TMPDIR=")
	})
	opts := []chromedp.ExecAllocatorOption{
		chromedp.ExecPath(path),
		chromedp.Flag("headless", true),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("no-zygote", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("no-proxy-server", true),
		chromedp.Flag("disable-extensions", true),
		chromedp.Flag("no-first-run", true),
		chromedp.Flag("no-default-browser-check", true),
		// Tabs run side by side, so none may be slowed as a hidden one.
		chromedp.Flag("disable-background-timer-throttling", true),
		chromedp.Flag("disable-backgrounding-occluded-windows", true),
		chromedp.Flag("disable-renderer-backgrounding", true),
		chromedp.UserDataDir(tmp + "/profile"),
		chromedp.NoInheritEnv,
		chromedp.Env(append(env, "TMPDIR="+tmp)...),
		chromedp.ModifyCmdFunc(func(cmd *exec.Cmd) {
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
		}),
	}
	actx, acancel := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancel := chromedp.NewContext(actx)
	started := make(chan error, 1)
	go func() { started <- chromedp.Do(ctx) }()
	select {
	case err = <-started:
	case <-time.After(time.Minute):
		err = errors.New("chromium did not start within a minute")
	}
	if err != nil {
		cancel()
		acancel()
		os.RemoveAll(tmp)
		return nil, err
	}
	return &shared{ctx: ctx, cancel: cancel, alloc: acancel, proc: chromedp.FromContext(ctx).Browser.Process(), tmp: tmp, slots: make(chan struct{}, slots())}, nil
}

func (b *shared) browser() *chromedp.Browser {
	return chromedp.FromContext(b.ctx).Browser
}

// open does what --virtual-time-budget did: virtual time stays paused until
// the page starts to load, then runs for budget, never past a pending fetch.
func (b *shared) open(id cdp.BrowserContextID, width, height int64, budget time.Duration, url string, c tab) (string, error) {
	deadline := budget * 9 / 2
	if slow() {
		deadline = budget * 8
	}
	cctx, ccancel := context.WithTimeout(context.Background(), deadline)
	defer ccancel()
	created, err := cdp.Call(cctx, b.browser(), target.CreateTarget, target.CreateTargetParams{
		URL: "about:blank", BrowserContextID: id, Width: width, Height: height, NewWindow: new(true),
	})
	if err != nil {
		return "", fmt.Errorf("new tab: %w", err)
	}
	tctx, tcancel := chromedp.NewContext(b.ctx, chromedp.WithTargetID(created.TargetID))
	defer tcancel()
	ctx, cancel := context.WithTimeout(tctx, deadline)
	defer cancel()
	out, err := chromedp.Run(ctx, func(ctx context.Context, s *chromedp.Target) (string, error) {
		if len(c.media) > 0 {
			if _, err := cdp.Call(ctx, s, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Features: c.media}); err != nil {
				return "", err
			}
		}
		expired, stop := s.Subscribe(emulation.VirtualTimeBudgetExpired.Method)
		defer stop()
		loading, stopLoading := s.Subscribe(page.FrameStartedLoading.Method)
		defer stopLoading()
		if _, err := cdp.Call(ctx, s, emulation.SetVirtualTimePolicy, emulation.SetVirtualTimePolicyParams{Policy: emulation.VirtualTimePolicyPause}); err != nil {
			return "", err
		}
		nav, err := cdp.Call(ctx, s, page.Navigate, page.NavigateParams{URL: url})
		if err != nil {
			return "", err
		}
		if nav.ErrorText != "" {
			return "", errors.New(nav.ErrorText)
		}
		select {
		case <-loading:
		case <-ctx.Done():
			return "", fmt.Errorf("the page did not start to load: %w", ctx.Err())
		}
		ms := float64(budget.Milliseconds())
		if _, err := cdp.Call(ctx, s, emulation.SetVirtualTimePolicy, emulation.SetVirtualTimePolicyParams{Policy: emulation.VirtualTimePolicyPauseIfNetworkFetchesPending, Budget: &ms}); err != nil {
			return "", err
		}
		select {
		case <-expired:
		case <-ctx.Done():
			return "", fmt.Errorf("the virtual time budget was not spent within the time limit: %w", ctx.Err())
		}
		res, err := cdp.Call(ctx, s, cdpruntime.Evaluate, cdpruntime.EvaluateParams{Expression: "document.documentElement.outerHTML", ReturnByValue: new(true)})
		if err != nil {
			return "", err
		}
		if res.ExceptionDetails != nil {
			return "", errors.New(res.ExceptionDetails.Text)
		}
		var dom string
		if err := json.Unmarshal(res.Result.Value, &dom); err != nil {
			return "", err
		}
		return dom, nil
	})
	return out, err
}

func Run(m *testing.M) int {
	code := m.Run()
	Close()
	return code
}

// Headless Chromium can hang on shutdown, hence SIGTERM and then SIGKILL
// to its process group.
func Close() {
	mu.Lock()
	defer mu.Unlock()
	if the == nil || closed {
		closed = true
		return
	}
	closed = true
	b := the
	done := make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(b.ctx, 10*time.Second)
		defer cancel()
		_ = chromedp.Cancel(ctx)
		b.cancel()
		b.alloc()
		close(done)
	}()
	group := -b.proc.Pid
	for _, s := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(group, s)
		}
	}
	<-done
	// Helpers left in the group outlive the browser otherwise.
	_ = syscall.Kill(group, syscall.SIGKILL)
	os.RemoveAll(b.tmp)
}
