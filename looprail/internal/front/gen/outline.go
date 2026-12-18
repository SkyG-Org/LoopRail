package gen

import (
	"maps"
	"slices"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Outline is a run as run.outline answers with it: the words a report
// takes its nouns from, the looprail's, each step's and each nested
// looprail's names and descriptions, and the references a report copies.
type Outline struct {
	Looprail    string        `json:"looprail"`
	Description string        `json:"description,omitempty"`
	State       string        `json:"state"`
	Steps       []OutlineStep `json:"steps"`
	Inputs      []string      `json:"inputs,omitempty"`
	Outputs     []string      `json:"outputs,omitempty"`
	StateKeys   []string      `json:"state_keys,omitempty"`
	Requests    []OutlineAsk  `json:"requests,omitempty"`
	// Refs says how to write a reference.
	Refs string `json:"refs"`
}

// OutlineStep is one step of the outline.
type OutlineStep struct {
	Ref         string `json:"ref"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
	// Round is the loop the step is on, when past the first; SentBack
	// counts the times the step sent the run back, and SendsBackTo is the
	// step it sends it back to.
	Round       int    `json:"round,omitempty"`
	SentBack    int    `json:"sent_back,omitempty"`
	SendsBackTo string `json:"sends_back_to,omitempty"`
	// Items are a for_each step's.
	Items *OutlineItems `json:"items,omitempty"`
	// Looprail and LooprailDescription are those of the looprail a
	// looprail step runs, and Steps its steps, unless Folded says they were
	// folded.
	Looprail            string        `json:"looprail,omitempty"`
	LooprailDescription string        `json:"looprail_description,omitempty"`
	Steps               []OutlineStep `json:"steps,omitempty"`
	Folded              string        `json:"folded,omitempty"`
}

// OutlineItems are the items of a for_each step: their counts, and each
// listed with its reference and label, those that passed folded unless
// asked for.
type OutlineItems struct {
	Count    int           `json:"count"`
	Passed   int           `json:"passed"`
	Known    bool          `json:"known"`
	List     []OutlineItem `json:"list,omitempty"`
	Unlisted int           `json:"unlisted,omitempty"`
}

// OutlineItem is one item of a for_each step.
type OutlineItem struct {
	Ref    string        `json:"ref"`
	Label  string        `json:"label"`
	Status string        `json:"status"`
	Steps  []OutlineStep `json:"steps,omitempty"`
}

// OutlineAsk is one open request of the run, with the ids of its options,
// which a note's lean names.
type OutlineAsk struct {
	Ref     string   `json:"ref"`
	Step    string   `json:"step,omitempty"`
	Ask     string   `json:"ask"`
	Options []string `json:"options,omitempty"`
}

// refsHelp is what Outline.Refs says.
const refsHelp = "Copy each ref exactly: a step as listed, outer/inner for a step of a looprail step's run, step[2] for an item, step@2 for a round, request:<id>, input:<name>, output:<name> for the run's own output or output:<step>/<name> for one step's while the run goes, state:<key>."

// mostListed is how many items of a for_each step the outline lists when
// not asked for them all: the asking, failed and running ones first.
const mostListed = 12

// OutlineOf is the outline of the run snap reads: a looprail step that
// passed or has not started is folded to one line, and an item lists its
// steps only while it runs, asks or failed, unless open names their ref or
// all is set. A step's description is given once, on its first instance.
func OutlineOf(snap *progress.Snapshot, open []string, all bool) Outline {
	run := snap.Run
	o := Outline{State: run.State, Refs: refsHelp}
	if d := run.Design; d != nil {
		o.Looprail, o.Description = d.Looprail, d.Description
		for _, st := range d.State {
			o.StateKeys = append(o.StateKeys, st.Name)
		}
	}
	o.Inputs = slices.Sorted(maps.Keys(run.Inputs[""]))
	o.Outputs = slices.Sorted(maps.Keys(run.Outputs))
	for _, r := range run.Requests {
		ask := OutlineAsk{Ref: RefRequest + r.ID, Step: r.Step, Ask: r.Ask}
		for _, op := range r.Options {
			ask.Options = append(ask.Options, op.ID)
		}
		ask.Options = append(ask.Options, r.Choices...)
		o.Requests = append(o.Requests, ask)
	}
	w := &outliner{tree: snap.Tree, open: open, all: all, described: map[string]bool{}}
	o.Steps = w.frame(snap.Root)
	return o
}

type outliner struct {
	tree *progress.Tree
	open []string
	all  bool
	// described holds the design steps whose description the outline gave,
	// which a step of a later item leaves out.
	described map[string]bool
}

func (w *outliner) opened(ref string) bool { return w.all || slices.Contains(w.open, ref) }

func (w *outliner) frame(f *progress.Frame) []OutlineStep {
	out := make([]OutlineStep, 0, len(f.Nodes))
	for _, n := range f.Nodes {
		out = append(out, w.step(n))
	}
	return out
}

func (w *outliner) step(n *progress.Node) OutlineStep {
	s := OutlineStep{Ref: n.Key, Kind: n.D.Kind, Status: n.St}
	if !w.described[n.D.Step] {
		s.Description = n.D.Description
		w.described[n.D.Step] = true
	}
	if n.S != nil && n.S.Loops > 1 {
		s.Round = n.S.Loops
	}
	if SendsBack(n) {
		s.SendsBackTo = n.D.OnFail
		s.SentBack = n.Rej
	}
	if r := n.D.Runs; r != nil {
		s.Looprail, s.LooprailDescription = r.Looprail, r.Description
	}
	if n.D.ForEach != "" {
		s.Items = w.items(n)
	}
	if n.D.Kind != spec.KindLooprail || len(n.Items) > 1 {
		return s
	}
	f := n.Frame
	if f == nil {
		f = w.tree.DesignFrame(n.D.Step, n.Key, n.Loop+"@1")
	}
	if (Done(n.St) || n.St == progress.Pending) && !w.opened(n.Key) {
		s.Folded = strconv.Itoa(len(f.Nodes)) + " steps, folded: ask for " + n.Key + " in open to see them"
		return s
	}
	s.Steps = w.frame(f)
	return s
}

func (w *outliner) items(n *progress.Node) *OutlineItems {
	its := &OutlineItems{Count: len(n.Items), Passed: progress.ItemsPassed(n.Items), Known: !n.Hatch}
	listAll := w.opened(n.Key) || len(n.Items) <= mostListed
	ranked := slices.Clone(n.Items)
	if !listAll {
		slices.SortStableFunc(ranked, func(a, b *progress.Item) int { return ItemRank(a.St) - ItemRank(b.St) })
		ranked = ranked[:mostListed]
		slices.SortFunc(ranked, func(a, b *progress.Item) int { return a.Index - b.Index })
		its.Unlisted = len(n.Items) - mostListed
	}
	for _, it := range ranked {
		ref := n.Key + "[" + strconv.Itoa(it.Index) + "]"
		item := OutlineItem{Ref: ref, Label: it.Label, Status: it.St}
		if it.Frame != nil && len(n.Items) > 1 && (progress.Live(it.St) || w.opened(ref)) {
			item.Steps = w.frame(it.Frame)
		}
		its.List = append(its.List, item)
	}
	return its
}

// ItemRank orders items as a long list shows the first of them: asking
// and failed first, then running, then the rest.
func ItemRank(st string) int {
	switch st {
	case progress.Asking, progress.Failed:
		return 0
	case progress.Running, progress.Waiting:
		return 1
	}
	return 2
}
