// Package browser opens a page in the person's browser: $BROWSER, or the
// desktop's opener when it is unset, for render, run --web and the
// notifier's click.
package browser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// argv is the command that opens a page, without the page.
func argv() ([]string, error) {
	if b := strings.Fields(os.Getenv("BROWSER")); len(b) > 0 {
		return b, nil
	}
	switch runtime.GOOS {
	case "darwin":
		return []string{"open"}, nil
	case "windows":
		return nil, errors.New("no opener on this system; set $BROWSER")
	}
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil, errors.New("no display: DISPLAY and WAYLAND_DISPLAY are unset")
	}
	return []string{"xdg-open"}, nil
}

// Open opens path, a file or an address, and waits for the opener to
// return.
func Open(path string) error {
	cmd, err := command(path)
	if err != nil {
		return err
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	return nil
}

// Start opens path without waiting: $BROWSER may not return until the
// browser quits. The opener is reaped once it returns.
func Start(path string) error {
	cmd, err := command(path)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s: %w", cmd.Args[0], err)
	}
	go cmd.Wait()
	return nil
}

func command(path string) (*exec.Cmd, error) {
	a, err := argv()
	if err != nil {
		return nil, err
	}
	return exec.Command(a[0], append(a[1:], path)...), nil
}
