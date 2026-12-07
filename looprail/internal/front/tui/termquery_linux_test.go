package tui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/sys/unix"
)

// detectProcessEnv makes TestDetectBackgroundProcess run detectBackground
// in a process of its own: termenv queries only the terminal that controls
// its process, which a test's process cannot take.
const detectProcessEnv = "LR_TEST_DETECT_BACKGROUND"

// TestDetectBackgroundProcess is the process the tests below start. It
// detects the background of stdout, or of a writer that is no terminal,
// as the variable says, and writes on stderr whether lipgloss then holds
// the background dark.
func TestDetectBackgroundProcess(t *testing.T) {
	target := os.Getenv(detectProcessEnv)
	if target == "" {
		t.Skip("run by the background tests")
	}
	if target == "stdout" {
		detectBackground(os.Stdout)
	} else {
		detectBackground(&bytes.Buffer{})
	}
	fmt.Fprintf(os.Stderr, "dark=%t\n", lipgloss.HasDarkBackground())
	os.Exit(0)
}

// startDetect starts TestDetectBackgroundProcess on a new pseudo-terminal
// that controls it, as a shell's command, and returns the terminal's
// controlling end and what the process says on stderr once it ends.
func startDetect(t *testing.T, target string) (master *os.File, said func() string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	master, pty := openDetectPTY(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, self, "-test.run=^TestDetectBackgroundProcess$")
	// termenv takes no terminal for one under CI, and reads COLORFGBG when
	// the terminal does not answer.
	env := slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "CI=") || strings.HasPrefix(v, "COLORFGBG=")
	})
	cmd.Env = append(env, detectProcessEnv+"="+target, "TERM=xterm-256color")
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = pty, pty, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pty.Close()
	return master, func() string {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("the process: %v: %s", err, stderr.String())
		}
		return strings.TrimSpace(stderr.String())
	}
}

// Follow and Run ask the terminal they draw to for its background, so the
// textarea's adaptive colours suit a light terminal as they did before
// front/termquery stored a dark one.
func TestDetectBackgroundAsksTheTerminal(t *testing.T) {
	master, said := startDetect(t, "stdout")
	query := readUntil(t, master, "\x1b[6n")
	if !strings.Contains(query, "\x1b]11;?") {
		t.Fatalf("the terminal got %q, not the background query", query)
	}
	// A white background, then the cursor position the query also asks.
	if _, err := io.WriteString(master, "\x1b]11;rgb:ffff/ffff/ffff\x1b\\\x1b[1;1R"); err != nil {
		t.Fatal(err)
	}
	if got := said(); got != "dark=false" {
		t.Errorf("after a white background the process said %q, want dark=false", got)
	}
}

// A writer that is no terminal is not asked, though stdout is a terminal:
// the stored dark background stays, and nothing waits for an answer.
func TestDetectBackgroundAsksNoOtherWriter(t *testing.T) {
	master, said := startDetect(t, "buffer")
	start := time.Now()
	got := said()
	if took := time.Since(start); took > time.Second {
		t.Errorf("the process took %v", took)
	}
	if got != "dark=true" {
		t.Errorf("the process said %q, want dark=true", got)
	}
	// Only the ended process held the terminal end, so this read ends.
	written, _ := io.ReadAll(master)
	if bytes.Contains(written, []byte("\x1b]")) || bytes.Contains(written, []byte("\x1b[6n")) {
		t.Errorf("the terminal got a query: %q", written)
	}
}

// readUntil reads r until what it read holds end, and returns it.
func readUntil(t *testing.T, r io.Reader, end string) string {
	t.Helper()
	var got []byte
	buf := make([]byte, 256)
	for !bytes.Contains(got, []byte(end)) {
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if err != nil {
			t.Fatalf("reading the terminal after %q: %v", got, err)
		}
	}
	return string(got)
}

// openDetectPTY opens a pseudo-terminal and returns its controlling end and
// its terminal end. It skips the test when the system has none.
func openDetectPTY(t *testing.T) (master, pty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { master.Close() })
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetUint32(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	pty, err = os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pty.Close() })
	return master, pty
}
