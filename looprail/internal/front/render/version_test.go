package render

import (
	"strings"
	"testing"
)

func TestVersionBadge(t *testing.T) {
	for _, live := range []bool{false, true} {
		page, err := execute(&doc{Live: live})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page), "looprail "+Version+"</div>") {
			t.Fatal("missing executable version")
		}
	}
}

func TestOnlyTheLivePageLinksAnUpdate(t *testing.T) {
	const url = "https://github.com/SkyG-Org/LoopRail/releases/tag/looprail-2026.12.3"
	page, err := Live(url)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `looprail `+Version+` · <a class="build-update" href="`+url+`" target="_blank" rel="noopener">update available</a></div>`) {
		t.Error("the live page has no update link")
	}
	page, err = Live("")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), "update available") {
		t.Error("the live page links an update it was not given")
	}
}
