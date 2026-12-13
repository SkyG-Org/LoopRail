package render

import (
	"strings"
	"testing"
)

// The selector of the views draws Simple only where there is a Simple
// page, Expert for the Line and Setup always, and State with its count
// only for a run or a looprail that keeps state; its entries lead to the
// Expert page's views, or to the page's own where it has no Expert page to
// lead to, and none is named Line.
func TestTheSelectorDrawsItsEntries(t *testing.T) {
	for _, c := range []struct {
		name      string
		s         Selector
		want, not []string
	}{
		{
			name: "the Simple page's, with state",
			s:    Selector{Simple: "simple", Expert: "expert", View: "overview", Label: runViews, State: true, Changes: 123, Here: "simple"},
			want: []string{
				`<nav class="pageswitch" data-el="view-selector" aria-label="Views of the run" data-view="overview">`,
				`<a href="simple" data-to="simple" aria-current="page" title="The Simple page of this run">Simple</a>`,
				`<a href="expert#overview~line" data-to="expert" title="The Expert page of this run, at the Line of its steps">Expert</a>`,
				`<a href="expert#overview~setup" data-to="setup"`,
				`<a href="expert#overview~state" data-to="state" aria-label="State, 123 changes"`,
				`>State<span class="stcount">123</span></a></nav>`,
			},
			not: []string{"js-only"},
		},
		{
			name: "one change",
			s:    Selector{Simple: "simple", Expert: "expert", View: "overview", Label: runViews, State: true, Changes: 1},
			want: []string{`aria-label="State, 1 change"`},
			not:  []string{"aria-current"},
		},
		{
			name: "no state",
			s:    Selector{Simple: "simple", Expert: "expert", View: "overview", Label: runViews},
			want: []string{`data-to="simple"`, `data-to="expert"`, `data-to="setup"`},
			not:  []string{`data-to="state"`, "stcount"},
		},
		{
			name: "no Simple page",
			s:    Selector{View: "ship", Label: "Views of ship", State: true},
			want: []string{
				`<nav class="pageswitch js-only" data-el="view-selector" aria-label="Views of ship" data-view="ship">`,
				`<a href="#ship~line" data-to="expert" title="The Line of the looprail's steps">Expert</a>`,
				`<a href="#ship~setup" data-to="setup"`, `<a href="#ship~state" data-to="state" aria-label="State, 0 changes"`,
			},
			not: []string{`data-to="simple"`, "aria-current"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, err := ViewSelector(c.s)
			if err != nil {
				t.Fatal(err)
			}
			got := string(h)
			for _, want := range c.want {
				if !strings.Contains(got, want) {
					t.Errorf("no %s in %s", want, got)
				}
			}
			for _, not := range append(c.not, ">Line<") {
				if strings.Contains(got, not) {
					t.Errorf("%s in %s", not, got)
				}
			}
		})
	}
}
