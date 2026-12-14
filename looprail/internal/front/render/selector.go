package render

import (
	"bytes"
	"html/template"
	"strconv"
)

// runViews is the label of the selector on a run's two pages, the same on
// both.
const runViews = "Views of the run"

// Selector is the one selector of a page's views, in the title row of the
// run's two pages and in the header of a page looprail render wrote: Gen,
// for a run with an operator, Simple, when there is a Simple page, then
// Expert, which shows the Line, Setup and,
// for a looprail that keeps state, State with the count of its changes.
// Each entry is a link to its view, which page.js and live-header.js mark
// current with aria-current.
type Selector struct {
	// Gen is the address of the Gen view, empty for a run with no operator
	// and on a page with no run.
	Gen string
	// Simple is the address of the Simple page, empty on a page that has
	// none.
	Simple string
	// Expert is the address of the Expert page the other entries lead to,
	// empty when they are views of the page itself, as on a page looprail
	// render wrote, whose selector shows only once its script runs.
	Expert string
	// View is the id of the view the entries name, as #<view>~setup.
	View string
	// Label is what the selector's nav is named.
	Label string
	// State says the run, or the looprail, keeps state, and Changes counts
	// the changes the run made to it.
	State   bool
	Changes int
	// Here is the entry the template marks current, gen, simple or none.
	Here string
}

// ChangesText is the count of changes in words.
func (s Selector) ChangesText() string {
	if s.Changes == 1 {
		return "1 change"
	}
	return strconv.Itoa(s.Changes) + " changes"
}

var selectorTemplate = template.Must(template.New("selector.html.tmpl").Parse(pageAssets.Selector))

// ViewSelector draws s, as the Simple page draws its views part.
func ViewSelector(s Selector) (template.HTML, error) {
	var b bytes.Buffer
	if err := selectorTemplate.ExecuteTemplate(&b, "selector", s); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil
}

// LiveSelector is the selector of the live page: with the Simple page when
// run --web serves it beside one, and with no State, which the Simple
// page's changes add once the run's design says it keeps state.
func (d *doc) LiveSelector() Selector {
	s := Selector{Simple: d.SimpleURL, View: overviewID, Label: runViews}
	if d.SimpleURL != "" {
		s.Expert = "expert"
	}
	return s
}

// Selector is the selector of the view v, on a page looprail render wrote.
func (v *view) Selector() Selector {
	return Selector{View: v.ID, Label: "Views of " + v.Root.Name, State: v.State != nil}
}
