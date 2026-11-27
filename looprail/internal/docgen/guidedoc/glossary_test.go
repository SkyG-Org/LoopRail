package guidedoc

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

var (
	glossaryAnchorRE = regexp.MustCompile(`<a id="([^"]+)"></a>`)
	glossaryLinkRE   = regexp.MustCompile(`glossary\.md#([A-Za-z0-9_-]+)`)
)

// Every term of the glossary is linked from a guide page, README.md or a
// page of docs/ other than the glossary, and every link of those pages into
// the glossary names a term it has.
func TestEveryGlossaryTermIsLinked(t *testing.T) {
	t.Chdir("../../..")
	b, err := os.ReadFile("../docs/glossary.md")
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]bool{}
	for _, m := range glossaryAnchorRE.FindAllStringSubmatch(string(b), -1) {
		anchors[m[1]] = true
	}
	if len(anchors) == 0 {
		t.Fatal("docs/glossary.md holds no anchor")
	}
	pages, err := filepath.Glob("../docs/*.md")
	if err != nil {
		t.Fatal(err)
	}
	pages = slices.DeleteFunc(pages, func(p string) bool { return filepath.Base(p) == "glossary.md" })
	pages = append(pages, "../README.md")
	linked := map[string]bool{}
	for _, page := range pages {
		b, err := os.ReadFile(page)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range glossaryLinkRE.FindAllStringSubmatch(string(b), -1) {
			linked[m[1]] = true
			if !anchors[m[1]] {
				t.Errorf("%s links glossary.md#%s, which the glossary does not have", page, m[1])
			}
		}
	}
	for id := range anchors {
		if !linked[id] {
			t.Errorf("no guide page links the glossary's term %s as glossary.md#%s", id, id)
		}
	}
}
