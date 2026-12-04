package render

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Each vendored script the binary embeds is the release its README
// records: the same sha256, so a copy that drifted or was edited fails.
func TestVendoredScriptsMatchTheirRecordedSum(t *testing.T) {
	readme, err := os.ReadFile("assets/vendor/README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range vendorScripts {
		row := regexp.MustCompile("(?m)^\\| `" + regexp.QuoteMeta(name) + "` \\|.*`([0-9a-f]{64})` \\|$").FindSubmatch(readme)
		if row == nil {
			t.Errorf("assets/vendor/README.md records no sha256 for %s", name)
			continue
		}
		b, err := assetFiles.ReadFile("assets/vendor/" + name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != string(row[1]) {
			t.Errorf("%s has sha256 %s, and the README records %s", name, got, row[1])
		}
		if !strings.Contains(pageAssets.JS, string(b)) {
			t.Errorf("the page does not carry %s", name)
		}
	}
}
