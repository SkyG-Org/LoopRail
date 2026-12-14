package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// The statuses of a step, as the step event has them.
const (
	Pending = string(spec.Pending)
	Running = string(spec.Running)
	Passed  = string(spec.Passed)
	Failed  = string(spec.Failed)
	Skipped = string(spec.Skipped)
)

// The outcomes of a failed step the step list names: it hit a usage limit,
// its gate rejected it, or a wait step timed out.
const (
	OutcomeLimited  = spec.OutcomeLimited
	OutcomeRejected = spec.OutcomeRejected
	OutcomeTimedOut = spec.OutcomeTimedOut
)

// The kinds of attempt.
const (
	// KindRetry is a run that failed before the step ran again.
	KindRetry = "retry"
	// KindIteration is a run that passed, or was skipped, before a loop
	// ran the step again.
	KindIteration = "iteration"
	// KindInterrupted is a run of an earlier session that never settled.
	KindInterrupted = "interrupted"
)

// Step is one step, as its step events tell it: the run it is on, and the
// attempts it made before.
type Step struct {
	// Name is the step's name in the events, as checks[1]/probe, and Path
	// the step it is drawn as, as checks/probe. Kind is the design's.
	Name string
	Path string
	Kind string
	// LoopPath is Name with the loop of each looprail step above it, as
	// w@3[0]/probe, as the step's events give it; empty for a step of the
	// run itself. Earlier says the step ran in a loop of a looprail step
	// above it that is no longer the latest: it is in the run's Earlier,
	// named by its LoopPath.
	LoopPath string
	Earlier  bool
	// Session is the session of the run the step is on.
	Session  int
	Status   string
	Loops    int
	Accepted *bool
	Error    string
	Outcome  string
	Started  *time.Time
	Finished *time.Time
	Model    string
	Brief    string
	Input    string
	Output   string
	Tokens   *events.Tokens
	Changes  *events.Changes
	// Files is the last list an event carried.
	Files    *events.Files
	Waiting  string
	Retry    int
	Feedback string
	// Failover says how a failure was handled when on_fail did not apply.
	Failover string
	// SessionWhy is why the step's agent got a new session.
	SessionWhy string
	// Log, OutputLog and StartState point to the step run's log folder,
	// output.log and start-state.json, relative to the run folder.
	Log        string
	OutputLog  string
	StartState string
	Outputs    map[string]any
	Tools      int
	// Note is the operator's latest note on the step, cut.
	Note string
	// NoteAfter says Note came once the step settled, after the run it is
	// on now started: it is that run's note.
	NoteAfter bool
	// NotePlain says the operator wrote Note by rule, with no turn.
	NotePlain bool
	// Decision is what the run last decided about the step's run: a gate's
	// verdict, a skip, a failure, a person's retry or a loop going round.
	Decision string
	// Items are a for_each step's items of the run it is on, by index.
	Items []*Item
	// Attempts are the runs the step made before, the first and the
	// latest; Dropped counts the others.
	Attempts []Attempt
	Dropped  int
	// Cut are the runs, as Loops counts them, that started and that a
	// send-back cut short, which no attempt keeps. A run the engine began
	// that never started, as one that waited for a slot or was skipped, is
	// in neither.
	Cut []int
	// Rounds are a looprail step's loops, oldest first, the one it is on
	// last.
	Rounds []Round
}

// Item is one item of a for_each step.
type Item struct {
	Index int
	// Label is the item's value, as JSON.
	Label      string
	Status     string
	Error      string
	Outcome    string
	Started    *time.Time
	Finished   *time.Time
	Model      string
	Output     string
	Tokens     *events.Tokens
	Outputs    map[string]any
	Log        string
	OutputLog  string
	StartState string
	Tools      int
	// Title is the title the operator gave the run of a looprail step's
	// item, which the fronts show in place of its index, "" until then.
	Title string
	// Attempts are the item's tries before, the first and the latest;
	// Dropped counts the others.
	Attempts []Attempt
	Dropped  int
}

// Attempt is one run a step, or an item, made before the one it is on.
type Attempt struct {
	// Kind is KindRetry, KindIteration or KindInterrupted.
	Kind string
	// Loop is the run of the step the attempt was, as Loops counts them,
	// and Session the session it ran in; an item's attempts have neither.
	Loop    int
	Session int
	// Retry and Feedback say which retry of a person's the attempt was,
	// and what they said.
	Retry      int
	Feedback   string
	Status     string
	Started    *time.Time
	Finished   *time.Time
	Output     string
	Error      string
	Outcome    string
	Outputs    map[string]any
	Decision   string
	Log        string
	OutputLog  string
	StartState string
	// Items are a for_each step's items in that run.
	Items []*Item
}

var itemIndex = regexp.MustCompile(`(@\d+)?\[\d+\]|@\d+/`)

// PathOf is the step a name from the events is drawn as: a looprail
// step's item, as checks[1]/probe, is drawn once, as checks/probe, and so
// is each of its loops, as checks@2[1]/probe.
func PathOf(name string) string {
	return itemIndex.ReplaceAllStringFunc(name, func(m string) string {
		if strings.HasSuffix(m, "/") {
			return "/"
		}
		return ""
	})
}

// Settled says a status is passed, failed or skipped.
func Settled(status string) bool {
	return status == Passed || status == Failed || status == Skipped
}

// named is the step name, made on first use.
func (m *Run) named(name string) *Step {
	if s := m.Step(name); s != nil {
		return s
	}
	path := PathOf(name)
	s := &Step{Name: name, Path: path, Kind: m.kind(path), Status: Pending, Session: m.Session}
	m.index[name] = len(m.Steps)
	m.Steps = append(m.Steps, s)
	return s
}

func (m *Run) step(ev *events.Step, c *Change) {
	m.changes(ev.Run, c)
	if m.routed(ev, c) {
		s := m.earlierStep(ev)
		c.earlier(s.Name)
		m.applyTo(s, ev)
		m.heard(ev)
		return
	}
	s := m.named(ev.Step)
	c.step(s.Name)
	if ev.LoopPath != "" {
		s.LoopPath = ev.LoopPath
	}
	m.ownLoop(s, ev, c)
	title := s.itemTitle(ev.Item)
	m.applyTo(s, ev)
	if t := s.itemTitle(ev.Item); t != title {
		m.retitled(s, *ev.Item, c)
	}
	m.heard(ev)
	m.settleQuestions(ev, c)
	m.settleWaits(ev, c)
	m.closeAsked(c)
}

func (m *Run) applyTo(s *Step, ev *events.Step) {
	if ev.Item != nil {
		s.applyItem(ev)
	} else {
		s.apply(ev, m.Session)
	}
	if m.looprail(s) {
		s.round(ev)
	}
}

// apply takes a step's own event, in session.
func (s *Step) apply(ev *events.Step, session int) {
	earlier := s.Session < session
	if !earlier && s.Status == Running && s.Started != nil && ev.Status == Pending && ev.Started == nil {
		s.Cut = append(s.Cut, s.Loops)
		// The cut run's items go with it: no attempt keeps them.
		s.Items = nil
	}
	// A continued run sends once each step its checkpoint marks finished,
	// settled and with no start: it is what the session before left.
	restored := earlier && ev.Started == nil && Settled(ev.Status) && Settled(s.Status) && s.Started != nil
	kind := attemptKind(s.Status, s.Started, ev.Started)
	if kind == "" && earlier && s.Started != nil && !restored && !sameTime(s.Started, ev.Started) {
		kind = KindInterrupted
	}
	ran := s.Session
	s.Session = session
	if restored {
		s.Status, s.Loops, s.Accepted = ev.Status, ev.Loops, ev.Accepted
		if ev.Outputs != nil {
			s.Outputs = ev.Outputs
		}
		s.Failover = cmpStr(ev.Failover, s.Failover)
		s.takeNote(ev.Note)
		return
	}
	if kind != "" {
		s.Attempts = keepAttempt(s.Attempts, &s.Dropped, Attempt{Kind: kind, Loop: s.Loops, Session: ran, Retry: s.Retry, Feedback: s.Feedback,
			Status: s.Status, Started: s.Started, Finished: s.Finished, Output: s.Output, Error: s.Error, Outcome: s.Outcome, Outputs: s.Outputs,
			Decision: s.Decision, Log: s.Log, OutputLog: s.OutputLog, StartState: s.StartState, Items: s.Items})
		s.Output, s.Input, s.Model, s.Decision, s.Log, s.OutputLog, s.StartState, s.SessionWhy = "", "", "", "", "", "", "", ""
		s.Outputs, s.Items, s.Tokens = nil, nil, nil
	}
	was, loops, retry := s.Status, s.Loops, s.Retry
	if ev.Status != was && !Settled(ev.Status) {
		s.NoteAfter = false
	}
	s.Status, s.Loops, s.Accepted, s.Error, s.Outcome = ev.Status, ev.Loops, ev.Accepted, ev.Error, ev.Outcome
	s.Retry, s.Feedback = ev.Retry, ev.Feedback
	s.Started, s.Finished = ev.Started, ev.Finished
	s.Model, s.Brief, s.Input, s.Output = cmpStr(ev.Model, s.Model), cmpStr(ev.Brief, s.Brief), cmpStr(ev.Input, s.Input), cmpStr(ev.Output, s.Output)
	s.SessionWhy, s.Log, s.OutputLog = cmpStr(ev.Session, s.SessionWhy), cmpStr(ev.Log, s.Log), cmpStr(ev.OutputLog, s.OutputLog)
	s.StartState = cmpStr(ev.StartState, s.StartState)
	s.Failover = ev.Failover
	if ev.Tokens != nil {
		s.Tokens = ev.Tokens
	}
	if ev.Changes != nil {
		s.Changes = ev.Changes
	}
	if ev.Files != nil {
		s.Files = ev.Files
	}
	if ev.Outputs != nil {
		s.Outputs = ev.Outputs
	}
	s.Waiting = ev.Waiting
	s.Tools = max(s.Tools, ev.Tools)
	s.takeNote(ev.Note)
	if d := decision(s, was, loops, retry); d != "" {
		s.Decision = d
	}
}

// applyItem takes the event of one of the step's items.
func (s *Step) applyItem(ev *events.Step) {
	it := s.item(*ev.Item)
	if kind := attemptKind(it.Status, it.Started, ev.Started); kind != "" {
		it.Attempts = keepAttempt(it.Attempts, &it.Dropped, Attempt{Kind: kind, Status: it.Status, Started: it.Started, Finished: it.Finished,
			Output: it.Output, Error: it.Error, Outcome: it.Outcome, Outputs: it.Outputs, Log: it.Log, OutputLog: it.OutputLog, StartState: it.StartState})
		it.Output, it.Outputs, it.Log, it.OutputLog, it.StartState = "", nil, "", "", ""
		it.Title = ""
	}
	if ev.Title != "" {
		it.Title = ev.Title
	}
	it.Status, it.Error, it.Outcome = ev.Status, ev.Error, ev.Outcome
	it.Started, it.Finished = ev.Started, ev.Finished
	it.Model, it.Output, it.Label = cmpStr(ev.Model, it.Model), cmpStr(ev.Output, it.Output), cmpStr(ev.Label, it.Label)
	it.Log, it.OutputLog, it.StartState = cmpStr(ev.Log, it.Log), cmpStr(ev.OutputLog, it.OutputLog), cmpStr(ev.StartState, it.StartState)
	if ev.Tokens != nil {
		it.Tokens = ev.Tokens
	}
	if ev.Outputs != nil {
		it.Outputs = ev.Outputs
	}
	it.Tools = max(it.Tools, ev.Tools)
}

// Item is the step's item i, nil when no event named it.
func (s *Step) Item(i int) *Item {
	for _, it := range s.Items {
		if it.Index == i {
			return it
		}
	}
	return nil
}

func (s *Step) item(i int) *Item {
	if it := s.Item(i); it != nil {
		return it
	}
	it := &Item{Index: i, Status: Pending}
	s.Items = append(s.Items, it)
	slices.SortFunc(s.Items, func(a, b *Item) int { return a.Index - b.Index })
	return it
}

func keepAttempt(attempts []Attempt, dropped *int, a Attempt) []Attempt {
	attempts = append(attempts, a)
	if len(attempts) > KeptAttempts {
		attempts = slices.Delete(attempts, 1, 2)
		*dropped++
	}
	return attempts
}

// attemptKind says whether an event, starting at next, begins a new run
// after a settled one, in status since old: a retry after a failure, or a
// loop's next iteration after a pass. A running step sent back to pending,
// as a reset does, is cut short: no attempt keeps it, and its step's Cut
// names its run.
func attemptKind(status string, old, next *time.Time) string {
	if old == nil || next != nil && old.Equal(*next) {
		return ""
	}
	switch status {
	case Failed:
		return KindRetry
	case Passed, Skipped:
		return KindIteration
	}
	return ""
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// gate says the step is a gate: the design says so, or its events say
// whether it accepted.
func (s *Step) gate() bool {
	return strings.HasSuffix(s.Kind, "gate") || s.Accepted != nil
}

// decision is what the run decided about s, which went from status was,
// after loops runs and retry retries, to where it is now, or "" when it
// decided nothing.
func decision(s *Step, was string, loops, retry int) string {
	switch {
	case s.Retry > retry:
		if s.Feedback == "" {
			return fmt.Sprintf("retried by a person: retry %d", s.Retry)
		}
		return fmt.Sprintf("retried by a person: retry %d, saying %q", s.Retry, s.Feedback)
	case s.Loops > loops && loops > 0 && s.Status == Running:
		return fmt.Sprintf("runs again: run %d", s.Loops)
	case s.Status == was:
		return ""
	case s.Status == Skipped:
		return strings.TrimSuffix("skipped: "+s.Outcome, ": ")
	case s.Status == Failed:
		first, _, _ := strings.Cut(s.Error, "\n")
		return strings.TrimSuffix("failed: "+first, ": ")
	case s.Status == Passed && s.gate():
		if s.Accepted != nil && *s.Accepted {
			return "accepted"
		}
		return "rejected"
	case s.Status == Passed && s.Kind == spec.KindDecisionModel && s.Output != "":
		return "decided: " + s.Output
	}
	return ""
}

// Again says the step ran before the run it is on: a run it keeps, one it
// no longer keeps, or one a send-back cut short.
func (s *Step) Again() bool {
	return len(s.Attempts) > 0 || s.Dropped > 0 || len(s.Cut) > 0
}

// RunRef is one run of a step a front end can show.
type RunRef struct {
	// Attempt is the run's index in the step's Attempts, -1 for the run it
	// is on.
	Attempt int
	// N is the run of the step, as Loops counts them, and Retry the
	// person's retry within it.
	N      int
	Retry  int
	Status string
}

// Runs are the runs of the step a front end can show, oldest first, the
// one it is on last; none while it kept no attempt. A step sent back and
// not started again waits for its next run, which the engine counts once
// it starts it; a person's retry stays in its run.
func (s *Step) Runs() []RunRef {
	if len(s.Attempts) == 0 {
		return nil
	}
	out := make([]RunRef, 0, len(s.Attempts)+1)
	for i, a := range s.Attempts {
		out = append(out, RunRef{Attempt: i, N: a.Loop, Retry: a.Retry, Status: a.Status})
	}
	last := s.Attempts[len(s.Attempts)-1]
	cur := RunRef{Attempt: -1, N: s.Loops, Retry: s.Retry, Status: s.Status}
	if s.Status == Pending && s.Started == nil && s.Retry <= last.Retry {
		cur.N, cur.Retry = s.Loops+1, 0
	}
	return append(out, cur)
}

// Backs counts the runs of a gate that sent its run back: each kept run
// that failed, or was rejected by a gate whose on_fail goes ahead, and was
// not followed by a person's retry. More says runs are no longer kept, so
// the count is at least n.
func (s *Step) Backs() (n int, more bool) {
	for i, a := range s.Attempts {
		next := s.Retry
		if i+1 < len(s.Attempts) {
			next = s.Attempts[i+1].Retry
		}
		if (a.Status == Failed || a.Outcome == OutcomeRejected) && next <= a.Retry {
			n++
		}
	}
	return n, s.Dropped > 0
}

// Stopped says the item failed because the engine cancelled it when
// another item failed: it was stopped, not wrong.
func (it *Item) Stopped() bool {
	return it.Status == Failed && strings.Contains(it.Error, "context canceled")
}

// LabelMax is the most characters an item's short label holds; a longer
// one is cut and ends in an ellipsis.
const LabelMax = 24

// Short is an item's short label, from its value as JSON, as the Expert
// page's loopback.named gives it: a string is itself, a number or a
// boolean its JSON. An object with a short id (id, number, issue or
// ticket) is named by it, as 412, else one with a title (title, name,
// summary, merge_main or the first line of task) by it, shortened as
// shortTitle does; any other object, and a list, by its short words, as
// eu-west/b. Each is cut to LabelMax. It is empty for an item with no
// value, a value with no words, and text that is not JSON, such as a
// value the run cut short.
func Short(raw string) string {
	label := text.OneLine(shortWords(raw))
	cut := text.ClipHard(label, LabelMax)
	if cut == label {
		return label
	}
	return strings.TrimRight(strings.TrimSuffix(cut, text.Ellipsis), " ") + text.Ellipsis
}

// shortWords is the words Short names an item by, not yet cut.
func shortWords(raw string) string {
	var v any
	if raw == "" || json.Unmarshal([]byte(raw), &v) != nil {
		return ""
	}
	switch v := v.(type) {
	case string:
		return v
	case float64, bool:
		return raw
	case map[string]any:
		if id := itemID(v); id != "" {
			return id
		}
		if t := itemTitle(v); t != "" {
			return shortTitle(t)
		}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		vals := make([]any, len(keys))
		for i, k := range keys {
			vals[i] = v[k]
		}
		return words(vals)
	case []any:
		return words(v)
	}
	return ""
}

// itemID is an item's short id: its first of id, number, issue and
// ticket that is a string or a number of 20 characters or fewer.
func itemID(o map[string]any) string {
	for _, k := range []string{"id", "number", "issue", "ticket"} {
		var w string
		switch x := o[k].(type) {
		case string:
			w = x
		case float64:
			w = fmt.Sprint(x)
		}
		if w != "" && len([]rune(w)) <= 20 {
			return w
		}
	}
	return ""
}

// itemTitle is an item's title: the first line, with no heading marks
// and no ellipsis at its end, of its first of title, name, summary,
// merge_main and task that has one.
func itemTitle(o map[string]any) string {
	for _, k := range []string{"title", "name", "summary", "merge_main", "task"} {
		t, _ := o[k].(string)
		t, _, _ = strings.Cut(t, "\n")
		t = strings.TrimSpace(titleEnd.ReplaceAllString(headMarks.ReplaceAllString(t, ""), ""))
		if t != "" {
			return t
		}
	}
	return ""
}

var (
	headMarks = regexp.MustCompile(`^\s*#+\s*`)
	titleEnd  = regexp.MustCompile(`(?:\s|…|\.\.\.)+$`)
	issueRef  = regexp.MustCompile(`#\d+`)
	issueWord = regexp.MustCompile(`(?i)\s*(?:\b(?:for|of|on|in)\s+)?#\d+\s*`)
)

// shortTitle is a title shortened, as the Expert page's loopback.short
// does: its issue and the words before it, as #863 follow-ups, else the
// title.
func shortTitle(t string) string {
	ref := issueRef.FindString(t)
	if ref == "" {
		return t
	}
	head, _, _ := strings.Cut(t, ":")
	head = strings.Join(strings.Fields(issueWord.ReplaceAllString(head, " ")), " ")
	if head != "" {
		ref += " " + strings.ToLower(head)
	}
	return ref
}

// words names a value by its short words, the first three of 20
// characters or fewer joined by /, else by its first word.
func words(vals []any) string {
	var all, short []string
	for _, x := range vals {
		var w string
		switch x := x.(type) {
		case string:
			w = x
		case float64:
			w = fmt.Sprint(x)
		default:
			continue
		}
		if w = text.OneLine(w); w == "" {
			continue
		}
		all = append(all, w)
		if len([]rune(w)) <= 20 {
			short = append(short, w)
		}
	}
	switch {
	case len(short) > 0:
		return strings.Join(short[:min(3, len(short))], "/")
	case len(all) > 0:
		return all[0]
	}
	return ""
}

// Label is the label a front end shows for the item i, counted from 1:
// its short label, or item i when it has none.
func Label(raw string, i int) string {
	return cmpStr(Short(raw), fmt.Sprintf("item %d", i))
}

// Name is the whole name of the item i of of, counted from 1, as
// item 3 of 6 · eu-west/b: item i of of, or item i when of is not known,
// then its short label when it has one.
func Name(raw string, i, of int) string {
	name := fmt.Sprintf("item %d", i)
	if of > 0 {
		name += fmt.Sprintf(" of %d", of)
	}
	if s := Short(raw); s != "" {
		name += " · " + s
	}
	return name
}

// List is the list the for_each step d of the design runs over in the run
// of the looprail step at prefix, empty for the run itself, and whether it
// is known yet, with the step that sets it: an earlier step's output,
// once that step passed, or an input of the run.
func (m *Run) List(d events.DesignStep, prefix string) ([]any, bool, string) {
	for _, tk := range d.Takes {
		from := tk.Step[strings.LastIndex(tk.Step, "/")+1:]
		if !strings.Contains(d.ForEach, "steps."+from+".outputs."+tk.Output) {
			continue
		}
		key := from
		if prefix != "" {
			key = prefix + "/" + from
		}
		s := m.Step(key)
		if s == nil || s.Status != Passed {
			return nil, false, from
		}
		list, ok := s.Outputs[tk.Output].([]any)
		return list, ok, from
	}
	if r := inputRef.FindStringSubmatch(d.ForEach); r != nil {
		if prefix != "" {
			prefix += "/"
		}
		list, ok := m.Inputs[prefix][r[1]].([]any)
		return list, ok, "the inputs"
	}
	return nil, false, "an earlier step"
}

var inputRef = regexp.MustCompile(`inputs\.([A-Za-z0-9_-]+)`)

// ItemValue is the value of the item i, counted from 0, as JSON: the
// list's when it is known, else the one its event holds, which is cut
// to 300 characters, kept only when it is whole. It is empty when not
// known, and cut says the event's was cut short.
func ItemValue(list []any, i int, it *Item) (raw string, cut bool) {
	if i < len(list) {
		if b, err := json.Marshal(list[i]); err == nil {
			return string(b), false
		}
	}
	if it == nil || it.Label == "" {
		return "", false
	}
	if json.Valid([]byte(it.Label)) {
		return it.Label, false
	}
	return "", true
}

// ItemName is the whole name of the item i, counted from 0, of the
// for_each step s, as Name gives it, from its list when it is known, or
// with the title of its run in place of its value.
func (m *Run) ItemName(s *Step, i int) string {
	raw, of := m.itemValue(s, i)
	if t := runTitle(s, i); t != "" {
		return Name("", i+1, of) + " · " + t
	}
	return Name(raw, i+1, of)
}

// ItemLabel is the label of the item i, counted from 0, of the for_each
// step s, as Label gives it, from its list when it is known, or the title
// of its run: what a row of the item shows, as the Expert page's does from
// ItemLabels and its title.
func (m *Run) ItemLabel(s *Step, i int) string {
	if t := runTitle(s, i); t != "" {
		return t
	}
	raw, _ := m.itemValue(s, i)
	return Label(raw, i+1)
}

// runTitle is the title the operator gave the run of the item i of the
// looprail step s, which names it in place of its value, "" for none.
func runTitle(s *Step, i int) string {
	if it := s.Item(i); it != nil {
		return it.Title
	}
	return ""
}

// ItemLabels is labels, the labels of the items of the for_each step s
// by their index, as their events hold them, with each its value from the
// list, whole, when the list is known: what the Expert page names them
// by, as a row of the terminal UI does.
func (m *Run) ItemLabels(s *Step, labels []string) []string {
	list, known := m.itemList(s)
	if !known {
		return labels
	}
	out := slices.Clone(labels)
	for i := range out {
		if out[i] == "" || i >= len(list) {
			continue
		}
		if b, err := json.Marshal(list[i]); err == nil {
			out[i] = string(b)
		}
	}
	return out
}

// itemList is the list the for_each step s runs over, and whether it is
// known yet.
func (m *Run) itemList(s *Step) ([]any, bool) {
	if m.Design == nil {
		return nil, false
	}
	for _, d := range m.Design.Steps {
		if d.Step == s.Path {
			prefix := ""
			if j := strings.LastIndex(s.Name, "/"); j >= 0 {
				prefix = s.Name[:j]
			}
			list, known, _ := m.List(d, prefix)
			return list, known
		}
	}
	return nil, false
}

// itemValue is the value of the item i of s as ItemValue gives it, and
// how many items its list holds, 0 while it is not known.
func (m *Run) itemValue(s *Step, i int) (string, int) {
	list, known := m.itemList(s)
	raw, _ := ItemValue(list, i, s.Item(i))
	if !known {
		return raw, 0
	}
	return raw, len(list)
}

func (s *Step) clone() *Step {
	out := *s
	out.Items = cloneItems(s.Items)
	out.Cut = slices.Clone(s.Cut)
	out.Rounds = slices.Clone(s.Rounds)
	out.Attempts = cloneAttempts(s.Attempts)
	return &out
}

func cloneItems(items []*Item) []*Item {
	if items == nil {
		return nil
	}
	out := make([]*Item, len(items))
	for i, it := range items {
		cp := *it
		cp.Attempts = cloneAttempts(it.Attempts)
		out[i] = &cp
	}
	return out
}

func cloneAttempts(attempts []Attempt) []Attempt {
	out := slices.Clone(attempts)
	for i := range out {
		out[i].Items = cloneItems(out[i].Items)
	}
	return out
}

// takeNote takes the note a step event carries, when it has one: a note
// that differs from the one the step holds came with no operator event, so
// who wrote it is not known, and it counts as the operator's.
func (s *Step) takeNote(note string) {
	if note != "" && note != s.Note {
		s.Note, s.NotePlain = note, false
	}
}
