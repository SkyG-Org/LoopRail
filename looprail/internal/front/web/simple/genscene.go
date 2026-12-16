package simple

import (
	"encoding/json"
	"fmt"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// SceneView is a scene as the Gen view draws it: a column per place, in
// the run's order, with the send-back arcs of the loops between them, and
// a row per lane, or one row, each with the cards of its live pieces in
// the places they are at. Finished and waiting lanes, and the live lanes
// past MaxLanes, fold into a line of names each.
type SceneView struct {
	One    bool
	Cols   template.CSS
	Places []PlaceView
	Arcs   []SceneArc
	Lanes  []LaneRow
	Folded []LaneFold
	Empty  string
	// key is what the scene is apart from its activity (Gen.LiveKey).
	key string
	// drawn are the keys of the live steps on a card of the scene, or, of
	// a for_each step that runs no looprail, of one of its items: the
	// footer lists every other live step.
	drawn map[string]bool
}

// PlaceView is the head of one place: its label and icon, State live
// while a piece is in it, done once every piece passed it, else ahead,
// and the live fact it shows.
type PlaceView struct {
	Label, Href, State, Words string
	Icon                      template.HTML
	Show, ShowLabel           string
	Marks                     []Sticker
}

// SceneArc is a loop between places: a gate's way back, from the column it
// sends the run back to, with how often it did and its round.
type SceneArc struct {
	Style template.CSS
	Label string
}

// LaneRow is one row of a scene: a lane's name, link, state and meter of
// its pieces passed, its cells, a cell per place, and the count by state
// of its pieces not drawn, with the link to its pieces' step.
type LaneRow struct {
	Name, Href, Class string
	Meter             *LaneMeter
	Cells             []SceneCell
	More, MoreHref    string
	// leaves are the keys of the live steps on the row's cards.
	leaves []string
}

// LaneMeter is the run bar's meter of one lane: its pieces passed of all,
// Noun what a piece is, plural.
type LaneMeter struct {
	Used, Max int
	Noun      string
	Fill      template.CSS
	Full      bool
}

// SceneCell is one place of one row: its state there and the cards of the
// pieces at it, and of those between it and the next.
type SceneCell struct {
	Place, State string
	Cards        []Card
}

// LaneFold is the lanes folded into one line by their state, with the
// count of those past mostFolded and the link to the lanes' step.
type LaneFold struct {
	Words string
	Lanes []TrailChip
	More  int
	Href  string
}

// TrailChip is one link of the trail, a folded lane or the footer: a part
// of the run with its name and state. Frame marks the trail's last, the
// scene's frame.
type TrailChip struct {
	Name, Href, Class string
	Frame             bool
}

// Foot is the footer of the view: how many of the run's steps are on the
// picture, the live steps on no card, off the picture or folded, each a
// link, at most mostOff with the count of the rest, and the links to the
// Simple and the Expert page.
type Foot struct {
	On, Of int
	Off    []TrailChip
	More   int
}

// The bounds of the scene beside gen's.
const (
	mostFolded  = 8
	mostOff     = 3
	mostCrumbed = 3
	// mostPerPiece is how many live steps of one piece get a card.
	mostPerPiece = 3
)

// sceneDraw draws one scene: the scene with its places in the run's order,
// the frames it is inside, and the run's live steps in them.
type sceneDraw struct {
	*genDraw
	s      *gen.Scene
	order  map[string]int
	frames []*progress.Frame
	live   []progress.Leaf
	byItem map[*progress.Item][]progress.Leaf
}

// scene draws s.
func (d *genDraw) scene(s *gen.Scene) *SceneView {
	b := d.b
	sd := &sceneDraw{genDraw: d, order: designOrder(b), byItem: map[*progress.Item][]progress.Leaf{}}
	c := *s
	c.Places = slices.Clone(s.Places)
	slices.SortStableFunc(c.Places, func(x, y gen.Place) int { return sd.first(x.Refs) - sd.first(y.Refs) })
	sd.s = &c
	sd.frames = sd.frameFrames()
	for _, l := range b.tree.Leaves {
		if gen.Live(l.Node.St) && c.InFrame(l.Node.Key) {
			sd.live = append(sd.live, l)
			for _, k := range l.Chain {
				if k.Item != nil {
					sd.byItem[k.Item] = append(sd.byItem[k.Item], l)
				}
			}
		}
	}
	return sd.draw()
}

// designOrder is each design step's place in the run's order.
func designOrder(b *builder) map[string]int {
	out := map[string]int{}
	if d := b.run.Design; d != nil {
		for i, st := range d.Steps {
			out[st.Step] = i
		}
	}
	return out
}

// first is the earliest place in the run's order of refs.
func (sd *sceneDraw) first(refs []string) int {
	lo := len(sd.order)
	for _, r := range refs {
		if i, ok := sd.order[r]; ok {
			lo = min(lo, i)
		}
	}
	return lo
}

// frameFrames are the frames the scene is inside: the run's, or those of
// its frame's looprail step, of each of its items, or of the one it names.
func (sd *sceneDraw) frameFrames() []*progress.Frame {
	if sd.s.Frame == "" {
		return []*progress.Frame{sd.b.root}
	}
	ts, _ := sd.f.Find(sd.s.Frame)
	var out []*progress.Frame
	for _, t := range ts {
		switch {
		case t.Index >= 0:
			if t.Item != nil && t.Item.Frame != nil {
				out = append(out, t.Item.Frame)
			}
		case len(t.Node.Items) > 1:
			for _, it := range t.Node.Items {
				if it.Frame != nil {
					out = append(out, it.Frame)
				}
			}
		case t.Node.Frame != nil:
			out = append(out, t.Node.Frame)
		}
	}
	return out
}

// nodes are the steps of design key key in frames, at any depth: the
// frame's own step when key is the frame's.
func (sd *sceneDraw) nodes(key string, frames []*progress.Frame) []*progress.Node {
	var out []*progress.Node
	if key == sd.s.FrameKey() && sd.s.Frame != "" {
		ts, _ := sd.f.Find(sd.s.Frame)
		for _, t := range ts {
			if !slices.Contains(out, t.Node) {
				out = append(out, t.Node)
			}
		}
		return out
	}
	for _, f := range frames {
		progress.Each(f, func(n *progress.Node) {
			if n.D.Step == key {
				out = append(out, n)
			}
		})
	}
	return out
}

// items are the items of the steps of design key key in frames.
func (sd *sceneDraw) items(key string, frames []*progress.Frame) []*progress.Item {
	var out []*progress.Item
	for _, n := range sd.nodes(key, frames) {
		out = append(out, n.Items...)
	}
	return out
}

// piece is one thing a scene draws moving through its places: an item of
// its pieces' step, or, with none, the frame itself, with its live steps.
type piece struct {
	it     *progress.Item
	frames []*progress.Frame
	leaves []progress.Leaf
	st     string
}

// lane is one row of a scene: an item of its lanes' step, nil for one
// row, and its pieces.
type lane struct {
	it     *progress.Item
	pieces []piece
}

// lanes are the rows of the scene.
func (sd *sceneDraw) lanes() []lane {
	s := sd.s
	pieces := func(frames []*progress.Frame) []piece {
		var out []piece
		for _, it := range sd.items(s.Pieces.Of, frames) {
			p := piece{it: it, st: it.St, leaves: sd.byItem[it]}
			if it.Frame != nil {
				p.frames = []*progress.Frame{it.Frame}
			}
			out = append(out, p)
		}
		return out
	}
	switch {
	case s.Lanes != nil:
		var out []lane
		for _, it := range sd.items(s.Lanes.Of, sd.frames) {
			l := lane{it: it}
			if it.Frame != nil {
				l.pieces = pieces([]*progress.Frame{it.Frame})
			}
			out = append(out, l)
		}
		return out
	case s.Pieces != nil:
		return []lane{{pieces: pieces(sd.frames)}}
	}
	states := make([]string, len(sd.live))
	for i, l := range sd.live {
		states[i] = l.Node.St
	}
	return []lane{{pieces: []piece{{frames: sd.frames, leaves: sd.live, st: gen.Joint(states)}}}}
}

// flat says the pieces are items of a step that runs no looprail: each is
// at that step.
func (sd *sceneDraw) flat() *progress.Node {
	if sd.s.Pieces == nil {
		return nil
	}
	for _, n := range sd.nodes(sd.s.Pieces.Of, sd.frames) {
		if n.D.Kind != spec.KindLooprail {
			return n
		}
	}
	return nil
}

// noun is what a piece is, one and plural, as the rows count them.
func (sd *sceneDraw) noun() (string, string) {
	if p := sd.s.Pieces; p != nil && p.Noun != "" {
		return p.Noun, p.Noun + "s"
	}
	return "piece", "pieces"
}

// stepHref is the link to the first step of design key key in frames.
func (sd *sceneDraw) stepHref(key string, frames []*progress.Frame) string {
	for _, n := range sd.nodes(key, frames) {
		if l := links(n.Loop); l != nil {
			return l.Simple
		}
	}
	return ""
}

func (sd *sceneDraw) draw() *SceneView {
	s := sd.s
	sv := &SceneView{One: s.Lanes == nil, drawn: map[string]bool{}}
	if len(s.Places) == 0 {
		sv.Empty = "Nothing to draw yet."
		sv.key = "empty"
		return sv
	}
	sv.Cols = template.CSS(fmt.Sprintf("grid-template-columns:repeat(%d,minmax(0,1fr))", len(s.Places)))
	lanes := sd.lanes()
	slices.SortStableFunc(lanes, func(a, c lane) int { return laneRank(a) - laneRank(c) })
	var keys []string
	live := make([]bool, len(s.Places))
	done := make([]bool, len(s.Places))
	for i := range done {
		done[i] = len(lanes) > 0
	}
	folds := map[string]*LaneFold{}
	var foldOrder []string
	drawn := 0
	for _, ln := range lanes {
		row := sd.row(ln)
		for i, c := range row.Cells {
			live[i] = live[i] || c.State == "live"
			done[i] = done[i] && c.State == "done"
		}
		st := laneState(ln)
		if ln.it == nil || gen.Live(st) && drawn < gen.MaxLanes {
			drawn++
			sv.Lanes = append(sv.Lanes, row)
			keys = append(keys, row.key())
			for _, k := range row.leaves {
				sv.drawn[k] = true
			}
			continue
		}
		words := stateWords[st]
		if gen.Done(st) {
			words = "passed"
		}
		f := folds[words]
		if f == nil {
			f = &LaneFold{Words: words, Href: sd.stepHref(s.Lanes.Of, sd.frames)}
			folds[words] = f
			foldOrder = append(foldOrder, words)
		}
		if len(f.Lanes) < mostFolded {
			f.Lanes = append(f.Lanes, TrailChip{Name: row.Name, Href: row.Href, Class: "st-" + st})
		} else {
			f.More++
		}
	}
	for _, w := range foldOrder {
		sv.Folded = append(sv.Folded, *folds[w])
		keys = append(keys, w+":"+strconv.Itoa(len(folds[w].Lanes)+folds[w].More))
	}
	for i, p := range s.Places {
		pv := sd.place(i, p)
		switch {
		case live[i]:
			pv.State = "live"
		case done[i]:
			pv.State = "done"
		default:
			pv.State = "ahead"
		}
		pv.Words = map[string]string{"live": "a piece is here", "done": "every piece passed it", "ahead": "not reached"}[pv.State]
		sv.Places = append(sv.Places, pv)
		keys = append(keys, pv.State)
	}
	sv.Arcs = sd.arcs()
	for _, a := range sv.Arcs {
		keys = append(keys, a.Label)
	}
	sv.key = strings.Join(keys, "|")
	return sv
}

// laneRank orders the lanes: asking and failed first, then running, then
// the rest, each in its order.
func laneRank(l lane) int {
	if l.it == nil {
		return 0
	}
	return pieceRank(l.it.St)
}

// laneState is the state of the lane l.
func laneState(l lane) string {
	if l.it == nil {
		return progress.Running
	}
	return l.it.St
}

// key is what the row is apart from its activity.
func (r LaneRow) key() string {
	parts := []string{r.Name, r.Class, r.More}
	for _, c := range r.Cells {
		parts = append(parts, c.State)
		for _, k := range c.Cards {
			parts = append(parts, k.key+":"+k.Class+":"+k.Round+":"+strconv.FormatBool(k.Between))
		}
	}
	return strings.Join(parts, ",")
}

// row draws the lane ln: its cells, the cards of its live pieces, at most
// MaxPieces, asking and failed first, and the count by state of the rest.
func (sd *sceneDraw) row(ln lane) LaneRow {
	s := sd.s
	r := LaneRow{Cells: make([]SceneCell, len(s.Places)), Class: "st-" + laneState(ln)}
	if ln.it != nil {
		r.Name = itemLabel(ln.it, s.Lanes.Label)
		if l := links(ln.it.Loop); l != nil {
			r.Href = l.Simple
		}
		passed := 0
		for _, p := range ln.pieces {
			if gen.Done(p.st) {
				passed++
			}
		}
		if n := len(ln.pieces); n > 0 {
			_, many := sd.noun()
			r.Meter = &LaneMeter{Used: passed, Max: n, Noun: many, Fill: template.CSS(fmt.Sprintf("width:%d%%", passed*100/n)), Full: passed == n}
		}
	}
	flat := sd.flat()
	var cards []Card
	var at []int
	add := func(c Card, place int, leaf string) {
		cards = append(cards, c)
		at = append(at, place)
		if !slices.Contains(r.leaves, leaf) {
			r.leaves = append(r.leaves, leaf)
		}
	}
	drawnPieces := map[int]bool{}
	ranked := make([]int, len(ln.pieces))
	for i := range ranked {
		ranked[i] = i
	}
	slices.SortStableFunc(ranked, func(a, c int) int { return pieceRank(ln.pieces[a].st) - pieceRank(ln.pieces[c].st) })
	for _, i := range ranked {
		p := ln.pieces[i]
		if len(drawnPieces) >= gen.MaxPieces || !gen.Live(p.st) && len(p.leaves) == 0 {
			continue
		}
		switch {
		case flat != nil && p.it != nil:
			if !gen.Live(p.st) {
				continue
			}
			add(sd.itemCard(flat, p.it, itemLabel(p.it, s.Pieces.Label)), max(s.PlaceOf(flat.D.Step), 0), flat.Key)
			drawnPieces[i] = true
		case p.it != nil:
			// A piece with several live steps at once has a card at each,
			// the most urgent first; the footer lists the rest.
			leaves := byUrgency(p.leaves)
			if len(leaves) == 0 {
				continue
			}
			for _, l := range leaves[:min(len(leaves), mostPerPiece)] {
				c, place := sd.placed(l, itemLabel(p.it, s.Pieces.Label), p.it)
				add(c, place, l.Node.Key)
			}
			drawnPieces[i] = true
		default:
			// The frame as one piece: a card per live step, at most
			// MaxPieces; the footer lists the rest.
			leaves := byUrgency(p.leaves)
			for _, l := range leaves[:min(len(leaves), gen.MaxPieces)] {
				c, place := sd.placed(l, l.Node.Name, nil)
				add(c, place, l.Node.Key)
			}
			drawnPieces[i] = true
		}
	}
	for i, c := range cards {
		r.Cells[at[i]].Cards = append(r.Cells[at[i]].Cards, c)
	}
	for i, p := range s.Places {
		cell := &r.Cells[i]
		cell.Place = p.Label
		if slices.ContainsFunc(cell.Cards, func(c Card) bool { return !c.Between }) {
			cell.State = "live"
			continue
		}
		passed := len(ln.pieces) > 0
		for _, pc := range ln.pieces {
			passed = passed && gen.Done(sd.stateAt(pc, p, flat))
		}
		if passed {
			cell.State = "done"
		} else {
			cell.State = "ahead"
		}
	}
	if s.Pieces != nil {
		counts := map[string]int{}
		var order []string
		for i, p := range ln.pieces {
			if drawnPieces[i] {
				continue
			}
			w := stateWords[p.st]
			if counts[w] == 0 {
				order = append(order, w)
			}
			counts[w]++
		}
		var parts []string
		rest := 0
		for _, w := range order {
			parts = append(parts, strconv.Itoa(counts[w])+" "+w)
			rest += counts[w]
		}
		if len(parts) > 0 {
			one, many := sd.noun()
			r.More = "and " + plural(rest, "more "+one, "more "+many) + ": " + strings.Join(parts, " · ")
			frames := sd.frames
			if ln.it != nil && ln.it.Frame != nil {
				frames = []*progress.Frame{ln.it.Frame}
			}
			r.MoreHref = sd.stepHref(s.Pieces.Of, frames)
		}
	}
	return r
}

// byUrgency are the live leaves of leaves in the order their cards show:
// asking and failed first, then running, each the longest first.
func byUrgency(leaves []progress.Leaf) []progress.Leaf {
	out := slices.Clone(leaves)
	slices.SortStableFunc(out, func(a, c progress.Leaf) int {
		if d := cardRank(a.Node.St) - cardRank(c.Node.St); d != 0 {
			return d
		}
		return progress.Started(a.Node).Compare(progress.Started(c.Node))
	})
	return out
}

// placed is the card of the live leaf l, named name, of the piece it when
// it is one, and the place it is drawn at: a leaf in no place is drawn
// after the place before it in the run's order, with its own name.
func (sd *sceneDraw) placed(l progress.Leaf, name string, it *progress.Item) (Card, int) {
	c := sd.card(l, name, it)
	key := l.Node.D.Step
	i := sd.s.PlaceOf(key)
	if i >= 0 {
		if it != nil && len(sd.s.Places[i].Refs) > 1 || it != nil && !slices.Contains(sd.s.Places[i].Refs, key) {
			c.Way = l.Node.Name
		}
		return c, i
	}
	c.Between, c.Way = true, l.Node.Name
	if it == nil {
		c.Way = "not in a place"
	}
	at := sd.order[key]
	i = 0
	for j, p := range sd.s.Places {
		if sd.first(p.Refs) < at {
			i = j
		}
	}
	return c, i
}

// stateAt is the joint state of the steps of the place p in the piece pc,
// its own state while it has no frame.
func (sd *sceneDraw) stateAt(pc piece, p gen.Place, flat *progress.Node) string {
	if flat != nil || len(pc.frames) == 0 || gen.Done(pc.st) {
		return pc.st
	}
	var states []string
	var walk func(f *progress.Frame)
	walk = func(f *progress.Frame) {
		for _, n := range f.Nodes {
			if slices.Contains(p.Refs, n.D.Step) {
				states = append(states, n.St)
				continue
			}
			if !slices.ContainsFunc(p.Refs, func(r string) bool { return strings.HasPrefix(r, n.D.Step+"/") }) {
				continue
			}
			switch {
			case len(n.Items) > 1:
				for _, it := range n.Items {
					if it.Frame != nil {
						walk(it.Frame)
					} else {
						states = append(states, it.St)
					}
				}
			case n.Frame != nil:
				walk(n.Frame)
			default:
				states = append(states, n.St)
			}
		}
	}
	for _, f := range pc.frames {
		walk(f)
	}
	return gen.Joint(states)
}

// place is the head of the place p, the i-th: its label, icon, link, live
// fact and the stickers on its steps.
func (sd *sceneDraw) place(i int, p gen.Place) PlaceView {
	pv := PlaceView{Label: p.Label}
	kind := p.Icon
	var nodes []*progress.Node
	for _, r := range p.Refs {
		nodes = append(nodes, sd.nodes(r, sd.frames)...)
	}
	if kind == "" {
		kind = sd.kind(p.Refs[0])
	}
	pv.Icon = mini(kind, 20)
	var inPlace []progress.Leaf
	for _, l := range sd.live {
		if sd.s.PlaceOf(l.Node.D.Step) == i {
			inPlace = append(inPlace, l)
		}
	}
	switch {
	case len(inPlace) > 0:
		if ln := links(byUrgency(inPlace)[0].Node.Loop); ln != nil {
			pv.Href = ln.Simple
		}
	case len(nodes) > 0:
		if ln := links(nodes[0].Loop); ln != nil {
			pv.Href = ln.Simple
		}
	}
	if sh := p.Show; sh != nil {
		switch {
		case sh.Last:
			var newest Line
			for _, l := range inPlace {
				if lines := sd.b.Lines[l.Node.Key]; len(lines) > 0 && !lines[len(lines)-1].At.Before(newest.At) {
					newest = lines[len(lines)-1]
				}
			}
			pv.Show = text.Clip(text.OneLine(newest.Text), 120)
		case sh.Round:
			round, most := 0, 0
			for _, n := range nodes {
				if n.S != nil && n.S.Loops > round {
					round, most = n.S.Loops, n.Max
				}
			}
			if round > 0 {
				pv.Show = "round " + strconv.Itoa(round)
				if most > 0 {
					pv.Show += " of at most " + strconv.Itoa(most)
				}
			}
		case sh.Value != "":
			pv.ShowLabel = sh.Label
			if v, ok := sd.value(sh.Value); ok {
				pv.Show = v
			} else {
				pv.Show = "not set yet"
			}
		}
	}
	pv.Marks = sd.marks.steps(func(k string) bool { return sd.s.PlaceOf(k) == i })
	return pv
}

// kind is the kind of the design step key.
func (sd *sceneDraw) kind(key string) string {
	if i, ok := sd.order[key]; ok {
		return sd.b.run.Design.Steps[i].Kind
	}
	return ""
}

// arcs are the loops between the places: each gate in a place that sent
// the run back to a place at or before it, spanning them, with how often
// and its round.
func (sd *sceneDraw) arcs() []SceneArc {
	var out []SceneArc
	if sd.b.run.Design == nil {
		return nil
	}
	for _, st := range sd.b.run.Design.Steps {
		if st.OnFail == "" || st.Kind == spec.KindLooprail {
			continue
		}
		from, to := sd.s.PlaceOf(st.Step), sd.s.PlaceOf(st.OnFail)
		if from < 0 || to < 0 || to > from {
			continue
		}
		rej, more, round, most := 0, false, 0, 0
		for _, n := range sd.nodes(st.Step, sd.frames) {
			rej += n.Rej
			more = more || n.More
			if n.S != nil && n.S.Loops > round {
				round, most = n.S.Loops, n.Max
			}
		}
		if rej == 0 {
			continue
		}
		label := "sent back " + atLeast(more) + times(rej)
		if round > 0 {
			label += " · round " + strconv.Itoa(round)
			if most > 0 {
				label += " of at most " + strconv.Itoa(most)
			}
		}
		out = append(out, SceneArc{Style: template.CSS(fmt.Sprintf("grid-column:%d / %d", to+1, from+2)), Label: label})
	}
	return out
}

// pathStep is one step of a label path: a field or an index.
var pathStep = regexp.MustCompile(`\.([A-Za-z0-9_-]+)|\[(\d+)\]`)

// itemLabel is the name of the item it: what path finds in its own value,
// else its label.
func itemLabel(it *progress.Item, path string) string {
	if path == "" || it.Raw == "" {
		return it.Label
	}
	var v any
	if json.Unmarshal([]byte(it.Raw), &v) != nil {
		return it.Label
	}
	for _, m := range pathStep.FindAllStringSubmatch(path, -1) {
		switch x := v.(type) {
		case map[string]any:
			v = x[m[1]]
		case []any:
			i, err := strconv.Atoi(m[2])
			if err != nil || i >= len(x) {
				return it.Label
			}
			v = x[i]
		default:
			return it.Label
		}
	}
	switch x := v.(type) {
	case nil:
		return it.Label
	case string:
		return text.Clip(text.OneLine(x), 40)
	}
	b, _ := json.Marshal(v)
	return text.Clip(string(b), 40)
}

// trail are the chips of what the run finished on the way into the
// scene's frame, level by level, the finished steps before the way in, at
// most mostCrumbed a level, the rest folded into one, then the frame's.
func (d *genDraw) trail(s *gen.Scene) []TrailChip {
	if s.Frame == "" {
		return nil
	}
	r := strings.Split(s.Frame, "/")
	f := d.b.root
	var out []TrailChip
	chip := func(n *progress.Node, name string, frame bool) TrailChip {
		c := TrailChip{Name: name, Class: "st-" + n.St, Frame: frame}
		if l := links(n.Loop); l != nil {
			c.Href = l.Simple
		}
		return c
	}
	for i, seg := range r {
		name, item := seg, -1
		if j := strings.IndexByte(seg, '['); j >= 0 && strings.HasSuffix(seg, "]") {
			name = seg[:j]
			item, _ = strconv.Atoi(seg[j+1 : len(seg)-1])
		}
		var on *progress.Node
		var done []*progress.Node
		for _, n := range f.Nodes {
			if n.Name == name {
				on = n
				break
			}
			if gen.Done(n.St) {
				done = append(done, n)
			}
		}
		if on == nil {
			break
		}
		if len(done) > mostCrumbed {
			c := chip(done[len(done)-1], "✓ "+strconv.Itoa(len(done))+" steps", false)
			out = append(out, c)
		} else {
			for _, n := range done {
				out = append(out, chip(n, n.Name, false))
			}
		}
		var next *progress.Frame
		switch {
		case item >= 0 && item < len(on.Items):
			next = on.Items[item].Frame
		case len(on.Items) <= 1:
			next = on.Frame
		}
		if i < len(r)-1 && next != nil {
			f = next
			continue
		}
		// The frame, or the deepest part of the way to it that ran.
		c := chip(on, on.Name, true)
		if item >= 0 && item < len(on.Items) {
			c.Name += " · " + on.Items[item].Label
			if l := links(on.Items[item].Loop); l != nil {
				c.Href = l.Simple
			}
		}
		out = append(out, c)
		break
	}
	return out
}

// foot is the footer: how many of the run's steps are in a place of s, and
// the live steps on no card, drawn the keys of those on one: off the
// picture, or in a piece or a lane the scene folds, each a link, the most
// urgent first.
func (d *genDraw) foot(s *gen.Scene, drawn map[string]bool) Foot {
	var ft Foot
	if run := d.b.run.Design; run != nil {
		for _, st := range run.Steps {
			if st.Kind == spec.KindLooprail {
				continue
			}
			ft.Of++
			if s.PlaceOf(st.Step) >= 0 {
				ft.On++
			}
		}
	}
	var not []progress.Leaf
	for _, l := range d.b.tree.Leaves {
		if gen.Live(l.Node.St) && !drawn[l.Node.Key] {
			not = append(not, l)
		}
	}
	slices.SortStableFunc(not, func(a, c progress.Leaf) int { return cardRank(a.Node.St) - cardRank(c.Node.St) })
	for _, l := range not {
		if len(ft.Off) >= mostOff {
			ft.More++
			continue
		}
		name := l.Node.Name
		if len(l.Chain) > 0 {
			name = crumb(l.Chain) + " › " + name
		}
		c := TrailChip{Name: name, Class: "st-" + l.Node.St}
		if ln := links(l.Node.Loop); ln != nil {
			c.Href = ln.Simple
		}
		ft.Off = append(ft.Off, c)
	}
	return ft
}

// pieceRank orders pieces and lanes: asking and failed first, then those
// that run, then the rest.
func pieceRank(st string) int {
	switch st {
	case progress.Asking, progress.Failed, progress.Stopped:
		return 0
	case progress.Running, progress.Waiting, progress.Open:
		return 1
	}
	return 2
}
