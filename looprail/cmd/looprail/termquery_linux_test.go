package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// asLooprailEnv makes the test binary run main, as the looprail binary,
// whose packages it links.
const asLooprailEnv = "LR_TEST_AS_LOOPRAIL"

func TestMain(m *testing.M) {
	if os.Getenv(asLooprailEnv) != "" {
		main()
	}
	os.Exit(m.Run())
}

// A command that draws no screen writes no terminal query at startup, as
// bubbletea's init did through lipgloss: on a terminal that never answers
// each one waited for termenv's OSCTimeout.
func TestCommandsSendNoTerminalQuery(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	for _, args := range [][]string{{"version"}, {"help"}, {"nosuchcommand"}, {"__complete", ""}} {
		master, pty := openPTY(t)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, self, args...)
		cmd.Env = append(os.Environ(), asLooprailEnv+"=1", "TERM=xterm-256color", "HOME="+home, telemetry.EnvTelemetry+"=off")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = pty, pty, pty
		// The terminal is the child's own, with it in the foreground, as in
		// a shell: termenv queries no terminal it does not control.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
		start := time.Now()
		if err := cmd.Start(); err != nil {
			cancel()
			t.Fatal(err)
		}
		// Only the child holds the terminal end now, so the read below ends
		// once it exits.
		pty.Close()
		written := make(chan []byte, 1)
		go func() {
			var b bytes.Buffer
			io.Copy(&b, master)
			written <- b.Bytes()
		}()
		cmd.Wait()
		took := time.Since(start)
		cancel()
		out := <-written
		for _, query := range []string{"\x1b]", "\x1b[6n"} {
			if bytes.Contains(out, []byte(query)) {
				t.Errorf("looprail %q wrote the terminal query %q: %q", args, query, out)
			}
		}
		if took > time.Second {
			t.Errorf("looprail %q took %v on a terminal that never answers", args, took)
		}
	}
}

// openPTY opens a pseudo-terminal and returns its controlling end and its
// terminal end, for a process the test starts. It skips the test when the
// system has no pseudo-terminals.
func openPTY(t *testing.T) (master, pty *os.File) {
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
