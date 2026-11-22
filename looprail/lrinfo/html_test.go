package lrinfo

import (
	"strings"
	"testing"
)

func TestContentsHaveFoldingGroupsUnderParts(t *testing.T) {
	page := Page(Doc{
		Nav: []Nav{
			{Part: "User guide"},
			{Label: "Overview", Sub: []Nav{{ID: "a", Label: "A"}}},
			{Part: "Specification"},
			{Label: "Load rules", Closed: true, Sub: []Nav{{ID: "b", Label: "B"}}},
		},
		Blocks: []Block{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}},
	})
	for _, want := range []string{
		`<p class="part">User guide</p>`,
		`<details class="group" data-group="overview" open>` + "\n<summary>Overview</summary>",
		`<p class="part">Specification</p>`,
		`<details class="group" data-group="load-rules">` + "\n<summary>Load rules</summary>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
}

func TestEachSectionLinksToItsNeighbours(t *testing.T) {
	page := Page(Doc{Blocks: []Block{{ID: "a", Title: "A"}, {ID: "b", Title: "B"}, {ID: "c", Title: "C"}}})
	sections := strings.Split(page, "<section ")[1:]
	if len(sections) != 3 {
		t.Fatalf("%d sections", len(sections))
	}
	if strings.Contains(sections[0], `class="prev"`) || !strings.Contains(sections[0], `<a class="next" href="#b">`) {
		t.Errorf("the first section's pager: %s", sections[0])
	}
	if !strings.Contains(sections[1], `<a class="prev" href="#a">`) || !strings.Contains(sections[1], `<a class="next" href="#c">`) {
		t.Errorf("the middle section's pager: %s", sections[1])
	}
	if !strings.Contains(sections[2], `<a class="prev" href="#b">`) || strings.Contains(sections[2], `class="next"`) {
		t.Errorf("the last section's pager: %s", sections[2])
	}
	if page := Page(Doc{Blocks: []Block{{ID: "a", Title: "A"}}}); strings.Contains(page, `class="pager"`) {
		t.Error("a page of one section has a pager")
	}
}

func TestTheBarLinksToSections(t *testing.T) {
	page := Page(Doc{Bar: []Link{{Label: "Glossary", Href: "#glossary"}}})
	if !strings.Contains(page, `<a class="other" href="#glossary">Glossary</a>`) {
		t.Error("the bar has no Glossary link")
	}
}
