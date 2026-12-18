package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

const (
	// RunsURI is the resource of every run the server reports, each in
	// short.
	RunsURI = "looprail://runs"
	// RunURI starts the resources of one run: RunURI<id> is the run, and
	// RunURI<id>/<part> each part of it.
	RunURI = "looprail://run/"
)

const (
	jsonMIME = "application/json"
	textMIME = "text/plain"
)

// The bounds of the parts that may be larger than a tool answer: each gives
// its newest part by default, and says which call gives the rest:
// get_looprail_events, get_looprail_trail, get_looprail_logs or
// get_looprail_output. maxRecords is the most records a call of the trail
// or the logs gives.
const (
	trailRecords = 50
	logRecords   = 50
	maxRecords   = 500
	outputBytes  = 64 << 10
)

// defaultResourcePage is how many resources a page of resources/list holds
// when Options leaves it out.
const defaultResourcePage = mcp.DefaultPageSize

// defaultMaxSubscriptions is how many resources a session may subscribe to
// when Options leaves it out. subscribe takes a run's resource before the
// run exists, so the limit keeps a session from piling up made-up URIs.
const defaultMaxSubscriptions = 1000

// The parts of a run that have a resource, as the URI below RunURI<id>
// names them.
const (
	partDesign   = "design"
	partSteps    = "steps"
	partRequests = "requests"
	partState    = "state"
	partOperator = "operator"
	partTurns    = "operator/turns"
	partTrail    = "trail"
	partLogs     = "logs"
	partOutput   = "output"
	partEvents   = "events"
	partLimits   = "limits"
	partInputs   = "inputs"
)

// RunResource is one resource template of a run: its URI template, its
// name, what it holds and its MIME type.
type RunResource struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description"`
	MIMEType    string `json:"mimeType"`
}

// RunResources are the resource templates of a run, the run itself first.
func RunResources() []RunResource {
	r := func(path, name, desc, mime string) RunResource {
		return RunResource{URITemplate: RunURI + "{id}" + path, Name: name, Description: desc, MIMEType: mime}
	}
	return []RunResource{
		r("", "looprail-run", "The run: its state, session, title, counts, steps in short, open requests, waits, limits, operator in short, resume and outputs. The same JSON as get_looprail_status with its run_id.", jsonMIME),
		r("/"+partDesign, "looprail-run-design", "The run's design, as its design event gave it: the looprail's steps with their kinds, needs and loops, and its agents. Before the event it is not found, as get_looprail_design errors then.", jsonMIME),
		r("/"+partSteps, "looprail-run-steps", fmt.Sprintf("The first page of the run's steps, in the order its events named them, then the steps of each looprail step's earlier loops by their loop paths: at most %d steps and %d KiB. next_page names the page of get_looprail_steps that gives the rest.", pageRecords, maxPage>>10), jsonMIME),
		r("/"+partSteps+"/{+path}", "looprail-run-step", fmt.Sprintf("One step, by its name as single[0]/review or its loop path as w@1[0]/probe, with its files and the first page of its parts, its outputs, items and attempts: at most %d and %d KiB, a part too large for a page alone cut into pieces. Or one item of a for_each step, as rollout[1], with the first page of its outputs and attempts. next_page names the page of get_looprail_steps with step that gives the rest.", pageRecords, maxPage>>10), jsonMIME),
		r("/"+partRequests, "looprail-run-requests", "Every request the run waits for a person to answer, each with the provide_looprail_input call that answers it.", jsonMIME),
		r("/"+partRequests+"/{request}", "looprail-run-request", "One open request, by its id, with the call that answers it.", jsonMIME),
		r("/"+partState, "looprail-run-state", "The run's [state]: its values, how many changes it had, and each entry's changes, writers and latest change.", jsonMIME),
		r("/"+partState+"/{+key}", "looprail-run-step-state", "The [state] of a looprail step's run, by its loop path, as w@3[0].", jsonMIME),
		r("/"+partOperator, "looprail-run-operator", "The run's operator: its state, note and latest status update, and its turns queued, running and ended.", jsonMIME),
		r("/"+partTurns+"/{turn}", "looprail-run-operator-turn", "One turn of the operator, by the number of its folder operator/turns/<n> or by its id: the turn and its transcript.", jsonMIME),
		r("/"+partTrail, "looprail-run-trail", fmt.Sprintf("The newest %d records of the run's trail, oldest first. When the trail holds older ones, more names the get_looprail_trail call that pages through them. Its resources/updated comes when a step changes: tail it in between with get_looprail_trail after the last record it gave.", trailRecords), jsonMIME),
		r("/"+partLogs+"/{+step}", "looprail-run-step-logs", fmt.Sprintf("The newest %d records of a step's latest log folder, or a for_each item's, as rollout[1], oldest first. When it holds older ones, more names the call that gives them. Its resources/updated comes when its step changes: tail it in between with get_looprail_logs after the last record it gave.", logRecords), jsonMIME),
		r("/"+partOutput+"/{+step}", "looprail-run-step-output", fmt.Sprintf("The output log of a shell or script step's latest run, or a for_each item's, as rollout[1]: its last %d KiB. When it is longer, a first line says so, and get_looprail_output with from gives any part of it. Its resources/updated comes when its step changes: tail it in between with get_looprail_output from the next of its last answer.", outputBytes>>10), textMIME),
		r("/"+partEvents, "looprail-run-events", fmt.Sprintf("The run as a brief status gives it, with its last events, oldest first: at most %d events and %d KiB. The same JSON as get_looprail_events with only its run_id.", pageRecords, maxPage>>10), jsonMIME),
		r("/"+partLimits, "looprail-run-limits", "The limit slots the run holds and waits for, by limit key, while it is live.", jsonMIME),
		r("/"+partInputs, "looprail-run-inputs", "The index of the inputs of the run and of each looprail step's run: each prefix, as checks[1]/, with its inputs' names and the size of each value.", jsonMIME),
		r("/"+partInputs+"/{+prefix}", "looprail-run-prefix-inputs", "The input values of a looprail step's run, by its prefix, as checks[1]/, each whole.", jsonMIME),
	}
}

// runsResource is the resource of every run the server reports, each in
// short: what get_looprail_status lists, with no limit.
func runsResource() *mcp.Resource {
	return &mcp.Resource{URI: RunsURI, Name: "looprail-runs", Description: "Every run the server reports, each in short: its state, counts, the steps that run or failed and what it waits for. What get_looprail_status lists with no run_id, with no limit.", MIMEType: jsonMIME}
}

// notFound is the SDK's resource-not-found error of uri, with the code the
// SDK gives it, whose message says what is missing.
func notFound(uri, what string) error {
	err := mcp.ResourceNotFoundError(uri)
	if e, ok := err.(*jsonrpc.Error); ok {
		e.Message += ": " + what
	}
	return err
}

// runRef is a URI of a run's resource, taken apart: the run's id, the part
// and its argument, such as steps and single[0]/review.
type runRef struct {
	id, part, arg string
}

// parseRunURI takes uri, a URI below RunURI, apart. It says what is wrong
// with one that names no resource of a run.
func parseRunURI(uri string) (runRef, error) {
	rest, ok := strings.CutPrefix(uri, RunURI)
	if !ok {
		return runRef{}, fmt.Errorf("%s is no resource of a run, %s<id>", uri, RunURI)
	}
	rawID, tail, _ := strings.Cut(rest, "/")
	part, rawArg, _ := strings.Cut(tail, "/")
	if part == partOperator && (rawArg == "turns" || strings.HasPrefix(rawArg, "turns/")) {
		part, rawArg = partTurns, strings.TrimPrefix(strings.TrimPrefix(rawArg, "turns"), "/")
	}
	id, err1 := url.PathUnescape(rawID)
	arg, err2 := url.PathUnescape(rawArg)
	if err := errors.Join(err1, err2); err != nil {
		return runRef{}, fmt.Errorf("%s is no resource of a run: %v", uri, err)
	}
	if id == "" {
		return runRef{}, fmt.Errorf("%s names no run", uri)
	}
	ref := runRef{id: id, part: part, arg: arg}
	switch part {
	case "", partDesign, partTrail, partEvents, partLimits:
		if arg != "" || strings.HasSuffix(tail, "/") {
			return runRef{}, fmt.Errorf("a run has no resource %s", uri)
		}
	case partSteps, partRequests, partState, partOperator, partInputs:
	case partTurns:
		if arg == "" {
			return runRef{}, fmt.Errorf("%s names no turn: %s<id>/%s/<n>", uri, RunURI, partTurns)
		}
	case partLogs, partOutput:
		if arg == "" {
			return runRef{}, fmt.Errorf("%s names no step: %s<id>/%s/<step>", uri, RunURI, part)
		}
	default:
		return runRef{}, fmt.Errorf("a run has no part %q", part)
	}
	return ref, nil
}

// readRun reads a resource of a run.
func (h *handlers) readRun(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	uri := req.Params.URI
	ref, err := parseRunURI(uri)
	if err != nil {
		return nil, notFound(uri, err.Error())
	}
	if ref.part == partEvents {
		// The same answer as get_looprail_events with only its run_id.
		rv, page, err := h.t.events(ref.id, nil, pageRecords)
		if err != nil {
			return nil, runErr(uri, ref.id, err)
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: jsonMIME, Text: asJSON(eventsOutput(rv, page))}}}, nil
	}
	rv, err := h.t.one(ref.id)
	if err != nil {
		return nil, runErr(uri, ref.id, err)
	}
	body, mime, err := runPart(rv, ref, time.Now())
	if err != nil {
		var missing *missingError
		if errors.As(err, &missing) {
			return nil, notFound(uri, missing.what)
		}
		return nil, err
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: mime, Text: body}}}, nil
}

// runErr is the error of finding the run id that uri names: not found when
// the server knows no such run, else an internal error that says what went
// wrong.
func runErr(uri, id string, err error) error {
	if errors.Is(err, ErrNoRun) {
		return notFound(uri, fmt.Sprintf("the server knows no run %q", id))
	}
	return &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: fmt.Sprintf("reading run %q: %v", id, err)}
}

// readRuns reads RunsURI.
func (h *handlers) readRuns(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	all, err := h.t.get("")
	if err != nil {
		return nil, err
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: jsonMIME, Text: asJSON(listStatus(all, DetailBrief, 0))}}}, nil
}

// missingError is what a run does not have that a URI names.
type missingError struct{ what string }

func (e *missingError) Error() string { return e.what }

func missing(format string, args ...any) error {
	return &missingError{what: fmt.Sprintf(format, args...)}
}

// runResource is the run rv at now as RunURI<id> gives it: the same JSON
// as get_looprail_status with its run_id. tasks/get carries it in its
// _meta, so the task and the resource are one projection of the run.
func runResource(rv runView, now time.Time) *StatusOutput {
	return runStatusAt(rv, view{}, now)
}

// runPart is the payload of the part ref names of the run rv, at now, and
// its MIME type.
func runPart(rv runView, ref runRef, now time.Time) (string, string, error) {
	var v any
	var err error
	switch ref.part {
	case "":
		v = runResource(rv, now)
	case partDesign:
		if rv.m.Design == nil {
			return "", "", missing("run %s has no design yet: its design event has not come", rv.facts.ID)
		}
		v = rv.m.Design
	case partSteps:
		if ref.arg == "" {
			v, err = stepsOutput(rv, stepsQuery{}, now)
		} else {
			v, err = stepPartOutput(rv, ref.arg, partQuery{}, now)
		}
	case partRequests:
		if ref.arg == "" {
			v = requestsOutput(rv)
		} else {
			v, err = requestPartOutput(rv, ref.arg)
		}
	case partState:
		v, err = statePartOutput(rv, ref.arg)
	case partOperator:
		if ref.arg != "" {
			return "", "", missing("run %s has no operator part %q", rv.facts.ID, ref.arg)
		}
		v, err = operatorPartOutput(rv, now)
	case partTurns:
		v, err = turnPartOutput(rv, ref.arg)
	case partTrail:
		v, err = trailOutput(rv, trailQuery{})
	case partLogs:
		v, err = logsOutput(rv, ref.arg, 0)
	case partOutput:
		s, err := outputText(rv, ref.arg)
		return s, textMIME, err
	case partLimits:
		v = limitsOutput(rv)
	case partInputs:
		if ref.arg == "" {
			v = inputsOutput(rv)
		} else {
			v, err = prefixInputsOutput(rv, ref.arg)
		}
	}
	if err != nil {
		return "", "", err
	}
	return asJSON(v), jsonMIME, nil
}

// StepsOutput is a page of the steps of a run.
type StepsOutput struct {
	RunID   string          `json:"run_id"`
	Steps   []StepRowOutput `json:"steps" std:"step" jsonschema:"the page's steps, in the order the run named them"`
	Earlier []StepRowOutput `json:"earlier,omitempty" std:"step.loop_path" jsonschema:"the steps of each looprail step's loops before its latest, each named by its loop path"`
	// Cursor is the run's version, which since takes, in an answer of
	// get_looprail_steps; Since is the cursor whose changed steps it gives,
	// and Expired one the run no longer knows, so it gives every step.
	Cursor  *uint64 `json:"cursor,omitempty"`
	Since   *uint64 `json:"since,omitempty"`
	Expired *uint64 `json:"expired,omitempty"`
	// NextPage is the page argument that gives the steps after these,
	// empty on the last page.
	NextPage string `json:"next_page,omitempty" jsonschema:"set when more steps follow: the page of the call, with the same other arguments, that gives them"`
}

// StepRowOutput is one step of StepsOutput, with the runs it made before
// the one it is on.
type StepRowOutput struct {
	StepOutput
	Attempts []AttemptOutput `json:"attempts,omitempty" std:"step.status,step.started_at"`
	Dropped  int             `json:"dropped_attempts,omitempty" std:"step.status,step.started_at"`
	// ItemsLeftOut counts the items of a for_each step whose row with
	// them is over a page: get_looprail_steps with the step pages them.
	ItemsLeftOut int `json:"items_left_out,omitempty" std:"step.item" jsonschema:"how many items a for_each step too large for a page comes without: get_looprail_steps with step pages them"`
	// LeftOut names the parts of a step still too large for a page without
	// its items, which it comes without: its outputs, then its attempts,
	// then its largest other fields, by their JSON names.
	LeftOut []string `json:"left_out,omitempty" jsonschema:"what a step too large for a page comes without: its outputs, then its attempts, then its largest other fields, as retries, by name; get_looprail_steps with step pages them"`
}

// StepPartOutput is one step of a run with its files and the runs it made
// before, or one item of a for_each step with its tries before: a page of
// its parts, its outputs, items and attempts, as pageStep cuts them.
type StepPartOutput struct {
	RunID string `json:"run_id"`
	// Step is the step, or for an item the for_each step without its
	// items.
	Step StepOutput  `json:"step" std:"step"`
	Item *ItemOutput `json:"item,omitempty" std:"step.item"`
	// Attempts are the runs the step, or the item, made before the one it
	// is on, the first and the latest; Dropped counts the others.
	Attempts []AttemptOutput `json:"attempts,omitempty" std:"step.status,step.started_at"`
	Dropped  int             `json:"dropped_attempts,omitempty" std:"step.status,step.started_at"`
	// Piece is a piece of the one part a page gives when that part is too
	// large for a page alone.
	Piece *PieceOutput `json:"piece,omitempty"`
	// LeftOut names the fields of the step, or of the item, too large to
	// come with it on a page, that the next pages give as parts.
	LeftOut []string `json:"left_out,omitempty" jsonschema:"the fields of the step or the item, as step.retries or item.label, too large to come with it, that the next pages give as parts, in pieces when too large for a page alone"`
	// NextPage is the page argument that gives the step's parts after
	// these, empty on the last page.
	NextPage string `json:"next_page,omitempty" jsonschema:"set when more of the step's outputs, items or attempts follow: the page of the call, with the same step, that gives them"`
}

// PieceOutput is a piece of one part of a step too large for a page alone:
// its JSON text from the byte From. Joined in order with the pieces the
// next pages give, the texts are the part's JSON.
type PieceOutput struct {
	Of   string `json:"of" jsonschema:"the part it is a piece of: a field of the step or the item as step.retries or item.label, an output as outputs.plan, an item as items[3], or an attempt as attempts[0]"`
	From int    `json:"from" jsonschema:"the byte of the part's JSON text where the piece starts"`
	Size int    `json:"size" jsonschema:"the length of the part's JSON text in bytes"`
	Text string `json:"text" jsonschema:"the part's JSON text from from on: join the texts of the pieces that next_page gives, in order, and read them as JSON"`
}

// AttemptOutput is one run a step, or an item, made before the one it is
// on.
type AttemptOutput struct {
	Kind       string         `json:"kind" std:"step.status,step.loops,step.retry"`
	Loop       int            `json:"loop,omitempty" std:"step.loops"`
	Session    int            `json:"session,omitempty" std:"run.state"`
	Retry      int            `json:"retry,omitempty" std:"step.retry"`
	Feedback   string         `json:"feedback,omitempty" std:"step.feedback"`
	Status     string         `json:"status" std:"step.status"`
	Started    *time.Time     `json:"started,omitempty" std:"step.started_at"`
	Finished   *time.Time     `json:"finished,omitempty" std:"step.finished_at"`
	Output     string         `json:"output,omitempty" std:"step.output"`
	Error      string         `json:"error,omitempty" std:"step.error"`
	Outcome    string         `json:"outcome,omitempty" std:"step.outcome"`
	Outputs    map[string]any `json:"outputs,omitempty" std:"step.outputs,step.outputs.<name>"`
	Decision   string         `json:"decision,omitempty" std:"step.status,step.loops,step.retry"`
	Log        string         `json:"log,omitempty" std:"step.log"`
	OutputLog  string         `json:"output_log,omitempty" std:"step.output_log"`
	StartState string         `json:"start_state,omitempty" std:"step.start_state"`
	Items      []ItemOutput   `json:"items,omitempty" std:"step.item"`
}

func attemptOutputs(as []model.Attempt) []AttemptOutput {
	var out []AttemptOutput
	for _, a := range as {
		e, _, _ := strings.Cut(a.Error, "\n")
		ao := AttemptOutput{Kind: a.Kind, Loop: a.Loop, Session: a.Session, Retry: a.Retry, Feedback: a.Feedback, Status: a.Status, Started: a.Started, Finished: a.Finished,
			Output: a.Output, Error: e, Outcome: a.Outcome, Outputs: a.Outputs, Decision: a.Decision, Log: a.Log, OutputLog: a.OutputLog, StartState: a.StartState}
		for _, it := range a.Items {
			ao.Items = append(ao.Items, itemOutput(it))
		}
		out = append(out, ao)
	}
	return out
}

// stepAt is the step path names, and the item when it names one of a
// for_each step: a step by its name as the events give it, as
// single[0]/review, one of an earlier loop by its loop path, as
// w@1[0]/probe, or an item as <step>[<index>]. Both are nil when the run
// has neither.
func stepAt(m *model.Run, path string) (*model.Step, *model.Item) {
	if s := m.Step(path); s != nil {
		return s, nil
	}
	i := strings.LastIndex(path, "[")
	if i <= 0 || !strings.HasSuffix(path, "]") {
		return nil, nil
	}
	n, err := strconv.Atoi(path[i+1 : len(path)-1])
	s := m.Step(path[:i])
	if err != nil || s == nil {
		return nil, nil
	}
	if it := s.Item(n); it != nil {
		return s, it
	}
	return nil, nil
}

// stepPartOutput is the step, or the item, path names of the run rv, with
// the page q names of its parts.
func stepPartOutput(rv runView, path string, q partQuery, now time.Time) (StepPartOutput, error) {
	out, err := wholeStep(rv, path, now)
	if err != nil {
		return StepPartOutput{}, err
	}
	return out, pageStep(&out, q)
}

// wholeStep is the step, or the item, path names of the run rv, with
// every part.
func wholeStep(rv runView, path string, now time.Time) (StepPartOutput, error) {
	s, it := stepAt(rv.m, path)
	if s == nil {
		return StepPartOutput{}, missing("run %s has no step %q", rv.facts.ID, path)
	}
	out := StepPartOutput{RunID: rv.facts.ID, Step: runStepOutput(rv.m, s, now, true)}
	if it == nil {
		out.Attempts, out.Dropped = attemptOutputs(s.Attempts), s.Dropped
		return out, nil
	}
	out.Step.Items = nil
	io := itemOutput(it)
	out.Item = &io
	out.Attempts, out.Dropped = attemptOutputs(it.Attempts), it.Dropped
	return out, nil
}

// RequestsOutput is every open request of a run.
type RequestsOutput struct {
	RunID    string          `json:"run_id"`
	Requests []RequestOutput `json:"requests" std:"question,inputs,confirm,migrate,checkpoint,proceed,authorize"`
}

func requestsOutput(rv runView) RequestsOutput {
	out := RequestsOutput{RunID: rv.facts.ID, Requests: []RequestOutput{}}
	for _, r := range rv.m.Requests {
		out.Requests = append(out.Requests, requestOutput(rv, r))
	}
	return out
}

// RequestPartOutput is one open request of a run.
type RequestPartOutput struct {
	RunID   string        `json:"run_id"`
	Request RequestOutput `json:"request" std:"question,inputs,confirm,migrate,checkpoint,proceed,authorize"`
}

func requestPartOutput(rv runView, id string) (RequestPartOutput, error) {
	for _, r := range rv.m.Requests {
		if r.ID == id {
			return RequestPartOutput{RunID: rv.facts.ID, Request: requestOutput(rv, r)}, nil
		}
	}
	return RequestPartOutput{}, missing("run %s has no open request %q", rv.facts.ID, id)
}

// StatePartOutput is one run's [state], with what changed each entry.
type StatePartOutput struct {
	RunID string `json:"run_id"`
	StateOutput
	Entries map[string]StateEntryOutput `json:"entries,omitempty" std:"state.values,state.change"`
	// Units are the runs of a step, or of an item, that changed the state,
	// in the order of their first change, with how many changes each made
	// to each entry: its history. DroppedUnits counts those no longer kept.
	Units        []StateUnitOutput `json:"units,omitempty" std:"state.change"`
	DroppedUnits int               `json:"dropped_units,omitempty" std:"state.change"`
}

// StateEntryOutput is one entry of a state a step changed: its value now,
// its count of changes, the steps that made them, and its latest change.
type StateEntryOutput struct {
	Value   any                `json:"value,omitempty" std:"state.values"`
	Changes int                `json:"changes" std:"state.change"`
	Writers []string           `json:"writers,omitempty" std:"state.change.step"`
	Last    events.StateChange `json:"last" std:"state.change"`
}

// StateUnitOutput is one run of a step, or of an item, that changed a
// state.
type StateUnitOutput struct {
	Step    string         `json:"step" std:"state.change.step"`
	Loop    int            `json:"loop,omitempty" std:"state.change.loop"`
	Item    *int           `json:"item,omitempty" std:"state.change.item"`
	Changes map[string]int `json:"changes" std:"state.change.name"`
}

// statePartOutput is the state of the run rv, or of its looprail step's
// run at key.
func statePartOutput(rv runView, key string) (StatePartOutput, error) {
	st := rv.m.RunState(key)
	if st == nil {
		if key == "" {
			return StatePartOutput{}, missing("run %s has no [state]", rv.facts.ID)
		}
		return StatePartOutput{}, missing("run %s has no state of a looprail step's run at %q", rv.facts.ID, key)
	}
	out := StatePartOutput{RunID: rv.facts.ID, StateOutput: StateOutput{Key: st.Key, Prefix: st.Prefix, Session: st.Session, Values: st.Values, Changes: st.Changes}}
	for name, e := range st.Entries {
		if out.Entries == nil {
			out.Entries = map[string]StateEntryOutput{}
		}
		out.Entries[name] = StateEntryOutput{Value: st.Values[name], Changes: e.Changes, Writers: e.Writers, Last: e.Last}
	}
	for _, u := range st.Units {
		out.Units = append(out.Units, StateUnitOutput{Step: u.Step, Loop: u.Loop, Item: u.Item, Changes: u.Changes})
	}
	out.DroppedUnits = st.DroppedUnits
	return out, nil
}

// OperatorPartOutput is a run's operator with its turns.
type OperatorPartOutput struct {
	RunID string `json:"run_id"`
	OperatorOutput
	// Running are the turns it takes now and Queue those that wait for it,
	// oldest first; Turns those that ended or left the queue, oldest first.
	Running []events.Turn `json:"running" std:"operator_work.running,operator_turn.turn"`
	Queue   []events.Turn `json:"queue" std:"operator_work.queue,operator_turn.turn"`
	Turns   []events.Turn `json:"turns" std:"operator_turn.turn"`
	// Statuses are its status updates before its latest, oldest first, as
	// their operator events gave them.
	Statuses []events.Operator `json:"statuses,omitempty" std:"operator"`
}

func operatorPartOutput(rv runView, now time.Time) (OperatorPartOutput, error) {
	op := rv.m.Operator
	if op == nil {
		return OperatorPartOutput{}, missing("run %s has no operator", rv.facts.ID)
	}
	return OperatorPartOutput{RunID: rv.facts.ID, OperatorOutput: OperatorOutput{State: op.State, Error: op.Error, Note: op.Note, Status: statusUpdateOutput(op.Status, rv.m.Exit != nil, rv.posted, now)},
		Running: nonNil(op.Running), Queue: nonNil(op.Queue), Turns: nonNil(op.Turns), Statuses: op.Statuses}, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// TurnPartOutput is one turn of a run's operator and its transcript.
type TurnPartOutput struct {
	RunID      string           `json:"run_id"`
	Turn       events.Turn      `json:"turn" std:"operator_turn.turn"`
	Transcript string           `json:"transcript,omitempty"`
	Lines      []TurnLineOutput `json:"lines,omitempty"`
	// Missing says why the turn has no transcript and no lines.
	Missing string `json:"missing,omitempty"`
}

// TurnLineOutput is one line of an operator's turn.
type TurnLineOutput struct {
	N    int    `json:"n"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// turnDir is the folder of the turn whose number is n, relative to the run
// folder.
func turnDir(n string) string { return partTurns + "/" + n }

// turnPartOutput is the turn of the run rv's operator that turn names, by
// the number of its folder or by its id: its transcript, or before one is
// written, its lines.
func turnPartOutput(rv runView, turn string) (TurnPartOutput, error) {
	op := rv.m.Operator
	if op == nil {
		return TurnPartOutput{}, missing("run %s has no operator", rv.facts.ID)
	}
	all := slices.Concat(op.Turns, op.Running, op.Queue)
	i := slices.IndexFunc(all, func(t events.Turn) bool { return t.Dir != "" && t.Dir == turnDir(turn) || t.ID != "" && t.ID == turn })
	if i < 0 {
		return TurnPartOutput{}, missing("run %s's operator has no turn %q", rv.facts.ID, turn)
	}
	out := TurnPartOutput{RunID: rv.facts.ID, Turn: all[i]}
	if out.Turn.Dir == "" {
		out.Missing = "the turn waits in the queue, and has no folder yet"
		return out, nil
	}
	r := content.Open(rv.facts.Dir)
	text, err := r.Transcript(out.Turn.Dir)
	if err == nil {
		out.Transcript = text
		return out, nil
	}
	lines, lerr := r.TurnLines(out.Turn.Dir)
	if lerr != nil {
		out.Missing = lerr.Error()
		return out, nil
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, TurnLineOutput{N: l.N, Kind: l.Kind, Text: l.Text})
	}
	if len(out.Lines) == 0 {
		out.Missing = err.Error()
	}
	return out, nil
}

// TrailOutput is a page of a run's trail, oldest first.
type TrailOutput struct {
	RunID   string           `json:"run_id"`
	Records []content.Record `json:"records" jsonschema:"the page's records, oldest first"`
	// Before is the id of the oldest record given, when the trail holds
	// older ones the page leaves out, and After the id of the newest, when
	// it holds newer ones; More is the get_looprail_trail call that gives
	// them.
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	More   string `json:"more,omitempty"`
}

// trailQuery is what a page of the trail holds: the records of step, or of
// its item, just newer than the record after names, or with no after the
// newest; at most limit, trailRecords when 0.
type trailQuery struct {
	step  string
	item  *int
	after string
	limit int
}

// trailOutput is the page of the run rv's trail q names. The trail reads
// from its start with after the id that comes before every record, which
// more names.
func trailOutput(rv runView, q trailQuery) (TrailOutput, error) {
	limit := q.limit
	if limit <= 0 {
		limit = trailRecords
	}
	limit = min(limit, maxRecords)
	tq := content.TrailQuery{Filter: content.TrailFilter{Step: q.step, Item: q.item}, After: q.after, Limit: limit}
	if err := tq.Check(); err != nil {
		return TrailOutput{}, fmt.Errorf("after is not the id of a record a trail page gave: %v", err)
	}
	page, err := content.Open(rv.facts.Dir).Trail(tq)
	if err != nil {
		return TrailOutput{}, contentErr(rv, "trail", err)
	}
	out := TrailOutput{RunID: rv.facts.ID, Records: nonNil(page.Records)}
	slices.Reverse(out.Records)
	args := map[string]any{"run_id": rv.facts.ID, "limit": limit}
	if q.step != "" {
		args["step"] = q.step
	}
	if q.item != nil {
		args["item"] = *q.item
	}
	switch {
	case q.after != "" && page.After != "":
		out.After = page.After
		args["after"] = page.After
		out.More = "The trail holds newer records: call get_looprail_trail " + call(args) + " for the next page."
	case q.after == "" && page.Before != "":
		out.Before = page.Before
		args["after"] = content.RecordID(content.Record{})
		out.More = "The trail holds records older than these: call get_looprail_trail " + call(args) + " to read it from its start, a page at a time."
	}
	return out, nil
}

// logsDir is the run's log folder, relative to its run folder.
func logsDir(m *model.Run) string {
	if m.Logs != "" {
		return m.Logs
	}
	return "logs"
}

// LogsOutput is the newest records of a step's log folder, or of the whole
// run.
type LogsOutput struct {
	RunID string `json:"run_id"`
	Step  string `json:"step,omitempty" std:"step.step" jsonschema:"the step, or item, whose log folder the records are from; absent for the whole run's"`
	// Log is the step's log folder, or the run's, relative to the run
	// folder.
	Log     string           `json:"log" std:"step.log"`
	Records []content.Record `json:"records" jsonschema:"the newest records, oldest first"`
	More    string           `json:"more,omitempty"`
}

// logsOutput is the newest n records, logRecords when 0, of the latest log
// folder of the step, or the item, path names, or of the whole run when
// path is empty.
func logsOutput(rv runView, path string, n int) (LogsOutput, error) {
	if n <= 0 {
		n = logRecords
	}
	n = min(n, maxRecords)
	r := content.Open(rv.facts.Dir)
	log, what := logsDir(rv.m), "log folder"
	var recs []content.Record
	var err error
	if path == "" {
		recs, err = r.RunRecords(n + 1)
	} else {
		if log, err = stepFile(rv, path, "log folder", func(s *model.Step) string { return s.Log }, func(it *model.Item) string { return it.Log }); err != nil {
			return LogsOutput{}, err
		}
		what = "step " + path + "'s log folder " + log
		recs, err = r.StepRecords(log, n+1)
	}
	if err != nil {
		return LogsOutput{}, contentErr(rv, what, err)
	}
	out := LogsOutput{RunID: rv.facts.ID, Step: path, Log: log, Records: nonNil(recs)}
	if len(recs) > n {
		out.Records = recs[len(recs)-n:]
		args := map[string]any{"run_id": rv.facts.ID, "after": content.RecordID(content.Record{}), "limit": maxRecords}
		if path != "" {
			args["step"] = path
		}
		out.More = "The log folder holds older records: call get_looprail_trail " + call(args) + " to read them from the start, a page at a time."
	}
	return out, nil
}

// OutputOutput is a part of a shell or script step's output log.
type OutputOutput struct {
	RunID string `json:"run_id"`
	Step  string `json:"step" std:"step.step"`
	// OutputLog is the log, relative to the run folder.
	OutputLog string `json:"output_log" std:"step.output_log"`
	From      int64  `json:"from" jsonschema:"the byte offset in the log of the first byte of text"`
	Next      int64  `json:"next" jsonschema:"the byte offset just after text, which from takes to give only what follows"`
	Size      int64  `json:"size" jsonschema:"the log's size when it was read"`
	Text      string `json:"text"`
}

// outputPart is a part of the latest output log of the shell or script step, or the
// item, path names: with from, at most outputBytes past that byte offset;
// else its last outputBytes, from a line's start.
func outputPart(rv runView, path string, from *int64) (OutputOutput, error) {
	rel, err := stepFile(rv, path, "output log", func(s *model.Step) string { return s.OutputLog }, func(it *model.Item) string { return it.OutputLog })
	if err != nil {
		return OutputOutput{}, err
	}
	r := content.Open(rv.facts.Dir)
	what := "step " + path + "'s output log " + rel
	out := OutputOutput{RunID: rv.facts.ID, Step: path, OutputLog: rel}
	if from == nil {
		tail, size, err := r.OutputTail(rel, outputBytes)
		if err != nil {
			return OutputOutput{}, contentErr(rv, what, err)
		}
		if size > int64(len(tail)) {
			if i := bytes.IndexByte(tail, '\n'); i >= 0 && i < len(tail)-1 {
				tail = tail[i+1:]
			} else {
				for len(tail) > 1 && !utf8.RuneStart(tail[0]) {
					tail = tail[1:]
				}
			}
		}
		out.From, out.Next, out.Size, out.Text = size-int64(len(tail)), size, size, string(tail)
		return out, nil
	}
	if *from < 0 {
		return OutputOutput{}, errors.New("from is a byte offset in the log, 0 or more")
	}
	b, size, err := r.OutputRange(rel, *from, outputBytes)
	if err != nil {
		return OutputOutput{}, contentErr(rv, what, err)
	}
	b = wholeRunes(b)
	out.Size = max(size, *from)
	out.From, out.Next, out.Text = *from, *from+int64(len(b)), string(b)
	return out, nil
}

// wholeRunes is b without a UTF-8 character its end cuts in two, so a page
// of the output log ends on a character's edge and the next page, from
// there, starts on one. It keeps b as it is when nothing would be left.
func wholeRunes(b []byte) []byte {
	for i := len(b) - 1; i >= max(len(b)-utf8.UTFMax, 0); i-- {
		if !utf8.RuneStart(b[i]) {
			continue
		}
		if i > 0 && !utf8.FullRune(b[i:]) {
			return b[:i]
		}
		break
	}
	return b
}

// outputText is the end of the latest output log of the shell or script step, or
// the item, path names, as outputPart gives it, after a line that says
// what it left out when the log is longer.
func outputText(rv runView, path string) (string, error) {
	out, err := outputPart(rv, path, nil)
	if err != nil {
		return "", err
	}
	if out.From == 0 {
		return out.Text, nil
	}
	return fmt.Sprintf("[looprail: the first %d bytes are left out; get_looprail_output with from gives them, and the whole log is %s, on the server's machine]\n", out.From, filepath.Join(rv.facts.Dir, filepath.FromSlash(out.OutputLog))) + out.Text, nil
}

// stepFile is what of the step, or the item, path names of the run rv
// ofStep or ofItem picks: a file or folder relative to the run folder,
// which what names.
func stepFile(rv runView, path, what string, ofStep func(*model.Step) string, ofItem func(*model.Item) string) (string, error) {
	s, it := stepAt(rv.m, path)
	if s == nil {
		return "", missing("run %s has no step %q", rv.facts.ID, path)
	}
	rel := ofStep(s)
	if it != nil {
		rel = ofItem(it)
	}
	if rel == "" {
		return "", missing("step %q of run %s has no %s", path, rv.facts.ID, what)
	}
	return rel, nil
}

// contentErr is the error of reading what of the run rv: not found when the
// run folder no longer keeps it.
func contentErr(rv runView, what string, err error) error {
	if errors.Is(err, content.ErrGone) {
		return missing("run %s no longer keeps the %s: its run folder was started afresh or cleaned up", rv.facts.ID, what)
	}
	return err
}

// LimitsOutput is the limit slots a run holds and waits for.
type LimitsOutput struct {
	RunID  string                  `json:"run_id"`
	Limits map[string]events.Limit `json:"limits" std:"limits.limits" jsonschema:"the slots of each limit key, empty once the run is no longer live"`
}

func limitsOutput(rv runView) LimitsOutput {
	out := LimitsOutput{RunID: rv.facts.ID, Limits: map[string]events.Limit{}}
	if live(rv.state) {
		for k, l := range rv.m.Limits {
			out.Limits[k] = l
		}
	}
	return out
}

// listCursor is where a page of resources/list goes on: after the fixed
// resource numbered Fixed, or after the run Started at with the id ID.
type listCursor struct {
	Fixed   int       `json:"f,omitempty"`
	Started time.Time `json:"s,omitzero"`
	ID      string    `json:"i,omitempty"`
}

func (c listCursor) encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeListCursor(s string) (listCursor, error) {
	var c listCursor
	if s == "" {
		return c, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil || c.Fixed < 0 || c.Fixed > 0 && c.ID != "" {
		return c, badListCursor()
	}
	return c, nil
}

func badListCursor() error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "the cursor is not one resources/list gave"}
}

// newestFirst orders runs newest first: by when they started, then by id.
func newestFirst(a, b runView) int {
	if c := b.facts.Started.Compare(a.facts.Started); c != 0 {
		return c
	}
	return strings.Compare(b.facts.ID, a.facts.ID)
}

// runListed is the resource of the run rv in resources/list.
func runListed(rv runView) *mcp.Resource {
	title := strings.Join(strings.Fields(rv.m.Title), " ")
	if title == "" && rv.m.Design != nil {
		title = rv.m.Design.Looprail
	}
	desc := fmt.Sprintf("Run %s, %s, started %s.", rv.facts.ID, rv.state, rv.facts.Started.UTC().Format(time.RFC3339))
	if rv.facts.File != "" {
		desc = fmt.Sprintf("Run %s of %s, %s, started %s.", rv.facts.ID, rv.facts.File, rv.state, rv.facts.Started.UTC().Format(time.RFC3339))
	}
	return &mcp.Resource{URI: RunURI + url.PathEscape(rv.facts.ID), Name: "looprail-run/" + rv.facts.ID, Title: title, Description: desc, MIMEType: jsonMIME}
}

// listResources is a page of resources/list: RunsURI and the documentation
// resources, then each run the server reports, newest first.
func (h *handlers) listResources(cursor string) (*mcp.ListResourcesResult, error) {
	c, err := decodeListCursor(cursor)
	if err != nil {
		return nil, err
	}
	size := h.o.resourcePage
	if size <= 0 {
		size = defaultResourcePage
	}
	all, err := h.t.get("")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(all, newestFirst)
	fixed := h.listed
	if c.Fixed > len(fixed) {
		return nil, badListCursor()
	}
	start := c.Fixed
	if c.ID != "" {
		key := runView{facts: Facts{ID: c.ID, Started: c.Started}}
		i, found := slices.BinarySearchFunc(all, key, newestFirst)
		if found {
			i++
		}
		start = len(fixed) + i
	}
	res := &mcp.ListResourcesResult{Resources: []*mcp.Resource{}}
	n := start
	for ; n < len(fixed)+len(all) && len(res.Resources) < size; n++ {
		if n < len(fixed) {
			res.Resources = append(res.Resources, fixed[n])
			continue
		}
		res.Resources = append(res.Resources, runListed(all[n-len(fixed)]))
	}
	if n < len(fixed)+len(all) {
		next := listCursor{Fixed: n}
		if n > len(fixed) {
			last := all[n-1-len(fixed)].facts
			next = listCursor{Started: last.Started, ID: last.ID}
		}
		res.NextCursor = next.encode()
	}
	return res, nil
}

// resourcesMiddleware answers resources/list, whose runs the SDK's own
// list of resources does not hold, and reads every URI below RunURI, so a
// URI that matches no template is still told what the run does not have.
func (h *handlers) resourcesMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case "resources/list":
			cursor := ""
			if p, ok := req.GetParams().(*mcp.ListResourcesParams); ok && p != nil {
				cursor = p.Cursor
			}
			return h.listResources(cursor)
		case "resources/read":
			if r, ok := req.(*mcp.ReadResourceRequest); ok && r.Params != nil && strings.HasPrefix(r.Params.URI, RunURI) {
				return h.readRun(ctx, r)
			}
		}
		return next(ctx, method, req)
	}
}

// serves says the server has the resource uri, or a run would have it:
// subscribe takes a run's resource before the run has the part it names.
func (h *handlers) serves(uri string) bool {
	if uri == RunsURI || slices.ContainsFunc(h.listed, func(r *mcp.Resource) bool { return r.URI == uri }) {
		return true
	}
	_, err := parseRunURI(uri)
	return err == nil
}

// subscriptions are the resources each session watches, which the server
// tells it of when they change.
type subscriptions struct {
	mu sync.Mutex
	by map[*mcp.ServerSession]map[string]bool
}

// add has the session ss watch uri, and says it does: false when ss
// already watches limit other resources.
func (s *subscriptions) add(ss *mcp.ServerSession, uri string, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if uris := s.by[ss]; !uris[uri] && len(uris) >= limit {
		return false
	}
	if s.by == nil {
		s.by = map[*mcp.ServerSession]map[string]bool{}
	}
	if s.by[ss] == nil {
		s.by[ss] = map[string]bool{}
		// A session that ends watches nothing.
		go func() {
			ss.Wait()
			s.mu.Lock()
			delete(s.by, ss)
			s.mu.Unlock()
		}()
	}
	s.by[ss][uri] = true
	return true
}

func (s *subscriptions) remove(ss *mcp.ServerSession, uri string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.by[ss], uri)
}

// watching are the sessions that watch uri.
func (s *subscriptions) watching(uri string) []*mcp.ServerSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*mcp.ServerSession
	for ss, uris := range s.by {
		if uris[uri] {
			out = append(out, ss)
		}
	}
	return out
}

// watched says a session watches uri.
func (s *subscriptions) watched(uri string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, uris := range s.by {
		if uris[uri] {
			return true
		}
	}
	return false
}

func (h *handlers) subscribe(_ context.Context, req *mcp.SubscribeRequest) error {
	if !h.serves(req.Params.URI) {
		return notFound(req.Params.URI, "the server has no resource "+req.Params.URI)
	}
	limit := cmp.Or(h.o.maxSubscriptions, defaultMaxSubscriptions)
	if !h.subs.add(req.Session, req.Params.URI, limit) {
		return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("the session already subscribes to %d resources, the most it may: unsubscribe from one first", limit)}
	}
	return nil
}

func (h *handlers) unsubscribe(_ context.Context, req *mcp.UnsubscribeRequest) error {
	h.subs.remove(req.Session, req.Params.URI)
	return nil
}
