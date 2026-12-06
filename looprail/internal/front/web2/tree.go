package web2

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

// The states a stop, an item or a frame shows. failed is only a failure
// that asks a person what to do; a step that failed and asks nothing is
// sent back when a gate's rejection sends the run back, and stopped
// otherwise.
const (
	stPending = "pending"
	stRunning = "running"
	stAsking  = "asking"
	stFailed  = "failed"
	stSent    = "sent"
	stStopped = "stopped"
	stPassed  = "passed"
	stSkipped = "skipped"
	// stAgain is a step that passed in a round a gate sent back: it will
	// run again.
	stAgain = "again"
	// stOpen is an item of a for_each step whose event has not come: no
	// event says an item started, so it is not finished, not running.
	stOpen = "open"
)

// stateWords are the words of each state.
var stateWords = map[string]string{
	stPending: "not started", stRunning: "running", stAsking: "asks you", stFailed: "failed, asks you",
	stSent: "sent back", stStopped: "failed", stPassed: "passed", stSkipped: "skipped", stAgain: "will run again",
	stOpen: "not finished",
}

// frame is one run of a looprail file: the run itself, an item of a
// looprail step, or a looprail step that runs once. Its steps are the
// design's under key.
type frame struct {
	// key is the design's name of the looprail step it runs, empty for the
	// run itself; prefix is what its steps' event names start with, as
	// outer[1]/inner[0]; loop is the same with each looprail step's loop, as
	// outer@1[1]/inner@2[0], which names it.
	key, prefix, loop string
	nodes             []*node
	// design says the frame is a looprail step's that has not run, drawn
	// from the design alone: its steps have no loop path of their own yet.
	design bool
}

// node is one step of a frame.
type node struct {
	d events.DesignStep
	// name is the step's own name, key its name in the events and loop its
	// loop path, which names it.
	name, key, loop string
	s               *model.Step
	st              string
	// q is the open question of the step, or of the first item of it that
	// asks.
	q *model.Request
	// rej counts the times the gate sent the run back, at least that many
	// when more; max is its max_loops when the page knows it.
	rej  int
	more bool
	max  int
	// items are a for_each step's items, once their list or an item's
	// event is known; hatch says the list is not known yet, set by src.
	items []*item
	hatch bool
	src   string
	// frame is the run of a looprail step that runs once, or of the one
	// item of a for_each looprail step, which is drawn as a plain stop.
	frame *frame
}

// item is one item of a for_each step.
type item struct {
	i int
	// label is what the page calls it, and raw its value as JSON, empty
	// when not known yet.
	label, raw string
	st         string
	it         *model.Item
	q          *model.Request
	// frame is the item's run, for a looprail step's item, and loop names
	// it.
	frame *frame
	loop  string
}

// link is one step of the way from the run to a step: a looprail step,
// with the item it goes into when it runs per item.
type link struct {
	n  *node
	it *item
}

// leaf is a step that runs no looprail, with the way to it.
type leaf struct {
	n     *node
	chain []link
}

// tree builds the frames of a run from its design and its model.
type tree struct {
	run    *model.Run
	kids   map[string][]events.DesignStep
	caps   map[string]int
	leaves []leaf
}

func newTree(run *model.Run, caps map[string]int) *tree {
	t := &tree{run: run, kids: map[string][]events.DesignStep{}, caps: caps}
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

// root is the frame of the run itself, with every frame under it.
func (t *tree) root() *frame {
	f := t.frame("", "", "")
	t.walk(f, nil)
	return f
}

func (t *tree) frame(key, prefix, loop string) *frame {
	f := &frame{key: key, prefix: prefix, loop: loop}
	for _, d := range t.kids[key] {
		_, name := splitLast(d.Step)
		n := &node{d: d, name: name, key: join(prefix, name), max: t.caps[d.Step]}
		n.s = t.run.Step(n.key)
		n.loop = join(loop, name)
		if n.s != nil && n.s.LoopPath != "" {
			n.loop = n.s.LoopPath
		}
		f.nodes = append(f.nodes, n)
	}
	for _, n := range f.nodes {
		t.fill(f, n)
	}
	t.again(f)
	return f
}

// fill works out what n shows: its items, the frames under it and its
// state.
func (t *tree) fill(f *frame, n *node) {
	if n.s != nil && gate(n.d.Kind, n.s) {
		n.rej, n.more = n.s.Backs()
		if n.s.Status == model.Failed && (n.s.Outcome == "rejected" || n.d.OnFail != "") {
			n.rej++
		}
	}
	rail := n.d.Kind == spec.KindLooprail
	loops := 1
	if n.s != nil && n.s.Loops > 1 {
		loops = n.s.Loops
	}
	inner := join(f.loop, n.name) + "@" + strconv.Itoa(loops)
	if n.s != nil && n.s.LoopPath != "" {
		inner = n.s.LoopPath + "@" + strconv.Itoa(loops)
	}
	if n.d.ForEach == "" {
		if rail && n.s != nil {
			n.frame = t.frame(n.d.Step, n.key, inner)
		}
		n.st = t.own(n, n.frame)
		return
	}
	list, known, src := t.list(f, n)
	count := len(list)
	if !known && n.s != nil {
		for _, it := range n.s.Items {
			count = max(count, it.Index+1)
		}
	}
	n.hatch, n.src = !known && count == 0, src
	for i := range count {
		it := &item{i: i, loop: inner + "[" + strconv.Itoa(i) + "]"}
		raw := ""
		if i < len(list) {
			if b, err := json.Marshal(list[i]); err == nil {
				raw = string(b)
			}
		}
		if n.s != nil {
			it.it = n.s.Item(i)
		}
		if it.it != nil && it.it.Label != "" {
			raw = it.it.Label
		}
		it.label, it.raw = model.Label(raw, i+1), raw
		if rail && n.s != nil {
			it.frame = t.frame(n.d.Step, n.key+"["+strconv.Itoa(i)+"]", it.loop)
		}
		it.st = t.itemState(n, it)
		n.items = append(n.items, it)
	}
	if rail && len(n.items) == 1 {
		n.frame = n.items[0].frame
	}
	n.st = t.own(n, nil)
}

// list is the list a for_each step runs over, once it is known, and the
// step that sets it: an earlier step's output, once that step passed, or
// an input of the run.
func (t *tree) list(f *frame, n *node) ([]any, bool, string) {
	for _, tk := range n.d.Takes {
		_, from := splitLast(tk.Step)
		if !strings.Contains(n.d.ForEach, "steps."+from+".outputs."+tk.Output) {
			continue
		}
		s := t.run.Step(join(f.prefix, from))
		if s == nil || s.Status != model.Passed {
			return nil, false, from
		}
		list, ok := s.Outputs[tk.Output].([]any)
		return list, ok, from
	}
	if m := inputRef.FindStringSubmatch(n.d.ForEach); m != nil {
		prefix := f.prefix
		if prefix != "" {
			prefix += "/"
		}
		list, ok := t.run.Inputs[prefix][m[1]].([]any)
		return list, ok, "the inputs"
	}
	return nil, false, "an earlier step"
}

var inputRef = regexp.MustCompile(`inputs\.([A-Za-z0-9_-]+)`)

// own is the state of a step from its own event, the question that names
// it and, for a looprail step, the frames under it.
func (t *tree) own(n *node, under *frame) string {
	if q := t.question(n.key, nil); q != nil {
		n.q = q
		if q.Failure != nil {
			return stFailed
		}
		return stAsking
	}
	inner := ""
	switch {
	case under != nil:
		inner = under.state()
	case len(n.items) > 0:
		inner = itemsState(n.items)
	}
	for _, it := range n.items {
		if it.q != nil && n.q == nil {
			n.q = it.q
		}
	}
	if inner == stAsking || inner == stFailed {
		return inner
	}
	if n.s == nil {
		return stPending
	}
	switch n.s.Status {
	case model.Running:
		return stRunning
	case model.Passed:
		return stPassed
	case model.Skipped:
		return stSkipped
	case model.Failed:
		if n.s.Outcome == "rejected" || n.d.OnFail != "" {
			return stSent
		}
		return stStopped
	}
	if inner == stRunning {
		return stRunning
	}
	return stPending
}

// itemState is the state of one item of n.
func (t *tree) itemState(n *node, it *item) string {
	if it.frame != nil {
		inner := it.frame.state()
		if q := it.frame.question(); q != nil {
			it.q = q
		}
		switch {
		case inner == stAsking || inner == stFailed:
			return inner
		case it.it != nil && it.it.Status == model.Passed:
			return stPassed
		case it.it != nil && it.it.Status == model.Failed:
			return stStopped
		case it.it != nil && it.it.Status == model.Skipped:
			return stSkipped
		case n.s == nil || n.s.Status == model.Pending:
			return stPending
		}
		return inner
	}
	idx := it.i
	if q := t.question(n.key, &idx); q != nil {
		it.q = q
		if q.Failure != nil {
			return stFailed
		}
		return stAsking
	}
	switch {
	case it.it == nil && n.s != nil && n.s.Status == model.Running:
		return stOpen
	case it.it == nil:
		return stPending
	case it.it.Status == model.Failed:
		return stStopped
	case it.it.Status == model.Running:
		return stOpen
	}
	return it.it.Status
}

// question is the open question of the step named key, or of its item
// when item is not nil.
func (t *tree) question(key string, item *int) *model.Request {
	for _, r := range t.run.Requests {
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
func (t *tree) again(f *frame) {
	for gi, g := range f.nodes {
		if g.d.OnFail == "" {
			continue
		}
		ti := slices.IndexFunc(f.nodes, func(n *node) bool { return n.d.Step == g.d.OnFail })
		if ti < 0 || ti >= gi || f.nodes[ti].s == nil || f.nodes[ti].s.Started == nil {
			continue
		}
		from := *f.nodes[ti].s.Started
		for _, n := range f.nodes[ti+1 : gi+1] {
			if n.s != nil && n.s.Finished != nil && n.s.Finished.Before(from) && settledState(n.st) {
				n.st = stAgain
			}
		}
	}
}

func settledState(st string) bool {
	return st == stPassed || st == stSkipped || st == stSent || st == stStopped
}

// state is a frame's state from its steps: asking or failed when one
// asks, running once one started, passed once all settled.
func (f *frame) state() string {
	var asking, failed, started, open bool
	for _, n := range f.nodes {
		switch n.st {
		case stAsking:
			asking = true
		case stFailed:
			failed = true
		case stPending, stAgain:
			open = true
		case stRunning, stOpen:
			open, started = true, true
		default:
			started = true
		}
	}
	switch {
	case failed:
		return stFailed
	case asking:
		return stAsking
	case started && open:
		return stRunning
	case started:
		return stPassed
	}
	return stPending
}

// question is the first open question in the frame, at any depth.
func (f *frame) question() *model.Request {
	for _, n := range f.nodes {
		if n.q != nil {
			return n.q
		}
	}
	return nil
}

func itemsState(items []*item) string {
	var asking, running bool
	for _, it := range items {
		switch it.st {
		case stFailed:
			return stFailed
		case stAsking:
			asking = true
		case stRunning, stOpen:
			running = true
		}
	}
	switch {
	case asking:
		return stAsking
	case running:
		return stRunning
	}
	return ""
}

// walk collects the steps that run no looprail, each with its way down.
func (t *tree) walk(f *frame, chain []link) {
	for _, n := range f.nodes {
		switch {
		case n.d.Kind == spec.KindLooprail && len(n.items) > 1:
			for _, it := range n.items {
				if it.frame != nil {
					t.walk(it.frame, append(slices.Clone(chain), link{n: n, it: it}))
				}
			}
		case n.frame != nil:
			var it *item
			if len(n.items) == 1 {
				it = n.items[0]
			}
			t.walk(n.frame, append(slices.Clone(chain), link{n: n, it: it}))
		default:
			t.leaves = append(t.leaves, leaf{n: n, chain: chain})
		}
	}
}

// gate says the step is a gate.
func gate(kind string, s *model.Step) bool {
	return strings.HasSuffix(kind, "gate") || s != nil && s.Accepted != nil
}

// live says a state is one the focus follows.
func live(st string) bool { return st == stAsking || st == stFailed || st == stRunning }

// focus is where the page looks: the step a person is asked about, else
// one that failed and asks, else the one running longest, and the way
// down to it. A pinned stop narrows it to the steps in that stop, or,
// when none of them is live, to the stop itself, with no leaf.
type focus struct {
	leaf  *node
	chain []link
	// frame is the frame the spotlight draws: the leaf's, or a pinned
	// item's with nothing live in it.
	frame *frame
	// tiles is the outermost for_each looprail step on the way with two
	// items or more, and the item the way goes into; it is nil when the
	// leaf itself runs per item.
	tiles *link
	// others counts the other steps live now.
	others int
	pinned bool
	// at is the stop a person pinned, nil when none is.
	at *spot
}

// spot is a stop a person can press: a step, or an item of a for_each
// step when it is not nil, with the looprail steps above it.
type spot struct {
	n     *node
	it    *item
	chain []link
}

// st is the spot's state.
func (s *spot) st() string {
	if s.it != nil {
		return s.it.st
	}
	return s.n.st
}

// own is the frame the spot runs, nil when it runs none or runs one per
// item.
func (s *spot) own() *frame {
	if s.it != nil {
		return s.it.frame
	}
	if len(s.n.items) <= 1 {
		return s.n.frame
	}
	return nil
}

// link is the step of the way down into the spot's own frame.
func (s *spot) link() link {
	it := s.it
	if it == nil && len(s.n.items) == 1 {
		it = s.n.items[0]
	}
	return link{n: s.n, it: it}
}

// holds says the leaf l is the spot or runs inside it.
func (s *spot) holds(l leaf) bool {
	if s.it != nil {
		return slices.ContainsFunc(l.chain, func(k link) bool { return k.it == s.it })
	}
	return l.n == s.n || slices.ContainsFunc(l.chain, func(k link) bool { return k.n == s.n })
}

// locate is the step or item of the tree from root whose loop path is
// pin, at any depth; nil when none is.
func locate(root *frame, pin string) *spot {
	if pin == "" {
		return nil
	}
	var found *spot
	var look func(f *frame, chain []link)
	look = func(f *frame, chain []link) {
		for _, n := range f.nodes {
			if found != nil {
				return
			}
			if n.loop == pin {
				found = &spot{n: n, chain: chain}
				return
			}
			for _, it := range n.items {
				if it.loop == pin {
					found = &spot{n: n, it: it, chain: chain}
					return
				}
			}
			switch {
			case len(n.items) > 1:
				for _, it := range n.items {
					if it.frame != nil {
						look(it.frame, append(slices.Clone(chain), link{n: n, it: it}))
					}
				}
			case n.frame != nil:
				s := spot{n: n}
				look(n.frame, append(slices.Clone(chain), s.link()))
			}
		}
	}
	look(root, nil)
	return found
}

func rank(st string) int {
	switch st {
	case stAsking:
		return 0
	case stFailed:
		return 1
	}
	return 2
}

func started(n *node) time.Time {
	if n.s != nil && n.s.Started != nil {
		return *n.s.Started
	}
	return time.Time{}
}

// focusOf picks the focus of the tree t built from root, with the step or
// item whose loop path is pin pinned. A pin that names no stop pins
// nothing.
func (t *tree) focusOf(root *frame, pin string) *focus {
	var cands []leaf
	for _, l := range t.leaves {
		if live(l.n.st) {
			cands = append(cands, l)
		}
	}
	at := locate(root, pin)
	if at != nil {
		var narrowed []leaf
		for _, l := range cands {
			if at.holds(l) {
				narrowed = append(narrowed, l)
			}
		}
		if len(narrowed) == 0 {
			return pinnedAt(root, at)
		}
		cands = narrowed
	}
	slices.SortStableFunc(cands, func(a, b leaf) int {
		if r := rank(a.n.st) - rank(b.n.st); r != 0 {
			return r
		}
		return started(a.n).Compare(started(b.n))
	})
	if len(cands) == 0 {
		return t.between(root)
	}
	l := cands[0]
	fc := &focus{leaf: l.n, chain: l.chain, frame: chainFrame(root, l.chain), others: len(cands) - 1, pinned: at != nil, at: at}
	fc.tiles = tilesOf(l.chain)
	return fc
}

// between is the focus of a run between steps: no step runs, asks or
// failed. It keeps the frame of the step that started last, so the stack
// stays where the run was, but has no leaf: that step is not the current
// one, as it passed or stopped. It is nil when no step started or the run
// is done.
func (t *tree) between(root *frame) *focus {
	var last *leaf
	for i, l := range t.leaves {
		if l.n.s != nil && l.n.s.Started != nil && l.n.st != stAgain && (last == nil || l.n.s.Started.After(*last.n.s.Started)) {
			last = &t.leaves[i]
		}
	}
	if last == nil || t.run.State == events.RunDone {
		return nil
	}
	return &focus{chain: last.chain, frame: chainFrame(root, last.chain), tiles: tilesOf(last.chain)}
}

// chainFrame is the frame at the end of chain: root when it is empty.
func chainFrame(root *frame, chain []link) *frame {
	k := len(chain)
	if k == 0 {
		return root
	}
	if last := chain[k-1]; last.it != nil {
		return last.it.frame
	}
	return chain[k-1].n.frame
}

// tilesOf is the outermost for_each looprail step on chain with two items
// or more, and the item chain goes into.
func tilesOf(chain []link) *link {
	for i, k := range chain {
		if len(k.n.items) > 1 {
			return &chain[i]
		}
	}
	return nil
}

// pinnedAt is the focus on the pinned stop at when no step is live in it,
// with no leaf: the frame it runs, when it runs one, else the frame it is
// a step of.
func pinnedAt(root *frame, at *spot) *focus {
	chain := slices.Clone(at.chain)
	f := at.own()
	if f != nil {
		chain = append(chain, at.link())
	} else {
		f = chainFrame(root, chain)
	}
	return &focus{chain: chain, frame: f, tiles: tilesOf(chain), pinned: true, at: at}
}

// crumb is the way down chain, as outer 900 › inner, each item named by its
// label when its step has two items or more.
func crumb(chain []link) string {
	parts := make([]string, 0, len(chain))
	for _, k := range chain {
		p := k.n.name
		if k.it != nil && len(k.n.items) > 1 {
			p += " " + k.it.label
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " › ")
}

// passedCount counts the steps of nodes that passed or were skipped.
func passedCount(nodes []*node) int {
	n := 0
	for _, x := range nodes {
		if x.st == stPassed || x.st == stSkipped {
			n++
		}
	}
	return n
}

func itemsPassed(items []*item) int {
	n := 0
	for _, it := range items {
		if it.st == stPassed {
			n++
		}
	}
	return n
}

// sentBack counts the times the gates of nodes sent the run back.
func sentBack(nodes []*node) (int, bool) {
	n, more := 0, false
	for _, x := range nodes {
		n += x.rej
		more = more || x.more
	}
	return n, more
}
