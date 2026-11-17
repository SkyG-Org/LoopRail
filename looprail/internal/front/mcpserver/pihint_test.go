package mcpserver

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/install/pi"
)

// The pi extension swaps startHint for its own, finding it by its start.
func TestPiExtensionFindsTheStartHint(t *testing.T) {
	src, err := fs.ReadFile(pi.Files, "index.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const SERVER_POLL_HINT = "([^"]+)";`).FindSubmatch(src)
	if m == nil {
		t.Fatal("index.ts has no SERVER_POLL_HINT")
	}
	if !strings.HasPrefix(startHint, string(m[1])) {
		t.Errorf("startHint %q does not start with the extension's %q", startHint, m[1])
	}
}
