package render

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// The picture runs left to right in layers: a step sits one column to the
// right of every step it needs, and a column's boxes stack top to bottom. A
// needs edge that skips columns passes through a slot of its own in each
// column between, so it never crosses a box. An on_fail edge leaves into the
// gap right of its step, runs in a lane of its own below (or above) every
// box, and comes back up the gap left of the step it sends the run to.
const (
	nodeMinW   = 132
	nodeH      = 48
	noteH      = 15
	nodePadX   = 12
	colGap     = 64
	rowGap     = 18
	passH      = 6
	runInset   = 14
	failGap    = 22
	laneGap    = 20
	gapStep    = 7
	corner     = 8
	nameSize   = 13
	kindSize   = 11
	kindDot    = 20
	forEachDot = 20
	framePad   = 10
	// toggleW is the room a looprail step's name leaves for the button that
	// opens and closes its picture on the page.
	toggleW = 28
)

// The V2 page gives three kinds a shape of their own, each at least this
// big and wider when its text needs it; v2/js/kit.js sizes them the same
// way. An agent is a box with a cap across its top and an eye in its lower
// right corner, which its kind and note leave room for. A shell-gate is a
// shield, and a gate of either kind wears a badge in its top right corner,
// which its name leaves room for. An inputs node is a door.
const (
	shapeAgent  = "agent"
	shapeShield = "shield"
	shapeDoor   = "door"

	agentW     = 108
	agentH     = 74
	agentNoteH = 82
	agentPadX  = 10
	eyeW       = 28
	shieldW    = 100
	shieldH    = 86
	badgeW     = 24
	doorW      = 72
	doorH      = 96
	// agentNameY is how far below its top an agent's name sits, under the
	// cap; every other box has it at plainNameY.
	agentNameY = 34
	plainNameY = 21
)

// layoutJSON is what page.js needs to lay the boxes out again when a run
// block opens or closes; the browser test checks its layout against this one.
var layoutJSON = func() string {
	b, _ := json.Marshal(map[string]int{
		"colGap": colGap, "rowGap": rowGap, "passH": passH, "runInset": runInset, "failGap": failGap,
		"laneGap": laneGap, "gapStep": gapStep, "corner": corner, "kindSize": kindSize, "framePad": framePad,
		"toggleW": toggleW, "nodePadX": nodePadX,
	})
	return string(b)
}()

type flow struct {
	W, H int
	// OX and OY move the boxes right of and below the lanes of the on_fail
	// edges that run outside them.
	OX, OY int
	Nodes  []*gnode
	Edges  []*gedge
	Labels []*glabel
	Pad    int
	VW, VH int
}

type gnode struct {
	ID    string
	Name  string
	Kind  string
	Note  string
	Class string
	Card  *card
	Layer int
	X, Y  int
	W, H  int
	TX    int
	// BW and BH are the size of the box with its picture closed. Needs,
	// Fail and FailLabel are its edges, by box ID, as layout drew them.
	BW, BH    int
	Needs     []string
	Fail      string
	FailLabel string
	// Flow is the picture of a looprail step's looprail, drawn inside the
	// box at FX, FY.
	Flow   *flow
	FX, FY int
	// Shape is the shape of the box on the V2 page, or empty for a plain
	// box, and Badge marks a gate's badge.
	Shape string
	Badge bool
}

type gedge struct {
	Class    string
	From, To string
	D        string
}

type glabel struct {
	X, Y int
	Text string
}

// slot is a place in a column: a box, or the point a long needs edge passes.
type slot struct {
	n     *gnode
	layer int
	y, h  int
	preds []*slot
}

func (s *slot) mid() int { return s.y + s.h/2 }

type grid struct {
	cols       [][]*slot
	colX, colW []int
	h          int
}

func (f *flow) frame() *flow {
	f.Pad, f.VW, f.VH = framePad, f.W+2*framePad, f.H+2*framePad
	return f
}

func layout(steps []*spec.Step, nodes []*gnode) *flow {
	index := make(map[string]int, len(steps))
	for i, s := range steps {
		index[s.Name] = i
		size(nodes[i])
	}
	layers := byLayer(steps)
	g := &grid{}
	slots := make([]*slot, len(nodes))
	for i, n := range nodes {
		n.Layer = layers[i]
		for _, name := range steps[i].Needs {
			if j, ok := index[name]; ok {
				n.Needs = append(n.Needs, nodes[j].ID)
			}
		}
		slots[i] = g.add(&slot{n: n, layer: n.Layer, h: n.H})
	}
	var chains [][]*slot
	for i, s := range steps {
		for _, name := range s.Needs {
			j, ok := index[name]
			if !ok {
				continue
			}
			c := []*slot{slots[j]}
			for l := slots[j].layer + 1; l < slots[i].layer; l++ {
				c = append(c, g.add(&slot{layer: l, h: passH}))
			}
			c = append(c, slots[i])
			for k := 1; k < len(c); k++ {
				c[k].preds = append(c[k].preds, c[k-1])
			}
			chains = append(chains, c)
		}
	}
	f := &flow{Nodes: nodes}
	if len(nodes) == 0 {
		return f
	}
	g.place()
	f.W, f.H = g.colX[len(g.colX)-1]+g.colW[len(g.colW)-1], g.h
	f.needs(g, chains)
	f.loops(g, steps, nodes, index)
	return f
}

func (g *grid) add(s *slot) *slot {
	for len(g.cols) <= s.layer {
		g.cols = append(g.cols, nil)
	}
	g.cols[s.layer] = append(g.cols[s.layer], s)
	return s
}

// place stacks each column, centred on the tallest, with its slots in the
// order of the slots they come from, so the edges cross as little as the
// columns allow.
func (g *grid) place() {
	heights := make([]int, len(g.cols))
	for l, col := range g.cols {
		heights[l] = -rowGap
		for _, s := range col {
			heights[l] += s.h + rowGap
		}
		g.h = max(g.h, heights[l])
	}
	x := 0
	for l, col := range g.cols {
		if l > 0 {
			at := make(map[*slot]int, len(col))
			for _, s := range col {
				sum := 0
				for _, p := range s.preds {
					sum += p.mid()
				}
				at[s] = sum / max(len(s.preds), 1)
			}
			slices.SortStableFunc(col, func(a, b *slot) int { return at[a] - at[b] })
		}
		w := 0
		for _, s := range col {
			if s.n != nil {
				w = max(w, s.n.W)
			}
		}
		y := (g.h - heights[l]) / 2
		for _, s := range col {
			s.y = y
			if s.n != nil {
				s.n.X, s.n.Y = x+(w-s.n.W)/2, y
			}
			y += s.h + rowGap
		}
		g.colX, g.colW = append(g.colX, x), append(g.colW, w)
		x += w + colGap
	}
}

// size gives a box room for its three lines of text, whose baselines are in
// page.html.tmpl, and for the picture of a looprail step's looprail below
// them.
func size(n *gnode) {
	w, h := n.box()
	n.BW, n.BH = w, h
	if n.Flow != nil {
		w = max(w, n.Flow.W+2*runInset)
		n.FY, h = h, h+n.Flow.H+runInset
		n.FX = (w - n.Flow.W) / 2
	}
	n.W, n.H, n.TX = w, h, nodePadX
	if n.Shape == shapeAgent {
		n.TX = agentPadX
	}
}

// box is the size of the box with its picture closed.
func (n *gnode) box() (int, int) {
	name, kind, note := textW(n.Name, nameSize), textW(n.Kind, kindSize), textW(n.Note, kindSize)
	switch n.Shape {
	case shapeAgent:
		w := max(agentW, name+2*agentPadX, agentPadX+kindDot+kind+n.forEachW()+eyeW)
		if n.Note == "" {
			return w, agentH
		}
		return max(w, agentPadX+note+eyeW), agentNoteH
	case shapeShield:
		w := max(shieldW, name+nodePadX+badgeW, nodePadX+kindDot+kind, note+2*nodePadX)
		if n.forEachW() > 0 {
			w = max(w, note+nodePadX+forEachFromRight+2)
		}
		return w, shieldH
	case shapeDoor:
		return max(doorW, name+2*nodePadX, nodePadX+kindDot+kind), doorH
	}
	pad := 0
	if n.Flow != nil {
		pad = toggleW
	}
	if n.Badge {
		pad += badgeW
	}
	w := max(nodeMinW, name+pad+2*nodePadX, kind+kindDot+n.forEachW()+2*nodePadX, note+2*nodePadX)
	if n.Note == "" {
		return w, nodeH
	}
	return w, nodeH + noteH
}

// shape gives the box the shape of its kind on the V2 page.
func (n *gnode) shape() {
	switch n.Kind {
	case spec.KindAgent:
		n.Shape = shapeAgent
	case spec.KindShellGate:
		n.Shape = shapeShield
	case inputsKind:
		n.Shape = shapeDoor
	}
	n.Badge = n.Kind == spec.KindShellGate || n.Kind == spec.KindAgentGate
}

func textW(text string, size int) int {
	return utf8.RuneCountInString(text) * size * 3 / 5
}

// byLayer puts each step one layer after every step it needs. The loader
// has already refused a cycle, so the walk settles.
func byLayer(steps []*spec.Step) []int {
	byName := make(map[string]*spec.Step, len(steps))
	for _, s := range steps {
		byName[s.Name] = s
	}
	layer := map[string]int{}
	var of func(s *spec.Step, path map[string]bool) int
	of = func(s *spec.Step, path map[string]bool) int {
		if l, ok := layer[s.Name]; ok {
			return l
		}
		if path[s.Name] {
			return 0
		}
		path[s.Name] = true
		l := 0
		for _, name := range s.Needs {
			if up := byName[name]; up != nil {
				l = max(l, of(up, path)+1)
			}
		}
		layer[s.Name] = l
		return l
	}
	out := make([]int, len(steps))
	for i, s := range steps {
		out[i] = of(s, map[string]bool{})
	}
	return out
}

// needs draws each chain from the right of the box needed to the left of
// the box that needs it. The edges into one box enter in the order they
// come from, top to bottom, so they do not cross at the box.
func (f *flow) needs(g *grid, chains [][]*slot) {
	into := map[*slot][]int{}
	for k, c := range chains {
		dst := c[len(c)-1]
		into[dst] = append(into[dst], k)
	}
	before := func(k int) int { return chains[k][len(chains[k])-2].mid() }
	for _, in := range into {
		slices.SortStableFunc(in, func(a, b int) int { return before(a) - before(b) })
	}
	for k, c := range chains {
		dst := c[len(c)-1]
		in := into[dst]
		i := slices.Index(in, k)
		spread := min(dst.h-16, 14*(len(in)-1))
		ty := dst.mid()
		if len(in) > 1 {
			ty = dst.mid() - spread/2 + spread*i/(len(in)-1)
		}
		src := c[0].n
		var b strings.Builder
		px, py := src.X+src.W, c[0].mid()
		fmt.Fprintf(&b, "M %d %d", px, py)
		for _, s := range c[1 : len(c)-1] {
			x := g.colX[s.layer]
			bezier(&b, px, py, x, s.mid())
			px, py = x+g.colW[s.layer], s.mid()
			fmt.Fprintf(&b, " L %d %d", px, py)
		}
		bezier(&b, px, py, dst.n.X, ty)
		f.Edges = append(f.Edges, &gedge{Class: "needs", From: src.ID, To: dst.n.ID, D: b.String()})
	}
}

func bezier(b *strings.Builder, x1, y1, x2, y2 int) {
	dx := (x2 - x1) / 2
	fmt.Fprintf(b, " C %d %d %d %d %d %d", x1+dx, y1, x2-dx, y2, x2, y2)
}

// loops draws the on_fail edges. One from a step in the top half of the
// picture runs above it, and any other below, each in its own lane, and
// each takes its own track down the gaps it uses.
func (f *flow) loops(g *grid, steps []*spec.Step, nodes []*gnode, index map[string]int) {
	lanes := [2]int{}
	tracks := map[int]int{}
	track := func(x, dir int) int {
		tracks[x]++
		return x + dir*gapStep*tracks[x]
	}
	minX, maxX, minY, maxY := 0, f.W, 0, f.H
	for i, s := range steps {
		j, ok := index[s.OnFail]
		if s.OnFail == "" || !ok {
			continue
		}
		src, dst := nodes[i], nodes[j]
		src.Fail = dst.ID
		above := 2*(src.Y+src.H/2) < f.H
		side := 1
		if above {
			side = 0
		}
		lane := f.H + failGap + lanes[side]*laneGap
		if above {
			lane = -failGap - lanes[side]*laneGap
		}
		lanes[side]++
		sy, ty := src.Y+src.H*3/4, dst.Y+dst.H*3/4
		if above {
			sy, ty = src.Y+src.H/4, dst.Y+dst.H/4
		}
		out := track(g.colX[src.Layer]+g.colW[src.Layer], 1)
		in := track(g.colX[dst.Layer], -1)
		label := "on_fail"
		if s.MaxLoops != nil {
			label = fmt.Sprintf("on_fail x%d", *s.MaxLoops)
		}
		d := orthogonal([][2]int{{src.X + src.W, sy}, {out, sy}, {out, lane}, {in, lane}, {in, ty}, {dst.X, ty}})
		f.Edges = append(f.Edges, &gedge{Class: "fail", From: src.ID, To: dst.ID, D: d})
		lx := min(in, out) + corner + 4
		ly := lane + 13
		if above {
			ly = lane - 5
		}
		src.FailLabel = label
		f.Labels = append(f.Labels, &glabel{X: lx, Y: ly, Text: label})
		minX, maxX = min(minX, in-2), max(maxX, out+2, lx+textW(label, kindSize))
		minY, maxY = min(minY, lane-laneGap+4), max(maxY, lane+laneGap-4)
	}
	f.OX, f.OY = -minX, -minY
	f.W, f.H = maxX-minX, maxY-minY
}

// orthogonal joins the points with straight lines and rounded corners.
func orthogonal(pts [][2]int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "M %d %d", pts[0][0], pts[0][1])
	for i := 1; i < len(pts)-1; i++ {
		p, c, n := pts[i-1], pts[i], pts[i+1]
		r := min(corner, dist(p, c)/2, dist(c, n)/2)
		a := toward(c, p, r)
		z := toward(c, n, r)
		fmt.Fprintf(&b, " L %d %d Q %d %d %d %d", a[0], a[1], c[0], c[1], z[0], z[1])
	}
	last := pts[len(pts)-1]
	fmt.Fprintf(&b, " L %d %d", last[0], last[1])
	return b.String()
}

func dist(a, b [2]int) int {
	return max(a[0]-b[0], b[0]-a[0], a[1]-b[1], b[1]-a[1])
}

func toward(from, to [2]int, r int) [2]int {
	step := func(a, b int) int {
		switch {
		case b > a:
			return a + r
		case b < a:
			return a - r
		}
		return a
	}
	return [2]int{step(from[0], to[0]), step(from[1], to[1])}
}

// inOrder lists the boxes in the order the stepper walks them: by column,
// and top to bottom within a column.
func inOrder(nodes []*gnode) []*gnode {
	out := slices.Clone(nodes)
	slices.SortStableFunc(out, func(a, b *gnode) int {
		if a.Layer != b.Layer {
			return a.Layer - b.Layer
		}
		return a.Y - b.Y
	})
	return out
}

// Layout is layoutJSON, for the page.
func (f *flow) Layout() string { return layoutJSON }

// ToggleX places a looprail step's button in its top right corner; page.js
// moves it the same way when the box changes width.
// forEachW is the room a for_each step's icon takes beside its kind.
func (n *gnode) forEachW() int {
	if n.Card != nil && n.Card.ForEach != "" {
		return forEachDot
	}
	return 0
}

// ForEachX is where the icon of a for_each step sits: after its kind, or,
// in a shield, which its kind fills, in the lower right beside its note.
func (n *gnode) ForEachX() int {
	if n.Shape == shapeShield {
		return n.W - forEachFromRight
	}
	return n.TX + kindDot + textW(n.Kind, kindSize)
}

// forEachFromRight is how far left of a shield's right edge its for_each
// icon starts.
const forEachFromRight = 34

func (n *gnode) ForEachY() int {
	if n.Shape == shapeShield {
		return n.KindY() + 4
	}
	return n.IconY()
}

// NameY, IconY, KindY and NoteY are the baselines of the box's three lines
// of text, and the top of the kind's icon.
func (n *gnode) NameY() int {
	if n.Shape == shapeAgent {
		return agentNameY
	}
	return plainNameY
}

func (n *gnode) IconY() int { return n.NameY() + 5 }
func (n *gnode) KindY() int { return n.NameY() + 16 }
func (n *gnode) NoteY() int { return n.NameY() + 31 }

// EyeX and EyeY are the centre of an agent's eye.
func (n *gnode) EyeX() int { return n.BW - 18 }
func (n *gnode) EyeY() int { return n.BH/2 + 17 }

func (n *gnode) PupilX() int { return n.EyeX() - 2 }
func (n *gnode) PupilY() int { return n.EyeY() + 2 }

// DoorPanelW and KnobX place a door's panels and knob, and DoorStepW is the
// step under it, wider than the door.
func (n *gnode) DoorPanelW() int { return n.BW - 20 }
func (n *gnode) KnobX() int      { return n.BW - 12 }
func (n *gnode) DoorStepW() int  { return n.BW + 14 }

// Cap is the outline of an agent's cap, and Shield the outline of a
// shell-gate.
func (n *gnode) Cap() string {
	return fmt.Sprintf("M2 0H%dQ%d 0 %d 2V20L0 10V2Q0 0 2 0z", n.BW-2, n.BW, n.BW)
}

func (n *gnode) Shield() string {
	w := n.BW
	return fmt.Sprintf("M3 0H%dQ%d 0 %d 3V52C%d 72 %d 78 %d 86C%d 78 0 72 0 52V3Q0 0 3 0z", w-3, w, w, w, w*74/100, w/2, w*26/100)
}

// BadgeX moves a gate's badge, drawn for a box nodeMinW wide, to its right
// edge.
func (n *gnode) BadgeX() int { return n.BW - nodeMinW }

func (n *gnode) ToggleX() int { return n.W - nodePadX - 20 }
