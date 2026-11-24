// Package web is the run --web front end: it serves the page a
// render.Live draws for the looprail, pushes the run's progress to
// it as server-sent events, and takes the answers to what the run asks from
// it.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const (
	recentEntries = 80
	// itemEntries is how many lines each item of a for_each step keeps.
	itemEntries  = 40
	recentText   = 4000
	trailLines   = 10
	clientBuffer = 1024
	keepAlive    = 15 * time.Second
	// noteLimit is how much of an operator's note a step's row shows, as
	// status does. The page reads the whole note from operator/notes.md.
	noteLimit = 300
	// reflectWait is how long the page stays up after the run ended for a
	// person to ask the operator for a Self-reflect.
	reflectWait = 2 * time.Minute
)

// Web is the front end. Its zero value is not usable: make one with New.
type Web struct {
	// uses holds the limits the run uses beyond its
	// files, which the page's Setup shows.
	uses  render.RunLimits
	token string
	hosts []string
	// ready is called once the page is up, with its address.
	ready func(url string)
	url   string
	// flushWait bounds how long Done waits for the pages to get the last
	// event.
	flushWait time.Duration
	// reflectWait is how long Linger waits for a Self-reflect to be asked
	// for.
	reflectWait time.Duration

	mu       sync.Mutex
	page     []byte
	run      runView
	steps    map[string]*stepView
	order    []string
	requests []*request
	asked    int
	limits   map[string]limitView
	// trail is the last lines any step wrote, thought or said, in order.
	trail []trailLine
	// records is the last log records the run wrote. Older ones are read
	// from the run folder's logs when a search asks for them.
	records  ring
	clients  map[*client]bool
	pages    sync.WaitGroup
	finished chan struct{}
	// control does what a person asks of the run from the page, nil while
	// the page offers no control.
	control func(action string) error
	// handle is the run's operator, nil while the page offers no ask or
	// reflect. runNote is its latest note on the run, whole.
	handle  operator.Handle
	runNote string
	// work is what the operator does now, and turns the turns of it that
	// ended, oldest first.
	work  opWorkView
	turns []operator.TurnRecord
	// watching counts the pages following the events, and heard says some
	// page was following when the run ended.
	watching int
	heard    bool
	// reflecting is closed when the running reflection returns, nil while
	// none runs; begun is closed once the first one starts, and lingered
	// once Linger stopped waiting for one.
	reflecting chan struct{}
	begun      chan struct{}
	lingered   bool
}

// New makes the front end for a server listening on addr, a loopback
// host:port, whose pages live under /token/. ready,
// when not nil, is called with the page's address once the looprail is
// loaded and the page is up.
func New(addr, token string, ready func(url string)) *Web {
	w := &Web{
		token: token, ready: ready, url: "http://" + addr + "/" + token + "/", flushWait: 5 * time.Second,
		hosts: allowedHosts(addr), steps: map[string]*stepView{}, clients: map[*client]bool{},
		finished: make(chan struct{}), run: runView{State: "starting"}, reflectWait: reflectWait, begun: make(chan struct{}),
	}
	return w
}

// URL is the page's address.
func (w *Web) URL() string { return w.url }

type runView struct {
	Looprail string `json:"loop,omitempty"`
	// Title is the run's title its operator set, shown above Looprail;
	// empty until it sets one.
	Title string `json:"title,omitempty"`
	// Dir is the run folder and Checkpoint the checkpoint in it, both
	// absolute.
	Dir        string `json:"dir,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
	// State is starting, running or done.
	State   string `json:"state"`
	Exit    *int   `json:"exit,omitempty"`
	Verdict string `json:"verdict,omitempty"`
	Resume  string `json:"resume,omitempty"`
	// Changes is what the run's agents changed and read.
	Changes *engine.Changes `json:"changes,omitempty"`
	// Inputs holds each run's input values, by the prefix its steps show
	// under: empty for the run itself, as checks[1]/ for a looprail step's.
	Inputs map[string]map[string]any `json:"inputs,omitempty"`
	// Pause is engine.Pausing or engine.Paused while a person has the run
	// paused.
	Pause string `json:"pause,omitempty"`
	// Controls says the page may pause, resume and kill the run, and
	// ControlNote what the page says about them.
	Controls    bool   `json:"controls,omitempty"`
	ControlNote string `json:"control_note,omitempty"`
	// Operator is the run's operator, nil while the page heard of none.
	Operator *operatorView `json:"operator,omitempty"`
}

// operatorView is the run's operator as the page shows it.
type operatorView struct {
	// State is running, stopped, failed or reflected, as rundir has it, and
	// Error why it failed.
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
	// Note is its latest note on the run itself, cut as a step's.
	Note string `json:"note,omitempty"`
	// Ask says the page may ask the operator, and have it reflect once the
	// run ended.
	Ask bool `json:"ask,omitempty"`
	// Reflecting says a reflection runs.
	Reflecting bool `json:"reflecting,omitempty"`
	// Stop says the page may stop the operator's turns.
	Stop bool `json:"stop,omitempty"`
}

type attemptView struct {
	Kind string `json:"kind"`
	// Loop is the engine's run of the step the attempt was, as the step's
	// Loops counts them; an item's attempts have none.
	Loop int `json:"loop,omitempty"`
	// Retry and Feedback say which retry of a person's the attempt was, and
	// what they said.
	Retry    int            `json:"retry,omitempty"`
	Feedback string         `json:"feedback,omitempty"`
	Items    []*itemView    `json:"items,omitempty"`
	Status   string         `json:"status"`
	Started  *time.Time     `json:"started,omitempty"`
	Finished *time.Time     `json:"finished,omitempty"`
	Output   string         `json:"output,omitempty"`
	Error    string         `json:"error,omitempty"`
	Outputs  map[string]any `json:"outputs,omitempty"`
	Recent   []liveLine     `json:"recent,omitempty"`
	// Outcome is a gate's, as rejected for one whose on_fail goes ahead.
	Outcome string `json:"outcome,omitempty"`
	// Labels and Lines are a for_each step's, as on stepView.
	Labels []string           `json:"labels,omitempty"`
	Lines  map[int][]liveLine `json:"lines,omitempty"`
	Begun  map[int]time.Time  `json:"begun,omitempty"`
}

type stepView struct {
	Attempts []attemptView `json:"attempts,omitempty"`
	// Dropped is how many attempts after the first are no longer kept.
	Dropped int `json:"dropped,omitempty"`
	// Cut are the runs of the step, as Loops counts them, that the page
	// heard start and that a send-back cut short, which no attempt keeps.
	// A run the engine began that never started, as one that waited for a
	// slot or was skipped, is in neither.
	Cut      []int           `json:"cut,omitempty"`
	Name     string          `json:"name"`
	Path     string          `json:"path"`
	Kind     string          `json:"kind,omitempty"`
	Status   string          `json:"status"`
	Loops    int             `json:"loops"`
	Accepted bool            `json:"accepted,omitempty"`
	Error    string          `json:"error,omitempty"`
	Outcome  string          `json:"outcome,omitempty"`
	Started  *time.Time      `json:"started,omitempty"`
	Finished *time.Time      `json:"finished,omitempty"`
	Model    string          `json:"model,omitempty"`
	Input    string          `json:"input,omitempty"`
	Output   string          `json:"output,omitempty"`
	Tokens   *engine.Tokens  `json:"tokens,omitempty"`
	Changes  *engine.Changes `json:"changes,omitempty"`
	Files    *engine.Files   `json:"files,omitempty"`
	Waiting  string          `json:"waiting,omitempty"`
	Outputs  map[string]any  `json:"outputs,omitempty"`
	Retry    int             `json:"retry,omitempty"`
	Feedback string          `json:"feedback,omitempty"`
	Items    []*itemView     `json:"items,omitempty"`
	Recent   []liveLine      `json:"recent,omitempty"`
	// Labels name the items of a for_each step's current loop by the values
	// of each, as JSON, once the loop starts and its list is known. Lines
	// are each item's own last lines, by index, so a long list keeps every
	// item's stream where Recent keeps the step's last lines only.
	Labels []string           `json:"labels,omitempty"`
	Lines  map[int][]liveLine `json:"lines,omitempty"`
	// Begun is when the page heard each item's first line: the engine
	// reports no item's start, so an item that wrote nothing has none.
	Begun map[int]time.Time `json:"begun,omitempty"`
	// Tools counts the tool calls the step's agents started.
	Tools int `json:"tools,omitempty"`
	// Note is the operator's latest note on the step, cut to noteLimit,
	// and note the whole of it.
	Note string `json:"note,omitempty"`
	note string
	// each is the list the labels were made from.
	each []any
	// again is when the page heard an item's first line after it settled:
	// the start of its next try, which becomes its Begun once that try
	// settles.
	again map[int]time.Time
}

type itemView struct {
	Attempts []attemptView  `json:"attempts,omitempty"`
	Dropped  int            `json:"dropped,omitempty"`
	Index    int            `json:"index"`
	Label    string         `json:"label,omitempty"`
	Status   string         `json:"status"`
	Error    string         `json:"error,omitempty"`
	Outcome  string         `json:"outcome,omitempty"`
	Started  *time.Time     `json:"started,omitempty"`
	Finished *time.Time     `json:"finished,omitempty"`
	Model    string         `json:"model,omitempty"`
	Output   string         `json:"output,omitempty"`
	Tokens   *engine.Tokens `json:"tokens,omitempty"`
	// Outputs are what the item wrote, as the engine keeps them; for a
	// looprail step's item, what its run gave back.
	Outputs map[string]any `json:"outputs,omitempty"`
	// Ended is when the page heard the item settle, set only for an item
	// whose start it heard, so the two time the item.
	Ended *time.Time `json:"ended,omitempty"`
}

type liveLine struct {
	Item *int   `json:"item,omitempty"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

type trailLine struct {
	Step string `json:"step"`
	liveLine
}

type limitView struct {
	Max     int `json:"max,omitempty"`
	InUse   int `json:"in_use"`
	Waiting int `json:"waiting,omitempty"`
}

// request is something the run waits for a person to answer: the inputs
// form, a question, or whether to continue from a checkpoint.
type request struct {
	ID       string     `json:"id"`
	Kind     string     `json:"kind"`
	Step     string     `json:"step,omitempty"`
	Path     string     `json:"path,omitempty"`
	Item     *int       `json:"item,omitempty"`
	Ask      string     `json:"ask,omitempty"`
	Fields   []field    `json:"fields,omitempty"`
	Errors   []fieldErr `json:"errors,omitempty"`
	Dir      string     `json:"dir,omitempty"`
	Saved    *time.Time `json:"saved,omitempty"`
	Finished []string   `json:"finished,omitempty"`
	Why      string     `json:"why,omitempty"`
	// Choices and Failure are a question's, as engine.Question has them.
	Choices []string        `json:"choices,omitempty"`
	Failure *engine.Failure `json:"failure,omitempty"`
	// Elsewhere marks a question a page that follows a run from its folder
	// shows but cannot answer: it is answered where the run was started.
	Elsewhere bool `json:"elsewhere,omitempty"`

	// asked is the id the run's record gives an Elsewhere question.
	asked  string
	answer chan answer
	// gone is closed once the request is no longer open.
	gone chan struct{}
}

type field struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Describe    string   `json:"describe"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required"`
	Values      []string `json:"values,omitempty"`
	Default     string   `json:"default,omitempty"`
	Given       string   `json:"given,omitempty"`
}

type fieldErr struct {
	Field string `json:"field"`
	Msg   string `json:"msg"`
}

// answer is what a page posts. Values are the inputs form's fields as
// typed; Result gets what was wrong with them, nil when they check out.
type answer struct {
	Action   string
	Text     string
	Continue bool
	Values   map[string]string
	result   chan []fieldErr
}

const (
	kindInputs     = "inputs"
	kindQuestion   = "question"
	kindCheckpoint = "checkpoint"
	kindProceed    = "proceed"
)

var itemIndex = regexp.MustCompile(`\[\d+\]`)

// stepPath is the step a name from the run's events stands for on the page:
// a looprail step's item, as checks[1]/probe, is drawn once, as checks/probe.
func stepPath(name string) string {
	return itemIndex.ReplaceAllString(name, "")
}

// Begin renders the page for f, whose looprail
// steps are loaded from base, and calls ready. The run calls it before it
// asks anything.
func (w *Web) Begin(f *spec.File, base string) error {
	page, err := render.LiveRun(f, base, w.uses)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.page = page
	w.run.Looprail = f.Name
	w.run.State = "running"
	w.broadcast(message{Type: "run", Run: &w.run})
	w.mu.Unlock()
	if w.ready != nil {
		w.ready(w.url)
	}
	return nil
}

// Uses takes what the run uses beyond its files: its --limit overrides and
// the home's kind limits. The run calls it before Begin.
func (w *Web) Uses(l render.RunLimits) {
	w.uses = l
}

// Located takes the run folder, once the run knows it, so the page shows
// where the run and its checkpoint are.
func (w *Web) Located(dir string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.run.Dir = absolute(dir)
	w.run.Checkpoint = filepath.Join(w.run.Dir, rundir.CheckpointFile)
	w.broadcast(message{Type: "run", Run: &w.run})
}

func absolute(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// Changed takes a step's event. It makes Web an engine.Observer. steps is
// nil for the events of a looprail step's looprail, which come through
// ChildChanged.
func (w *Web) Changed(ev engine.Event, steps []engine.StepState) {
	var st *engine.StepState
	for i := range steps {
		if steps[i].Name == ev.Step {
			st = &steps[i]
		}
	}
	w.ChildChanged(ev, st)
}

// ChildChanged takes a step's event with the step's state, whose outputs
// the page shows. It makes Web a flow.ChildObserver.
func (w *Web) ChildChanged(ev engine.Event, st *engine.StepState) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := w.step(ev.Step)
	if ev.Kind != "" {
		s.Kind = ev.Kind
	}
	if ev.Item == nil {
		if s.Status == engine.Running && s.Started != nil && ev.Status == engine.Pending && ev.Started == nil {
			s.Cut = append(s.Cut, s.Loops)
		}
		if kind := attemptKind(s.Status, s.Started, ev.Started); kind != "" {
			s.Attempts = keepAttempt(s.Attempts, &s.Dropped, attemptView{Kind: kind, Loop: s.Loops, Status: s.Status, Started: s.Started, Finished: s.Finished, Output: s.Output, Error: s.Error,
				Outputs: s.Outputs, Recent: slices.Clone(s.Recent), Items: s.Items, Retry: s.Retry, Feedback: s.Feedback, Outcome: s.Outcome, Labels: s.Labels, Lines: s.Lines, Begun: s.Begun})
			s.Output, s.Input, s.Model = "", "", ""
			s.Recent, s.Outputs, s.Items, s.Tokens, s.Labels, s.Lines, s.Begun, s.each, s.again = nil, nil, nil, nil, nil, nil, nil, nil, nil
		}
	}
	// Every event of a loop shares its list's array, so only a new loop relabels.
	// A new loop of an execution a reset cut short drops what that loop's
	// items did, which no attempt keeps.
	if st != nil && len(st.Each) > 0 && (len(s.each) != len(st.Each) || &s.each[0] != &st.Each[0]) {
		if s.each != nil {
			s.Items, s.Lines, s.Begun, s.again = nil, nil, nil, nil
		}
		s.label(st.Each)
	}
	if ev.Item != nil {
		it := s.item(*ev.Item)
		if kind := attemptKind(it.Status, it.Started, ev.Started); kind != "" {
			it.Attempts = keepAttempt(it.Attempts, &it.Dropped, attemptView{Kind: kind, Status: it.Status, Started: it.Started, Finished: it.Finished, Output: it.Output, Error: it.Error, Outputs: it.Outputs})
			it.Output, it.Outputs, it.Ended = "", nil, nil
			// The new try is timed from its own first line, when the page
			// heard one, and not from the first try's.
			if t, ok := s.again[*ev.Item]; ok {
				s.Begun[*ev.Item] = t
			} else {
				delete(s.Begun, *ev.Item)
			}
			delete(s.again, *ev.Item)
		}
		it.Status, it.Error, it.Outcome = ev.Status, ev.Error, ev.Outcome
		it.Started, it.Finished = ev.Started, ev.Finished
		it.Model, it.Output, it.Tokens = cmpStr(ev.Model, it.Model), cmpStr(ev.Output, it.Output), cmpTokens(ev.Tokens, it.Tokens)
		if begun, ok := s.Begun[*ev.Item]; ok && ev.Status != engine.Pending && ev.Status != engine.Running && it.Ended == nil {
			now := time.Now().UTC()
			if now.Before(begun) {
				now = begun
			}
			it.Ended = &now
		}
		if st != nil && *ev.Item < len(st.Items) && st.Items[*ev.Item].Index == *ev.Item && st.Items[*ev.Item].Outputs != nil {
			it.Outputs = st.Items[*ev.Item].Outputs
		}
	} else {
		was, loops, retry := s.Status, s.Loops, s.Retry
		s.Status, s.Loops, s.Accepted, s.Error, s.Outcome = ev.Status, ev.Loops, ev.Accepted, ev.Error, ev.Outcome
		s.Retry, s.Feedback = ev.Retry, ev.Feedback
		defer func() {
			if d := decision(s, was, loops, retry); d != "" {
				w.line(s, ev.Step, nil, liveDecision, d)
			}
		}()
		s.Started, s.Finished = ev.Started, ev.Finished
		s.Model, s.Input, s.Output = cmpStr(ev.Model, s.Model), cmpStr(ev.Input, s.Input), cmpStr(ev.Output, s.Output)
		s.Tokens = cmpTokens(ev.Tokens, s.Tokens)
		if ev.Changes != nil {
			s.Changes = ev.Changes
		}
		if ev.Files != nil {
			s.Files = ev.Files
		}
		s.Waiting = ev.Waiting
	}
	if st != nil {
		switch {
		case st.Outputs != nil:
			s.Outputs = st.Outputs
		case st.Entries != nil:
			s.Outputs = map[string]any{"entries": st.Entries}
		}
	}
	w.broadcast(message{Type: "step", Step: s})
	w.changes(ev.Run)
}

// RunInputs takes a run's input values. It makes Web a flow.InputsObserver.
func (w *Web) RunInputs(prefix string, inputs map[string]any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if old, ok := w.run.Inputs[prefix]; ok && reflect.DeepEqual(old, inputs) {
		return
	}
	if w.run.Inputs == nil {
		w.run.Inputs = map[string]map[string]any{}
	}
	w.run.Inputs[prefix] = maps.Clone(inputs)
	w.broadcast(message{Type: "run", Run: &w.run})
}

// SetChanges takes the run's changes as its record holds them, for a page
// that follows a run from its folder.
func (w *Web) SetChanges(c *engine.Changes) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.changes(c)
}

// changes keeps the run's latest changes and sends them when they moved.
// w.mu must be held.
func (w *Web) changes(c *engine.Changes) {
	latest := engine.Latest(w.run.Changes, c)
	if latest == nil || w.run.Changes != nil && *latest == *w.run.Changes {
		return
	}
	w.run.Changes = latest
	w.broadcast(message{Type: "run", Run: &w.run})
}

// keptAttempts is how many past attempts a step or item keeps: the first and
// the latest, so a long loop does not grow the page without bound.
const keptAttempts = 5

func keepAttempt(attempts []attemptView, dropped *int, a attemptView) []attemptView {
	attempts = append(attempts, a)
	if len(attempts) > keptAttempts {
		attempts = slices.Delete(attempts, 1, 2)
		*dropped++
	}
	return attempts
}

// attemptKind says whether an event starts a new execution after a settled
// one: a retry after a failure, or a loop's next iteration after a pass. A
// running step sent back to pending, as a reset does, is cut short: no
// attempt keeps it, and its step's Cut names its run.
func attemptKind(status string, old, next *time.Time) string {
	if old == nil || next != nil && old.Equal(*next) {
		return ""
	}
	switch status {
	case engine.Failed:
		return "retry"
	case engine.Passed, engine.Skipped:
		return "iteration"
	}
	return ""
}

func cmpStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func cmpTokens(a, b *engine.Tokens) *engine.Tokens {
	if a != nil {
		return a
	}
	return b
}

func (w *Web) step(name string) *stepView {
	s := w.steps[name]
	if s == nil {
		s = &stepView{Name: name, Path: stepPath(name), Status: engine.Pending}
		w.steps[name] = s
		w.order = append(w.order, name)
	}
	return s
}

func (s *stepView) item(i int) *itemView {
	for _, it := range s.Items {
		if it.Index == i {
			return it
		}
	}
	it := &itemView{Index: i, Status: engine.Pending}
	if i < len(s.Labels) {
		it.Label = s.Labels[i]
	}
	s.Items = append(s.Items, it)
	slices.SortFunc(s.Items, func(a, b *itemView) int { return a.Index - b.Index })
	return it
}

// settled is whether item i of s has passed, failed or been skipped.
func (s *stepView) settled(i int) bool {
	for _, it := range s.Items {
		if it.Index == i {
			return it.Status == engine.Passed || it.Status == engine.Failed || it.Status == engine.Skipped
		}
	}
	return false
}

// label names the items of s by the values in each, as JSON.
func (s *stepView) label(each []any) {
	s.each, s.Labels = each, make([]string, len(each))
	for i, v := range each {
		b, err := json.Marshal(v)
		if err != nil {
			b = fmt.Append(nil, v)
		}
		s.Labels[i] = string(b)
	}
	for _, it := range s.Items {
		if it.Index < len(s.Labels) {
			it.Label = s.Labels[it.Index]
		}
	}
}

// Live keeps the last lines a running unit wrote, thought or said. It makes
// Web an engine.LiveObserver.
func (w *Web) Live(step string, item *int, kind engine.LiveKind, text string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.line(w.step(step), step, item, kind, text)
}

// line keeps a live line of step s and sends it. w.mu must be held.
func (w *Web) line(s *stepView, step string, item *int, kind engine.LiveKind, text string) {
	if kind == engine.LiveTool && strings.HasPrefix(text, "call: ") {
		s.Tools++
	}
	chunk := kind == engine.LiveThought || kind == engine.LiveMessage
	s.Recent = keepLine(s.Recent, item, kind, text, chunk, recentEntries)
	if item != nil {
		if s.Lines == nil {
			s.Lines = map[int][]liveLine{}
		}
		s.Lines[*item] = keepLine(s.Lines[*item], item, kind, text, chunk, itemEntries)
		if _, ok := s.Begun[*item]; !ok && kind != liveDecision {
			if s.Begun == nil {
				s.Begun = map[int]time.Time{}
			}
			s.Begun[*item] = time.Now().UTC()
		} else if _, ok := s.again[*item]; !ok && kind != liveDecision && s.settled(*item) {
			if s.again == nil {
				s.again = map[int]time.Time{}
			}
			s.again[*item] = time.Now().UTC()
		}
	}
	w.keepTrail(step, item, kind, text, chunk)
	w.broadcast(message{Type: "live", Name: step, Line: &liveLine{Item: item, Kind: string(kind), Text: text}})
}

// keepLine adds a live line to lines, joining a chunk to the line it goes
// on, and keeps the last most.
func keepLine(lines []liveLine, item *int, kind engine.LiveKind, text string, chunk bool, most int) []liveLine {
	if n := len(lines); chunk && n > 0 && lines[n-1].Kind == string(kind) && sameItem(lines[n-1].Item, item) {
		lines[n-1].Text = tail(lines[n-1].Text + text)
		return lines
	}
	lines = append(lines, liveLine{Item: item, Kind: string(kind), Text: tail(text)})
	if len(lines) > most {
		lines = slices.Delete(lines, 0, len(lines)-most)
	}
	return lines
}

// keepTrail adds a live line to the run's trail, joining a chunk to the
// line it goes on. w.mu must be held.
func (w *Web) keepTrail(step string, item *int, kind engine.LiveKind, text string, chunk bool) {
	if n := len(w.trail); chunk && n > 0 {
		last := &w.trail[n-1]
		if last.Step == step && last.Kind == string(kind) && sameItem(last.Item, item) {
			last.Text = tail(last.Text + text)
			return
		}
	}
	w.trail = append(w.trail, trailLine{Step: step, liveLine: liveLine{Item: item, Kind: string(kind), Text: tail(text)}})
	if len(w.trail) > trailLines {
		w.trail = slices.Delete(w.trail, 0, len(w.trail)-trailLines)
	}
}

// liveDecision is a line the page shows for what the run decided about a
// step: a gate's verdict, a skip, a failure or a loop going round again.
const liveDecision engine.LiveKind = "decision"

// decision is the line for a step that went from status was, after loops
// runs, to where s is now, or "" when nothing was decided.
func decision(s *stepView, was string, loops, retry int) string {
	switch {
	case s.Retry > retry:
		if s.Feedback == "" {
			return fmt.Sprintf("retried by a person: retry %d", s.Retry)
		}
		return fmt.Sprintf("retried by a person: retry %d, saying %q", s.Retry, s.Feedback)
	case s.Loops > loops && loops > 0 && s.Status == "running":
		return fmt.Sprintf("runs again: run %d", s.Loops)
	case s.Status == was:
		return ""
	case s.Status == "skipped":
		return strings.TrimSuffix("skipped: "+s.Outcome, ": ")
	case s.Status == "failed":
		first, _, _ := strings.Cut(s.Error, "\n")
		return strings.TrimSuffix("failed: "+first, ": ")
	case s.Status == "passed" && strings.HasSuffix(s.Kind, "gate"):
		if s.Accepted {
			return "accepted"
		}
		return "rejected"
	case s.Status == "passed" && s.Kind == spec.KindDecisionModel && s.Output != "":
		return "decided: " + s.Output
	}
	return ""
}

func sameItem(a, b *int) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func tail(s string) string {
	if len(s) <= recentText {
		return s
	}
	return s[len(s)-recentText:]
}

// Limits takes the slots' usage. It makes Web a flow.LimitsObserver.
func (w *Web) Limits(usage map[string]engine.Usage) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.limits = make(map[string]limitView, len(usage))
	for k, u := range usage {
		w.limits[k] = limitView{Max: u.Max, InUse: u.InUse, Waiting: u.Waiting}
	}
	w.broadcast(message{Type: "limits", Limits: w.limits})
}

// open adds r to the requests the page shows, with a fresh id.
func (w *Web) open(r *request) *request {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked++
	r.ID = "r" + strconv.Itoa(w.asked)
	r.answer = make(chan answer, 1)
	r.gone = make(chan struct{})
	if r.Step != "" {
		r.Path = stepPath(r.Step)
	}
	w.requests = append(w.requests, r)
	w.broadcast(message{Type: "request", Request: r})
	return r
}

// take removes the request id from those open and returns it, nil when no
// request with that id is open.
func (w *Web) take(id string) *request {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.requests, func(r *request) bool { return r.ID == id })
	if i < 0 {
		return nil
	}
	r := w.requests[i]
	if r.Kind != kindInputs {
		w.requests = slices.Delete(w.requests, i, i+1)
		close(r.gone)
		w.broadcast(message{Type: "closed", ID: id})
	}
	return r
}

// close removes r, when it is still open.
func (w *Web) close(r *request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if i := slices.Index(w.requests, r); i >= 0 {
		w.requests = slices.Delete(w.requests, i, i+1)
		close(r.gone)
		w.broadcast(message{Type: "closed", ID: r.ID})
	}
}

// wait waits for r's answer. An answer that came as ctx ended still counts.
func (w *Web) wait(ctx context.Context, r *request) (answer, error) {
	select {
	case a := <-r.answer:
		return a, nil
	case <-ctx.Done():
	}
	w.close(r)
	select {
	case a := <-r.answer:
		return a, nil
	default:
		return answer{}, ctx.Err()
	}
}

// Ask shows the question on the page and waits for its answer. More than one
// question can be open at once.
func (w *Web) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	r := w.open(&request{Kind: kindQuestion, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure})
	a, err := w.wait(ctx, r)
	return engine.Answer{Action: a.Action, Text: a.Text}, err
}

// Revise replaces the open question of q's step and item with q, under
// the same id, so the page shows the operator's response and the fix
// choice without losing what was typed. It makes Web an engine.Reviser.
func (w *Web) Revise(q engine.Question) {
	w.revise(func(r *request) bool { return !r.Elsewhere && r.Step == q.Step && sameItem(r.Item, q.Item) }, q)
}

// revise replaces the open question which picks with q and sends it again,
// and reports whether one was open.
func (w *Web) revise(which func(*request) bool, q engine.Question) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.requests, func(r *request) bool { return r.Kind == kindQuestion && which(r) })
	if i < 0 {
		return false
	}
	r := w.requests[i]
	r.Ask, r.Choices, r.Failure = q.Ask, q.Choices, q.Failure
	w.broadcast(message{Type: "request", Request: r})
	return true
}

// Asked shows a question the run asks where it was started, which its
// record names id, for a page that follows the run from its folder. The
// page cannot answer it. A question asked again under an id that is open
// is its revision, and replaces it.
func (w *Web) Asked(id string, q engine.Question) {
	if w.revise(func(r *request) bool { return r.Elsewhere && r.asked == id }, q) {
		return
	}
	w.open(&request{Kind: kindQuestion, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices, Failure: q.Failure, Elsewhere: true, asked: id})
}

// Answered closes the question Asked showed as id, once its answer is
// recorded.
func (w *Web) Answered(id string) {
	w.mu.Lock()
	i := slices.IndexFunc(w.requests, func(r *request) bool { return r.Elsewhere && r.asked == id })
	var r *request
	if i >= 0 {
		r = w.requests[i]
	}
	w.mu.Unlock()
	if r != nil {
		w.close(r)
	}
}

// Resume asks on the page whether to continue from the checkpoint.
func (w *Web) Resume(ctx context.Context, cp flow.CheckpointInfo) (bool, error) {
	saved := cp.Saved
	finished := cp.Finished
	if finished == nil {
		finished = []string{}
	}
	r := w.open(&request{Kind: kindCheckpoint, Dir: absolute(cp.Dir), Saved: &saved, Finished: finished})
	a, err := w.wait(ctx, r)
	return a.Continue, err
}

// Proceed asks on the page whether to continue from a checkpoint although
// what it was saved from changed. It makes Web a flow.Cautious.
func (w *Web) Proceed(ctx context.Context, dir, why string) (bool, error) {
	r := w.open(&request{Kind: kindProceed, Dir: absolute(dir), Why: why})
	a, err := w.wait(ctx, r)
	return a.Continue, err
}

// Collect is the inputs form: it lists every static input, with what the
// invocation gave and what was wrong with it, and waits until try accepts
// what the page posts.
func (w *Web) Collect(ctx context.Context, inputs []spec.Input, given map[string]any, initial []spec.InputError, try func(map[string]any) []spec.InputError) error {
	if err := unknown(inputs, initial); err != nil {
		return err
	}
	fields := make([]field, len(inputs))
	for i, in := range inputs {
		fields[i] = field{
			Name: in.Name, Type: in.Type, Describe: term.Describe(in.Decl), Description: in.Description,
			Required: in.Default == nil, Values: in.Values,
		}
		if in.Default != nil {
			fields[i].Default = fmt.Sprint(in.Default)
		}
		if v, ok := given[in.Name]; ok && v != nil {
			fields[i].Given = fmt.Sprint(v)
		}
	}
	r := w.open(&request{Kind: kindInputs, Fields: fields, Errors: fieldErrs(initial)})
	defer w.close(r)
	for {
		var a answer
		select {
		case a = <-r.answer:
		case <-ctx.Done():
			return ctx.Err()
		}
		values, bad := convert(inputs, a.Values)
		if len(bad) == 0 {
			errs := try(values)
			if err := unknown(inputs, errs); err != nil {
				a.result <- []fieldErr{{Msg: err.Error()}}
				return err
			}
			bad = fieldErrs(errs)
		}
		if len(bad) > 0 {
			w.mu.Lock()
			r.Errors = bad
			w.broadcast(message{Type: "request", Request: r})
			w.mu.Unlock()
		}
		a.result <- bad
		if len(bad) == 0 {
			return nil
		}
	}
}

// convert turns the form's text into values as the terminal UI does. An
// empty field is left out, so the invocation's value or the default holds.
func convert(inputs []spec.Input, text map[string]string) (map[string]any, []fieldErr) {
	values := map[string]any{}
	var bad []fieldErr
	for _, in := range inputs {
		s, ok := text[in.Name]
		if !ok || s == "" {
			continue
		}
		v, err := in.FromText(s)
		if err != nil {
			bad = append(bad, fieldErr{Field: in.Name, Msg: err.Error()})
			continue
		}
		values[in.Name] = v
	}
	return values, bad
}

func fieldErrs(errs []spec.InputError) []fieldErr {
	var out []fieldErr
	for _, e := range errs {
		out = append(out, fieldErr{Field: e.Field, Msg: e.Msg})
	}
	return out
}

// unknown fails on an error about a field that is not an input, which no
// answer in the form can put right.
func unknown(inputs []spec.Input, errs []spec.InputError) error {
	for _, e := range errs {
		if !slices.ContainsFunc(inputs, func(in spec.Input) bool { return in.Name == e.Field }) {
			return fmt.Errorf("%s %s", e.Field, e.Msg)
		}
	}
	return nil
}

// SetControl gives the page the function that does what a person asks of
// the run, one of rundir.Actions, and offers the controls; nil takes them
// away. note, when given, is what the page says beside them.
func (w *Web) SetControl(do func(action string) error) {
	w.SetControlNote(do, "")
}

// SetControlNote is SetControl with note, what the page says beside the
// controls.
func (w *Web) SetControlNote(do func(action string) error, note string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	controls := do != nil
	w.control = do
	if w.run.Controls == controls && w.run.ControlNote == note {
		return
	}
	w.run.Controls, w.run.ControlNote = controls, note
	if !controls {
		w.run.ControlNote = ""
	}
	w.broadcast(message{Type: "run", Run: &w.run})
}

// Paused takes the run's pause state. It makes Web a flow.PauseObserver.
func (w *Web) Paused(state string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.run.Pause == state {
		return
	}
	w.run.Pause = state
	w.broadcast(message{Type: "run", Run: &w.run})
}

// controlFor is the function that does a person's action, nil once the run
// is over or while the page offers no control.
func (w *Web) controlFor() func(string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.run.State == "done" {
		return nil
	}
	return w.control
}

// Stopped tells the page how to continue the run, when it was stopped with
// its checkpoint kept.
func (w *Web) Stopped(resume string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.run.Resume = resume
}

// Done sends the run's end to the pages, and waits until each page that is
// connected got it, or flushWait passed.
func (w *Web) Done(exit int) {
	w.end(&exit, verdict(exit))
}

// Left ends the pages without the run's end, saying why: status --web
// stopped following a run that goes on, or whose process died.
func (w *Web) Left(why string) {
	w.end(nil, why)
}

func (w *Web) end(exit *int, why string) {
	w.mu.Lock()
	if w.run.State == "done" {
		w.mu.Unlock()
		return
	}
	w.run.State = "done"
	w.run.Exit = exit
	w.run.Verdict = why
	w.heard = w.watching > 0
	if exit == nil && w.run.Operator != nil {
		w.run.Operator.Ask = false
	}
	w.run.Pause, w.run.Controls, w.run.ControlNote, w.control = "", false, "", nil
	for _, r := range w.requests {
		close(r.gone)
	}
	w.requests = nil
	w.broadcast(message{Type: "run", Run: &w.run})
	close(w.finished)
	w.mu.Unlock()
	flushed := make(chan struct{})
	go func() {
		w.pages.Wait()
		close(flushed)
	}()
	select {
	case <-flushed:
	case <-time.After(w.flushWait):
	}
}

func verdict(exit int) string {
	switch exit {
	case 0:
		return "every step passed or was skipped"
	case 1:
		return "a step failed"
	case 2:
		return "the run could not start"
	}
	return "the run stopped"
}

var (
	errNotWaiting = errors.New("the run is not waiting for that: it was answered already, or the run moved on")
	errElsewhere  = errors.New("this page follows the run from its folder: answer it where the run was started")
)
