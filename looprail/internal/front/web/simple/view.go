package simple

import (
	"fmt"
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Input is what the page is drawn from: the model of the run, and what the
// server knows beside it.
type Input struct {
	Run *model.Run
	Now time.Time
	// Waits is what the page saw happen; nil when it saw nothing.
	Waits *Waits
	// Pin is the loop path of the step or item a person pinned, empty when
	// none is.
	Pin string
	// Lines are the last lines each step wrote in its run now, by its name
	// in the events, as the server read them from its logs; nil when it
	// read none. The Steps panel shows those of a running step.
	Lines map[string][]Line
	// Over says the page stopped following the run: Exit says how it ended,
	// nil when it stopped without an end, and Left why.
	Over bool
	Exit *int
	Left string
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
	// Retitle says the server takes a title a person sets on the page.
	Retitle bool
	// Open is the header's sections the page's address opens, as its
	// open names them: slots, inputs and now, comma-separated.
	Open string
	// View is the view of the page: ViewGen draws the Gen view of a run
	// with an operator, in place of the stack and the Steps panel, when Gen
	// is set.
	View string
	// Gen is the flag features.gen of the process that serves the page:
	// off, the page offers no Gen view, and ViewGen draws the Simple page,
	// even for a run that recorded reports.
	Gen bool
	// Agents are what each agent step's log says, by its name in the
	// events, and Decisions the questions the run asked that were answered,
	// oldest first, as the server read them from the run's records: the
	// Gen view's agent card, stall rows and decisions read them. QuietOK
	// and RedrawEvery are the settings gen.quiet_ok_minutes and
	// gen.redraw_every_minutes of the process that serves the page, zero
	// for their defaults.
	Agents      map[string]*gen.Activity
	Decisions   []Decision
	QuietOK     time.Duration
	RedrawEvery time.Duration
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
	// RunBar is the header's run bar: the state, the slots and the totals.
	RunBar RunBar
	Layers []Layer
	// Asking is what the page announces when it changes: the words of the
	// request that keeps the run from starting, as the Now strip shows
	// them, or else what the latest open request asks. Its requests show
	// in the Expert page's modals, which the page's scripts draw.
	Asking  string
	Time    TimeLine
	Summary *Summary
	// Details is the Run details card and the header's input chips, nil
	// when the run has neither inputs nor state.
	Details *Details
	// Steps is the Steps panel of the stop a person pinned, nil while none
	// is.
	Steps *StepDetail
	// Operator is the run's operator, nil when the run has none.
	Operator *Presence
	// Gen is the Gen view, nil on the Simple page, for a run with no
	// operator, and while the flag features.gen is off.
	Gen *Gen
	// OffersGen says the selector has a Gen entry: the flag features.gen
	// is on, and the run has an operator.
	OffersGen bool
	// KeepsState says the run's looprail, or one it runs, declares state,
	// and Changes counts the changes the run made to it: the selector of
	// the views offers State then, with the count.
	KeepsState bool
	Changes    int
	// Auto is the address that releases a pin, empty while none is.
	Auto               string
	Version, UpdateURL string
	// Open is the header's sections that start open.
	Open Open
}

// Open is which sections of the header are open; each folds otherwise.
type Open struct {
	Slots, Inputs, Now bool
}

// openOf is the sections the comma-separated list names open.
func openOf(list string) Open {
	var o Open
	for s := range strings.SplitSeq(list, ",") {
		switch s {
		case "slots":
			o.Slots = true
		case "inputs":
			o.Inputs = true
		case "now":
			o.Now = true
		}
	}
	return o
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
	// Waits are the wait steps that wait on their condition, listed apart
	// from what the run asks a person, which no answer ends.
	Waits []WaitRow
}

// WaitRow is a wait step that waits on its condition: Href pins it, Words
// says what it waits for and Facts the rest, as waitFacts words them.
type WaitRow struct {
	Name, Href, Words, Facts string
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
	// Name and Words are an item's whole label and its state, which name
	// its cell to a screen reader, as a stop's.
	Name, Words string
	Current     bool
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
	// Name and Words are the item's whole label and its state, which name
	// the tile to a screen reader, as a stop's.
	Name, Words       string
	Dots              []Cell
	Selected, Current bool
}

// Summary is what the page says once the run ended. The run's outputs
// are in the Expert page's Outputs modal, which the page carries.
type Summary struct {
	Lines []string
}

// Most tiles the items card draws; more are a strip of cells.
const mostTiles = 12

// builder builds the view from an Input, with the snapshot of the run
// progress reads.
type builder struct {
	Input
	run     *model.Run
	snap    *progress.Snapshot
	tree    *progress.Tree
	root    *progress.Frame
	focus   *progress.Focus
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
	b.snap = progress.New(b.run, b.waits.Waits, b.now, progress.Options{Pin: in.Pin, Ended: in.Over && in.Exit != nil})
	b.tree, b.root, b.focus = b.snap.Tree, b.snap.Root, b.snap.Focus
	b.start, b.elapsed, b.ended = b.snap.Start, b.snap.Elapsed, b.snap.Ended
	v := View{Version: in.Version, UpdateURL: in.UpdateURL, Open: openOf(in.Open)}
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
	v.Now.Waits = b.waitRows(v.End)
	v.RunBar = b.runBar(&v)
	v.Operator = b.presence(&v)
	v.KeepsState, v.Changes = b.keepsState(), b.changes()
	v.Bar = b.bar()
	v.OffersGen = in.Gen && v.Operator != nil
	if in.View == ViewGen && v.OffersGen {
		v.Gen = b.genOf(&v)
	}
	if v.Gen == nil {
		v.Layers = b.layers()
		v.Steps = b.steps()
	}
	v.Details = b.details()
	if in.Pin != "" && b.focus != nil && b.focus.Pinned {
		v.Auto = b.href("")
	}
	v.Asking = b.asking()
	v.Time = b.timeLine()
	if b.ended {
		v.Summary = b.summary()
	}
	v.Title = b.title(v)
	v.Favicon = template.URL(runIcon(v.Icon))
	return v
}

// Text is what the status bar says, as one line of plain words: the Now
// strip's sentence with its counts and pause, what it says under it, the
// wait steps it lists and the estimate, in the order the strip shows them.
// The MCP server's progress notifications say it.
func (v View) Text() string {
	n := v.Now
	sentence := []string{n.Name}
	for _, s := range []string{n.Verb, n.Counts, n.Pause} {
		if s != "" {
			sentence = append(sentence, s)
		}
	}
	parts := []string{strings.Join(sentence, " ")}
	add := func(s string) {
		if s != "" {
			parts = append(parts, s)
		}
	}
	add(n.Sub)
	if n.Where != "" {
		add("in " + n.Where)
	}
	add(n.Others)
	add(n.Note)
	for _, w := range n.Waits {
		row := w.Name + " " + w.Words
		if w.Facts != "" {
			row += " (" + w.Facts + ")"
		}
		add(row)
	}
	add(v.Time.Head)
	return strings.Join(parts, " · ")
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
	return events.EndOf(b.run.End, exit)
}

// late says the page began following the run after the run started.
func (b *builder) late() bool { return b.snap.Late() }

// waited is how long the run waited for a person, as the page saw it.
func (b *builder) waited() time.Duration { return b.snap.Waited() }

// now1 is the Now strip.
func (b *builder) now1(v *View) Now {
	var n Now
	if !b.Over {
		n.Pause = b.run.Pause
	}
	switch end := v.End; {
	case end != "":
		v.Icon, n.Class = end, end
		n.Name = map[string]string{events.EndPassed: "Finished: passed", events.EndFailed: "Stopped after a failure",
			events.EndCancelled: "Cancelled", events.EndInterrupted: "Interrupted"}[end]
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
	case b.focus != nil && b.focus.Leaf == nil && b.focus.At != nil && (b.focus.At.Item == nil || b.focus.At.Item.Frame == nil):
		b.pinnedNow(v, &n)
	case b.loose() != nil && (b.focus == nil || b.focus.Leaf == nil || !progress.Live(b.focus.Leaf.St)):
		v.Icon, n.Class = icons.Waiting, "blocked"
		n.Name, n.Verb = "The run", "is asking you"
		n.Sub = text.Clip(firstPlain(b.loose().Ask), 110)
	case b.focus == nil || b.focus.Leaf == nil:
		v.Icon = icons.Running
		n.Name = "Starting"
		if b.run.State == events.RunRunning && len(b.tree.Leaves) > 0 {
			n.Name = "Between steps"
			if b.focus != nil {
				n.Where = crumb(b.focus.Chain)
			}
		}
		if b.focus != nil && b.focus.Pinned {
			n.Name, n.Where = "Nothing runs in this item now", crumb(b.focus.Chain)
		}
		n.Sub = text.Clip(firstClause(v.Description), 120)
	default:
		b.stepNow(v, &n)
	}
	n.Icon = inlineIcon(v.Icon)
	return n
}

// waitRows are the steps of the run that wait on their condition, in rail
// order, while the run goes and the page follows it.
func (b *builder) waitRows(end string) []WaitRow {
	if b.Over || end != "" {
		return nil
	}
	var out []WaitRow
	for _, l := range b.tree.Leaves {
		n := l.Node
		if n.St != progress.Waiting || n.W == nil {
			continue
		}
		name := n.Name
		if len(l.Chain) > 0 {
			name = crumb(append(slices.Clone(l.Chain), progress.Link{Node: n}))
		}
		out = append(out, WaitRow{Name: name, Href: b.href(n.Loop), Words: waitWords(n.W), Facts: strings.Join(waitFacts(n.W, b.now), " · ")})
	}
	return out
}

// blocker is the open request that keeps the run from starting: the offer
// to update, the confirmation, the inputs, the checkpoint question or the
// sign-in to the MCP servers.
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

// asking is what the page announces: the words of the request that keeps
// the run from starting, with a proceed's reason after them, or else what
// the latest open request asks. It is empty once the page stops following
// the run.
func (b *builder) asking() string {
	if r := b.blocker(); r != nil {
		w := startWords(r)
		if r.Kind == model.KindProceed {
			if why := firstPlain(r.Why); why != "" {
				w += " " + why
			}
		}
		return text.Clip(w, 160)
	}
	if n := len(b.run.Requests); n > 0 && !b.Over {
		return text.Clip(firstPlain(b.run.Requests[n-1].Ask), 160)
	}
	return ""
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
	case model.KindAuthorize:
		if r.Authorize != nil && len(r.Authorize.Harnesses) > 0 {
			return "Sign in to the run's agent harnesses"
		}
		return "Sign in to the run's MCP servers"
	}
	return "Proceed although it changed?"
}

// stepNow is the Now strip of a run at a step.
func (b *builder) stepNow(v *View, n *Now) {
	f, l := b.focus, b.focus.Leaf
	v.Icon = icons.Running
	n.Name, n.Shape = l.Name, mini(l.D.Kind, 30)
	var counts []string
	if f.Tiles != nil && f.Tiles.Item != nil {
		counts = append(counts, f.Tiles.Item.Name)
	}
	if len(l.Items) > 1 {
		counts = append(counts, fmt.Sprintf("%d of %d items finished", progress.ItemsPassed(l.Items), len(l.Items)))
	}
	for _, k := range f.Chain {
		if k.Node.S != nil && k.Node.S.Loops > 1 {
			counts = append(counts, fmt.Sprintf("%s round %d", k.Node.Name, k.Node.S.Loops))
		}
	}
	if l.S != nil && l.S.Loops > 1 && !progress.Gate(l.D.Kind, l.S) {
		counts = append(counts, fmt.Sprintf("round %d", l.S.Loops))
	}
	if r, more := progress.SentBack(f.Frame.Nodes); r > 0 {
		counts = append(counts, "sent back "+atLeast(more)+times(r))
	}
	counts = append(counts, b.stepOf(l, f.Chain)...)
	n.Counts = strings.Join(counts, " · ")
	n.Sub = text.Clip(firstClause(l.D.Description), 110)
	n.Where = crumb(f.Chain)
	if f.Others > 0 && !f.Pinned {
		n.Others = fmt.Sprintf("and %d more running", f.Others)
	}
	switch l.St {
	case progress.Asking:
		n.Verb = "is asking you"
	case progress.Failed:
		n.Verb = "failed and asks what to do"
	case progress.Waiting:
		n.Verb = "is " + waitWords(l.W)
		if l.W != nil && l.W.Since != nil {
			n.Sub = "Waiting " + inWords(b.now.Sub(*l.W.Since)) + " so far; it goes on once its condition holds, and no answer ends it."
		}
	}
	if l.St != progress.Asking && l.St != progress.Failed {
		return
	}
	if slices.ContainsFunc(b.tree.Leaves, func(x progress.Leaf) bool { return x.Node.St == progress.Running }) {
		n.Class, n.Note = "partly", "Other steps still run; this one waits for you."
		return
	}
	v.Icon, n.Class = icons.Waiting, "blocked"
}

// stepOf is where the run is among its own steps: step n of m, or how
// many are done when several run at once, or the step that holds nearly
// all of the run's time so far.
func (b *builder) stepOf(l *progress.Node, chain []progress.Link) []string {
	top := l
	if len(chain) > 0 {
		top = chain[0].Node
	}
	nodes := b.root.Nodes
	running := 0
	for _, n := range nodes {
		if progress.Live(n.St) {
			running++
		}
	}
	if since := progress.Started(top); !since.IsZero() && b.elapsed >= time.Minute && float64(b.now.Sub(since)) > 0.9*float64(b.elapsed) {
		if top == l {
			return []string{"for " + inWords(b.now.Sub(since))}
		}
		return []string{"in " + top.Name + " for " + inWords(b.now.Sub(since))}
	}
	if running > 1 {
		return []string{fmt.Sprintf("%d of %d steps done", progress.PassedCount(nodes), len(nodes))}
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
	for _, n := range b.root.Nodes {
		seg := Seg{Class: segClass(n.St), Title: n.Name + " · " + stateWords[n.St]}
		cols = append(cols, width(n))
		switch {
		case n.Hatch:
			seg.Class += " hatch"
			seg.Title = n.Name + " · list not known yet · set by " + n.Src
			bar.Notes = append(bar.Notes, n.Name+": list not known yet · set by "+n.Src)
		case len(n.Items) > 1:
			for _, it := range n.Items {
				seg.Cells = append(seg.Cells, Cell{Class: segClass(it.St), Title: it.Name + " · " + stateWords[it.St]})
			}
		}
		bar.Segs = append(bar.Segs, seg)
	}
	bar.Cols = template.CSS("grid-template-columns:" + strings.Join(cols, " "))
	bar.Arcs = b.arcs(b.root.Nodes)
	return bar
}

// width is how wide a step is on a rail or the bar: a looprail step twice
// a step's.
func width(n *progress.Node) string {
	if n.D.Kind == spec.KindLooprail || len(n.Items) > 1 {
		return "2fr"
	}
	return "1fr"
}

func weight(n *progress.Node) float64 {
	if width(n) == "2fr" {
		return 2
	}
	return 1
}

// segClass is how a state draws on the bar: travelled, the current step,
// an open question, a failure that asks, or ahead.
func segClass(st string) string {
	switch st {
	case progress.Passed, progress.Skipped, progress.Sent:
		return "done"
	case progress.Running, progress.Open:
		return "cur"
	case progress.Asking:
		return "cur ask"
	case progress.Waiting:
		return "wait"
	case progress.Failed:
		return "bad"
	case progress.Stopped:
		return "stopped"
	}
	return "ahead"
}

// arcs are the ways back of the gates of nodes that sent the run back.
func (b *builder) arcs(nodes []*progress.Node) []Arc {
	var total float64
	centre := make([]float64, len(nodes))
	for i, n := range nodes {
		centre[i] = total + weight(n)/2
		total += weight(n)
	}
	var arcs []Arc
	for gi, g := range nodes {
		if g.D.OnFail == "" || g.Rej == 0 {
			continue
		}
		ti := slices.IndexFunc(nodes, func(n *progress.Node) bool { return n.D.Step == g.D.OnFail })
		if ti < 0 || ti >= gi {
			continue
		}
		left, right := centre[ti]/total*100, centre[gi]/total*100
		label := "sent back " + atLeast(g.More) + times(g.Rej)
		if g.Max > 0 {
			label += fmt.Sprintf(" (max %d)", g.Max)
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
	var sel *progress.Node
	if f != nil {
		sel = f.Leaf
		if len(f.Chain) > 0 {
			sel = f.Chain[0].Node
		} else if sel == nil && f.At != nil {
			sel = f.At.Node
		}
	}
	out := []Layer{{Level: 1, Head: "Run", Title: b.run.Design.Looprail,
		Counts: fmt.Sprintf("%d of %d steps passed", progress.PassedCount(b.root.Nodes), len(b.root.Nodes)), Rail: b.rail(b.root, sel)}}
	if f == nil {
		return out
	}
	each := b.snap.EachStep()
	if f.Pinned && each == nil {
		// With no items card, the run card carries the "auto" link.
		out[0].Auto = b.href("")
	}
	if each != nil {
		var on *progress.Item
		if f.Tiles != nil {
			on = f.Tiles.Item
		}
		l := Layer{Level: 2, Head: "Items", Title: each.Name, Tiles: b.tiles(each, on),
			Counts: fmt.Sprintf("%d of %d passed", progress.ItemsPassed(each.Items), len(each.Items))}
		if each.S != nil && each.S.Loops > 1 {
			l.Counts += fmt.Sprintf(" · round %d", each.S.Loops)
		}
		if f.Pinned {
			l.Auto = b.href("")
		}
		if slices.ContainsFunc(each.Items, func(it *progress.Item) bool { return it.St == progress.Asking || it.St == progress.Failed }) {
			l.Class = "amber"
		}
		out = append(out, l)
	}
	if len(f.Chain) > 0 {
		on := f.Leaf
		if on == nil && f.At != nil && f.At.Own() == nil {
			on = f.At.Node
		}
		l := Layer{Level: 3, Head: "Now in", Title: crumb(f.Chain), Rail: b.rail(f.Frame, on),
			Counts: fmt.Sprintf("%d of %d steps passed", progress.PassedCount(f.Frame.Nodes), len(f.Frame.Nodes))}
		if f.Leaf == nil && !f.Pinned {
			l.Note = "Nothing runs here now"
		}
		if f.Leaf != nil {
			l.Class = "st-" + f.Leaf.St
			l.Note = f.Leaf.Name + " " + nodeWords(f.Leaf)
			if since := progress.Started(f.Leaf); !since.IsZero() && progress.Live(f.Leaf.St) {
				l.Note += " for " + inWords(b.now.Sub(since))
			}
		}
		out = append(out, l)
	}
	return out
}

// rail draws a frame's steps as stops, sel marked as the one the focus is
// on or goes through.
func (b *builder) rail(f *progress.Frame, sel *progress.Node) *Rail {
	r := &Rail{Arcs: b.arcs(f.Nodes)}
	var cols []string
	for i, n := range f.Nodes {
		cols = append(cols, width(n))
		s := Stop{Class: "st-" + n.St, Label: n.Name, Shape: mini(n.D.Kind, 18), In: edge(n), Out: "ahead"}
		if i+1 < len(f.Nodes) {
			s.Out = edge(f.Nodes[i+1])
		}
		if progress.Live(n.St) {
			s.Class += " is-active"
		}
		if n == sel {
			s.Class += " sel"
		}
		s.Title = n.Name + " · " + stateWords[n.St]
		if d := firstClause(n.D.Description); d != "" {
			s.Title += " · " + text.Clip(d, 90)
		}
		s.Loop, s.Words, s.Current = n.Loop, stateWords[n.St], b.pinnedOn(n, nil)
		if !f.Design {
			s.Href = b.href(n.Loop)
		}
		switch {
		case n.Hatch:
			s.Hatch = true
			r.Notes = append(r.Notes, n.Name+": list not known yet · set by "+n.Src)
		case len(n.Items) > 1:
			for _, it := range n.Items[:min(len(n.Items), 10)] {
				s.Cells = append(s.Cells, Cell{Class: segClass(it.St)})
			}
			s.Extra = fmt.Sprintf("%d/%d", progress.ItemsPassed(n.Items), len(n.Items))
		case n.Frame != nil:
			s.Extra = fmt.Sprintf("%d of %d steps", progress.PassedCount(n.Frame.Nodes), len(n.Frame.Nodes))
		case n.S != nil && n.S.Loops > 1 && !progress.Gate(n.D.Kind, n.S):
			s.Extra = fmt.Sprintf("round %d", n.S.Loops)
		}
		r.Stops = append(r.Stops, s)
	}
	r.Cols = template.CSS("grid-template-columns:" + strings.Join(cols, " "))
	return r
}

// edge is how the track into a step draws: travelled, hot into a step
// that goes now, or ahead.
func edge(n *progress.Node) string {
	switch n.St {
	case progress.Pending, progress.Again:
		return "ahead"
	case progress.Passed, progress.Skipped, progress.Sent, progress.Stopped:
		return "done"
	}
	return "hot"
}

// tiles draws the items of n, on the one the focus goes into.
func (b *builder) tiles(n *progress.Node, on *progress.Item) *Tiles {
	t := &Tiles{}
	if len(n.Items) > mostTiles {
		for _, it := range n.Items {
			t.Cells = append(t.Cells, Cell{Class: segClass(it.St), Title: it.Name + " · " + stateWords[it.St], Href: b.href(it.Loop), Current: b.pinnedOn(n, it),
				Name: it.Name, Words: stateWords[it.St]})
		}
		return t
	}
	for _, it := range n.Items {
		tile := Tile{Label: tileLabel(it.Label), Class: "st-" + it.St, Title: it.Name + " · " + stateWords[it.St], Selected: it == on,
			Href: b.href(it.Loop), Loop: it.Loop, Current: b.pinnedOn(n, it), Name: it.Name, Words: stateWords[it.St]}
		tile.Sub = itemWords(it)
		if it.Frame != nil {
			for _, x := range it.Frame.Nodes {
				tile.Dots = append(tile.Dots, Cell{Class: segClass(x.St), Title: x.Name + " · " + stateWords[x.St]})
				if progress.Live(x.St) {
					tile.Sub = x.Name + " · " + stateWords[x.St]
				}
			}
			back := 0
			progress.Each(it.Frame, func(x *progress.Node) { back += x.Rej })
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
	return text.Clip(label, 22)
}

// pinnedOn says the stop a person pinned is n, or its item it when it is
// not nil.
func (b *builder) pinnedOn(n *progress.Node, it *progress.Item) bool {
	f := b.focus
	return f != nil && f.At != nil && f.At.Node == n && f.At.Item == it
}

// href is the page's address with the stop whose loop path is pin pinned
// and the question ask turned to. With neither it is the Simple page's
// own address, simple: ./ is the first page, which can be the Expert page.
func (b *builder) href(pin string) string {
	q := url.Values{}
	if pin != "" {
		q.Set("pin", pin)
	}
	if len(q) == 0 {
		return "simple"
	}
	return "?" + q.Encode()
}

// timeLine is what the page says of time.
func (b *builder) timeLine() TimeLine {
	var tl TimeLine
	tl.Elapsed = b.clockOf(b.elapsed, !b.ended && !b.Over && !b.start.IsZero())
	if w := b.waited(); w > 0 || b.waits.AnyOpen() && !b.Over {
		c := b.clockOf(w, b.waits.AnyOpen() && !b.ended && !b.Over)
		tl.Waited = &c
		tl.WaitedNote = waitedFromStart
		if b.late() {
			tl.WaitedNote = waitedSinceFollowed
		}
	}
	if h := b.snap.Held(); h > 0 || b.waits.AnyHeld() && !b.Over {
		c := b.clockOf(h, b.waits.AnyHeld() && !b.ended && !b.Over)
		tl.Held = &c
	}
	if b.late() {
		tl.Late = "Page joined mid-run; earlier history may be incomplete."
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
	if b.focus != nil && b.focus.Leaf != nil && b.focus.Leaf.St != progress.Running && b.focus.Leaf.St != progress.Waiting && !slices.ContainsFunc(b.tree.Leaves, func(x progress.Leaf) bool { return x.Node.St == progress.Running }) {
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
	for _, n := range b.root.Nodes {
		switch {
		case len(n.Items) > 1:
			s.Lines = append(s.Lines, fmt.Sprintf("%s: %d of %d items passed.", n.Name, progress.ItemsPassed(n.Items), len(n.Items)))
		case n.S != nil && n.S.Loops > 1 && !progress.Gate(n.D.Kind, n.S):
			s.Lines = append(s.Lines, fmt.Sprintf("%s ran %d rounds.", n.Name, n.S.Loops))
		}
		if n.Rej > 0 {
			s.Lines = append(s.Lines, fmt.Sprintf("%s sent the run back %s%s.", n.Name, atLeast(n.More), times(n.Rej)))
		}
	}
	exit := b.run.Exit
	if exit == nil {
		exit = b.Exit
	}
	if exit != nil {
		s.Lines = append(s.Lines, fmt.Sprintf("Exit %d.", *exit))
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
		return map[string]string{events.EndPassed: "Passed", events.EndFailed: "Failed", events.EndCancelled: "Cancelled", events.EndInterrupted: "Interrupted"}[v.End] + " · " + name
	case v.Needs > 0:
		return "Needs you · " + name
	case b.focus != nil && b.focus.Leaf != nil:
		return b.focus.Leaf.Name + " · " + name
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

// stateWords are the words of each state.
var stateWords = map[string]string{
	progress.Pending: "not started", progress.Running: "running", progress.Asking: "asks you", progress.Failed: "failed, asks you",
	progress.Sent: "sent back", progress.Stopped: "failed", progress.Passed: "passed", progress.Skipped: "skipped",
	progress.Again: "will run again", progress.Open: "not finished", progress.Waiting: "waiting",
}

// crumb is the way down chain, as outer · item 2 of 3 · 900 › inner, each
// item named when its step has two items or more.
func crumb(chain []progress.Link) string {
	parts := make([]string, 0, len(chain))
	for _, k := range chain {
		p := k.Node.Name
		if k.Item != nil && len(k.Node.Items) > 1 {
			p += " · " + k.Item.Name
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " › ")
}
