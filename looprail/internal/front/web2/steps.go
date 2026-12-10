package web2

import (
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The Steps panel shows the stop a person pinned: what it is, from the
// design, and what it did in this run, from its events. Its labels, the
// order of its sections and their class names are those of the Expert
// page's details of a step, in ../ts/expert/detail/live-detail.ts (In
// this run, Output, Outputs, Items, Attempts) and
// ../ts/expert/line/live-io.ts (Ran with each, Configuration), so the two
// pages read alike. The server draws all of it; the page's script only
// reads a step's whole output.log when a person asks for it.

const (
	// mostItems is how many items the panel lists before it folds the
	// rest away, and mostLines how many of a running step's last lines it
	// shows.
	mostItems = 100
	mostLines = 20
	// outputWidth is how long a step's output is cut to.
	outputWidth = 2000
)

// StepDetail is the Steps panel of the stop a person pinned.
type StepDetail struct {
	// Name is the stop's name, Kind its kind, State its state and Words
	// that state in words; Where is the way down to it.
	Name, Kind, State, Words, Where string
	Shape                           template.HTML
	Description                     string
	// Close is the address that unpins it and closes the panel.
	Close string
	// Ran is the value an item ran with, as render.Value draws it, and
	// RanCut says its event holds it cut short, so it cannot be drawn.
	Ran    template.HTML
	RanCut bool
	// Config is what the design says of the step.
	Config []Fact
	// Pending says it has not run: the panel shows the design alone.
	Pending bool
	// Time is how long it took or runs so far, Facts what its events say
	// of its run.
	Time  string
	Facts []Fact
	Error string
	// Asking is the step's open request, as a row that opens its modal.
	Asking *Asking
	// Wait is what a wait step, or its item, waiting on its condition
	// says of it, nil while it waits on nothing.
	Wait *WaitPart
	// Lines are the last lines a running step wrote.
	Lines []Line
	// Output is what the step gave back, cut, Prose when it is Markdown,
	// and OutputTree that output as render.Value draws it, in place of
	// Output, when it is a JSON object or list; Outputs are its named
	// outputs.
	Output     string
	Prose      bool
	OutputTree template.HTML
	Outputs    []Fact
	// Log names the output.log the page's script reads on Show log; NoLog
	// says there is none to read.
	Log   *LogRef
	NoLog bool
	// Rail and Steps are the steps of a looprail step, Design when they
	// come from the design alone, as the looprail step has not run.
	Rail   *Rail
	Steps  []StepRow
	Design bool
	Items  *ItemList
	// Attempts are the runs before the one it is on, and that run.
	Attempts []AttemptRow
	Rounds   []Fact
}

// WaitPart is what the Steps panel says of a wait that waits: its facts,
// as waitFacts words them, and Signal, the step a release or a failure
// names, while it takes one (LRP-0044); empty for a wait no person can
// end.
type WaitPart struct {
	Facts  []string
	Signal string
}

// Line is one line a step wrote: its item, its kind and its text.
type Line struct {
	Item       *int
	Kind, Text string
}

// Fact is one name and value of the panel. At is the time a value that is
// one says, in RFC 3339, which the page's script writes in the viewer's
// own time.
type Fact struct {
	Name, Value, At string
	// Tree is the value as render.Value draws it, in place of Value.
	Tree template.HTML
}

// LogRef names the output.log of a step, or of its item, as the content
// route reads it.
type LogRef struct {
	Step, Item string
}

// StepRow is one step of a looprail step: how long it took once it ran,
// else what it does and what it needs.
type StepRow struct {
	Name, State, Words, Sub, Description, Needs string
	Shape                                       template.HTML
}

// ItemList is the items of a for_each step: the first mostItems rows, the
// rest folded under More, and Hatch when the list is not known yet.
type ItemList struct {
	Head, Hatch, Keep string
	Rows, More        []ItemRow
}

// ItemRow is one item: Href pins it, and Current says it is pinned.
type ItemRow struct {
	Href, Label, State, Words, Sub string
	Current                        bool
}

// AttemptRow is one run of a step: Keep names it, so the page keeps it open
// or closed as a person left it.
type AttemptRow struct {
	Keep, Name, Kind, State, Words, Time, Error, Output string
}

// record is what the events say of one run of a step or of an item.
type record struct {
	status            string
	started, finished *time.Time
	loops             int
	output, err       string
	outcome, model    string
	outputs           map[string]any
	outputLog         string
	attempts          []model.Attempt
	dropped           int
	accepted          *bool
}

func stepRecord(s *model.Step) record {
	return record{status: s.Status, started: s.Started, finished: s.Finished, loops: s.Loops, output: s.Output, err: s.Error,
		outcome: s.Outcome, model: s.Model, outputs: s.Outputs, outputLog: s.OutputLog, attempts: s.Attempts, dropped: s.Dropped, accepted: s.Accepted}
}

func itemRecord(it *model.Item) record {
	return record{status: it.Status, started: it.Started, finished: it.Finished, output: it.Output, err: it.Error,
		outcome: it.Outcome, model: it.Model, outputs: it.Outputs, outputLog: it.OutputLog, attempts: it.Attempts, dropped: it.Dropped}
}

// recordOf is the record of the spot's run, nil when it has not run.
func recordOf(at *progress.Spot) *record {
	if at.Item != nil {
		if at.Item.It == nil {
			return nil
		}
		r := itemRecord(at.Item.It)
		return &r
	}
	if at.Node.S == nil {
		return nil
	}
	r := stepRecord(at.Node.S)
	return &r
}

// steps is the Steps panel of the stop a person pinned, nil when none is.
func (b *builder) steps() *StepDetail {
	if b.focus == nil || b.focus.At == nil {
		return nil
	}
	at := b.focus.At
	n := at.Node
	d := &StepDetail{Name: n.Name, Kind: n.D.Kind, State: at.St(), Shape: mini(n.D.Kind, 22), Description: n.D.Description,
		Close: b.href(""), Config: config(n)}
	d.Words = nodeWords(n)
	d.Where = crumb(append(slices.Clone(at.Chain), progress.Link{Node: n, Item: at.Item}))
	rail := n.D.Kind == spec.KindLooprail
	q := n.Q
	if at.Item != nil {
		d.Name = n.Name + " · " + at.Item.Name
		switch {
		case at.Item.Raw != "":
			d.Ran = valueOf("the value "+d.Name+" ran with", render.ParseJSON(at.Item.Raw))
		case at.Item.Cut:
			d.RanCut = true
		}
		q = at.Item.Q
		d.Words = itemWords(at.Item)
	}
	r := recordOf(at)
	d.Pending = (r == nil || r.status == model.Pending) && !progress.Live(d.State)
	if !d.Pending && r != nil {
		shell := n.D.Kind == spec.KindShell || n.D.Kind == spec.KindShellGate
		b.ran(d, at, *r, shell && (at.Item != nil || n.D.ForEach == ""))
	}
	if w := waitOf(at); w != nil {
		if w.Since != nil {
			d.Facts = append(d.Facts, stamp("Waiting since", *w.Since))
		}
		d.Wait = &WaitPart{Facts: waitFacts(w, b.now)}
		// A for_each step's own panel shows its first waiting item's wait,
		// which a signal to the step would not name.
		if w.Signalled() && !b.Over && (at.Item != nil || n.D.ForEach == "") {
			d.Wait.Signal = attach.SignalPlace(w.Step, w.Item)
		}
	}
	if q != nil && !b.Over {
		d.Asking = asking(q)
	}
	switch f := at.Own(); {
	case f != nil:
		b.children(d, f)
	case rail && (at.Item != nil || n.D.ForEach == ""):
		loop := n.Loop + "@1"
		if at.Item != nil {
			loop = at.Item.Loop
		}
		prefix := n.Key
		if at.Item != nil {
			prefix += "[" + strconv.Itoa(at.Item.Index) + "]"
		}
		f := b.tree.DesignFrame(n.D.Step, prefix, loop)
		b.children(d, f)
	}
	if at.Item == nil && n.D.ForEach != "" {
		d.Items = b.itemList(n)
	}
	return d
}

// config is what the design says of the step n, under the names the
// looprail file gives them.
func config(n *progress.Node) []Fact {
	var out []Fact
	add := func(name, value string) {
		if value != "" {
			out = append(out, Fact{Name: name, Value: value})
		}
	}
	add("kind", n.D.Kind)
	add("needs", strings.Join(n.D.Needs, ", "))
	var takes []string
	for _, tk := range n.D.Takes {
		from := tk.Step[strings.LastIndex(tk.Step, "/")+1:]
		takes = append(takes, from+"."+tk.Output)
	}
	add("takes", strings.Join(takes, ", "))
	add("for_each", n.D.ForEach)
	add("on_fail", n.D.OnFail)
	for _, row := range waitSettings(n.D.Wait) {
		add(row[0], row[1])
	}
	return out
}

// waitSettings are a wait step's condition and settings, as the design
// writes them, a template as its text, each a name and its value: none for
// any other step.
func waitSettings(w *events.DesignWait) [][2]string {
	if w == nil {
		return nil
	}
	ints := func(ns []int) string {
		s := make([]string, len(ns))
		for i, n := range ns {
			s[i] = strconv.Itoa(n)
		}
		return strings.Join(s, ", ")
	}
	out := [][2]string{{"until", w.Until}, {"timeout", w.Timeout}}
	if w.Retries > 0 {
		out = append(out, [2]string{"retries", strconv.Itoa(w.Retries)})
	}
	out = append(out, [2]string{"retry_delay", w.RetryDelay}, [2]string{"path", w.Path}, [2]string{"delete_file", strings.Join(w.DeleteFile, ", ")},
		[2]string{"command", strings.Join(w.Command, "\n")})
	if a := w.API; a != nil {
		out = append(out, [2]string{"api.url", a.URL}, [2]string{"api.method", a.Method}, [2]string{"api.poll", a.Poll},
			[2]string{"api.wait_status", ints(a.WaitStatus)}, [2]string{"api.fail_status", ints(a.FailStatus)},
			[2]string{"api.max_unanswered", strconv.Itoa(a.MaxUnanswered)})
	}
	return out
}

// ran fills in what the events say of the run r of the spot at; log says
// it is a shell or shell-gate step, or its item, the only runs that write
// an output.log, so that one missing reads as lost.
func (b *builder) ran(d *StepDetail, at *progress.Spot, r record, log bool) {
	n := at.Node
	d.Time = b.took(r)
	if r.started != nil {
		d.Facts = append(d.Facts, stamp("Started", *r.started))
	}
	// A running step's time, running for 3 min, shows in the title alone.
	if r.finished != nil {
		d.Facts = append(d.Facts, stamp("Finished", *r.finished))
		if d.Time != "" {
			d.Facts = append(d.Facts, Fact{Name: "Took", Value: d.Time})
		}
	}
	if r.loops > 1 {
		d.Facts = append(d.Facts, Fact{Name: "Loops", Value: strconv.Itoa(r.loops)})
	}
	if k := len(r.attempts); k > 0 {
		d.Facts = append(d.Facts, Fact{Name: "Attempts", Value: strconv.Itoa(k + r.dropped + 1)})
	}
	if r.accepted != nil {
		verdict := "rejected"
		if *r.accepted {
			verdict = "accepted"
		}
		d.Facts = append(d.Facts, Fact{Name: "Verdict", Value: verdict})
	}
	if r.outcome != "" {
		d.Facts = append(d.Facts, Fact{Name: "Outcome", Value: r.outcome})
	}
	if e := waitEnd(n.D.Kind, r.status, r.outcome, r.err); e != "" {
		d.Facts = append(d.Facts, Fact{Name: "How it ended", Value: e})
	}
	if r.model != "" {
		d.Facts = append(d.Facts, Fact{Name: "Model", Value: r.model})
	}
	d.Error = r.err
	if v, ok := parsedJSON(r.output); ok {
		d.OutputTree = valueOf("the output of "+d.Name, v)
	} else {
		d.Output = clip(r.output, outputWidth)
		d.Prose = strings.HasPrefix(n.D.Kind, "agent") && prose(d.Output)
	}
	d.Outputs = facts(r.outputs)
	if log {
		if r.outputLog != "" {
			d.Log = &LogRef{Step: n.Key}
			if at.Item != nil {
				d.Log.Item = strconv.Itoa(at.Item.Index)
			}
		} else {
			d.NoLog = true
		}
	}
	if r.status == model.Running {
		var item *int
		if at.Item != nil {
			item = &at.Item.Index
		}
		d.Lines = lastLines(b.Lines[n.Key], item)
	}
	key := n.Loop
	if at.Item != nil {
		key = at.Item.Loop
	}
	d.Attempts = attempts(key, r)
	if at.Item == nil && n.S != nil {
		for _, rd := range n.S.Rounds {
			v := stateWords[rd.Status]
			if v == "" {
				v = rd.Status
			}
			if t := tookSpan(rd.Started, rd.Finished); t != "" {
				v += " · took " + t
			}
			d.Rounds = append(d.Rounds, Fact{Name: model.LoopName(rd.N), Value: v})
		}
		if len(d.Rounds) < 2 {
			d.Rounds = nil
		}
	}
}

// took is how long the run r took, or runs so far; empty when its events
// do not say.
func (b *builder) took(r record) string {
	switch {
	case r.started == nil:
		return ""
	case r.finished != nil:
		return spanWords(max(r.finished.Sub(*r.started), 0))
	case r.status == model.Running:
		return "running for " + inWords(b.now.Sub(*r.started))
	}
	return ""
}

// tookSpan is how long a run that started and finished took, empty when it
// has not finished.
func tookSpan(from, to *time.Time) string {
	if from == nil || to == nil {
		return ""
	}
	return spanWords(max(to.Sub(*from), 0))
}

// stamp is the fact that says the time t under name, as Started. The
// page's script writes it in the viewer's own time, as the Expert page
// does; until it does, or with no script, it reads in UTC, and says so.
func stamp(name string, t time.Time) Fact {
	t = t.UTC()
	return Fact{Name: name, Value: t.Format("2 Jan 15:04:05") + " UTC", At: t.Format(time.RFC3339)}
}

// facts are the named values of m, in the order of their names, each as
// render.Value draws it: a text that is a JSON object or list as its
// value.
func facts(m map[string]any) []Fact {
	var out []Fact
	for _, k := range sortedKeys(m) {
		v := m[k]
		if s, ok := v.(string); ok {
			if parsed, ok := parsedJSON(s); ok {
				v = parsed
			}
		}
		out = append(out, Fact{Name: k, Tree: render.Value(v, render.ValueOpts{Name: k})})
	}
	return out
}

// lastLines are the last mostLines of lines, those of item alone when it
// is not nil.
func lastLines(lines []Line, item *int) []Line {
	var out []Line
	for _, l := range lines {
		if item == nil || l.Item != nil && *l.Item == *item {
			out = append(out, l)
		}
	}
	if len(out) > mostLines {
		out = out[len(out)-mostLines:]
	}
	return out
}

// attempts are the runs of r: each it keeps before, then the one it is
// on, numbered as the Expert page numbers them.
func attempts(key string, r record) []AttemptRow {
	if len(r.attempts) == 0 {
		return nil
	}
	var out []AttemptRow
	for i, a := range r.attempts {
		num := i + 1
		if i > 0 {
			num += r.dropped
		}
		kind := "loop iteration"
		switch a.Kind {
		case model.KindRetry:
			kind = "retried"
		case model.KindInterrupted:
			kind = "interrupted"
		}
		if a.Retry > 0 {
			kind += " · person’s retry " + strconv.Itoa(a.Retry)
		}
		out = append(out, AttemptRow{Keep: "attempt:" + key + ":" + strconv.Itoa(num), Name: "Attempt " + strconv.Itoa(num), Kind: kind,
			State: a.Status, Words: statusWords(a.Status), Time: tookSpan(a.Started, a.Finished), Error: a.Error, Output: clip(a.Output, outputWidth)})
	}
	num := len(r.attempts) + r.dropped + 1
	out = append(out, AttemptRow{Keep: "attempt:" + key + ":" + strconv.Itoa(num), Name: "Attempt " + strconv.Itoa(num), Kind: "current",
		State: r.status, Words: statusWords(r.status), Time: tookSpan(r.started, r.finished)})
	return out
}

// statusWords is a status of the events in words.
func statusWords(status string) string {
	if status == model.Failed {
		return stateWords[progress.Stopped]
	}
	if w, ok := stateWords[status]; ok {
		return w
	}
	return status
}

// children are the steps of the frame f, which a looprail step runs.
func (b *builder) children(d *StepDetail, f *progress.Frame) {
	d.Rail, d.Design = b.rail(f, nil), f.Design
	for _, x := range f.Nodes {
		row := StepRow{Name: x.Name, State: x.St, Words: nodeWords(x), Shape: mini(x.D.Kind, 18)}
		if x.St == progress.Pending {
			row.Description = clip(firstClause(x.D.Description), 140)
			row.Needs = strings.Join(x.D.Needs, ", ")
		} else {
			row.Sub = b.runWords(x)
		}
		d.Steps = append(d.Steps, row)
	}
}

// runWords is how a step that ran went, in a few words: how long it took
// or runs, its round and its items.
func (b *builder) runWords(n *progress.Node) string {
	var parts []string
	if n.S != nil {
		if t := b.took(stepRecord(n.S)); t != "" {
			if n.S.Finished != nil {
				t = "took " + t
			}
			parts = append(parts, t)
		}
		if n.S.Loops > 1 {
			parts = append(parts, "round "+strconv.Itoa(n.S.Loops))
		}
	}
	if len(n.Items) > 1 {
		parts = append(parts, fmt.Sprintf("%d of %d items passed", progress.ItemsPassed(n.Items), len(n.Items)))
	}
	return strings.Join(parts, " · ")
}

// itemList is the items of the for_each step n, ghost items and all.
func (b *builder) itemList(n *progress.Node) *ItemList {
	l := &ItemList{Keep: "items:" + n.Loop}
	if n.Hatch {
		l.Hatch = "list set by " + n.Src
		return l
	}
	l.Head = fmt.Sprintf("Items · %d", len(n.Items))
	for i, it := range n.Items {
		row := ItemRow{Href: b.href(it.Loop), Label: it.Name, State: it.St, Words: itemWords(it), Current: b.pinnedOn(n, it)}
		switch {
		case it.Frame != nil:
			for _, x := range it.Frame.Nodes {
				if progress.Live(x.St) {
					row.Sub = x.Name + " " + nodeWords(x)
				}
			}
		case it.It != nil && it.It.Error != "":
			row.Sub = clip(firstLine(it.It.Error), 90)
		case it.It != nil:
			if t := tookSpan(it.It.Started, it.It.Finished); t != "" {
				row.Sub = "took " + t
			}
		}
		if i < mostItems {
			l.Rows = append(l.Rows, row)
		} else {
			l.More = append(l.More, row)
		}
	}
	return l
}

// lineTags are the tags a line of each kind shows before its text, as the
// Expert page's feed shows them.
var lineTags = map[string]string{"thought": "thinking", "tool": "tool", "decision": "decision", "command": "$"}

// lineTag is the tag a line of kind shows, empty for none.
func lineTag(kind string) string { return lineTags[kind] }

// firstLine is the first line of s.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// pinnedNow is the Now strip of a page pinned on a stop where no step is
// live: the stop, and how it went. The tab's icon is the run's own, not
// the stop's: it waits on a person when a question about no step is open,
// or when a request is open and no step runs.
func (b *builder) pinnedNow(v *View, n *Now) {
	at := b.focus.At
	v.Icon = icons.Running
	if b.loose() != nil || v.Needs > 0 && !slices.ContainsFunc(b.tree.Leaves, func(x progress.Leaf) bool { return x.Node.St == progress.Running }) {
		v.Icon = icons.Waiting
	}
	n.Name, n.Shape = at.Node.Name, mini(at.Node.D.Kind, 30)
	if at.Item != nil {
		n.Name += " · " + at.Item.Name
	}
	n.Sub = b.howItWent(at)
	n.Where = crumb(at.Chain)
}

// howItWent is the state of the stop at as a sentence: Passed in 4 min
// 12 s, Failed: its error, Skipped or Not started.
func (b *builder) howItWent(at *progress.Spot) string {
	r := recordOf(at)
	var took, err, outcome string
	if r != nil {
		took, err, outcome = tookSpan(r.started, r.finished), clip(firstLine(r.err), 110), r.outcome
	}
	with := func(s, more, sep string) string {
		if more == "" {
			return s
		}
		return s + sep + more
	}
	switch at.St() {
	case progress.Passed:
		return with("Passed", took, " in ")
	case progress.Again:
		return with("Passed", took, " in ") + "; it will run again"
	case progress.Stopped, progress.Failed:
		return with("Failed", err, ": ")
	case progress.Sent:
		return with("Sent back", err, ": ")
	case progress.Skipped:
		return with("Skipped", outcome, ": ")
	case progress.Pending:
		return "Not started"
	case progress.Running:
		if r != nil {
			return with("Running", strings.TrimPrefix(b.took(*r), "running "), " ")
		}
		return "Running"
	case progress.Open:
		return "Not finished"
	case progress.Asking:
		return "Asks you"
	case progress.Waiting:
		return "Waiting" + strings.TrimPrefix(waitWords(waitOf(at)), "waiting")
	}
	return stateWords[at.St()]
}

// waitWords are the words of a wait step, or item, waiting on its
// condition w: waiting for: its description (LRP-0041).
func waitWords(w *model.Wait) string {
	if w == nil || w.Description == "" {
		return stateWords[progress.Waiting]
	}
	return "waiting for: " + w.Description
}

// nodeWords are the words of the state of the step n.
func nodeWords(n *progress.Node) string {
	if n.St == progress.Waiting {
		return waitWords(n.W)
	}
	return stateWords[n.St]
}

// itemWords are the words of the state of the item it.
func itemWords(it *progress.Item) string {
	if it.St == progress.Waiting {
		return waitWords(it.W)
	}
	return stateWords[it.St]
}

// waitFacts are what the pages say of the wait w at now, each a short
// phrase: its condition, how long it waited, and the model's Facts.
func waitFacts(w *model.Wait, now time.Time) []string {
	out := []string{"until." + w.Until}
	if w.Since != nil {
		out = append(out, "waited "+model.WaitTime(w.Waited(now)))
	}
	return append(out, w.Facts(now)...)
}

// waitEnd says how a wait step of kind, or its item, that settled with
// status, outcome and err ended: its condition held, it timed out, or its
// condition failed, and why. It is empty for any other step or status.
func waitEnd(kind, status, outcome, err string) string {
	if kind != spec.KindWait {
		return ""
	}
	switch {
	case status == model.Passed:
		return "its condition held"
	case status == model.Failed && outcome == model.OutcomeTimedOut:
		return "it timed out"
	case status == model.Failed && outcome == "" && err != "":
		return "its condition failed: " + firstLine(err)
	case status == model.Failed && outcome == "":
		return "its condition failed"
	}
	return ""
}

// waitOf is the open wait of the stop at, nil when it waits on nothing.
func waitOf(at *progress.Spot) *model.Wait {
	if at.Item != nil {
		return at.Item.W
	}
	return at.Node.W
}
