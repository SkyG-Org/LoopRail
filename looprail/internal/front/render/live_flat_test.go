package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The flat view of the trail lists the rows of a faked run of rows.toml as
// one table, oldest first: seven columns from 640 px of panel and four
// below, the selected row opened to the rest, the step events hidden until
// asked for; it keeps the trail's scope, follow-live, selection and bounds,
// opens a row's node on the Line, draws two-line rows on a phone and keeps
// the reader's view over a reload, as testdata/live-flat.js checks.
func TestLiveFlat(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-flat-")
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
	file := liveFile(t, "rows.toml", "live-flat.js")
	dir := filepath.Dir(file)
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			// The reload is a second browser on the same profile, as in
			// TestLivePanel.
			profile := filepath.Join(dir, "profile-"+size)
			browse(t, browser, profile, size, "file://"+file)
			browse(t, browser, profile, size, "file://"+file+"?phase=reload")
		})
	}
}
