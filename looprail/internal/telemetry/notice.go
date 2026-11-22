package telemetry

import (
	"io"
	"os"
	"testing"
)

// NoticeText is the first-run notice. install prints it every time.
func NoticeText() string {
	return "looprail collects anonymous usage data: which commands and features run, never your files, prompts or output.\n" +
		"Turn it off with `looprail telemetry off`, or LOOPRAIL_TELEMETRY=off.\n" +
		"What is sent: " + DocsURL + "\n"
}

// notice marks the notice as shown before it prints it, so a home it cannot
// write to never prints it on every run.
func (c *client) notice(w io.Writer) {
	defer func() { _ = recover() }()
	st := c.state()
	c.mu.Lock()
	terminal := c.terminal
	c.mu.Unlock()
	if !st.On || !terminal(w) {
		return
	}
	cfg, err := readConfig(st.dir)
	if err != nil || cfg.NoticeShown {
		return
	}
	if updateConfig(st.dir, func(cfg *config) { cfg.NoticeShown = true }) != nil {
		return
	}
	_, _ = io.WriteString(w, NoticeText())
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

// WaitForTest waits for the background sends started so far. Only tests
// call it: the process itself never waits for the sender.
func WaitForTest() {
	if testing.Testing() {
		std.wait()
	}
}

// ResetForTest waits for the background sends, then forgets the version,
// that Start ran and any SetTerminalForTest, so the next test starts clean.
// Outside a test binary it does nothing.
func ResetForTest() {
	if testing.Testing() {
		std.reset()
		std.setTerminal(isTerminal)
	}
}

// SetTerminalForTest makes Notice take a writer for a terminal when f says
// so, until ResetForTest. Outside a test binary it does nothing.
func SetTerminalForTest(f func(io.Writer) bool) {
	if testing.Testing() {
		std.setTerminal(f)
	}
}

func (c *client) setTerminal(f func(io.Writer) bool) {
	c.mu.Lock()
	c.terminal = f
	c.mu.Unlock()
}
