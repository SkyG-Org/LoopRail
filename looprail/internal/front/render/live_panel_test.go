package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The trail's frame on the live page stays hidden until something is
// mounted in it, then sits right of the Line on a desktop, resized by its
// grip and its keys, and at the bottom on a phone, as a sheet whose handle
// snaps it to peek, half or full; both collapse, leave a step's details and
// keep their width and collapse over a reload, as testdata/live-panel.js
// checks.
func TestLivePanel(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-panel-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	t.Setenv("TMPDIR", tmp)
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	file := liveFile(t, "ship.toml", "live-panel.js")
	dir := filepath.Dir(file)
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			// The reload is a second browser on the same profile, as in
			// TestPageInTheBrowser.
			profile := filepath.Join(dir, "profile-"+size)
			browse(t, browser, profile, size, "file://"+file)
			browse(t, browser, profile, size, "file://"+file+"?phase=reload")
		})
	}
}
