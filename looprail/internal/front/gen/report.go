// Package gen is the progress report of a run's Gen view, as
// site/mds/progress-reports.md and site/mds/simple-page.md describe it: the
// JSON a run's operator posts with report.post, a headline (title), one
// sentence of why, the scene the page draws (scene.go) and at most five
// stickers (marks), and the one validation of it, against the run as
// front/model and front/progress read it, which the operator's tool and the
// web page share. It resolves a report's references to the steps, items,
// rounds and requests of the run, builds the outline of the run that
// run.outline answers with, the scene the page draws by rule where the
// operator drew none, and what of the run a scene leaves off its picture.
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

// Version is the version of the report's format that report.post takes.
// Parse reads a report of version 1 too, of a recorded run: its title, why
// and marks, which the page draws on its scene by rule.
const Version = 2

// The limits of a report. A text over its limit is refused, or cut on the
// last try, as Options.Refuse says.
const (
	MaxBytes      = 16 << 10
	MaxTitle      = 70
	MaxWhy        = 200
	MaxMarkWhy    = 60
	MaxMarks      = 5
	MaxPlaces     = 7
	MaxPlaceLabel = 40
	MaxNoun       = 20
	// MaxLanes and MaxPieces are how many lanes the page draws, and how
	// many pieces in a lane; it folds the rest by state.
	MaxLanes  = 6
	MaxPieces = 12
)

// WhySteps is how many step names of one looprail a why holds before
// report.post warns of a sequence.
const WhySteps = 3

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
var keys = []string{"v", "title", "why", "scene", "marks"}

// Icons are the step kinds whose icon a place may carry.
var Icons = []string{"shell", "agent", "shell-gate", "agent-gate", "decision-model", "human", "api", "mcp", "looprail", "wait", "script"}

// Report is a progress report: what the operator wrote, and when. Posted
// and Notes are the tool's: when it took the report, and how many of the
// operator's notes there were as it did. Drawn is when the scene it holds
// was first posted, which bounds how soon a later report may change it
// (report.post's redraw rule).
type Report struct {
	V      int       `json:"v"`
	Title  string    `json:"title"`
	Why    string    `json:"why,omitempty"`
	Scene  *Scene    `json:"scene,omitempty"`
	Marks  []Mark    `json:"marks,omitempty"`
	Posted time.Time `json:"posted,omitzero"`
	Notes  int       `json:"notes,omitempty"`
	Drawn  time.Time `json:"drawn,omitzero"`
}

// Mark is a sticker the operator pins on a part of the run: a step, an
// item, a round or a request. Tag says what kind, and Why says it in a few
// words.
type Mark struct {
	Ref string `json:"ref"`
	Tag string `json:"tag"`
	Why string `json:"why,omitempty"`
}

// Redraws says r changes the scene of last.
func (r Report) Redraws(last Report) bool {
	a, _ := json.Marshal(r.Scene)
	b, _ := json.Marshal(last.Scene)
	return string(a) != string(b)
}

// Same says r says what last says: the same words, scene and marks,
// whenever each was posted.
func (r Report) Same(last Report) bool {
	strip := func(x Report) string {
		x.Posted, x.Notes, x.Drawn = time.Time{}, 0, time.Time{}
		b, _ := json.Marshal(x)
		return string(b)
	}
	return strip(r) == strip(last)
}

// Result is a report as validated: what is kept, and what was dropped or
// is warned of, one line each, for the operator to fix. Refusals are what
// report.post refuses while Options.Refuse is set: a text over its limit,
// a title that opens with the looprail's name or the run's title, and a
// scene that breaks a rule of its own; report.post then saves nothing.
type Result struct {
	Report   Report
	Drops    []string
	Warnings []string
	Refusals []string
}

// Options are how Check treats a report beyond the rules of its format.
type Options struct {
	// Refuse refuses what is over a limit or breaks a rule of the scene, as
	// report.post does on a turn's first and second try. Unset, a text is
	// cut at the last sentence end inside its limit, the title loses the
	// name, and what breaks a rule of the scene is dropped.
	Refuse bool
	// Last is the report the operator posted last, nil for none: a report
	// that says the same is warned of.
	Last *Report
}

// Parse reads a report that report.post validated, as an operator event
// carries it: of this version, or of version 1, of which it keeps the
// title, why and marks.
func Parse(raw []byte) (Report, error) {
	var r Report
	if err := json.Unmarshal(raw, &r); err != nil {
		return Report{}, fmt.Errorf("the report: %w", err)
	}
	switch r.V {
	case Version:
	case 1:
		r.Scene = nil
	default:
		return Report{}, fmt.Errorf("the report is of version %d, not %d", r.V, Version)
	}
	return r, nil
}

// Check validates the report raw against the run: it keeps what is valid,
// drops the rest, refuses or cuts what is over a limit, and warns of what
// goes out of date and of a report that narrates the run, as Result says.
// It fails only on what leaves no report: no JSON object, more than
// MaxBytes, or another version.
func Check(raw []byte, run *model.Run, opts Options) (Result, error) {
	if len(raw) > MaxBytes {
		return Result{}, fmt.Errorf("the report is %d bytes, over the limit of %d: write less", len(raw), MaxBytes)
	}
	var top map[string]json.RawMessage
	if err := strictJSON(raw, &top); err != nil || top == nil {
		return Result{}, errors.New(`the report is a JSON object: {"v": 2, "title": "...", "why": "...", "scene": {...}}`)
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
	r.Scene = c.scene(top["scene"])
	c.lint(r, run, opts.Last)
	return Result{Report: r, Drops: c.drops, Warnings: c.warnings, Refusals: c.refusals}, nil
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

// wrong notes what breaks a rule of the scene: refused while the checker
// refuses, and else dropped.
func (c *checker) wrong(format string, a ...any) {
	if c.refuse {
		c.refused(format, a...)
		return
	}
	c.drop(format, a...)
}

// states are the words that state a count or a status, which go out of
// date as the run moves: the page says them itself.
var states = regexp.MustCompile(`(?i)\b(\d+\s*(/|of)\s*\d+|\d+\s+(steps?|items?|rounds?)|\d+\s*%|passed|failed|failing|running|finished|succeeded|completed?|pending|in progress)\b`)

// clocks are the words that state a time or a round, which a label never
// holds: the page draws each live.
var clocks = regexp.MustCompile(`(?i)\b(\d+\s*(s|sec|secs|seconds?|m|min|mins|minutes?|h|hrs?|hours?|days?)|\d{1,2}:\d{2}|round\s+\d+)\b`)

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

var webAddress = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*:\/\/|\bwww\.|\bjavascript:|\bdata:)`)

// address says s holds a web address or a script's.
func address(s string) bool { return webAddress.MatchString(s) }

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
