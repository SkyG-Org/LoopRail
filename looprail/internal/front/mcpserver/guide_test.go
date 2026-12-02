package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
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

// TestGuideLeavesValuesToTheTools checks that the guide and the skill name
// the arguments and leave their values to each tool's argument table: no
// sentence names wait_seconds beside a number, and the prose lists no run
// state and no answer action.
func TestGuideLeavesValuesToTheTools(t *testing.T) {
	named := regexp.MustCompile("`(awaiting_inputs|needs_input|running|passed|failed|cancelled|interrupted|retry|skip|feedback|ask|decline)`")
	digit := regexp.MustCompile(`\d`)
	for name, text := range map[string]string{"the guide": Guide(), "the skill": install.Skill} {
		prose := fence.ReplaceAllString(text, "")
		for _, s := range regexp.MustCompile(`[.!?]\s`).Split(prose, -1) {
			if strings.Contains(s, "wait_seconds") && digit.MatchString(s) {
				t.Errorf("%s gives wait_seconds a number: %q", name, s)
			}
		}
		if m := named.FindAllString(prose, -1); len(m) > 0 {
			t.Errorf("%s names run states or answer actions: %v", name, m)
		}
	}
}
