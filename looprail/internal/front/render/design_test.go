package render

import (
	"maps"
	"slices"
	"testing"
)

// The live scripts load live.js, then live-answer.js, which the scripts
// that answer a request read as they load, then the rest by name: a new
// script whose name sorts before live-answer.js still loads after it.
func TestTheLiveScriptsLoadInTheirOrder(t *testing.T) {
	names := []string{"page.js", "live-zone.js", "live-answer.js", "live-alert.js", "live.js", "kit.js"}
	got := liveNames(names, liveHead...)
	want := []string{"live.js", "live-answer.js", "live-alert.js", "live-zone.js"}
	if !slices.Equal(got, want) {
		t.Errorf("liveNames = %v, want %v", got, want)
	}
	if got := liveNames([]string{"live-modal.css", "live.css", "live-ask.css"}, "live.css"); !slices.Equal(got, []string{"live.css", "live-ask.css", "live-modal.css"}) {
		t.Errorf("the live styles = %v", got)
	}
}

// The Simple page carries its live scripts in the live page's order.
func TestTheSimplePageCarriesItsLiveScriptsInTheLiveOrder(t *testing.T) {
	order := liveNames(slices.Collect(maps.Keys(scriptPaths())), liveHead...)
	at := 0
	for _, name := range simpleScripts {
		i := slices.Index(order[at:], name)
		if i < 0 {
			t.Fatalf("simpleScripts has %s out of the live order %v", name, order)
		}
		at += i + 1
	}
}
