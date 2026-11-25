// Package browsertest opens a page in headless Chromium for a test and
// judges it by its body, as the page tests of front/render and
// front/parity do: a page's checks mark the body data-test="passed", or
// data-failure with what failed. Only tests import it.
package browsertest

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Chromium is the browser on the PATH. With none, the test is skipped, or
// fails on CI, where nix develop provides it.
func Chromium(t testing.TB) string {
	t.Helper()
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	return browser
}

var (
	bodyTag = regexp.MustCompile(`<body[^>]*>`)
	failure = regexp.MustCompile(`data-failure="([^"]*)"`)
)

// Browse opens url in a headless browser with its own profile, within a
// virtual time budget, and fails unless the page marks its body
// data-test="passed". It answers the page as the browser dumped it. The
// deadline only catches a browser that hangs: the page's own checks run
// within the virtual time budget, which a loaded machine, running every
// package's tests at once, can take well over that budget in wall time to
// spend. A browser that prints the whole page and then hangs on exit is
// stopped and judged by its page, as awaitDump says. flags go to the
// browser as well.
func Browse(t testing.TB, budget time.Duration, browser, profile, size, url string, flags ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), budget*9/2)
	defer cancel()
	// As in TestResponsiveRunNavigation: --no-zygote lets Chromium start on
	// the CI runner, and nix develop's LD_LIBRARY_PATH points a system
	// Chromium at the wrong glibc. --disable-extensions keeps out the
	// extensions a machine's policy forces into every profile, whose
	// background pages can keep the browser busy past the timeout.
	args := []string{"--headless", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage", "--no-proxy-server", "--disable-extensions",
		"--user-data-dir=" + profile, "--window-size=" + size, "--virtual-time-budget=" + strconv.FormatInt(budget.Milliseconds(), 10)}
	args = append(append(args, flags...), "--dump-dom", url)
	cmd := exec.Command(browser, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") })
	// Its own process group, so stopping the browser stops its helpers too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr syncBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("browser: %v", err)
	}
	stopped, err := awaitDump(ctx, cmd, &stdout)
	out := stdout.String()
	if err != nil && !stopped {
		t.Fatalf("browser: %v\n%s%s", err, stderr.String(), out)
	}
	if stopped {
		t.Log("the browser printed the page but did not exit; it was stopped")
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

// awaitDump waits for the browser to exit or ctx to end. Headless Chromium
// can hang on shutdown after it has printed the whole page, so once the
// dump ends with </html> the browser gets a moment to exit, then SIGTERM,
// then SIGKILL. stopped says the browser was stopped after a full dump,
// when its exit status means nothing.
func awaitDump(ctx context.Context, cmd *exec.Cmd, stdout *syncBuffer) (stopped bool, err error) {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	group := -cmd.Process.Pid
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var since time.Time
	signal := syscall.SIGTERM
	for {
		select {
		case err := <-done:
			return stopped, err
		case <-ctx.Done():
			_ = syscall.Kill(group, syscall.SIGKILL)
			<-done
			return false, fmt.Errorf("no full page within the time limit: %w", ctx.Err())
		case <-tick.C:
			if !strings.HasSuffix(strings.TrimSpace(stdout.String()), "</html>") {
				continue
			}
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) < 3*time.Second {
				continue
			}
			_ = syscall.Kill(group, signal)
			stopped, since, signal = true, time.Now(), syscall.SIGKILL
		}
	}
}

// syncBuffer is a bytes.Buffer the browser's output can be written to while
// awaitDump reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
