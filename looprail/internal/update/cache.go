package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/fsx"
)

// cacheEntry is latest.json: when the check last asked, whether it got an
// answer, and the latest release it knows. Asking marks a check that began
// at Checked and has not ended, whose process may have exited first.
type cacheEntry struct {
	Checked time.Time `json:"checked"`
	OK      bool      `json:"ok"`
	Asking  bool      `json:"asking,omitempty"`
	Latest  string    `json:"latest,omitempty"`
}

// fresh says the entry is young enough that the check does not ask again:
// a day after an answer, an hour after a failure, and a minute after a
// check began that never ended.
func (e cacheEntry) fresh(now time.Time) bool {
	if e.Checked.IsZero() {
		return false
	}
	age := now.Sub(e.Checked)
	switch {
	case age < 0:
		return false
	case e.Asking:
		return age < askingFor
	case e.OK:
		return age < okFor
	}
	return age < failedFor
}

// dir is the folder that holds the cache.
func (c *client) dir() (string, error) {
	home, err := c.home()
	if err != nil {
		return "", err
	}
	if home == "" {
		return "", errNoHome
	}
	if fi, err := os.Stat(home); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("home %s is not a folder", home)
	}
	return filepath.Join(home, ".looprail", "update"), nil
}

var errNoHome = errors.New("no home folder")

func cachePath(dir string) string { return filepath.Join(dir, "latest.json") }

func shownPath(dir string) string { return filepath.Join(dir, "notice") }

// readCache reads latest.json. A missing or corrupt file, or one whose
// latest is no release, is the empty entry.
func readCache(dir string) cacheEntry {
	data, err := os.ReadFile(cachePath(dir))
	if err != nil {
		return cacheEntry{}
	}
	var e cacheEntry
	if json.Unmarshal(data, &e) != nil {
		return cacheEntry{}
	}
	if _, ok := parseDate(e.Latest); !ok {
		e.Latest = ""
	}
	return e
}

func writeCache(dir string, e cacheEntry) error {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return fsx.Replace(cachePath(dir), append(data, '\n'), fsx.Options{DirMode: 0o700})
}

// readShown is when the stderr notice was last shown.
func readShown(dir string) (time.Time, bool) {
	data, err := os.ReadFile(shownPath(dir))
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	return t, err == nil
}

func writeShown(dir string, now time.Time) error {
	return fsx.Replace(shownPath(dir), []byte(now.UTC().Format(time.RFC3339)+"\n"), fsx.Options{DirMode: 0o700})
}
