package progress

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The states of a step, an item or a frame. Failed is only a failure that
// asks a person what to do; a step that failed and asks nothing is Sent
// when a gate's rejection sends the run back, and Stopped otherwise.
const (
	Pending = "pending"
	Running = "running"
	Asking  = "asking"
	Failed  = "failed"
	Sent    = "sent"
	Stopped = "stopped"
	Passed  = "passed"
	Skipped = "skipped"
	// Again is a step that passed in a round a gate sent back: it will
	// run again.
	Again = "again"
	// Open is an item of a for_each step whose event has not come: no
	// event says an item started, so it is not finished, not running.
	Open = "open"
)

// Frame is one run of a looprail file: the run itself, an item of a
// looprail step, or a looprail step that runs once. Its steps are the
// design's under Key.
type Frame struct {
	// Key is the design's name of the looprail step it runs, empty for the
	// run itself; Prefix is what its steps' event names start with, as
	// outer[1]/inner[0]; Loop is the same with each looprail step's loop,
	// as outer@1[1]/inner@2[0], which names it.
	Key, Prefix, Loop string
	Nodes             []*Node
}

// Node is one step of a frame.
type Node struct {
	D events.DesignStep
	// Name is the step's own name, Key its name in the events and Loop its
	// loop path, which names it.
	Name, Key, Loop string
	S               *model.Step
	St              string
	// Q is the open question of the step, or of the first item of it that
	// asks.
	Q *model.Request
	// Rej counts the times the gate sent the run back, at least that many
	// when More; Max is its max_loops when the caller knows it.
	Rej  int
	More bool
	Max  int
	// Items are a for_each step's items, once their list or an item's
	// event is known; Hatch says the list is not known yet, set by Src.
	Items []*Item
	Hatch bool
	Src   string
	// Frame is the run of a looprail step that runs once, or of the one
	// item of a for_each looprail step, which is drawn as a plain step.
	Frame *Frame
}

// Item is one item of a for_each step, Index from 0.
type Item struct {
	Index int
	Label string
	St    string
	It    *model.Item
	Q     *model.Request
	// Frame is the item's run, for a looprail step's item, and Loop names
	// it.
	Frame *Frame
	Loop  string
}

// Link is one step of the way from the run to a step: a looprail step,
// with the item it goes into when it runs per item.
type Link struct {
	Node *Node
	Item *Item
}

// Leaf is a step that runs no looprail, with the way to it.
type Leaf struct {
	Node  *Node
	Chain []Link
}

// Tree builds the frames of a run from its design and its model. Root
// builds them, and fills Leaves: the steps that run no looprail, each
// with its way down.
type Tree struct {
	Run    *model.Run
	kids   map[string][]events.DesignStep
	caps   map[string]int
	Leaves []Leaf
}

// NewTree is the tree of run, with the max_loops of its gates by the
// design's step name in caps, nil when they are not known.
func NewTree(run *model.Run, caps map[string]int) *Tree {
	t := &Tree{Run: run, kids: map[string][]events.DesignStep{}, caps: caps}
	if run.Design == nil {
		return t
	}
	for _, d := range run.Design.Steps {
		parent, _ := splitLast(d.Step)
		t.kids[parent] = append(t.kids[parent], d)
	}
	return t
}

// splitLast splits a design step's name into the looprail step it is in
// and its own name.
func splitLast(key string) (parent, name string) {
	if i := strings.LastIndex(key, "/"); i >= 0 {
		return key[:i], key[i+1:]
	}
	return "", key
}

func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
}

// Root is the frame of the run itself, with every frame under it.
func (t *Tree) Root() *Frame {
	f := t.frame("", "", "")
	t.walk(f, nil)
	return f
}

func (t *Tree) frame(key, prefix, loop string) *Frame {
	f := &Frame{Key: key, Prefix: prefix, Loop: loop}
	for _, d := range t.kids[key] {
		_, name := splitLast(d.Step)
		n := &Node{D: d, Name: name, Key: join(prefix, name), Max: t.caps[d.Step]}
		n.S = t.Run.Step(n.Key)
		n.Loop = join(loop, name)
		if n.S != nil && n.S.LoopPath != "" {
			n.Loop = n.S.LoopPath
		}
		f.Nodes = append(f.Nodes, n)
	}
	for _, n := range f.Nodes {
		t.fill(f, n)
	}
	t.again(f)
	return f
}

// fill works out what n shows: its items, the frames under it and its
// state.
func (t *Tree) fill(f *Frame, n *Node) {
	if n.S != nil && Gate(n.D.Kind, n.S) {
		n.Rej, n.More = n.S.Backs()
		if n.S.Status == model.Failed && (n.S.Outcome == "rejected" || n.D.OnFail != "") {
			n.Rej++
		}
	}
	rail := n.D.Kind == spec.KindLooprail
	loops := 1
	if n.S != nil && n.S.Loops > 1 {
		loops = n.S.Loops
	}
	inner := join(f.Loop, n.Name) + "@" + strconv.Itoa(loops)
	if n.S != nil && n.S.LoopPath != "" {
		inner = n.S.LoopPath + "@" + strconv.Itoa(loops)
	}
	if n.D.ForEach == "" {
		if rail && n.S != nil {
			n.Frame = t.frame(n.D.Step, n.Key, inner)
		}
		n.St = t.own(n, n.Frame)
		return
	}
	list, known, src := t.list(f, n)
	count := len(list)
	if !known && n.S != nil {
		for _, it := range n.S.Items {
			count = max(count, it.Index+1)
		}
	}
	n.Hatch, n.Src = !known && count == 0, src
	for i := range count {
		it := &Item{Index: i, Loop: inner + "[" + strconv.Itoa(i) + "]"}
		raw := ""
		if i < len(list) {
			if b, err := json.Marshal(list[i]); err == nil {
				raw = string(b)
			}
		}
		if n.S != nil {
			it.It = n.S.Item(i)
		}
		if it.It != nil && it.It.Label != "" {
			raw = it.It.Label
		}
		it.Label = model.Label(raw, i+1)
		if rail && n.S != nil {
			it.Frame = t.frame(n.D.Step, n.Key+"["+strconv.Itoa(i)+"]", it.Loop)
		}
		it.St = t.itemState(n, it)
		n.Items = append(n.Items, it)
	}
	if rail && len(n.Items) == 1 {
		n.Frame = n.Items[0].Frame
	}
	n.St = t.own(n, nil)
}

// list is the list a for_each step runs over, once it is known, and the
// step that sets it: an earlier step's output, once that step passed, or
// an input of the run.
func (t *Tree) list(f *Frame, n *Node) ([]any, bool, string) {
	for _, tk := range n.D.Takes {
		_, from := splitLast(tk.Step)
		if !strings.Contains(n.D.ForEach, "steps."+from+".outputs."+tk.Output) {
			continue
		}
		s := t.Run.Step(join(f.Prefix, from))
		if s == nil || s.Status != model.Passed {
			return nil, false, from
		}
		list, ok := s.Outputs[tk.Output].([]any)
		return list, ok, from
	}
	if m := inputRef.FindStringSubmatch(n.D.ForEach); m != nil {
		prefix := f.Prefix
		if prefix != "" {
			prefix += "/"
		}
		list, ok := t.Run.Inputs[prefix][m[1]].([]any)
		return list, ok, "the inputs"
	}
	return nil, false, "an earlier step"
}

var inputRef = regexp.MustCompile(`inputs\.([A-Za-z0-9_-]+)`)

// own is the state of a step from its own event, the question that names
// it and, for a looprail step, the frames under it.
func (t *Tree) own(n *Node, under *Frame) string {
	if q := t.question(n.Key, nil); q != nil {
		n.Q = q
		if q.Failure != nil {
			return Failed
		}
		return Asking
	}
	inner := ""
	switch {
	case under != nil:
		inner = under.state()
	case len(n.Items) > 0:
		inner = itemsState(n.Items)
	}
	for _, it := range n.Items {
		if it.Q != nil && n.Q == nil {
			n.Q = it.Q
		}
	}
	if inner == Asking || inner == Failed {
		return inner
	}
	if n.S == nil {
		return Pending
	}
	switch n.S.Status {
	case model.Running:
		return Running
	case model.Passed:
		return Passed
	case model.Skipped:
		return Skipped
	case model.Failed:
		if n.S.Outcome == "rejected" || n.D.OnFail != "" {
			return Sent
		}
		return Stopped
	}
	if inner == Running {
		return Running
	}
	return Pending
}

// itemState is the state of one item of n.
func (t *Tree) itemState(n *Node, it *Item) string {
	if it.Frame != nil {
		inner := it.Frame.state()
		if q := it.Frame.question(); q != nil {
			it.Q = q
		}
		switch {
		case inner == Asking || inner == Failed:
			return inner
		case it.It != nil && it.It.Status == model.Passed:
			return Passed
		case it.It != nil && it.It.Status == model.Failed:
			return Stopped
		case it.It != nil && it.It.Status == model.Skipped:
			return Skipped
		case n.S == nil || n.S.Status == model.Pending:
			return Pending
		}
		return inner
	}
	idx := it.Index
	if q := t.question(n.Key, &idx); q != nil {
		it.Q = q
		if q.Failure != nil {
			return Failed
		}
		return Asking
	}
	switch {
	case it.It == nil && n.S != nil && n.S.Status == model.Running:
		return Open
	case it.It == nil:
		return Pending
	case it.It.Status == model.Failed:
		return Stopped
	case it.It.Status == model.Running:
		return Open
	}
	return it.It.Status
}

// question is the open question of the step named key, or of its item
// when item is not nil.
func (t *Tree) question(key string, item *int) *model.Request {
	for _, r := range t.Run.Requests {
		if r.Kind != model.KindQuestion || r.Step != key {
			continue
		}
		if item == nil || r.Item != nil && *r.Item == *item {
			return r
		}
	}
	return nil
}

// again marks the steps a gate's send-back will run again: those after the
// step it sent the run back to that settled before that step last
// started.
func (t *Tree) again(f *Frame) {
	for gi, g := range f.Nodes {
		if g.D.OnFail == "" {
			continue
		}
		ti := slices.IndexFunc(f.Nodes, func(n *Node) bool { return n.D.Step == g.D.OnFail })
		if ti < 0 || ti >= gi || f.Nodes[ti].S == nil || f.Nodes[ti].S.Started == nil {
			continue
		}
		from := *f.Nodes[ti].S.Started
		for _, n := range f.Nodes[ti+1 : gi+1] {
			if n.S != nil && n.S.Finished != nil && n.S.Finished.Before(from) && settledState(n.St) {
				n.St = Again
			}
		}
	}
}

func settledState(st string) bool {
	return st == Passed || st == Skipped || st == Sent || st == Stopped
}

// state is a frame's state from its steps: asking or failed when one
// asks, running once one started, passed once all settled.
func (f *Frame) state() string {
	var asking, failed, started, open bool
	for _, n := range f.Nodes {
		switch n.St {
		case Asking:
			asking = true
		case Failed:
			failed = true
		case Pending, Again:
			open = true
		case Running, Open:
			open, started = true, true
		default:
			started = true
		}
	}
	switch {
	case failed:
		return Failed
	case asking:
		return Asking
	case started && open:
		return Running
	case started:
		return Passed
	}
	return Pending
}

// question is the first open question in the frame, at any depth.
func (f *Frame) question() *model.Request {
	for _, n := range f.Nodes {
		if n.Q != nil {
			return n.Q
		}
	}
	return nil
}

func itemsState(items []*Item) string {
	var asking, running bool
	for _, it := range items {
		switch it.St {
		case Failed:
			return Failed
		case Asking:
			asking = true
		case Running, Open:
			running = true
		}
	}
	switch {
	case asking:
		return Asking
	case running:
		return Running
	}
	return ""
}

// walk collects the steps that run no looprail, each with its way down.
func (t *Tree) walk(f *Frame, chain []Link) {
	for _, n := range f.Nodes {
		switch {
		case n.D.Kind == spec.KindLooprail && len(n.Items) > 1:
			for _, it := range n.Items {
				if it.Frame != nil {
					t.walk(it.Frame, append(slices.Clone(chain), Link{Node: n, Item: it}))
				}
			}
		case n.Frame != nil:
			var it *Item
			if len(n.Items) == 1 {
				it = n.Items[0]
			}
			t.walk(n.Frame, append(slices.Clone(chain), Link{Node: n, Item: it}))
		default:
			t.Leaves = append(t.Leaves, Leaf{Node: n, Chain: chain})
		}
	}
}

// Gate says the step is a gate.
func Gate(kind string, s *model.Step) bool {
	return strings.HasSuffix(kind, "gate") || s != nil && s.Accepted != nil
}

// Live says a state is one the focus follows.
func Live(st string) bool { return st == Asking || st == Failed || st == Running }

// Focus is the place that runs now: the step a person is asked about,
// else one that failed and asks, else the one running longest, and the
// way down to it. A pinned item narrows it to the steps in that item.
type Focus struct {
	Leaf  *Node
	Chain []Link
	// Frame is the frame the focus is in: the leaf's, or a pinned item's
	// with nothing live in it.
	Frame *Frame
	// Tiles is the outermost for_each looprail step on the way with two
	// items or more, and the item the way goes into; it is nil when the
	// leaf itself runs per item.
	Tiles *Link
	// Others counts the other steps live now.
	Others int
	Pinned bool
}

func rank(st string) int {
	switch st {
	case Asking:
		return 0
	case Failed:
		return 1
	}
	return 2
}

// Started is when the step of n last started, zero when it did not.
func Started(n *Node) time.Time {
	if n.S != nil && n.S.Started != nil {
		return *n.S.Started
	}
	return time.Time{}
}

// FocusOf picks the focus of the tree t built from root, with the item
// whose loop path is pin pinned.
func (t *Tree) FocusOf(root *Frame, pin string) *Focus {
	var cands []Leaf
	for _, l := range t.Leaves {
		if Live(l.Node.St) {
			cands = append(cands, l)
		}
	}
	in := func(l Leaf) bool {
		return slices.ContainsFunc(l.Chain, func(k Link) bool { return k.Item != nil && k.Item.Loop == pin })
	}
	pinned := false
	if pin != "" {
		var narrowed []Leaf
		for _, l := range cands {
			if in(l) {
				narrowed = append(narrowed, l)
			}
		}
		if len(narrowed) > 0 {
			cands, pinned = narrowed, true
		} else if f := t.pinnedFrame(pin); f != nil {
			return f
		}
	}
	slices.SortStableFunc(cands, func(a, b Leaf) int {
		if r := rank(a.Node.St) - rank(b.Node.St); r != 0 {
			return r
		}
		return Started(a.Node).Compare(Started(b.Node))
	})
	if len(cands) == 0 {
		return t.between(root)
	}
	l := cands[0]
	fc := &Focus{Leaf: l.Node, Chain: l.Chain, Frame: chainFrame(root, l.Chain), Others: len(cands) - 1, Pinned: pinned}
	fc.Tiles = tilesOf(l.Chain)
	return fc
}

// between is the focus of a run between steps: no step runs, asks or
// failed. It keeps the frame of the step that started last, so the stack
// stays where the run was, but has no leaf: that step is not the current
// one, as it passed or stopped. It is nil when no step started or the run
// is done.
func (t *Tree) between(root *Frame) *Focus {
	var last *Leaf
	for i, l := range t.Leaves {
		if l.Node.S != nil && l.Node.S.Started != nil && l.Node.St != Again && (last == nil || l.Node.S.Started.After(*last.Node.S.Started)) {
			last = &t.Leaves[i]
		}
	}
	if last == nil || t.Run.State == events.RunDone {
		return nil
	}
	return &Focus{Chain: last.Chain, Frame: chainFrame(root, last.Chain), Tiles: tilesOf(last.Chain)}
}

// chainFrame is the frame at the end of chain: root when it is empty.
func chainFrame(root *Frame, chain []Link) *Frame {
	k := len(chain)
	if k == 0 {
		return root
	}
	if last := chain[k-1]; last.Item != nil {
		return last.Item.Frame
	}
	return chain[k-1].Node.Frame
}

// tilesOf is the outermost for_each looprail step on chain with two items
// or more, and the item chain goes into.
func tilesOf(chain []Link) *Link {
	for i, k := range chain {
		if len(k.Node.Items) > 1 {
			return &chain[i]
		}
	}
	return nil
}

// pinnedFrame is the focus on the item whose loop path is pin, when no
// step is live in it: its frame, with no leaf.
func (t *Tree) pinnedFrame(pin string) *Focus {
	for _, l := range t.Leaves {
		for i, k := range l.Chain {
			if k.Item != nil && k.Item.Loop == pin && k.Item.Frame != nil {
				chain := slices.Clone(l.Chain[:i+1])
				return &Focus{Chain: chain, Frame: k.Item.Frame, Tiles: tilesOf(chain), Pinned: true}
			}
		}
	}
	return nil
}

// PassedCount counts the steps of nodes that passed or were skipped.
func PassedCount(nodes []*Node) int {
	n := 0
	for _, x := range nodes {
		if x.St == Passed || x.St == Skipped {
			n++
		}
	}
	return n
}

// ItemsPassed counts the items that passed.
func ItemsPassed(items []*Item) int {
	n := 0
	for _, it := range items {
		if it.St == Passed {
			n++
		}
	}
	return n
}

// SentBack counts the times the gates of nodes sent the run back.
func SentBack(nodes []*Node) (int, bool) {
	n, more := 0, false
	for _, x := range nodes {
		n += x.Rej
		more = more || x.More
	}
	return n, more
}
