// Package gen is the progress report of a run's Gen view, as
// site/mds/progress-reports.md and site/mds/simple-page.md describe it: the
// JSON a run's operator posts with report.post, a headline (title), one
// sentence of why, the lens and focus the page opens on, labels for steps
// (names) and at most five stickers (marks), with the seven components of
// older reports and their limits, and the one validation of it, against the
// run as front/model and front/progress read it, which the operator's tool
// and the web page share. It resolves a report's references to the steps,
// items, rounds and requests of the run, builds the outline of the run that
// run.outline answers with, and the components the page draws by rule
// where a report leaves a part of the run out.
//
// The report holds words, grouping and where to look only: every status,
// count and clock is the run's, read when the report is drawn. Nothing here
// holds a word of any one looprail: every name comes from the run's design
// and events.
//
// It imports front/model, front/progress, protocol/events and spec, and
// nothing under internal/run/, so the operator's tools and the web page
// both use it.
package gen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// Version is the version of the report's format.
const Version = 1

// The limits of a report. A text over its limit is refused, or cut on the
// last try, as Options.Refuse says.
const (
	MaxBytes      = 16 << 10
	MaxComponents = 3
	MaxPhases     = 8
	MaxDepth      = 3
	MaxTitle      = 70
	MaxWhy        = 200
	MaxMarkWhy    = 60
	MaxNameLabel  = 28
	MaxNames      = 6
	MaxMarks      = 5
	MaxText       = 200
	MaxNote       = 100
	MaxCallout    = 160
	MaxLabel      = 80
	MaxFactTiles  = 4
)

// Inventory is how many steps of one looprail, three in four of its steps
// at least, a body names before report.post warns that it lists the run
// rather than reports on it; WhySteps is how many step names of one
// looprail a why holds before it warns of a sequence.
const (
	Inventory = 3
	WhySteps  = 3
)

// The components a report is made of.
const (
	ElText    = "text"
	ElSection = "section"
	ElSteps   = "steps"
	ElItems   = "items"
	ElRounds  = "rounds"
	ElCallout = "callout"
	ElFacts   = "facts"
)

// Elements are the components, in the order the docs list them.
var Elements = []string{ElText, ElSection, ElSteps, ElItems, ElRounds, ElCallout, ElFacts}

// The lenses of the Gen view: the visual that leads.
const (
	LensFlow      = "flow"
	LensItems     = "items"
	LensTime      = "time"
	LensAttention = "attention"
)

// Lenses are the lenses, in the order the page's tabs show them.
var Lenses = []string{LensFlow, LensItems, LensTime, LensAttention}

// The tags of a mark.
const (
	TagDo    = "do"
	TagRisk  = "risk"
	TagCause = "cause"
	TagWatch = "watch"
	TagSlow  = "slow"
)

// Tags are the tags a mark takes.
var Tags = []string{TagDo, TagRisk, TagCause, TagWatch, TagSlow}

// keys are the top-level keys of a report.
var keys = []string{"v", "title", "why", "lens", "focus", "names", "marks", "body"}

// Icons are the step kinds whose icon a section or a phase may carry.
var Icons = []string{"shell", "agent", "shell-gate", "agent-gate", "decision-model", "human", "api", "mcp", "looprail", "wait"}

// The kinds of a callout.
var Callouts = []string{"needs-you", "blocked", "risk", "info"}

// The ways an items component shows its items, and a facts component its
// rows.
const (
	ShowRows  = "rows"
	ShowBar   = "bar"
	ShowTiles = "tiles"
)

// fields are the fields each component takes, beside el.
var fields = map[string][]string{
	ElText:    {"md"},
	ElSection: {"label", "icon", "ref", "refs", "note", "fold", "body"},
	ElSteps:   {"of", "phases"},
	ElItems:   {"ref", "label", "phases", "show"},
	ElRounds:  {"ref", "label"},
	ElCallout: {"kind", "md", "ref"},
	ElFacts:   {"rows", "show"},
}

// Report is a progress report: what the operator wrote, and when. Posted
// and Notes are the tool's: when it took the report, and how many of the
// operator's notes there were as it did. Drawn is when the lens and focus
// it holds were first posted, which bounds how soon a later report may
// change them (report.post's redraw rule).
type Report struct {
	V      int         `json:"v"`
	Title  string      `json:"title"`
	Why    string      `json:"why,omitempty"`
	Lens   string      `json:"lens,omitempty"`
	Focus  string      `json:"focus,omitempty"`
	Names  []Name      `json:"names,omitempty"`
	Marks  []Mark      `json:"marks,omitempty"`
	Body   []Component `json:"body,omitempty"`
	Posted time.Time   `json:"posted,omitzero"`
	Notes  int         `json:"notes,omitempty"`
	Drawn  time.Time   `json:"drawn,omitzero"`
}

// Name is a label the operator gives a step or an item, which the page
// draws beside its own name on every visual that draws it.
type Name struct {
	Ref   string `json:"ref"`
	Label string `json:"label"`
}

// Mark is a sticker the operator pins on a part of the run: a step, an
// item, a round or a request. Tag says what kind, and Why says it in a few
// words.
type Mark struct {
	Ref string `json:"ref"`
	Tag string `json:"tag"`
	Why string `json:"why,omitempty"`
}

// Redraws says r changes the lens or the focus of last.
func (r Report) Redraws(last Report) bool {
	return r.Lens != last.Lens || r.Focus != last.Focus
}

// Same says r says what last says: the same words, lens, focus, names,
// marks and body, whenever each was posted.
func (r Report) Same(last Report) bool {
	strip := func(x Report) string {
		x.Posted, x.Notes, x.Drawn = time.Time{}, 0, time.Time{}
		b, _ := json.Marshal(x)
		return string(b)
	}
	return strip(r) == strip(last)
}

// Component is one component of a report. El says which, and only the
// fields fields names for it are set. Missing is the validation's: the
// component names a part that is not in the run, and is drawn as plain
// text marked so.
type Component struct {
	El      string      `json:"el"`
	MD      string      `json:"md,omitempty"`
	Label   string      `json:"label,omitempty"`
	Icon    string      `json:"icon,omitempty"`
	Ref     string      `json:"ref,omitempty"`
	Refs    []string    `json:"refs,omitempty"`
	Note    string      `json:"note,omitempty"`
	Fold    bool        `json:"fold,omitempty"`
	Body    []Component `json:"body,omitempty"`
	Of      string      `json:"of,omitempty"`
	Phases  []Phase     `json:"phases,omitempty"`
	Show    string      `json:"show,omitempty"`
	Kind    string      `json:"kind,omitempty"`
	Rows    []Fact      `json:"rows,omitempty"`
	Missing bool        `json:"missing,omitempty"`
	// Only, on a steps component the page draws by rule, are the steps of
	// its looprail it draws, by their own names; all when empty.
	Only []string `json:"-"`
}

// Phase is a group of steps of one looprail, named by the report.
type Phase struct {
	Label string   `json:"label"`
	Refs  []string `json:"refs"`
	Icon  string   `json:"icon,omitempty"`
}

// Fact is one row of a facts component: a label and the value it names.
type Fact struct {
	Label string `json:"label"`
	Ref   string `json:"ref"`
}

// Result is a report as validated: what is kept, and what was dropped or
// is warned of, one line each, for the operator to fix. Refusals are the
// texts over a limit, and a title that opens with the looprail's name or
// the run's title, while Options.Refuse is set: report.post then saves
// nothing.
type Result struct {
	Report   Report
	Drops    []string
	Warnings []string
	Refusals []string
}

// Options are how Check treats a report beyond the rules of its format.
type Options struct {
	// Refuse refuses a text over its limit, and a title that opens with the
	// looprail's name or the run's title, as report.post does on a turn's
	// first and second try. Unset, the text is cut at the last sentence end
	// inside its limit, and the title loses the name.
	Refuse bool
	// Last is the report the operator posted last, nil for none: a report
	// that says the same is warned of.
	Last *Report
}

// NotInRun is how the page marks a component whose reference is not in the
// run.
const NotInRun = "not in this run"

// Parse reads a report that report.post validated, as an operator event
// carries it.
func Parse(raw []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(raw, &r); err != nil {
		return Report{}, fmt.Errorf("the report: %w", err)
	}
	if r.V != Version {
		return Report{}, fmt.Errorf("the report is of version %d, not %d", r.V, Version)
	}
	return r, nil
}

// Check validates the report raw against the run: it keeps what is valid,
// drops the rest, refuses or cuts what is over a limit, and warns of what
// goes out of date and of a report that narrates or lists the run, as
// Result says. It fails only on what leaves no report: no JSON object, more
// than MaxBytes, or another version.
func Check(raw []byte, run *model.Run, opts Options) (Result, error) {
	if len(raw) > MaxBytes {
		return Result{}, fmt.Errorf("the report is %d bytes, over the limit of %d: write less", len(raw), MaxBytes)
	}
	var top map[string]json.RawMessage
	if err := strictJSON(raw, &top); err != nil || top == nil {
		return Result{}, errors.New(`the report is a JSON object: {"v": 1, "title": "...", "why": "..."}`)
	}
	c := &checker{shape: shapeOf(run), refuse: opts.Refuse}
	var v int
	if err := json.Unmarshal(top["v"], &v); err != nil || v != Version {
		return Result{}, fmt.Errorf("v is %d, the version of the format", Version)
	}
	for _, k := range slices.Sorted(maps.Keys(top)) {
		if !slices.Contains(keys, k) {
			c.drop("the field %q of the report: a report has %s", k, strings.Join(keys, ", "))
		}
	}
	r := Report{V: Version}
	c.keys(&r, top, run)
	var body []json.RawMessage
	if b, ok := top["body"]; ok && string(b) != "null" && json.Unmarshal(b, &body) != nil {
		c.drop("body: it is a list of components")
	}
	r.Body = c.components(body, "body", 1)
	c.inventory(r.Body)
	c.lint(r, run, opts.Last)
	return Result{Report: r, Drops: c.drops, Warnings: c.warnings, Refusals: c.refusals}, nil
}

// inventory warns of a body that lists the run rather than reports on it:
// one that names nearly every step of a looprail, which the page draws
// itself.
func (c *checker) inventory(body []Component) {
	named := map[string]bool{}
	c.named(body, named)
	for _, key := range slices.Sorted(maps.Keys(c.shape.kids)) {
		kids := c.shape.kids[key]
		n := 0
		for _, k := range kids {
			if named[join(key, k)] {
				n++
			}
		}
		if n >= Inventory && n*4 >= len(kids)*3 {
			of := "the run"
			if key != "" {
				of = "the looprail of " + key
			}
			c.warn("the report names %d of the %d steps of %s: the page draws every step itself, live, so name only the one that needs attention now", n, len(kids), of)
		}
	}
}

// named marks in named the design key of each step body refers to, and of
// each step above it.
func (c *checker) named(body []Component, named map[string]bool) {
	mark := func(ref string) {
		r, ok := parseStep(ref)
		if !ok {
			return
		}
		key := ""
		for _, sg := range r.segs {
			key = join(key, sg.name)
			named[key] = true
		}
	}
	phases := func(key string, list []Phase) {
		for _, p := range list {
			for _, r := range p.Refs {
				named[join(key, r)] = true
			}
		}
	}
	for _, comp := range body {
		if comp.Missing {
			continue
		}
		switch comp.El {
		case ElSection:
			mark(comp.Ref)
			for _, r := range comp.Refs {
				mark(r)
			}
			c.named(comp.Body, named)
		case ElSteps:
			key, _ := c.shape.frameOf(comp.Of)
			mark(comp.Of)
			phases(key, comp.Phases)
		case ElItems:
			mark(comp.Ref)
			d, _ := c.shape.design(comp.Ref)
			phases(d.Step, comp.Phases)
		case ElRounds, ElCallout:
			mark(comp.Ref)
		case ElFacts:
			for _, row := range comp.Rows {
				mark(row.Ref)
			}
		}
	}
}

// join is the design key of the step name of the looprail whose design key
// is key.
func join(key, name string) string {
	if key == "" {
		return name
	}
	return key + "/" + name
}

// strictJSON decodes b into v, refusing more after the value.
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.More() {
		return errors.New("more after the value")
	}
	return nil
}

type checker struct {
	shape    *shape
	count    int
	refuse   bool
	drops    []string
	warnings []string
	refusals []string
}

func (c *checker) drop(format string, a ...any) {
	c.drops = append(c.drops, fmt.Sprintf(format, a...))
}

func (c *checker) warn(format string, a ...any) {
	c.warnings = append(c.warnings, fmt.Sprintf(format, a...))
}

// refused notes a rule that refuses the report while the checker refuses.
func (c *checker) refused(format string, a ...any) {
	c.refusals = append(c.refusals, fmt.Sprintf(format, a...))
}

// states are the words that state a count or a status, which go out of
// date as the run moves: the page says them itself.
var states = regexp.MustCompile(`(?i)\b(\d+\s*(/|of)\s*\d+|\d+\s+(steps?|items?|rounds?)|\d+\s*%|passed|failed|failing|running|finished|succeeded|completed?|pending|in progress)\b`)

// stale warns when what, at at, states a count or a status.
func (c *checker) stale(at, s string) {
	if m := states.FindString(s); m != "" {
		c.warn("%s says %q, a count or a status, which goes out of date: the page shows each live, so leave it out", at, m)
	}
}

// text is the string field at, false when it is absent, empty or no
// string. Over most characters it is refused while the checker refuses,
// and else cut at the last sentence end inside the limit.
func (c *checker) text(raw json.RawMessage, at string, most int) (string, bool) {
	if raw == nil {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		c.drop("%s: it is a string", at)
		return "", false
	}
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n > most {
		if c.refuse {
			c.refused("%s: %d characters, %d over its limit of %d", at, n, n-most, most)
			return s, true
		}
		s = Cut(s, most)
		c.warn("%s: %d characters, over its limit of %d, so it was cut to %q", at, n, most, s)
	}
	return s, s != ""
}

// Cut is s cut to at most most characters: at the last sentence end inside
// the limit, else at the last space, with an ellipsis.
func Cut(s string, most int) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	in := string(r[:most])
	end := -1
	for i, ch := range in {
		if !strings.ContainsRune(".!?", ch) {
			continue
		}
		if next := i + utf8.RuneLen(ch); next == len(in) || in[next] == ' ' || in[next] == '\n' {
			end = next
		}
	}
	if end > 0 {
		return strings.TrimSpace(in[:end])
	}
	in = string(r[:most-1])
	if i := strings.LastIndexAny(in, " \n"); i > 0 {
		in = in[:i]
	}
	return strings.TrimRight(strings.TrimSpace(in), ",;:-") + "…"
}

// label is the one-line label at, dropped when it holds a web address.
func (c *checker) label(raw json.RawMessage, at string) (string, bool) {
	s, ok := c.text(raw, at, MaxLabel)
	if !ok {
		return "", false
	}
	if address(s) {
		c.drop("%s: it holds a web address, which a report shows only as a fact's value from the run", at)
		return "", false
	}
	return strings.Join(strings.Fields(s), " "), true
}

var webAddress = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*:\/\/|\bwww\.|\bjavascript:|\bdata:)`)

// address says s holds a web address or a script's.
func address(s string) bool { return webAddress.MatchString(s) }

// components checks the list of components at, depth deep in sections.
func (c *checker) components(list []json.RawMessage, at string, depth int) []Component {
	var out []Component
	for i, raw := range list {
		where := fmt.Sprintf("%s[%d]", at, i)
		if c.count >= MaxComponents {
			c.drop("%s and what follows: a body has at most %d components; why and marks say what a text, a section or a callout said", where, MaxComponents)
			break
		}
		if comp, ok := c.component(raw, where, depth); ok {
			out = append(out, comp)
		}
	}
	return out
}

func (c *checker) component(raw json.RawMessage, at string, depth int) (Component, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		c.drop("%s: a component is an object with el", at)
		return Component{}, false
	}
	var el string
	json.Unmarshal(m["el"], &el)
	allowed, known := fields[el]
	if !known {
		c.drop("%s: el %q is no component; the components are %s", at, el, strings.Join(Elements, ", "))
		return Component{}, false
	}
	if el == ElSection && depth > MaxDepth {
		c.drop("%s: sections nest at most %d deep", at, MaxDepth)
		return Component{}, false
	}
	at += " (" + el + ")"
	for k := range m {
		if k != "el" && !slices.Contains(allowed, k) {
			c.drop("%s: the field %q, which %s does not take; it takes %s", at, k, el, strings.Join(allowed, ", "))
			delete(m, k)
		}
	}
	c.count++
	comp := Component{El: el}
	switch el {
	case ElText:
		md, ok := c.text(m["md"], at+".md", MaxText)
		if !ok {
			if m["md"] == nil {
				c.drop("%s: a text needs md", at)
			}
			c.count--
			return Component{}, false
		}
		comp.MD = md
		c.stale(at+".md", md)
	case ElSection:
		comp.Label, _ = c.label(m["label"], at+".label")
		comp.Icon = c.icon(m["icon"], at+".icon")
		comp.Note, _ = c.text(m["note"], at+".note", MaxNote)
		comp.Note = strings.Join(strings.Fields(comp.Note), " ")
		if address(comp.Note) {
			c.drop("%s.note: it holds a web address, which a report shows only as a fact's value from the run", at)
			comp.Note = ""
		}
		c.stale(at+".note", comp.Note)
		json.Unmarshal(m["fold"], &comp.Fold)
		comp.Ref, comp.Refs = c.refs(m["ref"], m["refs"], at)
		var body []json.RawMessage
		if m["body"] != nil && json.Unmarshal(m["body"], &body) != nil {
			c.drop("%s.body: it is a list of components", at)
		}
		comp.Body = c.components(body, at+".body", depth+1)
		if comp.Label == "" && comp.Ref == "" && len(comp.Refs) == 0 {
			c.drop("%s: a section needs a label or a ref", at)
			c.count--
			return Component{}, false
		}
		comp.Missing = c.missing(at, comp.Ref, comp.Refs, false)
	case ElSteps:
		var of string
		if m["of"] != nil && json.Unmarshal(m["of"], &of) != nil {
			c.drop("%s.of: it is a string", at)
		}
		comp.Of = strings.TrimSpace(of)
		key, ok := c.shape.frameOf(comp.Of)
		if !ok {
			c.warn("%s.of: %s is no step of this run that runs a nested looprail, nor one item of one; the page shows it as plain text, marked %s", at, comp.Of, NotInRun)
			comp.Missing = true
		}
		comp.Phases = c.phases(m["phases"], at, key)
		if len(comp.Phases) == 0 {
			c.warn("%s has no phases: the page draws the steps of a looprail as they are, so a steps component adds nothing without them", at)
		}
	case ElItems:
		comp.Ref = c.ref(m["ref"], at+".ref")
		comp.Label, _ = c.label(m["label"], at+".label")
		json.Unmarshal(m["show"], &comp.Show)
		if comp.Show != "" && comp.Show != ShowRows && comp.Show != ShowBar {
			c.drop("%s.show: %q is neither rows nor bar", at, comp.Show)
			comp.Show = ""
		}
		d, ok := c.shape.design(comp.Ref)
		switch {
		case comp.Ref == "":
			c.drop("%s: items needs the ref of a step with for_each", at)
			c.count--
			return Component{}, false
		case !ok:
			comp.Missing = c.gone(at, comp.Ref, false)
		case d.ForEach == "" || strings.HasSuffix(comp.Ref, "]") || strings.Contains(comp.Ref, "@"):
			c.drop("%s: %s is no step with for_each", at, comp.Ref)
			c.count--
			return Component{}, false
		default:
			comp.Phases = c.phases(m["phases"], at, d.Step)
		}
	case ElRounds:
		comp.Ref = c.ref(m["ref"], at+".ref")
		comp.Label, _ = c.label(m["label"], at+".label")
		d, ok := c.shape.design(comp.Ref)
		switch {
		case comp.Ref == "":
			c.drop("%s: rounds needs the ref of a gate that can send the run back", at)
			c.count--
			return Component{}, false
		case !ok:
			comp.Missing = c.gone(at, comp.Ref, false)
		case d.OnFail == "" || strings.HasSuffix(comp.Ref, "]") || strings.Contains(comp.Ref, "@"):
			c.drop("%s: %s is no gate that can send the run back", at, comp.Ref)
			c.count--
			return Component{}, false
		}
	case ElCallout:
		json.Unmarshal(m["kind"], &comp.Kind)
		if !slices.Contains(Callouts, comp.Kind) {
			c.drop("%s.kind: %q is none of %s; info is used", at, comp.Kind, strings.Join(Callouts, ", "))
			comp.Kind = "info"
		}
		md, ok := c.text(m["md"], at+".md", MaxCallout)
		if !ok {
			if m["md"] == nil {
				c.drop("%s: a callout needs md", at)
			}
			c.count--
			return Component{}, false
		}
		comp.MD = md
		c.stale(at+".md", md)
		comp.Ref = c.ref(m["ref"], at+".ref")
		comp.Missing = c.missing(at, comp.Ref, nil, true)
	case ElFacts:
		var rows []struct {
			Label json.RawMessage `json:"label"`
			Ref   json.RawMessage `json:"ref"`
		}
		if json.Unmarshal(m["rows"], &rows) != nil {
			c.drop("%s.rows: a list of {label, ref}", at)
		}
		for i, row := range rows {
			where := fmt.Sprintf("%s.rows[%d]", at, i)
			label, ok := c.label(row.Label, where+".label")
			ref := c.ref(row.Ref, where+".ref")
			if !ok || ref == "" {
				c.drop("%s: a row needs a label and a ref", where)
				continue
			}
			if !c.shape.has(ref) {
				c.drop("%s: %s is %s", where, ref, NotInRun)
				continue
			}
			comp.Rows = append(comp.Rows, Fact{Label: label, Ref: ref})
		}
		if len(comp.Rows) == 0 {
			c.drop("%s: facts needs a row", at)
			c.count--
			return Component{}, false
		}
		json.Unmarshal(m["show"], &comp.Show)
		switch {
		case comp.Show == "" || comp.Show == ShowRows:
			comp.Show = ""
		case comp.Show != ShowTiles:
			c.drop("%s.show: %q is neither rows nor tiles", at, comp.Show)
			comp.Show = ""
		case len(comp.Rows) > MaxFactTiles:
			c.drop("%s.rows beyond the first %d: facts shown as tiles have at most %d rows", at, MaxFactTiles, MaxFactTiles)
			comp.Rows = comp.Rows[:MaxFactTiles]
		}
	}
	return comp, true
}

// icon is the icon at, empty when it is none of Icons.
func (c *checker) icon(raw json.RawMessage, at string) string {
	if raw == nil {
		return ""
	}
	var s string
	json.Unmarshal(raw, &s)
	if !slices.Contains(Icons, s) {
		c.drop("%s: %q is none of the icons, %s", at, s, strings.Join(Icons, ", "))
		return ""
	}
	return s
}

// ref is the one reference at.
func (c *checker) ref(raw json.RawMessage, at string) string {
	if raw == nil {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		c.drop("%s: it is a string", at)
		return ""
	}
	return strings.TrimSpace(s)
}

// refs are a section's ref and refs: one of them, refs only of steps.
func (c *checker) refs(one, many json.RawMessage, at string) (string, []string) {
	ref := c.ref(one, at+".ref")
	var list []string
	if many != nil && json.Unmarshal(many, &list) != nil {
		c.drop("%s.refs: a list of steps", at)
	}
	var kept []string
	for _, r := range list {
		if r = strings.TrimSpace(r); r != "" && !slices.Contains(kept, r) {
			kept = append(kept, r)
		}
	}
	if ref != "" && len(kept) > 0 {
		c.drop("%s.refs: a section has ref or refs, and ref is kept", at)
		kept = nil
	}
	return ref, kept
}

// missing says a component's references name nothing of the run, and tells
// the agent why. Each names a step, an item or a round; a callout's may
// also name a request. A reference of another kind, such as an input, is
// dropped, and one to nothing in the run warned of: either way the page
// draws the component as plain text marked NotInRun.
func (c *checker) missing(at, ref string, refs []string, request bool) bool {
	out := false
	for _, r := range append([]string{ref}, refs...) {
		switch {
		case r == "":
		case request && strings.HasPrefix(r, RefRequest):
			out = c.gone(at, r, c.shape.has(r)) || out
		case strings.Contains(r, ":"):
			what := "step, item or round"
			if request {
				what = "step, item, round or request"
			}
			c.drop("%s: %s names no %s, which is all it points at; the page shows it as %s", at, r, what, NotInRun)
			out = true
		default:
			_, ok := c.shape.design(r)
			out = c.gone(at, r, ok) || out
		}
	}
	return out
}

// gone warns that ref, at at, is not in the run unless it is there, and
// says it is gone.
func (c *checker) gone(at, ref string, there bool) bool {
	if !there {
		c.warn("%s: %s is %s; the page shows it as plain text, marked so", at, ref, NotInRun)
	}
	return !there
}

// phases checks the phases at, over the steps of the looprail whose design
// key is key: each ref a step of it by its own name.
func (c *checker) phases(raw json.RawMessage, at, key string) []Phase {
	if raw == nil {
		return nil
	}
	var list []struct {
		Label json.RawMessage `json:"label"`
		Refs  []string        `json:"refs"`
		Icon  json.RawMessage `json:"icon"`
	}
	if json.Unmarshal(raw, &list) != nil {
		c.drop("%s.phases: a list of {label, refs, icon}", at)
		return nil
	}
	if len(list) > MaxPhases {
		c.drop("%s.phases beyond the first %d", at, MaxPhases)
		list = list[:MaxPhases]
	}
	var out []Phase
	seen := map[string]bool{}
	for i, p := range list {
		where := fmt.Sprintf("%s.phases[%d]", at, i)
		label, ok := c.label(p.Label, where+".label")
		if !ok {
			c.drop("%s: a phase needs a label", where)
			continue
		}
		if bad := slices.IndexFunc(p.Refs, func(r string) bool { return !c.shape.inFrame(key, r) }); bad >= 0 {
			c.drop("%s: %q is no step of that looprail", where, p.Refs[bad])
			continue
		}
		for _, r := range p.Refs {
			if seen[r] {
				c.warn("%s: %s is in two phases", where, r)
			}
			seen[r] = true
		}
		out = append(out, Phase{Label: label, Refs: slices.Clone(p.Refs), Icon: c.icon(p.Icon, where+".icon")})
	}
	return out
}
