package simple

import (
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// Flow is the flow lens, the rail map: one rail per level on the way to
// the open step, stacked, the top one the whole run; the levels between
// the first and the last mostRails-1 fold into Crumb. Small says the run
// has one level: one small rail with no head and no ties.
type Flow struct {
	Rails []FlowRail
	Crumb string
	Small bool
}

// FlowRail is one level: its head, the way into it from the rail above,
// its ranks of stops, the arcs of its gates that sent the run back, the
// phases of the report's steps component over it, and the band of a
// for_each step on it.
type FlowRail struct {
	Head   string
	Tie    string
	Cols   template.CSS
	Ranks  []Rank
	Arcs   []FlowArc
	Phases []FlowPhase
	Bands  []Band
}

// Rank is the stops of a rail that need none of each other, stacked: a
// rank is one more than the longest needs path to it.
type Rank struct {
	Stops []FlowStop
}

// FlowStop is one step on a rail, or a fold of several: Fold says how
// many it holds.
type FlowStop struct {
	Name, State, Words, Href string
	Shape                    template.HTML
	// Open says the stop is on the open path, Extra its counts or round.
	Open  bool
	Extra string
	Fold  string
	Marks []Sticker
}

// FlowArc is a gate's way back over a rail, from the rank it sends the
// run back to.
type FlowArc struct {
	Style template.CSS
	Label string
	Marks []Sticker
}

// FlowPhase is a phase of the report's steps component, over the ranks of
// its steps.
type FlowPhase struct {
	Style template.CSS
	Label string
}

// Band is a for_each step's items: a cell per item up to mostCells, else
// one bar in proportion with the asking and failed items still a cell
// each; its counts, and a lane for each live item off the open path.
type Band struct {
	Name, Counts string
	Cells        []BandCell
	Bar          []BandSeg
	Lanes        []string
	LanesMore    string
}

// BandCell is one item of a band.
type BandCell struct {
	Class, Title, Href string
	Marks              []Sticker
}

// BandSeg is a state's share of a bar.
type BandSeg struct {
	Class string
	Style template.CSS
	Title string
}

// The bounds of the rail map.
const (
	mostRails    = 5
	mostStops    = 9
	mostCells    = 400
	mostLanes    = 3
	mostCellsCol = 60
)

// openPath is the way to the open step: progress's focus, asking first,
// then failed, then running longest, or the report's focus while nothing
// asks or failed, the frames it goes through and the stop of each.
func (d *genDraw) openPath() []progress.Link {
	b := d.b
	f := b.focus
	urgent := f != nil && f.Leaf != nil && (f.Leaf.St == progress.Asking || f.Leaf.St == progress.Failed)
	if !urgent && d.posted && d.rep.Focus != "" {
		if ts, ok := d.f.Find(d.rep.Focus); ok && len(ts) > 0 {
			t := ts[0]
			if l := d.f.Live(ts); l != nil {
				return append(slices.Clone(l.Chain), progress.Link{Node: l.Node})
			}
			return append(slices.Clone(t.Chain), progress.Link{Node: t.Node, Item: t.Item})
		}
	}
	if f == nil {
		return nil
	}
	path := slices.Clone(f.Chain)
	if f.Leaf != nil {
		path = append(path, progress.Link{Node: f.Leaf})
	}
	return path
}

// flow is the rail map.
func (d *genDraw) flow() *Flow {
	b := d.b
	d.phased = map[string]bool{}
	path := d.openPath()
	type level struct {
		frame *progress.Frame
		on    progress.Link
		of    string
		tie   string
	}
	levels := []level{{frame: b.root}}
	of := ""
	for i, k := range path {
		levels[len(levels)-1].on = k
		if i == len(path)-1 {
			break
		}
		var next *progress.Frame
		if k.Item != nil && k.Item.Frame != nil {
			next = k.Item.Frame
		} else if k.Node.Frame != nil {
			next = k.Node.Frame
		}
		if next == nil {
			break
		}
		of = k.Node.Key
		tie := d.names.of(k.Node, nil, k.Node.Name)
		if k.Item != nil && len(k.Node.Items) > 1 {
			of += "[" + strconv.Itoa(k.Item.Index) + "]"
			tie += " · " + d.names.of(k.Node, k.Item, k.Item.Name)
		}
		levels = append(levels, level{frame: next, of: of, tie: tie})
	}
	fl := &Flow{}
	if len(levels) == 1 && !slices.ContainsFunc(b.root.Nodes, func(n *progress.Node) bool { return n.Frame != nil || len(n.Items) > 1 }) {
		fl.Small = true
	}
	if len(levels) > mostRails {
		var mid []string
		for _, l := range levels[1 : len(levels)-(mostRails-1)] {
			mid = append(mid, l.tie)
		}
		fl.Crumb = strings.Join(mid, " › ")
		levels = append(levels[:1], levels[len(levels)-(mostRails-1):]...)
	}
	for i, l := range levels {
		r := d.rail(l.frame, l.on.Node, l.of)
		if i > 0 {
			r.Head, r.Tie = l.tie, "inside "+l.tie
		} else if !fl.Small {
			r.Head = "The run"
		}
		fl.Rails = append(fl.Rails, r)
	}
	return fl
}

// ranks are the ranks of the steps of f: each one more than the longest
// needs path to it among f's steps.
func ranks(f *progress.Frame) map[*progress.Node]int {
	by := map[string]*progress.Node{}
	for _, n := range f.Nodes {
		by[n.D.Step] = n
	}
	out := map[*progress.Node]int{}
	var rankOf func(n *progress.Node, seen map[*progress.Node]bool) int
	rankOf = func(n *progress.Node, seen map[*progress.Node]bool) int {
		if r, ok := out[n]; ok {
			return r
		}
		if seen[n] {
			return 0
		}
		seen[n] = true
		r := 0
		for _, need := range n.D.Needs {
			if m := by[need]; m != nil {
				r = max(r, rankOf(m, seen)+1)
			}
		}
		out[n] = r
		return r
	}
	for _, n := range f.Nodes {
		rankOf(n, map[*progress.Node]bool{})
	}
	return out
}

// rail draws the frame f, on the stop on, with the phases of the report's
// steps component of of over it.
func (d *genDraw) rail(f *progress.Frame, on *progress.Node, of string) FlowRail {
	rk := ranks(f)
	count := 0
	for _, r := range rk {
		count = max(count, r+1)
	}
	cols := make([][]*progress.Node, count)
	for _, n := range f.Nodes {
		cols[rk[n]] = append(cols[rk[n]], n)
	}
	// Fold the passed stretch at the start and the far stretch at the end
	// of a level of more than mostStops steps.
	from, to := 0, len(cols)
	if len(f.Nodes) > mostStops {
		done := func(c []*progress.Node) bool {
			return !slices.ContainsFunc(c, func(n *progress.Node) bool { return !gen.Done(n.St) || n == on })
		}
		ahead := func(c []*progress.Node) bool {
			return !slices.ContainsFunc(c, func(n *progress.Node) bool { return n.St != progress.Pending || n == on })
		}
		for from < len(cols)-1 && done(cols[from]) {
			from++
		}
		for to > from+1 && ahead(cols[to-1]) && stopsIn(cols[from:to]) > mostStops {
			to--
		}
		for from > 0 && stopsIn(cols[from:to])+len(cols[from-1]) <= mostStops-1 {
			from--
		}
	}
	r := FlowRail{}
	var colW []string
	if from > 0 {
		r.Ranks = append(r.Ranks, Rank{Stops: []FlowStop{{Fold: "✓ " + strconv.Itoa(stopsIn(cols[:from])), State: progress.Passed, Words: "passed"}}})
		colW = append(colW, "minmax(3rem,.6fr)")
	}
	col := map[*progress.Node]int{}
	for i, c := range cols[from:to] {
		var stops []FlowStop
		for _, n := range c {
			col[n] = len(r.Ranks)
			stops = append(stops, d.stop(n, n == on))
			if len(n.Items) > 1 || n.Hatch {
				r.Bands = append(r.Bands, d.band(n, on))
			}
		}
		_ = i
		r.Ranks = append(r.Ranks, Rank{Stops: stops})
		colW = append(colW, "minmax(5rem,1fr)")
	}
	if to < len(cols) {
		r.Ranks = append(r.Ranks, Rank{Stops: []FlowStop{{Fold: strconv.Itoa(stopsIn(cols[to:])) + " to go", State: progress.Pending, Words: "not started"}}})
		colW = append(colW, "minmax(3rem,.6fr)")
	}
	r.Cols = template.CSS("grid-template-columns:" + strings.Join(colW, " "))
	span := func(a, b int) template.CSS {
		return template.CSS(fmt.Sprintf("grid-column:%d / %d", a+1, b+2))
	}
	for _, g := range f.Nodes {
		if !gen.SendsBack(g) || g.Rej == 0 {
			continue
		}
		t := slices.IndexFunc(f.Nodes, func(n *progress.Node) bool { return n.D.Step == g.D.OnFail })
		gc, gok := col[g]
		if t < 0 || !gok {
			continue
		}
		tc, tok := col[f.Nodes[t]]
		if !tok {
			tc = 0
		}
		label := "sent back " + atLeast(g.More) + times(g.Rej)
		if g.S != nil {
			label += " · round " + strconv.Itoa(max(g.S.Loops, 1))
			if g.Max > 0 {
				label += " of at most " + strconv.Itoa(g.Max)
			}
		}
		r.Arcs = append(r.Arcs, FlowArc{Style: span(min(tc, gc), max(tc, gc)), Label: label})
	}
	for _, c := range d.rep.Body {
		if c.El != gen.ElSteps || c.Missing || c.Of != of || len(c.Phases) == 0 {
			continue
		}
		d.phased[c.Of] = true
		for _, p := range c.Phases {
			lo, hi := -1, -1
			for _, n := range f.Nodes {
				k, ok := col[n]
				if !ok || !slices.Contains(p.Refs, n.Name) {
					continue
				}
				if lo < 0 || k < lo {
					lo = k
				}
				hi = max(hi, k)
			}
			if lo >= 0 {
				r.Phases = append(r.Phases, FlowPhase{Style: span(lo, hi), Label: p.Label})
			}
		}
	}
	return r
}

func stopsIn(cols [][]*progress.Node) int {
	n := 0
	for _, c := range cols {
		n += len(c)
	}
	return n
}

// stop is the stop of n, open when it is on the open path.
func (d *genDraw) stop(n *progress.Node, open bool) FlowStop {
	s := FlowStop{Name: d.names.of(n, nil, n.Name), State: n.St, Words: stateWords[n.St], Shape: mini(n.D.Kind, 18), Open: open, Marks: d.marks.node(n)}
	if l := links(n.Loop); l != nil {
		s.Href = l.Simple
	}
	switch {
	case n.Hatch:
		s.Extra = "list not known yet"
	case len(n.Items) > 1:
		s.Extra = fmt.Sprintf("%d of %d items", progress.ItemsPassed(n.Items), len(n.Items))
	case n.Frame != nil:
		s.Extra = fmt.Sprintf("%d of %d steps", progress.PassedCount(n.Frame.Nodes), len(n.Frame.Nodes))
	case n.S != nil && n.S.Loops > 1:
		s.Extra = "round " + strconv.Itoa(n.S.Loops)
		if n.Max > 0 {
			s.Extra += " of " + strconv.Itoa(n.Max)
		}
	}
	return s
}

// band draws the items of the for_each step n: a cell each up to
// mostCells, else a bar of their states in proportion with the asking and
// failed ones a cell each, and a lane for each live item that is not on
// the open path through on.
func (d *genDraw) band(n *progress.Node, on *progress.Node) Band {
	bd := Band{Name: d.names.of(n, nil, n.Name)}
	if n.Hatch {
		bd.Counts = "the list is not known yet · set by " + n.Src
		return bd
	}
	counts := map[string]int{}
	for _, it := range n.Items {
		counts[it.St]++
	}
	var parts []string
	for _, st := range []string{progress.Asking, progress.Failed, progress.Running, progress.Waiting, progress.Passed, progress.Sent, progress.Stopped, progress.Pending, progress.Open} {
		if counts[st] > 0 {
			parts = append(parts, strconv.Itoa(counts[st])+" "+stateWords[st])
		}
	}
	bd.Counts = strings.Join(parts, " · ")
	cell := func(it *progress.Item) BandCell {
		c := BandCell{Class: segClass(it.St), Title: d.names.of(n, it, it.Name) + " · " + stateWords[it.St], Marks: d.marks.item(it)}
		if l := links(it.Loop); l != nil {
			c.Href = l.Simple
		}
		return c
	}
	if len(n.Items) <= mostCells {
		for _, it := range n.Items {
			bd.Cells = append(bd.Cells, cell(it))
		}
	} else {
		for _, st := range []string{progress.Passed, progress.Running, progress.Waiting, progress.Sent, progress.Stopped, progress.Pending, progress.Open} {
			if k := counts[st]; k > 0 {
				bd.Bar = append(bd.Bar, BandSeg{Class: segClass(st), Style: template.CSS(fmt.Sprintf("flex-grow:%d", k)), Title: strconv.Itoa(k) + " " + stateWords[st]})
			}
		}
		for _, it := range n.Items {
			if urgent(it.St) {
				bd.Cells = append(bd.Cells, cell(it))
			}
		}
	}
	var lanes []string
	for _, it := range n.Items {
		if !progress.Live(it.St) || it.Frame == nil {
			continue
		}
		if slices.ContainsFunc(it.Frame.Nodes, func(x *progress.Node) bool { return x == on }) {
			continue
		}
		lane := d.names.of(n, it, it.Name)
		for _, x := range it.Frame.Nodes {
			if progress.Live(x.St) {
				lane += " › " + d.names.of(x, nil, x.Name) + " " + stateWords[x.St]
				break
			}
		}
		lanes = append(lanes, lane)
	}
	bd.Lanes = lanes[:min(len(lanes), mostLanes)]
	if more := len(lanes) - len(bd.Lanes); more > 0 {
		bd.LanesMore = "and " + strconv.Itoa(more) + " more running"
	}
	return bd
}
