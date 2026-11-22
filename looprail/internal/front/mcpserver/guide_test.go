package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

var fence = regexp.MustCompile("(?s)```(toml|json)\n(.*?)```")

func TestGuideExamplesLoad(t *testing.T) {
	blocks := fence.FindAllStringSubmatch(Guide(), -1)
	if len(blocks) < 5 {
		t.Fatalf("the guide has %d examples", len(blocks))
	}
	for _, b := range blocks {
		lang, body := b[1], b[2]
		if lang == "json" {
			var v map[string]any
			if err := json.Unmarshal([]byte(body), &v); err != nil {
				t.Errorf("a JSON example does not parse: %v\n%s", err, body)
			}
			continue
		}
		path := filepath.Join(t.TempDir(), "example.toml")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if v := catalog.Validate(path, "."); !v.Valid {
			t.Errorf("the guide's looprail does not load:\n%s", v.Text())
		}
	}
}
