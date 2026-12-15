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
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// ViewGen is the value of the Simple page's view that draws the Gen view,
// as its address simple?view=gen says.
const ViewGen = "gen"

// GenURL is the address of the Gen view, beside the Simple page's.
const GenURL = "simple?view=" + ViewGen

// Gen is the Gen view of a run with an operator: the run drawn as live
// visuals, every one by rule from the run, with or without a report, and
// the operator's report as a caption on them: a headline, one sentence of
// why, the lens and focus the view opens on, labels for steps and a few
// stickers pinned on parts of the run. Top to bottom: what asks a person,
// the hero, the lens, a card per live step, the totals and what changed
// since the report, every step folded, and the components of an older
// report. The header, the run's state and its controls are the page's own,
// around it.
type Gen struct {
	Hero Hero
	// Attention are the rows of what asks a person, at most mostAttention,
	// with the count of the rest; none while nothing asks.
	Attention []AttRow
	AttMore   int
	// Lens is the lens drawn, Tabs the links to each.
	Lens string
	Tabs []LensTab
	// The lens drawn: one of them is set.
	Flow  *Flow
	Items *ItemFlow
	Time  *Spend
	Attn  *AttnLens
	// Cards are the live steps, at most mostCards, CardsMore the rest.
	Cards     []Card
	CardsMore string
	// Tiles are the run's totals, each only when not zero, then Facts, the
	// report's facts shown as tiles, then Since, what changed since the
	// report.
	Tiles []StatTile
	Facts []GenFact
	Since []string
	// Loose are the marks of the report on parts no visual draws, each
	// with that part's live state.
	Loose []Sticker
	// Outline is every step of the run as rows, drawn folded; Body the
	// components of a report written before this view's fourth version.
	Outline []Block
	Body    []Block
	// LiveKey is what the live cards and tiles are, apart from their
	// activity: the page's server sends a change of it at once, and a change
	// of activity alone in batches.
	LiveKey string
}

// Hero is the head of the view: a ring of the run's steps done, the
// headline, the operator's sentence with who wrote it and when, and the
// chips of what goes on. The estimate, the run's clock and the meter are
// the page's own, drawn beside it.
type Hero struct {
	Done, Of int
	Ring     string
	Title    string
	Why      string
	By       string
	Reported bool
	Chips    []Chip
}

// Chip is one short fact of the hero or a row: Class colours it.
type Chip struct {
	Class, Text string
}

// LensTab is the link to one lens: Current says it is drawn, Picked that
// the operator's report picked it.
type LensTab struct {
	Name, Label, Href string
	Current, Picked   bool
}

// AttRow is one row of what asks a person: an open request with its
// Answer button, a gate that sent the run back while its loop is live, or
// steps queued for a slot. Note is the operator's one line on it, from a
// do mark.
type AttRow struct {
	Class string
	Shape template.HTML
	Name  string
	Words string
	Ask   *Asking
	Href  string
	Note  *Sticker
	Marks []Sticker
	// Lines are the last lines of a failed part, on the attention lens.
	Lines []Line
}

// AttnLens is the attention lens: every row of what asks a person, then
// every failed part with its stickers and its last lines.
type AttnLens struct {
	Rows   []AttRow
	Failed []AttRow
	Worry  []string
	Empty  string
}

// Sticker is a mark of the report as the page pins it: its tag and words,
// Stale when its part changed state since the report, and for a mark no
// visual draws, the part's name and live state.
type Sticker struct {
	Tag, Why     string
	Stale        bool
	Where        string
	State, Words string
}

// StatTile is one of the run's totals.
type StatTile struct {
	Label, Value, Sub string
}

// The bounds of the view.
const (
	mostAttention = 5
	mostCards     = 6
	mostItemRows  = 12
)

// The lenses' labels, by name.
var lensLabels = map[string]string{gen.LensFlow: "Flow", gen.LensItems: "Items", gen.LensTime: "Time", gen.LensAttention: "Attention"}

// Who wrote a step's note.
const (
	byOperator = "operator's note"
	byRule     = "written by rule"
)

// genOf is the Gen view of the run, nil when it has no operator.
func (b *builder) genOf(v *View) *Gen {
	op := b.run.Operator
	if op == nil {
		return nil
	}
	var rep gen.Report
	posted := false
	if op.Report != nil {
		if r, err := gen.Parse(op.Report.Report); err == nil {
			rep, posted = r, true
		}
	}
	f := gen.NewFinder(b.snap)
	g := &Gen{}
	d := &genDraw{b: b, f: f, rep: rep, posted: posted, marks: newStickers(f, rep, b), names: namesOf(f, rep)}
	g.Hero = d.hero(v)
	all := d.attention()
	g.Attention = all[:min(len(all), mostAttention)]
	g.AttMore = len(all) - len(g.Attention)
	g.Lens = d.lensOf()
	for _, name := range gen.Lenses {
		g.Tabs = append(g.Tabs, LensTab{Name: name, Label: lensLabels[name], Href: GenURL + "&lens=" + url.QueryEscape(name),
			Current: name == g.Lens, Picked: posted && name == rep.Lens})
	}
	switch g.Lens {
	case gen.LensItems:
		g.Items = d.itemFlow()
	case gen.LensTime:
		g.Time = d.spend()
	case gen.LensAttention:
		g.Attn = d.attnLens(v, all)
	default:
		g.Flow = d.flow()
	}
	g.Cards, g.CardsMore, g.LiveKey = d.cards()
	g.Tiles = d.tiles(v)
	g.Since = d.since()
	dr := drawer{b: b, f: f}
	for _, c := range rep.Body {
		if c.El == gen.ElFacts && c.Show == gen.ShowTiles && !c.Missing {
			g.Facts = append(g.Facts, dr.facts(c.Rows)...)
			continue
		}
		if c.El == gen.ElSteps && d.phased[c.Of] {
			continue
		}
		g.Body = append(g.Body, dr.block(c))
	}
	g.Outline = dr.blocks(f.Uncovered(nil))
	g.Loose = d.marks.loose()
	g.LiveKey += "\x00" + strconv.Itoa(len(g.Tiles)) + "\x00" + strings.Join(g.Since, ",")
	return g
}

// genDraw draws the Gen view of one render: the run, the finder of its
// references, the report and its stickers and names.
type genDraw struct {
	b      *builder
	f      *gen.Finder
	rep    gen.Report
	posted bool
	marks  *stickers
	names  names
	// phased are the frames, by a steps component's of, whose phases the
	// flow lens drew.
	phased map[string]bool
}

// ago says how long ago d was, in whole minutes.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < 2*time.Hour:
		return plural(int(d/time.Minute), "min ago", "min ago")
	}
	return plural(int(d/time.Hour), "h ago", "h ago")
}

// hero is the head of the view.
func (d *genDraw) hero(v *View) Hero {
	b := d.b
	h := Hero{Done: progress.PassedCount(b.root.Nodes), Of: len(b.root.Nodes), Title: v.Head.Title}
	if h.Of > 0 {
		h.Ring = fmt.Sprintf("%d 100", h.Done*100/h.Of)
	} else {
		h.Ring = "0 100"
	}
	if h.Title == "" {
		h.Title = v.Looprail
	}
	if d.posted {
		h.Reported = true
		if d.rep.Title != "" {
			h.Title = d.rep.Title
		}
		h.Why = d.rep.Why
		h.By = "operator · " + ago(b.now.Sub(d.rep.Posted))
	}
	running, failed, rounds := 0, 0, 0
	for _, l := range b.tree.Leaves {
		switch l.Node.St {
		case progress.Running:
			running++
		case progress.Failed, progress.Stopped:
			failed++
		}
	}
	if b.focus != nil {
		for _, k := range b.focus.Chain {
			if k.Node.S != nil && k.Node.S.Loops > 1 {
				rounds = max(rounds, k.Node.S.Loops)
			}
		}
		if l := b.focus.Leaf; l != nil && l.S != nil && l.S.Loops > 1 {
			rounds = max(rounds, l.S.Loops)
		}
	}
	if running > 0 && v.End == "" {
		h.Chips = append(h.Chips, Chip{Class: "st-running", Text: plural(running, "running", "running")})
	}
	if v.Needs > 0 {
		h.Chips = append(h.Chips, Chip{Class: "st-asking", Text: plural(v.Needs, "asks you", "ask you")})
	}
	if rounds > 1 && v.End == "" {
		h.Chips = append(h.Chips, Chip{Class: "st-sent", Text: "on round " + strconv.Itoa(rounds)})
	}
	if failed > 0 {
		h.Chips = append(h.Chips, Chip{Class: "st-failed", Text: plural(failed, "failed", "failed")})
	}
	if v.End == "" {
		for _, n := range b.root.Nodes {
			if n.St == progress.Pending {
				h.Chips = append(h.Chips, Chip{Class: "st-pending", Text: "next: " + d.names.of(n, nil, n.Name)})
				break
			}
		}
	}
	return h
}

// lensOf is the lens drawn: the address's, else the report's, else the
// rule's: attention while a request is open or a failure asks with
// nothing else live, items while a for_each step has mostLiveItems or more
// items live, time once the run ended, and flow otherwise.
func (d *genDraw) lensOf() string {
	if slices.Contains(gen.Lenses, d.b.Lens) {
		return d.b.Lens
	}
	if d.posted && slices.Contains(gen.Lenses, d.rep.Lens) {
		return d.rep.Lens
	}
	return d.ruleLens()
}

// mostLiveItems is how many live items of a for_each step make the items
// lens the rule's.
const mostLiveItems = 8

func (d *genDraw) ruleLens() string {
	b := d.b
	asks := !b.Over && len(b.run.Requests) > 0
	running := slices.ContainsFunc(b.tree.Leaves, func(l progress.Leaf) bool { return l.Node.St == progress.Running })
	failed := slices.ContainsFunc(b.tree.Leaves, func(l progress.Leaf) bool { return l.Node.St == progress.Failed })
	switch {
	case (asks || failed) && !running:
		return gen.LensAttention
	case b.ended || b.Over:
		return gen.LensTime
	}
	if n := busiestEach(b.root); n != nil && liveItems(n) >= mostLiveItems {
		return gen.LensItems
	}
	return gen.LensFlow
}

// busiestEach is the for_each step of the run, at any depth, with the most
// live items, nil when none has one.
func busiestEach(root *progress.Frame) *progress.Node {
	var best *progress.Node
	progress.Each(root, func(n *progress.Node) {
		if len(n.Items) > 1 && liveItems(n) > 0 && (best == nil || liveItems(n) > liveItems(best)) {
			best = n
		}
	})
	return best
}

func liveItems(n *progress.Node) int {
	k := 0
	for _, it := range n.Items {
		if progress.Live(it.St) {
			k++
		}
	}
	return k
}

// attention are the rows of what asks a person: each open request, a do
// mark on it or its step as its note, then each gate that sent the run
// back while its loop is live, then the steps queued for a slot. None
// once the run is over.
func (d *genDraw) attention() []AttRow {
	b := d.b
	if b.Over {
		return nil
	}
	var out []AttRow
	for _, r := range b.run.Requests {
		a := asking(r)
		if a.Words == "" {
			a.Words = startWords(r)
		}
		row := AttRow{Class: "st-asking", Ask: a, Name: "the run"}
		if a.Fail {
			row.Class = "st-failed"
		}
		n, chain := b.find(r.Step)
		var item *progress.Item
		if n != nil {
			row.Shape = mini(n.D.Kind, 18)
			row.Name = d.names.of(n, nil, n.Name)
			if len(chain) > 0 {
				row.Name = crumb(chain) + " › " + row.Name
			}
			if r.Item != nil && *r.Item < len(n.Items) {
				item = n.Items[*r.Item]
				row.Name += " · " + item.Name
			}
			if l := links(n.Loop); l != nil {
				row.Href = l.Simple
			}
		} else if r.Step != "" {
			row.Name = r.Step
		}
		marks := d.marks.request(r.ID)
		if n != nil {
			marks = append(marks, d.marks.node(n)...)
			if item != nil {
				marks = append(marks, d.marks.item(item)...)
			}
		}
		for _, m := range marks {
			if m.Tag == gen.TagDo && row.Note == nil {
				row.Note = &m
				continue
			}
			row.Marks = append(row.Marks, m)
		}
		out = append(out, row)
	}
	progress.Each(b.root, func(n *progress.Node) {
		if !gen.SendsBack(n) || n.Rej == 0 || !loopLive(b.root, n) {
			return
		}
		words := "sent the run back " + atLeast(n.More) + times(n.Rej)
		if n.S != nil {
			words += " · round " + strconv.Itoa(max(n.S.Loops, 1))
			if n.Max > 0 {
				words += " of at most " + strconv.Itoa(n.Max)
			}
		}
		row := AttRow{Class: "st-sent", Shape: mini(n.D.Kind, 18), Name: d.names.of(n, nil, n.Name), Words: words, Marks: d.marks.node(n)}
		if l := links(n.Loop); l != nil {
			row.Href = l.Simple
		}
		out = append(out, row)
	})
	if q := b.queue(); q != "" {
		out = append(out, AttRow{Class: "st-pending", Name: "queued", Words: q})
	}
	return out
}

// loopLive says the frame that holds n runs something now: the loop its
// send-back opened is live.
func loopLive(root *progress.Frame, n *progress.Node) bool {
	var in *progress.Frame
	var look func(f *progress.Frame)
	look = func(f *progress.Frame) {
		for _, x := range f.Nodes {
			if in != nil {
				return
			}
			if x == n {
				in = f
				return
			}
			if x.Frame != nil {
				look(x.Frame)
			}
			for _, it := range x.Items {
				if it.Frame != nil {
					look(it.Frame)
				}
			}
		}
	}
	look(root)
	return in != nil && slices.ContainsFunc(in.Nodes, func(x *progress.Node) bool { return progress.Live(x.St) })
}

// attnLens is the attention lens: the rows in full, then every failed part
// with its stickers and its last lines, and the operator's worries.
func (d *genDraw) attnLens(v *View, rows []AttRow) *AttnLens {
	b := d.b
	a := &AttnLens{Rows: rows}
	for _, l := range b.tree.Leaves {
		n := l.Node
		if n.St != progress.Failed && n.St != progress.Stopped {
			continue
		}
		name := d.names.of(n, nil, n.Name)
		if len(l.Chain) > 0 {
			name = crumb(l.Chain) + " › " + name
		}
		row := AttRow{Class: "st-" + n.St, Shape: mini(n.D.Kind, 18), Name: name, Words: nodeWords(n), Marks: d.marks.node(n), Lines: lastLines(b.Lines[n.Key], nil)}
		if len(row.Lines) > 4 {
			row.Lines = row.Lines[len(row.Lines)-4:]
		}
		if n.S != nil && n.S.Error != "" {
			row.Lines = append(row.Lines, Line{Kind: "error", Text: text.Clip(firstPlain(n.S.Error), 200)})
		}
		if l := links(n.Loop); l != nil {
			row.Href = l.Simple
		}
		a.Failed = append(a.Failed, row)
	}
	if p := v.Operator; p != nil {
		a.Worry = p.Worries
	}
	if len(a.Rows) == 0 && len(a.Failed) == 0 {
		a.Empty = "Nothing asks you, and nothing failed."
	}
	return a
}

// since are what changed since the report, as chips: how many parts
// passed, failed and were sent back, and how many requests opened, after
// the report was posted.
func (d *genDraw) since() []string {
	if !d.posted {
		return nil
	}
	b := d.b
	after := d.rep.Posted
	counts := map[string]int{}
	ended := func(st string, at *time.Time) {
		if at != nil && at.After(after) {
			counts[st]++
		}
	}
	for _, l := range b.tree.Leaves {
		n := l.Node
		if len(n.Items) > 1 {
			for _, it := range n.Items {
				if it.It != nil {
					ended(it.St, it.It.Finished)
				}
			}
			continue
		}
		if n.S != nil {
			ended(n.St, n.S.Finished)
		}
	}
	opened := 0
	for _, r := range b.run.Requests {
		if at := b.waits.OpenSince(r.ID, r.Step); !at.IsZero() && at.After(after) {
			opened++
		}
	}
	var out []string
	for _, c := range []struct{ st, words string }{{progress.Passed, "passed"}, {progress.Failed, "failed"}, {progress.Stopped, "failed"}, {progress.Sent, "sent back"}, {progress.Again, "sent back"}} {
		if n := counts[c.st]; n > 0 {
			out = append(out, strconv.Itoa(n)+" "+c.words)
		}
	}
	if opened > 0 {
		out = append(out, plural(opened, "request opened", "requests opened"))
	}
	return mergeChips(out)
}

// mergeChips adds up the chips that say the same words.
func mergeChips(chips []string) []string {
	var order []string
	sum := map[string]int{}
	for _, c := range chips {
		n, words, _ := strings.Cut(c, " ")
		k, _ := strconv.Atoi(n)
		if _, ok := sum[words]; !ok {
			order = append(order, words)
		}
		sum[words] += k
	}
	out := make([]string, len(order))
	for i, w := range order {
		out[i] = strconv.Itoa(sum[w]) + " " + w
	}
	return out
}

// tiles are the run's totals, each only when not zero: the lines changed,
// the files edited, the tokens and the send-backs.
func (d *genDraw) tiles(v *View) []StatTile {
	var out []StatTile
	if c := v.RunBar.Changed; c != nil && c.Added+c.Removed > 0 {
		out = append(out, StatTile{Label: "lines changed", Value: "+" + strconv.Itoa(c.Added) + " −" + strconv.Itoa(c.Removed)})
		if c.Edited > 0 {
			out = append(out, StatTile{Label: "files edited", Value: strconv.Itoa(c.Edited)})
		}
	}
	if t := d.b.tokens(); t != nil && t.In+t.Out > 0 {
		out = append(out, StatTile{Label: "tokens", Value: count(t.In + t.Out), Sub: count(t.In) + " in · " + count(t.Out) + " out"})
	}
	back := 0
	progress.Each(d.b.root, func(n *progress.Node) { back += n.Rej })
	if back > 0 {
		out = append(out, StatTile{Label: "send-backs", Value: strconv.Itoa(back)})
	}
	return out
}

// names are the labels the report gives steps and items.
type names struct {
	nodes map[string]string
	items map[*progress.Item]string
}

// namesOf are the labels of rep's names: a step's label stands for it in
// every item, as its reference does.
func namesOf(f *gen.Finder, rep gen.Report) names {
	ns := names{nodes: map[string]string{}, items: map[*progress.Item]string{}}
	for _, n := range rep.Names {
		ts, _ := f.Find(n.Ref)
		for _, t := range ts {
			switch {
			case t.Index >= 0 && t.Item != nil:
				ns.items[t.Item] = n.Label
			case t.Index < 0:
				ns.nodes[t.Node.D.Step] = n.Label
			}
		}
	}
	return ns
}

// of is the name of n, or of its item it, drawn with the report's label
// beside own: "own · label".
func (ns names) of(n *progress.Node, it *progress.Item, own string) string {
	label := ""
	if it != nil {
		label = ns.items[it]
	} else if n != nil {
		label = ns.nodes[n.D.Step]
	}
	if label == "" || strings.EqualFold(label, own) {
		return own
	}
	return own + " · " + label
}

// stickers are the report's marks, by the parts they are pinned on, which
// each visual takes as it draws its parts: what none took is loose.
type stickers struct {
	b        *builder
	posted   time.Time
	all      []*pinned
	nodes    map[*progress.Node][]*pinned
	items    map[*progress.Item][]*pinned
	rounds   map[*progress.Node][]*pinned
	requests map[string][]*pinned
}

type pinned struct {
	s     Sticker
	drawn bool
	ref   string
	ts    []gen.Target
}

func newStickers(f *gen.Finder, rep gen.Report, b *builder) *stickers {
	s := &stickers{b: b, posted: rep.Posted, nodes: map[*progress.Node][]*pinned{}, items: map[*progress.Item][]*pinned{},
		rounds: map[*progress.Node][]*pinned{}, requests: map[string][]*pinned{}}
	for _, m := range rep.Marks {
		p := &pinned{s: Sticker{Tag: m.Tag, Why: m.Why}, ref: m.Ref}
		s.all = append(s.all, p)
		if id, ok := strings.CutPrefix(m.Ref, gen.RefRequest); ok {
			p.s.Stale = b.run.Request(id) == nil
			s.requests[id] = append(s.requests[id], p)
			continue
		}
		ts, _ := f.Find(m.Ref)
		p.ts = ts
		for _, t := range ts {
			start, end := t.Span()
			p.s.Stale = p.s.Stale || after(start, rep.Posted) || after(end, rep.Posted)
			switch {
			case t.Round > 0:
				s.rounds[t.Node] = append(s.rounds[t.Node], p)
			case t.Index >= 0 && t.Item != nil:
				s.items[t.Item] = append(s.items[t.Item], p)
			case t.Index < 0:
				s.nodes[t.Node] = append(s.nodes[t.Node], p)
			}
		}
	}
	return s
}

func after(t *time.Time, than time.Time) bool { return t != nil && !than.IsZero() && t.After(than) }

func take(list []*pinned) []Sticker {
	var out []Sticker
	for _, p := range list {
		p.drawn = true
		if !slices.Contains(out, p.s) {
			out = append(out, p.s)
		}
	}
	return out
}

// node are the stickers on the step of n, its rounds' with them.
func (s *stickers) node(n *progress.Node) []Sticker {
	return take(append(slices.Clone(s.nodes[n]), s.rounds[n]...))
}

// item are the stickers on the item it.
func (s *stickers) item(it *progress.Item) []Sticker { return take(s.items[it]) }

// request are the stickers on the request id.
func (s *stickers) request(id string) []Sticker { return take(s.requests[id]) }

// loose are the stickers no visual drew, each with its part's name and live
// state.
func (s *stickers) loose() []Sticker {
	var out []Sticker
	for _, p := range s.all {
		if p.drawn {
			continue
		}
		st := p.s
		st.Where = p.ref
		switch {
		case strings.HasPrefix(p.ref, gen.RefRequest):
			if r := s.b.run.Request(strings.TrimPrefix(p.ref, gen.RefRequest)); r != nil {
				st.State, st.Words = progress.Asking, "open"
			} else {
				st.State, st.Words = progress.Passed, "answered"
			}
		case len(p.ts) > 0:
			states := make([]string, len(p.ts))
			for i, t := range p.ts {
				states[i] = t.State()
			}
			st.State = gen.Joint(states)
			st.Words = jointWords(st.State)
		default:
			st.State, st.Words = progress.Pending, "not started"
		}
		out = append(out, st)
	}
	return out
}

// stickerNote is the first sticker of list, nil for none: a card's note.
func stickerNote(list []Sticker) *Sticker {
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

// lineAgo is the clock of how long ago at was, which the page counts on.
func lineAgo(at, now time.Time, running bool) *Clock {
	if at.IsZero() {
		return nil
	}
	c := Clock{Text: clock(now.Sub(at))}
	if running {
		c.Since = at.UTC().Format(time.RFC3339)
	}
	return &c
}

// requestOf is the open request of the item it of n or of n, nil for none.
func requestOf(n *progress.Node, it *progress.Item) *model.Request {
	if it != nil && it.Q != nil {
		return it.Q
	}
	return n.Q
}
