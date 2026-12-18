// Package gen is the progress report of a run's Gen view, as
// site/mds/progress-reports.md and site/mds/simple-page.md describe it: the
// JSON a run's operator posts with report.post, of version 3, and the one
// validation of it, against the run as front/model and front/progress read
// it, which the operator's tool and the web page share. A report says what
// matters, one sentence of what the run does now, at most one picture of
// one of six shapes (focus.go), which live agent step the page shows and
// in what words (agent.go), notes on what asks a person, and earlier
// pictures to keep one click away. It resolves a report's references to
// the steps, items, rounds and requests of the run, fills its live tokens
// (tokens.go), reads what an agent step's log says (activity.go), and
// builds the outline of the run that run.outline answers with.
//
// The report holds words, a choice of picture and where to look only:
// every state, count, clock and round is the run's, which the operator
// writes as a token and the page fills as it draws. Nothing here holds a
// word of any one looprail: every name comes from the run's design and
// events.
//
// It imports front/model, front/progress, protocol/events and spec, and
// nothing under internal/run/, so the operator's tools and the web page
// both use it.
package gen

import (
	"bytes"
	"cmp"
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
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Version is the version of the report's format that report.post takes.
// Parse reads the reports of versions 1 and 2 of a recorded run too, as
// Parse says.
const Version = 3

// The limits of a report, in characters. A text over its limit is refused,
// or cut on the last try, as Options.Refuse says.
const (
	MaxBytes      = 16 << 10
	MaxNow        = 140
	MaxMatters    = 140
	MaxBecause    = 200
	MaxWhy        = 100
	MaxLabel      = 60
	MaxBranch     = 90
	MaxAs         = 24
	MaxDoing      = 140
	MaxNext       = 160
	MaxPinBecause = 140
	MaxCrux       = 140
	MaxParts      = 8
	MaxPartName   = 40
	MaxMore       = 2
	MaxPlaces     = 7
	MaxPlaceLabel = 40
	MaxNoun       = 20
	// MinStops and MaxStops bound the places of a flow and the stops of
	// items.
	MinStops = 2
	MaxStops = 5
	// MaxLanes and MaxPieces are how many lanes a scene draws, and how
	// many pieces in a lane; it folds the rest by state.
	MaxLanes  = 6
	MaxPieces = 12
	// MostEarlier is how many earlier sentences of now a report keeps.
	MostEarlier = 6
)

// The bounds of agent.quiet_ok.
const (
	MinQuietOK = time.Minute
	MaxQuietOK = 15 * time.Minute
	// DefaultQuietOK is the default of gen.quiet_ok_minutes.
	DefaultQuietOK = 5 * time.Minute
)

// keys are the top-level keys of a report.
var keys = []string{"v", "matters", "now", "because", "focus", "agent", "attention", "more"}

// oldKeys are the keys of the scene format, version 2, which a report of
// this version leaves out.
var oldKeys = []string{"title", "why", "scene", "marks"}

// Icons are the step kinds whose icon a place of a scene may carry.
var Icons = []string{"shell", "agent", "shell-gate", "agent-gate", "decision-model", "human", "api", "mcp", "looprail", "wait", "script"}

// Report is a progress report: what the operator wrote, with what
// report.post kept of the reports before it, and when.
//
// Matters, Focus, and the agent's Ref, As and QuietOK carry over from the
// report before when a report leaves them out (Carry). Posted and Notes
// are the tool's: when it took the report, and how many of the operator's
// notes there were as it did. Drawn is when the picture it holds was first
// posted, which bounds how soon a later report may change it. Said is Now
// with its tokens filled as it was posted, and Earlier the Said of the
// reports before it, at most MostEarlier, oldest first. Shelf are the
// earlier pictures More names. Cleared says the report asked for no
// picture, a focus of the shape none, so Carry keeps none of the last;
// it is never saved.
type Report struct {
	V         int       `json:"v"`
	Matters   string    `json:"matters,omitempty"`
	Now       string    `json:"now"`
	Because   string    `json:"because,omitempty"`
	Focus     *Focus    `json:"focus,omitempty"`
	Agent     *Agent    `json:"agent,omitempty"`
	Attention []Note    `json:"attention,omitempty"`
	More      []string  `json:"more,omitempty"`
	Posted    time.Time `json:"posted,omitzero"`
	Notes     int       `json:"notes,omitempty"`
	Drawn     time.Time `json:"drawn,omitzero"`
	Said      string    `json:"said,omitempty"`
	Earlier   []Said    `json:"earlier,omitempty"`
	Shelf     []Focus   `json:"shelf,omitempty"`
	Cleared   bool      `json:"-"`
}

// Said is what the page said of the run at a time: a report's now, its
// tokens filled.
type Said struct {
	Now string    `json:"now"`
	At  time.Time `json:"at"`
}

// Note is the operator's note on a row of what asks a person: Ref is
// request:<id>, stall:<step> or fault:<step>, Crux the matter in one line,
// and for a request Lean the id of the option the operator leans to, with
// how Sure it is and Why.
type Note struct {
	Ref  string `json:"ref"`
	Crux string `json:"crux,omitempty"`
	Lean string `json:"lean,omitempty"`
	Sure string `json:"sure,omitempty"`
	Why  string `json:"why,omitempty"`
}

// The prefixes of a note's ref beside RefRequest.
const (
	RefStall = "stall:"
	RefFault = "fault:"
)

// Sures are how sure a lean is.
var Sures = []string{"low", "some", "high"}

// Redraws says r changes the picture of last.
func (r Report) Redraws(last Report) bool {
	a, _ := json.Marshal(r.Focus)
	b, _ := json.Marshal(last.Focus)
	return string(a) != string(b)
}

// Same says r says what last says, whenever each was posted.
func (r Report) Same(last Report) bool {
	strip := func(x Report) string {
		x.Posted, x.Notes, x.Drawn, x.Said, x.Earlier, x.Shelf = time.Time{}, 0, time.Time{}, "", nil, nil
		b, _ := json.Marshal(x)
		return string(b)
	}
	return strip(r) == strip(last)
}

// Carry fills what r leaves out with what last says, which stays until a
// later report changes it: what matters, the picture, and the agent step's
// ref, name and quiet_ok. A report that names another agent step keeps
// none of the last one's, and one that cleared its picture keeps no
// picture. Nothing else carries over.
func (r *Report) Carry(last *Report) {
	if last == nil {
		return
	}
	if r.Matters == "" {
		r.Matters = last.Matters
	}
	if r.Focus == nil && !r.Cleared && last.Focus != nil {
		f := *last.Focus
		r.Focus = &f
	}
	if la := last.Agent; la != nil && la.Ref != "" {
		if r.Agent == nil {
			r.Agent = &Agent{Ref: la.Ref, As: la.As, QuietOK: la.QuietOK}
		} else if r.Agent.Ref == "" || r.Agent.Ref == la.Ref {
			r.Agent.Ref = la.Ref
			r.Agent.As = cmp.Or(r.Agent.As, la.As)
			r.Agent.QuietOK = cmp.Or(r.Agent.QuietOK, la.QuietOK)
		}
	}
}

// NoteOn is the operator's note on the row ref, nil for none.
func (r Report) NoteOn(ref string) *Note {
	for i := range r.Attention {
		if r.Attention[i].Ref == ref {
			return &r.Attention[i]
		}
	}
	return nil
}

// AgentRef is the agent step the report names, empty for none.
func (r Report) AgentRef() string {
	if r.Agent == nil {
		return ""
	}
	return r.Agent.Ref
}

// Draws says the page draws the step named key in the events beside what
// asks a person: it is in the picture, or it is agent, the key of the live
// agent step the agent card shows as AgentOf picks it, the one the report
// names or else the longest running; empty for none.
func (r Report) Draws(key, agent string) bool {
	if r.Focus != nil && r.Focus.Shows(key) {
		return true
	}
	return agent != "" && within(key, agent)
}

// OffPicture are the live steps of the run the page draws nowhere under
// the report, as NotDrawn counts them: neither in its picture nor the
// agent step the agent card shows.
func (r Report) OffPicture(snap *progress.Snapshot) []progress.Leaf {
	agent := ""
	if l, ok := AgentOf(snap, r.AgentRef()); ok {
		agent = l.Node.Key
	}
	return NotDrawn(snap, func(key string) bool { return r.Draws(key, agent) })
}

// NotDrawn are the live steps of snap the page draws nowhere, which its
// chip row counts: each step that runs no looprail, running or waiting,
// that drawn says neither the picture nor the agent card shows. A step
// that asks a person or failed is always in what asks a person, so it is
// never one of them.
func NotDrawn(snap *progress.Snapshot, drawn func(key string) bool) []progress.Leaf {
	var out []progress.Leaf
	for _, l := range snap.Tree.Leaves {
		n := l.Node
		if n.St != progress.Running && n.St != progress.Waiting || n.D.Kind == spec.KindLooprail || drawn(n.Key) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// Result is a report as validated: what is kept, and what was dropped or
// is warned of, one line each, for the operator to fix. Refusals are what
// report.post refuses while Options.Refuse is set; report.post then saves
// nothing.
type Result struct {
	Report   Report
	Drops    []string
	Warnings []string
	Refusals []string
}

// Options are how Check treats a report beyond the rules of its format.
type Options struct {
	// Refuse refuses what breaks a rule, as report.post does on a turn's
	// first and second try. Unset, a text is cut at the last sentence end
	// inside its limit, and what breaks a rule is dropped.
	Refuse bool
	// Last is the report the operator posted last on this run, nil for
	// none: a report that says the same is warned of, and what it leaves
	// out carries over from it.
	Last *Report
	// Pictures are the pictures of the earlier reports of this run, oldest
	// first, which more may name.
	Pictures []Focus
	// Now is when the report is checked; zero for the snapshot's time.
	Now time.Time
	// Logs is what the log of the step named key in the events says, nil
	// when it has none; nil for no logs at all.
	Logs func(key string) *Activity
	// QuietOK is how long a live agent step may stay quiet when no report
	// says: gen.quiet_ok_minutes.
	QuietOK time.Duration
}

// Parse reads a report that report.post validated, as an operator event
// carries it. A report of version 2 draws its title as now, its why as
// because, its scene as a picture of the shape scene, and a do mark on a
// request as a note on it; one of version 1 its title and why.
func Parse(raw []byte) (Report, error) {
	var head struct {
		V int `json:"v"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return Report{}, fmt.Errorf("the report: %w", err)
	}
	switch head.V {
	case Version:
		var r Report
		if err := json.Unmarshal(raw, &r); err != nil {
			return Report{}, fmt.Errorf("the report: %w", err)
		}
		return r, nil
	case 1, 2:
		var old struct {
			Title  string    `json:"title"`
			Why    string    `json:"why"`
			Scene  *Scene    `json:"scene"`
			Posted time.Time `json:"posted"`
			Drawn  time.Time `json:"drawn"`
			Marks  []struct {
				Ref, Tag, Why string
			} `json:"marks"`
		}
		if err := json.Unmarshal(raw, &old); err != nil {
			return Report{}, fmt.Errorf("the report: %w", err)
		}
		r := Report{V: Version, Now: old.Title, Because: old.Why, Posted: old.Posted, Drawn: old.Drawn}
		if head.V == 2 && old.Scene != nil {
			r.Focus = &Focus{Shape: ShapeScene, Frame: old.Scene.Frame, Lanes: old.Scene.Lanes, Pieces: old.Scene.Pieces, Places: old.Scene.Places}
		}
		for _, m := range old.Marks {
			if m.Tag == "do" && strings.HasPrefix(m.Ref, RefRequest) && r.NoteOn(m.Ref) == nil {
				r.Attention = append(r.Attention, Note{Ref: m.Ref, Crux: m.Why})
			}
		}
		return r, nil
	}
	return Report{}, fmt.Errorf("the report is of version %d, not %d", head.V, Version)
}

// Check validates the report raw against the run: it keeps what is valid,
// drops the rest, refuses or cuts what breaks a rule, and warns, as Result
// says. It fails only on what leaves no report: no JSON object, more than
// MaxBytes, or another version. What the report leaves out it does not
// carry over: Carry does.
func Check(raw []byte, snap *progress.Snapshot, opts Options) (Result, error) {
	if len(raw) > MaxBytes {
		return Result{}, fmt.Errorf("the report is %d bytes, over the limit of %d: write less", len(raw), MaxBytes)
	}
	var top map[string]json.RawMessage
	if err := strictJSON(raw, &top); err != nil || top == nil {
		return Result{}, errors.New(`the report is a JSON object: {"v": 3, "now": "...", "focus": {...}, "agent": {...}}`)
	}
	var v int
	if err := json.Unmarshal(top["v"], &v); err != nil || v != Version {
		return Result{}, fmt.Errorf("v is %d, the version of the format", Version)
	}
	run, now := snap.Run, opts.Now
	if now.IsZero() {
		now = snap.Now
	}
	c := &checker{shape: shapeOf(run), refuse: opts.Refuse, run: run, find: NewFinder(snap), now: now, opts: opts}
	for _, k := range slices.Sorted(maps.Keys(top)) {
		switch {
		case slices.Contains(oldKeys, k):
			c.warn("%q is a key of the scene format of version 2, which this version leaves out: say it in now, because or a focus of the shape scene", k)
		case !slices.Contains(keys, k):
			c.drop("the field %q of the report: a report has %s", k, strings.Join(keys, ", "))
		}
	}
	r := Report{V: Version}
	r.Now = c.say(top["now"], "now", MaxNow)
	if r.Now == "" {
		c.wrong("now: every report says in one sentence what the run does now, at most %d characters", MaxNow)
		if opts.Last != nil {
			r.Now = opts.Last.Now
		}
	}
	r.Matters = c.say(top["matters"], "matters", MaxMatters)
	if r.Matters == "" && (opts.Last == nil || opts.Last.Matters == "") {
		c.warn("the report has no matters: your first report says what a person cares about in this run, at most %d characters", MaxMatters)
	}
	r.Because = c.say(top["because"], "because", MaxBecause)
	if n := len(sentences(r.Because)); n > 1 {
		c.warn("because has %d sentences: keep one, only what the page does not show", n)
	}
	r.Focus, r.Cleared = c.focus(top["focus"])
	r.Agent = c.agent(top["agent"], opts.Last)
	r.Attention = c.attention(top["attention"], r.Agent, opts.Last)
	r.More = c.more(top["more"], &r, opts.Pictures)
	if opts.Last != nil && r.Same(*opts.Last) {
		c.warn("it says what your last report said: when it is still true, post nothing and end the turn with the one word unchanged")
	}
	return Result{Report: r, Drops: c.drops, Warnings: c.warnings, Refusals: c.refusals}, nil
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

// join is the design key of the step name of the looprail whose design key
// is key.
func join(key, name string) string {
	if key == "" {
		return name
	}
	return key + "/" + name
}

type checker struct {
	shape    *shape
	run      *model.Run
	find     *Finder
	now      time.Time
	opts     Options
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

// wrong notes what breaks a rule: refused while the checker refuses, and
// else dropped.
func (c *checker) wrong(format string, a ...any) {
	if c.refuse {
		c.refusals = append(c.refusals, fmt.Sprintf(format, a...))
		return
	}
	c.drop(format, a...)
}

// text is the string field at, false when it is absent, empty or no
// string. Over most characters it is refused while the checker refuses,
// and else cut at the last sentence end inside the limit.
func (c *checker) text(raw json.RawMessage, at string, most int) (string, bool) {
	if raw == nil || string(raw) == "null" {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		c.wrong("%s: it is a string", at)
		return "", false
	}
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n > most {
		if c.refuse {
			c.wrong("%s: %d characters, %d over its limit of %d", at, n, n-most, most)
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

// ref is the one reference at.
func (c *checker) ref(raw json.RawMessage, at string) string {
	if raw == nil || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		c.wrong("%s: it is a string", at)
		return ""
	}
	return strings.TrimSpace(s)
}

// sentenceEnd ends a sentence.
var sentenceEnd = regexp.MustCompile(`[.!?]+(\s+|$)`)

// sentences are the sentences of s.
func sentences(s string) []string {
	var out []string
	rest := strings.TrimSpace(s)
	for rest != "" {
		loc := sentenceEnd.FindStringIndex(rest)
		if loc == nil {
			out = append(out, rest)
			break
		}
		out = append(out, strings.TrimSpace(rest[:loc[1]]))
		rest = strings.TrimSpace(rest[loc[1]:])
	}
	return out
}
