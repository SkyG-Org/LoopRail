package optools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

type pageIn struct {
	Offset int `json:"offset,omitempty" jsonschema:"How many entries to pass over, 0 by default."`
	Limit  int `json:"limit,omitempty" jsonschema:"The most entries to return: 50 by default, at most 200."`
}

type stepPageIn struct {
	Step   string `json:"step" jsonschema:"The step, as run_status names it; a step of a looprail step is <step>/<name>, or <step>[<item>]/<name> in a for_each item."`
	Offset int    `json:"offset,omitempty" jsonschema:"How many entries to pass over, 0 by default."`
	Limit  int    `json:"limit,omitempty" jsonschema:"The most entries to return: 50 by default, at most 200."`
}

type linesIn struct {
	From int `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max  int `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type stepLinesIn struct {
	Step string `json:"step" jsonschema:"The step, as run_status names it; a step of a looprail step is <step>/<name>, or <step>[<item>]/<name> in a for_each item."`
	From int    `json:"from,omitempty" jsonschema:"The first line, counted from 1; 1 by default."`
	Max  int    `json:"max,omitempty" jsonschema:"The most lines to return: 200 by default, at most 500."`
}

type eventsIn struct {
	Step   string `json:"step,omitempty" jsonschema:"Only the events of this step and the steps within it."`
	Kind   string `json:"kind,omitempty" jsonschema:"Only events of this kind: step, question, answer, operator or resolution."`
	Text   string `json:"text,omitempty" jsonschema:"Only events whose text holds this, whatever its case."`
	Since  string `json:"since,omitempty" jsonschema:"An event's id: only the events after it."`
	Before string `json:"before,omitempty" jsonschema:"An event's id: only the events before it."`
	Limit  int    `json:"limit,omitempty" jsonschema:"The most events to return: 50 by default, at most 200."`
}

func (s *Server) runTools() []tool {
	return []tool{
		{"run.status", typed(s.status),
			"The run's state and its steps, a page at a time: each step's status, loops, retries, elapsed time, model, tokens, error and the operator's note on it."},
		{"run.events", typed(s.events),
			"The run's events from its own log (step changes, questions, answers, the operator's records, resolutions), newest last, a page at a time. Pass the id of the first event as before for older ones, or of the last as since for newer ones."},
		{"run.question", typed(s.question),
			"The questions the run asked that nobody answered yet: step, choices, error, the end of the failed output, the log folder, the summary and any operator response. Apart from them, the wait steps waiting on their condition, each with what it waits for and since when: no answer ends a wait."},
		{"run.capacity", typed(s.capacity),
			"The run's slots: per limit key the slots in use, waiting and their cap, and the steps running now with how long they have run and what they wait for."},
		{"run.inputs", typed(s.inputs),
			"The run's inputs as the run recorded them, static and derived, a page at a time; a large value is cut."},
		{"run.outputs", typed(s.outputs),
			"A step's outputs, or a for_each step's entries, a page at a time; a large value is cut."},
		{"run.file", typed(s.file),
			"The looprail file the run loaded, by lines, and whether it changed on disk since the run loaded it."},
		{"run.brief", typed(s.brief),
			"An agent step's brief, by lines."},
	}
}

func (s *Server) state() (rundir.State, error) {
	st, err := rundir.Read(s.runDir)
	if err != nil {
		return st, fmt.Errorf("the run's record: %w", err)
	}
	return st, nil
}

type stepView struct {
	Name       string         `json:"name"`
	Kind       string         `json:"kind"`
	Status     string         `json:"status"`
	Loops      int            `json:"loops"`
	Accepted   *bool          `json:"accepted,omitempty"`
	Outcome    string         `json:"outcome,omitempty"`
	Error      string         `json:"error,omitempty"`
	Retry      int            `json:"retries,omitempty"`
	Returns    int            `json:"returns,omitempty"`
	Failover   string         `json:"failover,omitempty"`
	Started    *time.Time     `json:"started,omitempty"`
	Finished   *time.Time     `json:"finished,omitempty"`
	Elapsed    float64        `json:"elapsed_seconds,omitempty"`
	Model      string         `json:"model,omitempty"`
	Tokens     *engine.Tokens `json:"tokens,omitempty"`
	Waiting    string         `json:"waiting,omitempty"`
	Items      map[string]int `json:"items,omitempty"`
	Note       string         `json:"operator_note,omitempty"`
	LooprailOf bool           `json:"has_steps,omitempty"`
}

func viewStep(st engine.StepState, notes map[string]string, now time.Time) stepView {
	v := stepView{Name: st.Name, Kind: st.Kind, Status: st.Status, Loops: st.Loops, Outcome: st.Outcome,
		Error: text.ClipBytes(st.Error, 2000, text.CutBytes), Retry: st.Retry, Returns: st.Returns, Failover: st.Failover,
		Started: st.Started, Finished: st.Finished, Model: st.Model, Tokens: st.Tokens, Waiting: st.Waiting,
		Note: notes[st.Name], LooprailOf: st.Kind == spec.KindLooprail}
	if st.Kind == spec.KindShellGate || st.Kind == spec.KindAgentGate {
		v.Accepted = &st.Accepted
	}
	if st.Started != nil {
		end := now
		if st.Finished != nil {
			end = *st.Finished
		}
		v.Elapsed = end.Sub(*st.Started).Round(time.Second).Seconds()
	}
	for _, it := range st.Items {
		if v.Items == nil {
			v.Items = map[string]int{}
		}
		v.Items[it.Status]++
	}
	return v
}

type statusOut struct {
	Looprail string                `json:"looprail"`
	State    string                `json:"state"`
	File     string                `json:"file,omitempty"`
	Project  string                `json:"working_folder,omitempty"`
	Started  time.Time             `json:"started"`
	Finished *time.Time            `json:"finished,omitempty"`
	Exit     *int                  `json:"exit,omitempty"`
	Operator *rundir.OperatorState `json:"operator,omitempty"`
	Steps    []stepView            `json:"steps"`
	Total    int                   `json:"total_steps"`
	Next     int                   `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

func runState(st rundir.State) string {
	switch {
	case st.Exit != nil:
		return fmt.Sprintf("finished, exit %d", *st.Exit)
	case st.Pause != "":
		return st.Pause + " (a person paused it)"
	}
	return "not finished (still running, or its process died)"
}

func (s *Server) status(_ context.Context, in pageIn) (any, error) {
	st, err := s.state()
	if err != nil {
		return nil, err
	}
	// Each step carries its own note, so the operator's state goes without
	// the map of them.
	var notes map[string]string
	var op *rundir.OperatorState
	if st.Operator != nil {
		notes = st.Operator.Notes
		op = &rundir.OperatorState{State: st.Operator.State, Error: text.ClipBytes(st.Operator.Error, 2000, text.CutBytes), Title: st.Operator.Title, Note: st.Operator.Note}
	}
	now := time.Now()
	steps, next, more, err := pageItems(st.Steps, in.Offset, in.Limit, Name("run.status"), "steps", func(_ int, step engine.StepState) stepView {
		return viewStep(step, notes, now)
	})
	if err != nil {
		return nil, err
	}
	return statusOut{Looprail: st.Looprail, State: runState(st), File: st.File, Project: st.Project, Started: st.Started,
		Finished: st.Finished, Exit: st.Exit, Operator: op, Steps: steps, Total: len(st.Steps), Next: next, More: more}, nil
}

type eventView struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Session int    `json:"session"`
	Source  string `json:"source"`
	Kind    string `json:"kind"`
	Step    string `json:"step,omitempty"`
	Loop    int    `json:"loop"`
	Item    *int   `json:"item,omitempty"`
	Text    string `json:"text,omitempty"`
	Data    any    `json:"data,omitempty"`
}

func viewEvent(r logs.Record) eventView {
	v := eventView{ID: logs.ID(r), At: r.At.UTC().Format(time.RFC3339Nano), Session: r.Session, Source: r.Source,
		Kind: r.Kind, Step: r.Step, Loop: r.Loop, Item: r.Item, Text: text.ClipBytes(r.Text, maxLineBytes, text.CutBytes)}
	if len(r.Data) > 0 && string(r.Data) != "null" {
		if len(r.Data) <= maxLineBytes {
			v.Data = r.Data
		} else {
			v.Data = text.ClipBytes(string(r.Data), maxLineBytes, text.CutBytes)
		}
	}
	return v
}

type eventsOut struct {
	Events []eventView `json:"events"`
	Older  string      `json:"older,omitempty"`
	Newer  string      `json:"newer,omitempty"`
}

func (s *Server) events(_ context.Context, in eventsIn) (any, error) {
	limit := in.Limit
	if limit < 0 || limit > maxItems {
		return nil, fmt.Errorf("limit is at most %d", maxItems)
	}
	if limit == 0 {
		limit = defaultItems
	}
	q := logs.Query{Filter: logs.Filter{Step: in.Step, Text: in.Text}, Before: in.Before, After: in.Since, Limit: limit}
	if in.Kind != "" {
		q.Filter.Kind = logs.OneOf{Values: []string{in.Kind}}
	}
	page, err := logs.Search(s.runDir, q, logs.OnlyProducer(logs.RunProducer))
	if err != nil {
		return nil, err
	}
	// The page's records are newest first. A page after since keeps the
	// oldest of them that fit, any other the newest, so the next page goes
	// on from the last one kept.
	recs := page.Records
	if in.Since != "" {
		recs = slices.Clone(recs)
		slices.Reverse(recs)
	}
	var kept []logs.Record
	var size pageSize
	for _, r := range recs {
		if !size.fits(viewEvent(r)) {
			break
		}
		kept = append(kept, r)
	}
	before, after := page.Before, page.After
	if len(kept) < len(recs) {
		if in.Since != "" {
			after = logs.ID(kept[len(kept)-1])
		} else {
			before = logs.ID(kept[len(kept)-1])
		}
	}
	if in.Since == "" {
		slices.Reverse(kept)
	}
	out := eventsOut{Events: []eventView{}}
	for _, r := range kept {
		out.Events = append(out.Events, viewEvent(r))
	}
	if before != "" {
		out.Older = "call run_events with before = " + before + " for older events"
	}
	if after != "" {
		out.Newer = "call run_events with since = " + after + " for newer events"
	}
	return out, nil
}

type failureView struct {
	Error        string                   `json:"error"`
	Output       string                   `json:"output_tail,omitempty"`
	Log          string                   `json:"log_folder,omitempty"`
	Summary      string                   `json:"summary,omitempty"`
	Reply        string                   `json:"reply,omitempty"`
	SessionError string                   `json:"session_error,omitempty"`
	Operator     *engine.OperatorResponse `json:"operator,omitempty"`
}

type questionView struct {
	ID      string       `json:"id"`
	Step    string       `json:"step"`
	Item    *int         `json:"item,omitempty"`
	Ask     string       `json:"ask"`
	Choices []string     `json:"choices,omitempty"`
	Failure *failureView `json:"failure,omitempty"`
}

// waitStepView is a wait step waiting on its condition, which asks nobody.
type waitStepView struct {
	Step       string     `json:"step"`
	Item       *int       `json:"item,omitempty"`
	WaitingFor string     `json:"waiting_for"`
	Until      string     `json:"until"`
	Since      *time.Time `json:"since,omitempty"`
}

type questionOut struct {
	Open    []questionView `json:"open"`
	Waiting []waitStepView `json:"waiting,omitempty"`
	Note    string         `json:"note,omitempty"`
}

func (s *Server) question(context.Context, struct{}) (any, error) {
	a, err := rundir.ReadActivity(s.runDir)
	if err != nil {
		return nil, err
	}
	out := questionOut{Open: []questionView{}}
	for _, q := range a.Open {
		if q.Waits() {
			out.Waiting = append(out.Waiting, waitStepView{Step: q.Step, Item: q.Item, WaitingFor: q.Description, Until: q.Until, Since: q.Since})
		}
	}
	open := slices.DeleteFunc(slices.Clone(a.Open), rundir.Question.Waits)
	var size pageSize
	for _, q := range open {
		v := questionView{ID: q.ID, Step: q.Step, Item: q.Item, Ask: text.ClipBytes(q.Ask, questionTextBytes, text.CutBytes), Choices: q.Choices}
		if f := q.Failure; f != nil {
			v.Failure = &failureView{Error: text.ClipBytes(f.Error, questionTextBytes, text.CutBytes), Output: text.ClipBytes(f.Output, maxTextBytes, text.CutBytes), Log: f.Log,
				Summary: text.ClipBytes(f.Summary, questionTextBytes, text.CutBytes), Reply: text.ClipBytes(f.Reply, questionTextBytes, text.CutBytes),
				SessionError: text.ClipBytes(f.SessionError, questionTextBytes, text.CutBytes), Operator: f.Operator}
		}
		if !size.fits(v) {
			out.Note = fmt.Sprintf("%d more open questions: %s with kind = question lists them", len(open)-len(out.Open), Name("run.events"))
			break
		}
		out.Open = append(out.Open, v)
	}
	if len(out.Open) == 0 {
		out.Note = "no question is open"
	}
	return out, nil
}

// questionTextBytes is the most of each text of an open question that
// run.question holds, but the end of its output.
const questionTextBytes = 4000

type runningView struct {
	Step    string  `json:"step"`
	Elapsed float64 `json:"elapsed_seconds,omitempty"`
	Waiting string  `json:"waiting,omitempty"`
}

type capacityOut struct {
	Limits  map[string]engine.Usage `json:"limits"`
	Running []runningView           `json:"running"`
	Pending []string                `json:"pending,omitempty"`
}

func (s *Server) capacity(context.Context, struct{}) (any, error) {
	st, err := s.state()
	if err != nil {
		return nil, err
	}
	out := capacityOut{Limits: st.Limits, Running: []runningView{}}
	if out.Limits == nil {
		out.Limits = map[string]engine.Usage{}
	}
	now := time.Now()
	for _, step := range st.Steps {
		switch step.Status {
		case engine.Running:
			v := viewStep(step, nil, now)
			out.Running = append(out.Running, runningView{Step: step.Name, Elapsed: v.Elapsed, Waiting: step.Waiting})
		case engine.Pending:
			if len(out.Pending) < maxItems {
				out.Pending = append(out.Pending, step.Name)
			}
		}
	}
	return out, nil
}

type valueView struct {
	Name  string `json:"name,omitempty"`
	Item  *int   `json:"item,omitempty"`
	Value any    `json:"value"`
}

type valuesOut struct {
	Values []valueView `json:"values"`
	Total  int         `json:"total"`
	Next   int         `json:"next_offset,omitempty"`
	// More says how to get the next page, empty on the last.
	More string `json:"more,omitempty"`
}

func pageMap(m map[string]any, offset, limit int, call string) (valuesOut, error) {
	keys := slices.Sorted(maps.Keys(m))
	values, next, more, err := pageItems(keys, offset, limit, call, "values", func(_ int, k string) valueView {
		return valueView{Name: k, Value: capValue(m[k])}
	})
	if err != nil {
		return valuesOut{}, err
	}
	return valuesOut{Values: values, Total: len(keys), Next: next, More: more}, nil
}

func (s *Server) inputs(_ context.Context, in pageIn) (any, error) {
	st, err := s.state()
	if err != nil {
		return nil, err
	}
	return pageMap(st.Inputs, in.Offset, in.Limit, Name("run.inputs"))
}

func (s *Server) outputs(_ context.Context, in stepPageIn) (any, error) {
	step, _, err := s.findStep(in.Step)
	if err != nil {
		return nil, err
	}
	call := Name("run.outputs")
	if len(step.Entries) == 0 {
		return pageMap(step.Outputs, in.Offset, in.Limit, call)
	}
	values, next, more, err := pageItems(step.Entries, in.Offset, in.Limit, call, "entries", func(i int, e any) valueView {
		return valueView{Item: &i, Value: capValue(e)}
	})
	if err != nil {
		return nil, err
	}
	return valuesOut{Values: values, Total: len(step.Entries), Next: next, More: more}, nil
}

// findStep is the state of the step name, and the run folder whose record
// holds it, as resolveStep finds them in the server's run folder.
func (s *Server) findStep(name string) (engine.StepState, string, error) {
	return resolveStep(s.runDir, name)
}

// resolveStep is the state of the step name in the run folder runDir, and
// the run folder whose record holds it. A step of a looprail step is named
// <step>/<name>, or <step>[<item>]/<name> within a for_each item, as the
// logs name it.
func resolveStep(runDir, name string) (engine.StepState, string, error) {
	if name == "" {
		return engine.StepState{}, "", errors.New("name a step")
	}
	dir := runDir
	parts := strings.Split(name, "/")
	for i, part := range parts {
		st, err := rundir.Read(dir)
		if err != nil {
			return engine.StepState{}, "", fmt.Errorf("the record of %s: %w", strings.Join(parts[:i], "/"), err)
		}
		base, item, err := stepPart(part, i == len(parts)-1)
		if err != nil {
			return engine.StepState{}, "", fmt.Errorf("step %q: %w", name, err)
		}
		idx := slices.IndexFunc(st.Steps, func(s engine.StepState) bool { return s.Name == base })
		if idx < 0 {
			return engine.StepState{}, "", fmt.Errorf("the run has no step %q; its steps are %s", strings.Join(append(parts[:i:i], base), "/"), stepNames(st.Steps))
		}
		step := st.Steps[idx]
		if i == len(parts)-1 {
			return step, dir, nil
		}
		if step.Kind != spec.KindLooprail {
			return engine.StepState{}, "", fmt.Errorf("step %q is no looprail step, so it has no steps", base)
		}
		dir = filepath.Join(dir, "steps", url.PathEscape(base), strconv.Itoa(step.Loops))
		if item != nil {
			dir = filepath.Join(dir, "items", strconv.Itoa(*item))
		}
		dir = filepath.Join(dir, "run")
	}
	panic("unreachable")
}

// stepPart splits one part of a step's name into the step and its for_each
// item. The last part names no item.
func stepPart(part string, last bool) (string, *int, error) {
	base, rest, ok := strings.Cut(part, "[")
	if !ok {
		return part, nil, nil
	}
	digits, ok := strings.CutSuffix(rest, "]")
	n, err := strconv.Atoi(digits)
	if last || !ok || err != nil || n < 0 {
		return "", nil, fmt.Errorf("%q is not <step> or <step>[<item>]", part)
	}
	return base, &n, nil
}

func stepNames(steps []engine.StepState) string {
	names := make([]string, 0, len(steps))
	for _, s := range steps {
		names = append(names, s.Name)
	}
	if len(names) > 50 {
		names = append(names[:50], "…")
	}
	return strings.Join(names, ", ")
}

type fileOut struct {
	Path    string `json:"path"`
	Changed bool   `json:"changed_since_loaded,omitempty"`
	Lines
}

func (s *Server) file(_ context.Context, in linesIn) (any, error) {
	st, err := s.state()
	if err != nil {
		return nil, err
	}
	if st.File == "" {
		return nil, errors.New("the run recorded no looprail file")
	}
	path := st.File
	if !filepath.IsAbs(path) {
		path = filepath.Join(st.Project, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	page, err := pageLines(splitLines(string(b)), in.From, in.Max, Name("run.file"))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return fileOut{Path: path, Changed: st.Hash != "" && hex.EncodeToString(sum[:]) != st.Hash, Lines: page}, nil
}

type briefOut struct {
	Step string `json:"step"`
	Path string `json:"path"`
	Lines
}

func (s *Server) brief(_ context.Context, in stepLinesIn) (any, error) {
	step, _, err := s.findStep(in.Step)
	if err != nil {
		return nil, err
	}
	if step.Brief == "" {
		return nil, fmt.Errorf("step %q has no brief: only an agent step or gate has one, once it started", in.Step)
	}
	b, err := os.ReadFile(step.Brief)
	if err != nil {
		return nil, err
	}
	page, err := pageLines(splitLines(string(b)), in.From, in.Max, Name("run.brief"))
	if err != nil {
		return nil, err
	}
	return briefOut{Step: in.Step, Path: step.Brief, Lines: page}, nil
}
