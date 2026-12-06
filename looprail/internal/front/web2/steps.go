package web2

import (
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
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
	// Ran is the value an item ran with, as JSON.
	Ran string
	// Config is what the design says of the step.
	Config []Fact
	// Pending says it has not run: the panel shows the design alone.
	Pending bool
	// Time is how long it took or runs so far, Facts what its events say
	// of its run.
	Time  string
	Facts []Fact
	Error string
	// Card is the open failure of the step, which asks what to do.
	Card *Card
	// Lines are the last lines a running step wrote.
	Lines []Line
	// Output is what the step gave back, cut, Prose when it is Markdown;
	// Outputs are its named outputs.
	Output  string
	Prose   bool
	Outputs []Fact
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

// Line is one line a step wrote: its item, its kind and its text.
type Line struct {
	Item       *int
	Kind, Text string
}

// Fact is one name and value of the panel, Block when the value shows
// whole in a block of its own.
type Fact struct {
	Name, Value string
	Block       bool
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
func recordOf(at *spot) *record {
	if at.it != nil {
		if at.it.it == nil {
			return nil
		}
		r := itemRecord(at.it.it)
		return &r
	}
	if at.n.s == nil {
		return nil
	}
	r := stepRecord(at.n.s)
	return &r
}

// steps is the Steps panel of the stop a person pinned, nil when none is.
func (b *builder) steps() *StepDetail {
	if b.focus == nil || b.focus.at == nil {
		return nil
	}
	at := b.focus.at
	n := at.n
	d := &StepDetail{Name: n.name, Kind: n.d.Kind, State: at.st(), Shape: mini(n.d.Kind, 22), Description: n.d.Description,
		Close: b.href("", b.Ask), Config: config(n)}
	d.Words = stateWords[d.State]
	d.Where = crumb(append(slices.Clone(at.chain), link{n: n, it: at.it}))
	rail := n.d.Kind == spec.KindLooprail
	q := n.q
	if at.it != nil {
		d.Name = n.name + " · " + at.it.label
		if at.it.raw != "" {
			d.Ran = clip(pretty(at.it.raw), fullWidth)
		}
		q = at.it.q
	}
	r := recordOf(at)
	d.Pending = (r == nil || r.status == model.Pending) && !live(d.State)
	if !d.Pending && r != nil {
		shell := n.d.Kind == spec.KindShell || n.d.Kind == spec.KindShellGate
		b.ran(d, at, *r, shell && (at.it != nil || n.d.ForEach == ""))
	}
	if q != nil && q.Failure != nil && !b.Over {
		d.Card = b.card(q)
	}
	switch f := at.own(); {
	case f != nil:
		b.children(d, f)
	case rail && (at.it != nil || n.d.ForEach == ""):
		loop := n.loop + "@1"
		if at.it != nil {
			loop = at.it.loop
		}
		prefix := n.key
		if at.it != nil {
			prefix += "[" + strconv.Itoa(at.it.i) + "]"
		}
		f := b.tree.frame(n.d.Step, prefix, loop)
		f.design = true
		b.children(d, f)
	}
	if at.it == nil && n.d.ForEach != "" {
		d.Items = b.itemList(n)
	}
	return d
}

// pretty is a value given as JSON, indented.
func pretty(raw string) string {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	return fullText(v)
}

// config is what the design says of the step n, under the names the
// looprail file gives them.
func config(n *node) []Fact {
	var out []Fact
	add := func(name, value string) {
		if value != "" {
			out = append(out, Fact{Name: name, Value: value})
		}
	}
	add("kind", n.d.Kind)
	add("needs", strings.Join(n.d.Needs, ", "))
	var takes []string
	for _, tk := range n.d.Takes {
		_, from := splitLast(tk.Step)
		takes = append(takes, from+"."+tk.Output)
	}
	add("takes", strings.Join(takes, ", "))
	add("for_each", n.d.ForEach)
	add("on_fail", n.d.OnFail)
	return out
}

// ran fills in what the events say of the run r of the spot at; log says
// it is a shell or shell-gate step, or its item, the only runs that write
// an output.log, so that one missing reads as lost.
func (b *builder) ran(d *StepDetail, at *spot, r record, log bool) {
	n := at.n
	d.Time = b.took(r)
	if r.started != nil {
		d.Facts = append(d.Facts, Fact{Name: "Started", Value: stamp(*r.started)})
	}
	if r.finished != nil {
		d.Facts = append(d.Facts, Fact{Name: "Finished", Value: stamp(*r.finished)})
	}
	if d.Time != "" {
		d.Facts = append(d.Facts, Fact{Name: "Took", Value: d.Time})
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
	if r.model != "" {
		d.Facts = append(d.Facts, Fact{Name: "Model", Value: r.model})
	}
	d.Error = r.err
	d.Output = clip(r.output, outputWidth)
	d.Prose = strings.HasPrefix(n.d.Kind, "agent") && prose(d.Output)
	d.Outputs = facts(r.outputs)
	if log {
		if r.outputLog != "" {
			d.Log = &LogRef{Step: n.key}
			if at.it != nil {
				d.Log.Item = strconv.Itoa(at.it.i)
			}
		} else {
			d.NoLog = true
		}
	}
	if r.status == model.Running {
		var item *int
		if at.it != nil {
			item = &at.it.i
		}
		d.Lines = lastLines(b.Lines[n.key], item)
	}
	key := n.loop
	if at.it != nil {
		key = at.it.loop
	}
	d.Attempts = attempts(key, r)
	if at.it == nil && n.s != nil {
		for _, rd := range n.s.Rounds {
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

// stamp is when something happened, as the page says it.
func stamp(t time.Time) string { return t.Local().Format("2 Jan 15:04:05") }

// facts are the named values of m, in the order of their names: a long or
// many-line value, or one that is not text, shows whole in a block.
func facts(m map[string]any) []Fact {
	var out []Fact
	for _, k := range sortedKeys(m) {
		text := clip(fullText(m[k]), fullWidth)
		_, str := m[k].(string)
		out = append(out, Fact{Name: k, Value: text, Block: !str || len(text) > lineWidth || strings.Contains(text, "\n")})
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
		return stateWords[stStopped]
	}
	if w, ok := stateWords[status]; ok {
		return w
	}
	return status
}

// children are the steps of the frame f, which a looprail step runs.
func (b *builder) children(d *StepDetail, f *frame) {
	d.Rail, d.Design = b.rail(f, nil), f.design
	for _, x := range f.nodes {
		row := StepRow{Name: x.name, State: x.st, Words: stateWords[x.st], Shape: mini(x.d.Kind, 18)}
		if x.st == stPending {
			row.Description = clip(firstClause(x.d.Description), 140)
			row.Needs = strings.Join(x.d.Needs, ", ")
		} else {
			row.Sub = b.runWords(x)
		}
		d.Steps = append(d.Steps, row)
	}
}

// runWords is how a step that ran went, in a few words: how long it took
// or runs, its round and its items.
func (b *builder) runWords(n *node) string {
	var parts []string
	if n.s != nil {
		if t := b.took(stepRecord(n.s)); t != "" {
			if n.s.Finished != nil {
				t = "took " + t
			}
			parts = append(parts, t)
		}
		if n.s.Loops > 1 {
			parts = append(parts, "round "+strconv.Itoa(n.s.Loops))
		}
	}
	if len(n.items) > 1 {
		parts = append(parts, fmt.Sprintf("%d of %d items passed", itemsPassed(n.items), len(n.items)))
	}
	return strings.Join(parts, " · ")
}

// itemList is the items of the for_each step n, ghost items and all.
func (b *builder) itemList(n *node) *ItemList {
	l := &ItemList{Keep: "items:" + n.loop}
	if n.hatch {
		l.Hatch = "list set by " + n.src
		return l
	}
	l.Head = fmt.Sprintf("Items · %d", len(n.items))
	for i, it := range n.items {
		row := ItemRow{Href: b.href(it.loop, b.Ask), Label: clip(it.label, 60), State: it.st, Words: stateWords[it.st], Current: b.pinnedOn(n, it)}
		switch {
		case it.frame != nil:
			for _, x := range it.frame.nodes {
				if live(x.st) {
					row.Sub = x.name + " " + stateWords[x.st]
				}
			}
		case it.it != nil && it.it.Error != "":
			row.Sub = clip(firstLine(it.it.Error), 90)
		case it.it != nil:
			if t := tookSpan(it.it.Started, it.it.Finished); t != "" {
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
// live: the stop, and how it went.
func (b *builder) pinnedNow(v *View, n *Now) {
	at := b.focus.at
	v.Icon = icons.Running
	n.Name, n.Shape = at.n.name, mini(at.n.d.Kind, 30)
	if at.it != nil {
		n.Name += " " + tileLabel(at.it.label)
	}
	n.Sub = b.howItWent(at)
	n.Where = crumb(at.chain)
}

// howItWent is the state of the stop at as a sentence: Passed in 4 min
// 12 s, Failed: its error, Skipped or Not started.
func (b *builder) howItWent(at *spot) string {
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
	switch at.st() {
	case stPassed:
		return with("Passed", took, " in ")
	case stAgain:
		return with("Passed", took, " in ") + "; it will run again"
	case stStopped, stFailed:
		return with("Failed", err, ": ")
	case stSent:
		return with("Sent back", err, ": ")
	case stSkipped:
		return with("Skipped", outcome, ": ")
	case stPending:
		return "Not started"
	case stRunning:
		if r != nil {
			return with("Running", strings.TrimPrefix(b.took(*r), "running "), " ")
		}
		return "Running"
	case stOpen:
		return "Not finished"
	case stAsking:
		return "Asks you"
	}
	return stateWords[at.st()]
}
