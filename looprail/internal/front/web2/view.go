package web2

import (
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// loopMark is the loop of a looprail step in a loop path, as @2.
var loopMark = regexp.MustCompile(`@\d+`)

// Input is what the page is drawn from: the model of the run, and what the
// server knows beside it.
type Input struct {
	Run *model.Run
	Now time.Time
	// Waits is what the page saw happen; nil when it saw nothing.
	Waits *Waits
	// Caps are the max_loops of the gates, by the design's step name, when
	// the server loaded the looprail file; nil when it did not.
	Caps map[string]int
	// Pin is the loop path of the step or item a person pinned, and Ask the
	// id of the question they turned to; each empty when none.
	Pin, Ask string
	// Lines are the last lines each step wrote in its run now, by its name
	// in the events, as the server read them from its logs; nil when it
	// read none. The Steps panel shows those of a running step.
	Lines map[string][]Line
	// Over says the page stopped following the run: Exit says how it ended,
	// nil when it stopped without an end, and Left why.
	Over bool
	Exit *int
	Left string
	// Controls says the page may pause, resume and stop the run.
	Controls bool
	// Version is looprail's, and UpdateURL a newer release's page, when
	// one is out.
	Version, UpdateURL string
	// Title is the run's title the server set once the run ended, which no
	// event carries: nil when it set none, and the run's own shows; an
	// empty title is one a person cleared, and the header shows none.
	Title *string
	// Root is the folder the run started in, which the header shows the
	// paths relative to; empty when the server does not know it.
	Root string
}

// View is the page, as the templates draw it.
type View struct {
	Looprail, Description string
	Head                  Head
	// Title is the tab's title, Icon its run icon's name, Favicon that
	// icon as a data URL, End how the run ended once it did, and Needs how
	// many requests wait for a person.
	Title, Icon, End string
	Favicon          template.URL
	Needs            int
	Now              Now
	Bar              Bar
	Layers           []Layer
	Ask              *Ask
	Time             TimeLine
	Summary          *Summary
	// Details is the Run details card and the header's input chips, nil
	// when the run has neither inputs nor state.
	Details *Details
	// Steps is the Steps panel of the stop a person pinned, nil while none
	// is.
	Steps    *StepDetail
	Controls Controls
	// Auto is the address that releases a pin, empty while none is.
	Auto               string
	Version, UpdateURL string
}

// Now is the Now strip's sentence.
type Now struct {
	Icon  template.HTML
	Shape template.HTML
	// Name is the step the run is at, or what the run does when it is at
	// no step; Verb what it asks, Counts the counts that exist.
	Name, Verb, Counts string
	// Sub is the step's description, clipped to a line, Where the way
	// down to it and Others how many more steps run.
	Sub, Where, Others string
	// Note says the step waits for a person while others run.
	Note string
	// Class is the strip's state: blocked, partly, passed, failed,
	// cancelled or interrupted, or empty while the run goes.
	Class string
	Pause string
}

// Bar is the progress bar: a segment per step of the run, in rail order,
// each as wide as its kind, never as long as it took.
type Bar struct {
	Segs  []Seg
	Cols  template.CSS
	Arcs  []Arc
	Notes []string
}

// Seg is one step of the bar, with a cell per item of a for_each step.
type Seg struct {
	Class, Title string
	Cells        []Cell
}

// Cell is one item, or one step, as a small block. Href pins it, and
// Current says it is the item pinned.
type Cell struct {
	Class, Title, Href string
	Current            bool
}

// Arc is a gate's way back over a rail or the bar, from the step it sends
// the run back to.
type Arc struct {
	Style template.CSS
	Label string
}

// Layer is one card of the stack: the run, the items of its outermost
// for_each step, or the frame the run is at now.
type Layer struct {
	Level                     int
	Head, Title, Counts, Note string
	Class                     string
	Rail                      *Rail
	Tiles                     *Tiles
	// Auto is the address that releases a pin, shown on the items card, or on
	// the run card when there is none.
	Auto string
}

// Rail is a frame's steps as a row of stops.
type Rail struct {
	Stops []Stop
	Cols  template.CSS
	Arcs  []Arc
	Notes []string
}

// Stop is one step on a rail. Href pins it and opens its steps, empty
// for a step of a looprail step that has not run; Loop names it, Words
// says its state, and Current says it is the stop pinned.
type Stop struct {
	Class, In, Out, Label, Title, Extra string
	Href, Loop, Words                   string
	Shape                               template.HTML
	Cells                               []Cell
	Hatch, Current                      bool
}

// Tiles are the items of a for_each step: a tile each up to twelve, else
// a strip of cells with the counts.
type Tiles struct {
	Tiles []Tile
	Cells []Cell
}

// Tile is one item: Href pins it, Loop names it, Selected says the focus
// goes into it and Current that it is the item pinned.
type Tile struct {
	Href, Loop, Label, Sub, Back, Class, Title string
	Dots                                       []Cell
	Selected, Current                          bool
}

// Summary is what the page says once the run ended.
type Summary struct {
	Lines   []string
	Outputs []Output
}

// Output is one output of the run. A Prose value is Markdown, which the
// page renders; any other is data, shown clipped as it is.
type Output struct {
	Name, Value string
	Prose       bool
}

// Controls are the buttons that pause, resume and stop the run.
type Controls struct {
	Live, Paused bool
}

// Most tiles the items card draws; more are a strip of cells.
const mostTiles = 12

// builder builds the view from an Input.
type builder struct {
	Input
	run     *model.Run
	tree    *tree
	root    *frame
	focus   *focus
	waits   *Waits
	now     time.Time
	start   time.Time
	elapsed time.Duration
	ended   bool
}

// Build builds the page's view.
func Build(in Input) View {
	b := &builder{Input: in, run: in.Run, now: in.Now, waits: in.Waits}
	if b.waits == nil {
		b.waits = NewWaits(in.Now)
	}
	b.tree = newTree(b.run, in.Caps)
	b.root = b.tree.root()
	b.focus = b.tree.focusOf(b.root, in.Pin)
	b.ended = b.run.Exit != nil || in.Over && in.Exit != nil
	first, last := runBounds(b.run)
	b.start = first
	end := b.now
	if b.ended {
		end = last
		if at, seen := b.waits.end(); seen {
			end = at
		}
	}
	if !first.IsZero() {
		b.elapsed = max(end.Sub(first), 0)
	}
	v := View{Version: in.Version, UpdateURL: in.UpdateURL}
	if d := b.run.Design; d != nil {
		v.Looprail, v.Description = d.Looprail, d.Description
	}
	v.Head = b.head()
	v.End = b.endOf()
	v.Needs = len(b.run.Requests)
	if in.Over {
		v.Needs = 0
	}
	v.Now = b.now1(&v)
	v.Bar = b.bar()
	v.Layers = b.layers()
	v.Details = b.details()
	v.Steps = b.steps()
	if in.Pin != "" && b.focus != nil && b.focus.pinned {
		v.Auto = b.href("", in.Ask)
	}
	if !in.Over {
		v.Ask = b.asks()
	}
	// One form per request: the Steps panel holds a pinned failed step's.
	if a, s := v.Ask, v.Steps; a != nil && a.Card != nil && s != nil && s.Card != nil && a.Card.ID == s.Card.ID {
		a.Card, a.InPanel = nil, true
	}
	v.Time = b.timeLine()
	if b.ended {
		v.Summary = b.summary()
	}
	v.Controls = Controls{Live: in.Controls && !in.Over, Paused: b.run.Pause != ""}
	v.Title = b.title(v)
	v.Favicon = template.URL(runIcon(v.Icon))
	return v
}

// endOf is how the run ended, empty while it goes.
func (b *builder) endOf() string {
	exit := b.run.Exit
	if exit == nil {
		exit = b.Exit
	}
	if exit == nil {
		return ""
	}
	switch b.run.End {
	case "passed", "failed", "cancelled", "interrupted":
		return b.run.End
	}
	if *exit == 0 {
		return "passed"
	}
	return "failed"
}

// late says the page began following the run after the run started.
func (b *builder) late() bool { return !b.start.IsZero() && b.waits.unseen(b.start) }

// waited is how long the run waited for a person, as the page saw it.
func (b *builder) waited() time.Duration {
	if b.start.IsZero() {
		return b.waits.waited(b.waits.Since(), b.now, b.now, "")
	}
	end := b.now
	if b.ended {
		end = b.start.Add(b.elapsed)
	}
	return b.waits.waited(b.start, end, b.now, "")
}

// now1 is the Now strip.
func (b *builder) now1(v *View) Now {
	var n Now
	if b.run.Pause != "" {
		n.Pause = b.run.Pause
	}
	switch end := v.End; {
	case end != "":
		v.Icon, n.Class = end, end
		n.Name = map[string]string{"passed": "Finished: passed", "failed": "Stopped after a failure",
			"cancelled": "Cancelled", "interrupted": "Interrupted"}[end]
		n.Sub = "Took " + spanWords(b.elapsed)
		if w := b.waited(); w > 0 {
			n.Sub += ", of which " + spanWords(w) + " waiting for you"
		}
		n.Sub += "."
	case b.Over:
		v.Icon, n.Class = icons.Interrupted, "interrupted"
		n.Name, n.Sub = "No longer following the run", b.Left
	case b.blocker() != nil:
		v.Icon, n.Class = icons.Waiting, "blocked"
		n.Name, n.Sub = startWords(b.blocker()), "The run starts once you answer."
	case b.focus != nil && b.focus.leaf == nil && b.focus.at != nil && (b.focus.at.it == nil || b.focus.at.it.frame == nil):
		b.pinnedNow(v, &n)
	case b.loose() != nil && (b.focus == nil || b.focus.leaf == nil || !live(b.focus.leaf.st)):
		v.Icon, n.Class = icons.Waiting, "blocked"
		n.Name, n.Verb = "The run", "is asking you"
		n.Sub = clip(firstPlain(b.loose().Ask), 110)
	case b.focus == nil || b.focus.leaf == nil:
		v.Icon = icons.Running
		n.Name = "Starting"
		if b.run.State == events.RunRunning && len(b.tree.leaves) > 0 {
			n.Name = "Between steps"
			if b.focus != nil {
				n.Where = crumb(b.focus.chain)
			}
		}
		if b.focus != nil && b.focus.pinned {
			n.Name, n.Where = "Nothing runs in this item now", crumb(b.focus.chain)
		}
		n.Sub = clip(firstClause(v.Description), 120)
	default:
		b.stepNow(v, &n)
	}
	n.Icon = inlineIcon(v.Icon)
	return n
}

// blocker is the open request that keeps the run from starting: the offer
// to update, the confirmation, the inputs or the checkpoint question.
func (b *builder) blocker() *model.Request {
	if b.Over {
		return nil
	}
	for _, r := range b.run.Requests {
		if r.Kind != model.KindQuestion {
			return r
		}
	}
	return nil
}

// loose is the first open question about no step of the run, as the
// operator's queue at the end.
func (b *builder) loose() *model.Request {
	if b.Over {
		return nil
	}
	for _, r := range b.run.Requests {
		if r.Kind == model.KindQuestion {
			if n, _ := b.find(r.Step); n == nil {
				return r
			}
		}
	}
	return nil
}

func startWords(r *model.Request) string {
	switch r.Kind {
	case model.KindMigrate:
		return "Update the looprail files first?"
	case model.KindConfirm:
		return "Confirm to start the run"
	case model.KindInputs:
		return "The run needs its inputs"
	case model.KindCheckpoint:
		return "Continue from the checkpoint?"
	}
	return "Proceed although it changed?"
}

// stepNow is the Now strip of a run at a step.
func (b *builder) stepNow(v *View, n *Now) {
	f, l := b.focus, b.focus.leaf
	v.Icon = icons.Running
	n.Name, n.Shape = l.name, mini(l.d.Kind, 30)
	var counts []string
	if f.tiles != nil && f.tiles.it != nil {
		counts = append(counts, fmt.Sprintf("item %d of %d", f.tiles.it.i+1, len(f.tiles.n.items)))
	}
	if len(l.items) > 1 {
		counts = append(counts, fmt.Sprintf("%d of %d items finished", itemsPassed(l.items), len(l.items)))
	}
	for _, k := range f.chain {
		if k.n.s != nil && k.n.s.Loops > 1 {
			counts = append(counts, fmt.Sprintf("%s round %d", k.n.name, k.n.s.Loops))
		}
	}
	if l.s != nil && l.s.Loops > 1 && !gate(l.d.Kind, l.s) {
		counts = append(counts, fmt.Sprintf("round %d", l.s.Loops))
	}
	if r, more := sentBack(f.frame.nodes); r > 0 {
		counts = append(counts, "sent back "+atLeast(more)+times(r))
	}
	counts = append(counts, b.stepOf(l, f.chain)...)
	n.Counts = strings.Join(counts, " · ")
	n.Sub = clip(firstClause(l.d.Description), 110)
	n.Where = crumb(f.chain)
	if f.others > 0 && !f.pinned {
		n.Others = fmt.Sprintf("and %d more running", f.others)
	}
	switch l.st {
	case stAsking:
		n.Verb = "is asking you"
	case stFailed:
		n.Verb = "failed and asks what to do"
	}
	if l.st != stAsking && l.st != stFailed {
		return
	}
	if slices.ContainsFunc(b.tree.leaves, func(x leaf) bool { return x.n.st == stRunning }) {
		n.Class, n.Note = "partly", "Other steps still run; this one waits for you."
		return
	}
	v.Icon, n.Class = icons.Waiting, "blocked"
}

// stepOf is where the run is among its own steps: step n of m, or how
// many are done when several run at once, or the step that holds nearly
// all of the run's time so far.
func (b *builder) stepOf(l *node, chain []link) []string {
	top := l
	if len(chain) > 0 {
		top = chain[0].n
	}
	nodes := b.root.nodes
	running := 0
	for _, n := range nodes {
		if live(n.st) {
			running++
		}
	}
	if since := started(top); !since.IsZero() && b.elapsed >= time.Minute && float64(b.now.Sub(since)) > 0.9*float64(b.elapsed) {
		if top == l {
			return []string{"for " + inWords(b.now.Sub(since))}
		}
		return []string{"in " + top.name + " for " + inWords(b.now.Sub(since))}
	}
	if running > 1 {
		return []string{fmt.Sprintf("%d of %d steps done", passedCount(nodes), len(nodes))}
	}
	i := slices.Index(nodes, top)
	if i < 0 {
		return nil
	}
	return []string{fmt.Sprintf("step %d of %d", i+1, len(nodes))}
}

func atLeast(more bool) string {
	if more {
		return "at least "
	}
	return ""
}

// bar is the progress bar of the run's own steps.
func (b *builder) bar() Bar {
	var bar Bar
	var cols []string
	for _, n := range b.root.nodes {
		seg := Seg{Class: segClass(n.st), Title: n.name + " · " + stateWords[n.st]}
		cols = append(cols, width(n))
		switch {
		case n.hatch:
			seg.Class += " hatch"
			seg.Title = n.name + " · list not known yet · set by " + n.src
			bar.Notes = append(bar.Notes, n.name+": list not known yet · set by "+n.src)
		case len(n.items) > 1:
			for _, it := range n.items {
				seg.Cells = append(seg.Cells, Cell{Class: segClass(it.st), Title: it.label + " · " + stateWords[it.st]})
			}
		}
		bar.Segs = append(bar.Segs, seg)
	}
	bar.Cols = template.CSS("grid-template-columns:" + strings.Join(cols, " "))
	bar.Arcs = b.arcs(b.root.nodes)
	return bar
}

// width is how wide a step is on a rail or the bar: a looprail step twice
// a step's.
func width(n *node) string {
	if n.d.Kind == spec.KindLooprail || len(n.items) > 1 {
		return "2fr"
	}
	return "1fr"
}

func weight(n *node) float64 {
	if width(n) == "2fr" {
		return 2
	}
	return 1
}

// segClass is how a state draws on the bar: travelled, the current step,
// an open question, a failure that asks, or ahead.
func segClass(st string) string {
	switch st {
	case stPassed, stSkipped, stSent:
		return "done"
	case stRunning, stOpen:
		return "cur"
	case stAsking:
		return "cur ask"
	case stFailed:
		return "bad"
	case stStopped:
		return "stopped"
	}
	return "ahead"
}

// arcs are the ways back of the gates of nodes that sent the run back.
func (b *builder) arcs(nodes []*node) []Arc {
	var total float64
	centre := make([]float64, len(nodes))
	for i, n := range nodes {
		centre[i] = total + weight(n)/2
		total += weight(n)
	}
	var arcs []Arc
	for gi, g := range nodes {
		if g.d.OnFail == "" || g.rej == 0 {
			continue
		}
		ti := slices.IndexFunc(nodes, func(n *node) bool { return n.d.Step == g.d.OnFail })
		if ti < 0 || ti >= gi {
			continue
		}
		left, right := centre[ti]/total*100, centre[gi]/total*100
		label := "sent back " + atLeast(g.more) + times(g.rej)
		if g.max > 0 {
			label += fmt.Sprintf(" (max %d)", g.max)
		}
		arcs = append(arcs, Arc{Style: template.CSS(fmt.Sprintf("left:%.2f%%;width:%.2f%%", left, max(right-left, 2))), Label: label})
	}
	return arcs
}

// layers are the card stack: the run, the items of the outermost for_each
// step on the way to the focus, and the frame the focus is in.
func (b *builder) layers() []Layer {
	if b.run.Design == nil {
		return nil
	}
	f := b.focus
	var sel *node
	if f != nil {
		sel = f.leaf
		if len(f.chain) > 0 {
			sel = f.chain[0].n
		} else if sel == nil && f.at != nil {
			sel = f.at.n
		}
	}
	out := []Layer{{Level: 1, Head: "Run", Title: b.run.Design.Looprail,
		Counts: fmt.Sprintf("%d of %d steps passed", passedCount(b.root.nodes), len(b.root.nodes)), Rail: b.rail(b.root, sel)}}
	if f == nil {
		return out
	}
	each := b.eachStep()
	if f.pinned && each == nil {
		// With no items card, the run card carries the "auto" link.
		out[0].Auto = b.href("", b.Ask)
	}
	if each != nil {
		var on *item
		if f.tiles != nil {
			on = f.tiles.it
		}
		l := Layer{Level: 2, Head: "Items", Title: each.name, Tiles: b.tiles(each, on),
			Counts: fmt.Sprintf("%d of %d passed", itemsPassed(each.items), len(each.items))}
		if each.s != nil && each.s.Loops > 1 {
			l.Counts += fmt.Sprintf(" · round %d", each.s.Loops)
		}
		if f.pinned {
			l.Auto = b.href("", b.Ask)
		}
		if slices.ContainsFunc(each.items, func(it *item) bool { return it.st == stAsking || it.st == stFailed }) {
			l.Class = "amber"
		}
		out = append(out, l)
	}
	if len(f.chain) > 0 {
		on := f.leaf
		if on == nil && f.at != nil && f.at.own() == nil {
			on = f.at.n
		}
		l := Layer{Level: 3, Head: "Now in", Title: crumb(f.chain), Rail: b.rail(f.frame, on),
			Counts: fmt.Sprintf("%d of %d steps passed", passedCount(f.frame.nodes), len(f.frame.nodes))}
		if f.leaf == nil && !f.pinned {
			l.Note = "Nothing runs here now"
		}
		if f.leaf != nil {
			l.Class = "st-" + f.leaf.st
			l.Note = f.leaf.name + " " + stateWords[f.leaf.st]
			if since := started(f.leaf); !since.IsZero() && live(f.leaf.st) {
				l.Note += " for " + inWords(b.now.Sub(since))
			}
		}
		out = append(out, l)
	}
	return out
}

// rail draws a frame's steps as stops, sel marked as the one the focus is
// on or goes through.
func (b *builder) rail(f *frame, sel *node) *Rail {
	r := &Rail{Arcs: b.arcs(f.nodes)}
	var cols []string
	for i, n := range f.nodes {
		cols = append(cols, width(n))
		s := Stop{Class: "st-" + n.st, Label: n.name, Shape: mini(n.d.Kind, 18), In: edge(n), Out: "ahead"}
		if i+1 < len(f.nodes) {
			s.Out = edge(f.nodes[i+1])
		}
		if live(n.st) {
			s.Class += " is-active"
		}
		if n == sel {
			s.Class += " sel"
		}
		s.Title = n.name + " · " + stateWords[n.st]
		if d := firstClause(n.d.Description); d != "" {
			s.Title += " · " + clip(d, 90)
		}
		s.Loop, s.Words, s.Current = n.loop, stateWords[n.st], b.pinnedOn(n, nil)
		if !f.design {
			s.Href = b.href(n.loop, b.Ask)
		}
		switch {
		case n.hatch:
			s.Hatch = true
			r.Notes = append(r.Notes, n.name+": list not known yet · set by "+n.src)
		case len(n.items) > 1:
			for _, it := range n.items[:min(len(n.items), 10)] {
				s.Cells = append(s.Cells, Cell{Class: segClass(it.st)})
			}
			s.Extra = fmt.Sprintf("%d/%d", itemsPassed(n.items), len(n.items))
		case n.frame != nil:
			s.Extra = fmt.Sprintf("%d of %d steps", passedCount(n.frame.nodes), len(n.frame.nodes))
		case n.s != nil && n.s.Loops > 1 && !gate(n.d.Kind, n.s):
			s.Extra = fmt.Sprintf("round %d", n.s.Loops)
		}
		r.Stops = append(r.Stops, s)
	}
	r.Cols = template.CSS("grid-template-columns:" + strings.Join(cols, " "))
	return r
}

// edge is how the track into a step draws: travelled, hot into a step
// that goes now, or ahead.
func edge(n *node) string {
	switch n.st {
	case stPending, stAgain:
		return "ahead"
	case stPassed, stSkipped, stSent, stStopped:
		return "done"
	}
	return "hot"
}

// tiles draws the items of n, on the one the focus goes into.
func (b *builder) tiles(n *node, on *item) *Tiles {
	t := &Tiles{}
	if len(n.items) > mostTiles {
		for _, it := range n.items {
			t.Cells = append(t.Cells, Cell{Class: segClass(it.st), Title: it.label + " · " + stateWords[it.st], Href: b.href(it.loop, b.Ask), Current: b.pinnedOn(n, it)})
		}
		return t
	}
	for _, it := range n.items {
		tile := Tile{Label: tileLabel(it.label), Class: "st-" + it.st, Title: it.label + " · " + stateWords[it.st], Selected: it == on,
			Href: b.href(it.loop, b.Ask), Loop: it.loop, Current: b.pinnedOn(n, it)}
		tile.Sub = stateWords[it.st]
		if it.frame != nil {
			for _, x := range it.frame.nodes {
				tile.Dots = append(tile.Dots, Cell{Class: segClass(x.st), Title: x.name + " · " + stateWords[x.st]})
				if live(x.st) {
					tile.Sub = x.name + " · " + stateWords[x.st]
				}
			}
			back := 0
			each(it.frame, func(x *node) { back += x.rej })
			if back > 0 {
				tile.Back = fmt.Sprintf("↺%d", back)
			}
		}
		t.Tiles = append(t.Tiles, tile)
	}
	return t
}

// tileLabel is an item's label on its tile: #900 for a whole number.
func tileLabel(label string) string {
	if _, err := strconv.Atoi(label); err == nil {
		return "#" + label
	}
	return clip(label, 22)
}

// pinnedOn says the stop a person pinned is n, or its item it when it is
// not nil.
func (b *builder) pinnedOn(n *node, it *item) bool {
	f := b.focus
	return f != nil && f.at != nil && f.at.n == n && f.at.it == it
}

// href is the page's address with the stop whose loop path is pin pinned
// and the question ask turned to.
func (b *builder) href(pin, ask string) string {
	q := url.Values{}
	if pin != "" {
		q.Set("pin", pin)
	}
	if ask != "" {
		q.Set("q", ask)
	}
	if len(q) == 0 {
		return "./"
	}
	return "?" + q.Encode()
}

// timeLine is what the page says of time.
func (b *builder) timeLine() TimeLine {
	var tl TimeLine
	tl.Elapsed = b.clockOf(b.elapsed, !b.ended && !b.Over && !b.start.IsZero())
	if w := b.waited(); w > 0 || b.waits.anyOpen() && !b.Over {
		c := b.clockOf(w, b.waits.anyOpen() && !b.ended && !b.Over)
		tl.Waited = &c
		tl.WaitedNote = "measured while this page was open"
		if b.late() {
			tl.WaitedNote += ", which was after the run started: waits before that are not known"
		}
	}
	if b.late() {
		tl.Late = "This page began following the run after it started, so it may know less of what came before: earlier passes and sent-back counts only as far as the run's record keeps them, and none of the time the run waited for you before then."
	}
	tl.Queue = b.queue()
	if b.ended {
		tl.Done, tl.Head, tl.Kind = true, "Run time "+spanWords(b.elapsed), ""
		return tl
	}
	if b.Over {
		tl.Head, tl.Kind = "No longer following the run", ""
		return tl
	}
	if b.focus != nil && b.focus.leaf != nil && b.focus.leaf.st != stRunning && !slices.ContainsFunc(b.tree.leaves, func(x leaf) bool { return x.n.st == stRunning }) {
		tl.Stopped = true
	}
	b.estimate(&tl)
	return tl
}

// queue is how many steps wait for a slot of each limit, from the limits'
// totals: no event names the steps that wait.
func (b *builder) queue() string {
	var parts []string
	for _, key := range sortedKeys(b.run.Limits) {
		l := b.run.Limits[key]
		if l.Waiting == nil || *l.Waiting == 0 {
			continue
		}
		p := fmt.Sprintf("%d waiting for a %s slot", *l.Waiting, key)
		if l.Max > 0 {
			p += fmt.Sprintf(" (%d at once)", l.Max)
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " · ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// summary is what the page says of a run that ended.
func (b *builder) summary() *Summary {
	s := &Summary{}
	line := "Took " + spanWords(b.elapsed)
	if w := b.waited(); w > 0 {
		line += ", of which you were waited on for " + spanWords(w)
	}
	s.Lines = append(s.Lines, line+".")
	for _, n := range b.root.nodes {
		switch {
		case len(n.items) > 1:
			s.Lines = append(s.Lines, fmt.Sprintf("%s: %d of %d items passed.", n.name, itemsPassed(n.items), len(n.items)))
		case n.s != nil && n.s.Loops > 1 && !gate(n.d.Kind, n.s):
			s.Lines = append(s.Lines, fmt.Sprintf("%s ran %d rounds.", n.name, n.s.Loops))
		}
		if n.rej > 0 {
			s.Lines = append(s.Lines, fmt.Sprintf("%s sent the run back %s%s.", n.name, atLeast(n.more), times(n.rej)))
		}
	}
	exit := b.run.Exit
	if exit == nil {
		exit = b.Exit
	}
	if exit != nil {
		s.Lines = append(s.Lines, fmt.Sprintf("Exit %d.", *exit))
	}
	for _, name := range sortedKeys(b.run.Outputs) {
		out := Output{Name: name, Value: textOf(b.run.Outputs[name])}
		if out.Prose = prose(out.Value); !out.Prose {
			out.Value = clip(out.Value, 160)
		}
		s.Outputs = append(s.Outputs, out)
	}
	return s
}

// title is the tab's title: what the run does, then the run's title, else
// the looprail's name, as the Expert page's tab.
func (b *builder) title(v View) string {
	name := v.Head.Title
	if name == "" {
		name = v.Looprail
	}
	if name == "" {
		name = "looprail"
	}
	switch {
	case v.End != "":
		return map[string]string{"passed": "Passed", "failed": "Failed", "cancelled": "Cancelled", "interrupted": "Interrupted"}[v.End] + " · " + name
	case v.Needs > 0:
		return "Needs you · " + name
	case b.focus != nil && b.focus.leaf != nil:
		return b.focus.leaf.name + " · " + name
	}
	return name
}

// firstClause is the first clause of a description, which a line holds,
// as plain text.
func firstClause(s string) string {
	s = firstPlain(s)
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	return s
}

// clip cuts s to n runes, at a word when it can.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n-1])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}
