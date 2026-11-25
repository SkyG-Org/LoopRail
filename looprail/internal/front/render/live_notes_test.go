package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The Line view of the live page shows each drawn node's newest log
// records in a note beside it, rolled up for a parent and a fold and summed
// up once the node settled; a node pulses once per record; the notes sit in
// the margin of a wide Line pane and under their nodes on a narrow one, open
// their node when clicked, and turn off and on with a toggle kept over a
// reload, as testdata/live-notes.js checks.
func TestLiveNotes(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "lr-notes-")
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
	file := liveFile(t, "rows.toml", "live-notes.js")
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
