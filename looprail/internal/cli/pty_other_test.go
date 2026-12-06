//go:build !linux

package cli

import (
	"os"
	"testing"
)

// openPTY skips the test: it opens pseudo-terminals on Linux only.
func openPTY(t *testing.T) *os.File {
	t.Helper()
	t.Skip("the test opens a pseudo-terminal on Linux only")
	return nil
}
