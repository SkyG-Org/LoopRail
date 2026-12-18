// Package mcpserver is looprail's MCP server: the tools and resources that
// let an agent validate, list, start, answer, watch, stop and resume
// looprails. The runs themselves belong to a supervisor.
package mcpserver

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/follow"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

const (
	// SpecURI is the index of the spec, and SpecURI/<page> each page.
	SpecURI  = lrinfo.SpecURI
	GuideURI = "looprail://guide"
	// CLIURI is every command of the command line as JSON, what
	// looprail help --json prints.
	CLIURI = "looprail://cli"
)

// guide is the guide resource and tool's text: guide.md on finding,
// starting and following a run, guide-answering.md on answering,
// controlling, stopping and resuming one, then guide-writing.md on writing
// and updating one. It is three files because the docs check holds each
// Markdown file to 300 lines.
var guide = guideRunning + "\n" + guideAnswering + "\n" + guideWriting

var (
	//go:embed guide.md
	guideRunning string
	//go:embed guide-answering.md
	guideAnswering string
	//go:embed guide-writing.md
	guideWriting string
)

const instructions = `looprail runs looprail files: each step a shell command, a gate, an agent, a person, or another looprail.

Tools:
- list_looprails finds the looprails of the project and of the home directory; validate_looprail says what is wrong with one file.
- start_looprail starts a run and answers with its run_id and status once it first changes. It never waits for the run to finish.
- get_looprail_status reports a run, or lists the runs. While a run goes, call it often with a short wait_seconds, 5 to 15, and since the last cursor or wait_for step, so each change reaches the user soon. get_looprail_events gives a run's events after a cursor.
- A status answer is data: the run's state, its steps with their times, models, tokens and summaries, what it waits for a person to answer under pending, the wait steps waiting on their condition under waiting, which no answer ends, and next, the one call to make next; follow it. Show the user that data in the way that suits them and their question. After each call say what changed; show the steps once more when the run ends; on a failure name the failed step and its last output; after a limited step say when to resume. Report only what the data says, and never guess a step's result.
- A run in the state awaiting_inputs or needs_input does not move on until provide_looprail_input answers its pending request, of any kind: the offer to update its files, the confirmation, the inputs, a question, a checkpoint, a proceed or a sign-in to its MCP servers or agent harnesses. It answers any run, one another process runs too. Only a person decides to give the operator's proposal.
- get_looprail_design, get_looprail_steps, get_looprail_requests, get_looprail_state, get_looprail_operator, get_looprail_trail, get_looprail_logs, get_looprail_output, get_looprail_limits and get_looprail_inputs each read one part of a run as JSON.
- A status stays short: it gives the run's own inputs, and get_looprail_inputs those of its looprail steps' runs; a brief or since status lists a for_each step's running and failed items, and get_looprail_steps with step pages through every one; a since status gives the newest changes, and get_looprail_steps with since pages through every step that changed. A get_looprail_steps or get_looprail_events answer is one page: follow its next_page or after until none comes.
- control_looprail_run pauses, resumes or kills a live run, set_looprail_title gives it a person's title, and stop_operator_turn stops one of its operator's turns; each answers with the run's status.
- signal_looprail sends a signal to a wait step on until.signal of a running or stopped run, to release it or fail it. One sent before the step waits is refused as early: send it again until it is taken.
- ask_operator puts a person's question to the operator of a running or ended run whose looprail has one, and reflect has it look back at an ended run; each answers with what the operator wrote, and the operator never answers the run's questions on its own.
- cancel_looprail stops a run and keeps its checkpoint; resume_looprail continues a paused run, or a cancelled or interrupted run from that checkpoint. Interrupted runs are never restarted on their own. Only the process that runs a run can cancel or resume it.
- get_looprail_capacity shows the active runs, the steps of each kind running in your home against their kind limits, and the limit slots the runs hold. A looprail's limits.*.max_parallel caps each run on its own.
- Every looprail of the project and of the home directory also has its own tool, looprail_<name>, whose arguments are the looprail's inputs: it starts a run of that file, or with run_id resumes a stopped run of it. The list changes as the looprail files do.
- get_looprail_file_spec returns the looprail file format one page at a time. The index is the resource ` + SpecURI + `, and each page the resource ` + SpecURI + `/<page>.
- get_looprail_guide returns the guide to running and writing looprails, the same text as the resource ` + GuideURI + `.
- get_looprail_migration returns the migration guides a looprail file needs; call it when validate_looprail names it. Each guide is the resource ` + SpecURI + `/migrations/<version>, and each proposal ` + SpecURI + `/proposals/<NNNN>.
- migrate_looprail makes those guides' automatic steps for a file of an older spec major and every looprail it runs. Ask the user before you have it write. start_looprail refuses such a file and names this call.
- get_looprail_cli returns the looprail command line as JSON, the same text as the resource ` + CLIURI + `. Read it before you call a looprail command you have not used.
- Each run is also the resource ` + RunURI + `<id>, the JSON of its status, and each part of it a resource below it, such as /steps, /requests and /events, which a client can read and subscribe to; ` + RunsURI + ` lists the runs. The guide lists them.

Read the guide before you write or change a looprail file, and validate the file after.`

type Options struct {
	Version string
	// Dir is the project folder: list_looprails looks in its
	// .agents/looprails, and relative files are relative to it.
	Dir string
	// Home holds the global scope's .agents/looprails.
	Home string
	// Global makes list_looprails list only the global scope by default.
	Global bool
	// Runs owns the runs' processes: the supervisor, which cli/mcp.go
	// wires in.
	Runs Runs
	// Follow wraps the front end of each run the server follows through
	// front/follow, for a test that sees what each receives; nil wraps none.
	Follow follow.Wrap
	// CLI is what looprail help --json prints for a command, such as run or
	// runs resume, and for every command when it is empty. The CLI tool and
	// resource answer with an error when it is nil.
	CLI func(ctx context.Context, command string) (string, error)
	// Log takes the server's own lines, such as why a looprail has no tool.
	Log io.Writer
	// RescanEvery is how often the looprail folders are looked at for
	// changes to the looprails' own tools; two seconds when zero.
	RescanEvery time.Duration
	// DefaultWait is how long get_looprail_status and start_looprail wait
	// for a change when wait_seconds is left out; five seconds when zero.
	DefaultWait time.Duration
	// ProgressEvery is how often a waiting call sends a progress
	// notification when nothing changes; five seconds when zero.
	ProgressEvery time.Duration
	// TelemetryEvery is how often a session records its counts for
	// telemetry while it runs; ten minutes when zero.
	TelemetryEvery time.Duration
	// UpdateNotice is the line that says a newer looprail is out, or that
	// the install is outdated or was updated, empty when there is nothing
	// to say, one or more lines. Every start and status answer calls it,
	// and it checks again in the background when its cache is stale. Each
	// line shows once a session, in the first answer that gets it, so a
	// line that comes later shows alone. Nil shows none.
	UpdateNotice func() string
	// onTelemetryTick, when set, is called after each interval's record,
	// so a test can wait for intervals to pass instead of sleeping.
	onTelemetryTick func()
	// resourcePage is how many resources a page of resources/list holds;
	// defaultResourcePage when zero.
	resourcePage int
	// maxSubscriptions is how many resources a session may subscribe to;
	// defaultMaxSubscriptions when zero.
	maxSubscriptions int
	// updateEvery is the most often a resource's resources/updated goes
	// out, and updateSettle how long the first change waits for more;
	// UpdateEvery and UpdateSettle when zero.
	updateEvery, updateSettle time.Duration
}

const (
	defaultWait   = 5 * time.Second
	progressEvery = 5 * time.Second
)

// Instructions is what the server tells a client when it connects.
func Instructions() string { return instructions }

// Guide is the text of the guide resource and tool.
func Guide() string { return guide }

// SpecText is one page of the spec, the index when page is empty, as the
// spec resources and tool give it: what looprail spec <page> prints.
func SpecText(page string) (string, error) {
	b, err := lrinfo.SpecPageText(cmp.Or(page, lrinfo.SpecIndex))
	return string(b), err
}

// SpecPageURI is the resource of one page of the spec.
func SpecPageURI(page string) string {
	if page == lrinfo.SpecIndex {
		return SpecURI
	}
	return SpecURI + "/" + page
}

// New makes the server. Nothing in it loads a looprail or starts a
// process until the client asks for something. Then every looprail of the
// server's scopes gets its own tool, kept up to date as the looprail
// folders change, and the run folders are looked at once the client has
// finished the handshake.
func New(o Options) *Server {
	h := &handlers{o: o, t: newTracker(o.Runs)}
	h.t.wrap = o.Follow
	a := &aliases{h: h}
	s := mcp.NewServer(&mcp.Implementation{Name: "looprail", Version: o.Version}, &mcp.ServerOptions{
		Instructions: instructions,
		InitializedHandler: func(context.Context, *mcp.InitializedRequest) {
			go func() {
				o.Runs.Discover()
				h.t.watch()
			}()
		},
		SubscribeHandler:   h.subscribe,
		UnsubscribeHandler: h.unsubscribe,
	})
	a.s = s
	h.s = s
	h.updates = newCoalescer(cmp.Or(o.updateEvery, UpdateEvery), cmp.Or(o.updateSettle, UpdateSettle), h.sendUpdated)
	h.t.onEvent, h.t.onFacts, h.t.onList = h.runChanged, h.factsChanged, h.listChanged
	s.AddReceivingMiddleware(a.middleware, h.resourcesMiddleware)
	for i, spec := range toolSpecs() {
		spec.add(s, h, toolNames[i], spec.summary)
	}
	add := func(r *mcp.Resource, read mcp.ResourceHandler) {
		s.AddResource(r, read)
		h.listed = append(h.listed, r)
	}
	add(runsResource(), h.readRuns)
	add(&mcp.Resource{URI: GuideURI, Name: "looprail-guide", Description: guideDesc, MIMEType: "text/markdown"}, h.guideResource)
	add(&mcp.Resource{URI: CLIURI, Name: "looprail-cli", Description: cliDesc + " The same text as looprail help --json.", MIMEType: "application/json"}, h.cliResource)
	for _, p := range lrinfo.SpecPages() {
		uri := SpecPageURI(p.Name)
		desc := p.Title + ": " + p.Summary + " The same text as looprail spec " + p.Name + "."
		add(&mcp.Resource{URI: uri, Name: "looprail-file-spec/" + p.Name, Title: p.Title, Description: desc, MIMEType: "text/markdown"}, h.specResource(p.Name))
	}
	for _, r := range RunResources() {
		s.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: r.URITemplate, Name: r.Name, Description: r.Description, MIMEType: r.MIMEType}, h.readRun)
	}
	return &Server{Server: s, h: h, a: a}
}

type handlers struct {
	o Options
	t *tracker
	// listed are the resources resources/list gives before the runs:
	// RunsURI and the documentation, in order.
	listed []*mcp.Resource
	// subs are the resources each session subscribed to, and updates
	// sends their resources/updated, at most one a resource each
	// UpdateEvery.
	subs    subscriptions
	updates *coalescer
	s       *mcp.Server
	// connMu guards conns, the connections open now.
	connMu sync.Mutex
	conns  map[*extConn]bool
	// updateMu guards updateShown, the update lines the session has shown.
	updateMu    sync.Mutex
	updateShown map[string]bool
}

func (h *handlers) logf(format string, args ...any) {
	if h.o.Log != nil {
		fmt.Fprintf(h.o.Log, format, args...)
	}
}

func (h *handlers) abs(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(h.o.Dir, path)
}

func textResult(parts ...string) *mcp.CallToolResult {
	res := &mcp.CallToolResult{}
	for _, p := range parts {
		res.Content = append(res.Content, &mcp.TextContent{Text: p})
	}
	return res
}

func asJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

type validateIn struct {
	File string `json:"file" jsonschema:"the looprail file, absolute or relative to the project folder"`
}

func (h *handlers) validate(_ context.Context, _ *mcp.CallToolRequest, in validateIn) (*mcp.CallToolResult, any, error) {
	if in.File == "" {
		return nil, nil, errors.New("validate_looprail needs the looprail file")
	}
	_, v := catalog.Load(h.abs(in.File), h.o.Dir)
	s := v.Text()
	if next := h.migrationNext(in.File, v); next != "" {
		s += "\n" + next
	}
	return textResult(s, string(v.JSON())), nil, nil
}

type listIn struct {
	Dir   string `json:"dir,omitempty" jsonschema:"the project folder whose .agents/looprails is the project scope; the server's folder by default"`
	Scope string `json:"scope,omitempty" jsonschema:"all lists the project and the global looprails, global only the global ones; all by default, or global when the server was started with --global"`
}

func (h *handlers) list(_ context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, any, error) {
	global := h.o.Global
	switch in.Scope {
	case "":
	case "all", catalog.ScopeProject:
		global = false
	case catalog.ScopeGlobal:
		global = true
	default:
		return nil, nil, fmt.Errorf("scope is all or global, not %q", in.Scope)
	}
	dir := h.o.Dir
	if in.Dir != "" {
		dir = h.abs(in.Dir)
	}
	res, err := catalog.List(dir, h.o.Home, global)
	if err != nil {
		return nil, nil, err
	}
	var b strings.Builder
	res.WriteText(&b)
	return textResult(b.String(), string(res.JSON())), nil, nil
}

type startIn struct {
	File        string         `json:"file" jsonschema:"the looprail file, absolute or relative to the project folder"`
	Inputs      map[string]any `json:"inputs,omitempty" jsonschema:"the looprail's static inputs; leave out to have the run ask for them"`
	Mode        string         `json:"mode,omitempty" jsonschema:"fresh starts from the first step (the default); continue resumes the latest stopped run of this file with a checkpoint, and with these inputs when they are given"`
	WaitSeconds *int           `json:"wait_seconds,omitempty" jsonschema:"once the run has started and while it is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300"`
	Unattended  bool           `json:"unattended,omitempty" jsonschema:"true when nobody will answer the run, as in CI or cron: a failure that would ask a person, a human step and an agent's ask_human stop it instead, and missing inputs fail it; for this start only"`
	Detail      string         `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next; all steps once ended), normal (all steps, tokens, changes, outputs, operator) or full, the default, adding the last output"`
}

const startHint = "The run goes on after this answer. Tell the user it started, show them its steps in the way that suits them, and follow next: call get_looprail_status often with a short wait_seconds, so they see each change soon."

// waitFor is how long a call waits: the default when wait_seconds is left
// out, never below zero or above MaxWait.
func (h *handlers) waitFor(seconds *int) time.Duration {
	if seconds == nil {
		return cmp.Or(h.o.DefaultWait, defaultWait)
	}
	return min(time.Duration(max(*seconds, 0))*time.Second, MaxWait)
}

func (h *handlers) start(ctx context.Context, req *mcp.CallToolRequest, in startIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	mode := Fresh
	switch in.Mode {
	case "", string(Fresh):
	case string(Continue):
		mode = Continue
	default:
		return nil, nil, fmt.Errorf("mode is fresh or continue, not %q", in.Mode)
	}
	if err := h.olderMajor(in.File); err != nil {
		return nil, nil, err
	}
	f, err := h.o.Runs.Start(ctx, h.abs(in.File), in.Inputs, mode, in.Unattended)
	if err != nil {
		return nil, nil, err
	}
	rv := h.t.settle(ctx, f, h.t.movedOf(f.ID), settleWait)
	if wait := h.waitFor(in.WaitSeconds); wait > 0 {
		if all, err := h.wait(ctx, req, f.ID, wait, WaitAny); err == nil && len(all) == 1 {
			rv = all[0]
		}
	}
	out := runStatus(rv, view{detail: detail})
	h.showUpdate(out)
	// The hint goes before the trailer, which stays the answer's last block.
	return out.result(startHint), out, nil
}

// How long a call that starts a run or answers it waits for the run's
// first change after.
const (
	settleWait = 3 * time.Second
	answerWait = 2 * time.Second
	// stopWait is how long a cancel waits for the last events of the run
	// it stopped.
	stopWait = 5 * time.Second
)

type runIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
}

type cancelIn struct {
	RunID  string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Detail string `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next; all steps once ended), normal (all steps, tokens, changes, outputs, operator) or full, the default, adding the last output"`
}

type resumeIn struct {
	RunID      string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Unattended bool   `json:"unattended,omitempty" jsonschema:"true when nobody will answer the run, as start_looprail's unattended says; for this resume only, as a run does not keep it"`
	Detail     string `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next), normal (all steps, tokens, changes, outputs, operator) or full, adding the last output; default brief if live, else full"`
}

type statusIn struct {
	RunID       string `json:"run_id,omitempty" jsonschema:"the run to report, by its id or the path of its run folder in the project's runs folder, even one another process started; left out, every run the server owns or found there live or interrupted"`
	Step        string `json:"step,omitempty" jsonschema:"with run_id, a step of the run, such as code or single[0]/review, whose files read and edited and commands run the status lists; no step lists them when left out"`
	WaitSeconds *int   `json:"wait_seconds,omitempty" jsonschema:"when the run is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300; while a run goes, poll often with 5 to 15"`
	WaitFor     string `json:"wait_for,omitempty" jsonschema:"what ends the wait early: any change (any, the default), a step starting or finishing or the state changing (step), the state changing (state), or a request opening or the run ending (input)"`
	Detail      string `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next), normal (all steps, tokens, changes, outputs, operator) or full, adding the last output; default full, or brief in a list"`
	Since       *int   `json:"since,omitempty" jsonschema:"with run_id, a cursor an earlier status gave: a brief status of what changed since, at once if anything did; a cursor this server does not know, as one from before a restart, gives the brief status"`
	State       string `json:"state,omitempty" jsonschema:"with no run_id, list only the runs in this state, such as running or needs_input, or live for every run that is awaiting_inputs, running, needs_input or waiting"`
	Limit       int    `json:"limit,omitempty" jsonschema:"with no run_id, list at most this many runs, the latest; 20 by default"`
}

func (h *handlers) status(ctx context.Context, req *mcp.CallToolRequest, in statusIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	until, err := ParseWaitFor(in.WaitFor)
	if err != nil {
		return nil, nil, err
	}
	if in.Since != nil {
		if in.RunID == "" || *in.Since < 0 {
			return nil, nil, errors.New("since takes run_id, and the cursor an earlier status of that run ended with")
		}
		return h.since(ctx, in, uint64(*in.Since), until)
	}
	all, err := h.wait(ctx, req, in.RunID, h.waitFor(in.WaitSeconds), until)
	if err != nil {
		return nil, nil, err
	}
	if in.RunID != "" && len(all) == 1 {
		out := runStatus(all[0], view{detail: detail, step: in.Step})
		h.showUpdate(out)
		return out.result(""), out, nil
	}
	if len(all) == 0 {
		out := &StatusOutput{Runs: []RunOutput{}, Next: "The server owns no runs, and found no running or interrupted run in " + h.o.Runs.RunsDir() + ". There is nothing to call."}
		return out.result(""), out, nil
	}
	kept, more, err := filterRuns(all, in.State, in.Limit)
	if err != nil {
		return nil, nil, err
	}
	if len(kept) == 0 {
		out := &StatusOutput{Runs: []RunOutput{}, Next: fmt.Sprintf("No run is %s. There is nothing to call.", in.State)}
		return out.result(""), out, nil
	}
	if in.Detail == "" {
		detail = DetailBrief
	}
	out := listStatus(kept, detail, more)
	h.showUpdate(out)
	return out.result(""), out, nil
}

// since answers a status call with since: at once when a step or a
// request changed since the cursor, or the run no longer knows it, else
// once a change wait_for names came, or after the wait.
func (h *handlers) since(ctx context.Context, in statusIn, cursor uint64, until WaitFor) (*mcp.CallToolResult, *StatusOutput, error) {
	rv, changes, ok, err := h.t.sinceUntil(ctx, in.RunID, cursor, h.waitFor(in.WaitSeconds), until)
	if err != nil {
		return nil, nil, err
	}
	v := view{since: &cursor, changes: changes, step: in.Step}
	if !ok {
		v = view{expired: &cursor, step: in.Step, detail: DetailBrief}
	}
	out := runStatus(rv, v)
	h.showUpdate(out)
	return out.result(""), out, nil
}

type provideIn struct {
	RunID     string                `json:"run_id" jsonschema:"the run that waits"`
	ID        string                `json:"id,omitempty" jsonschema:"the pending request's id, such as q2, confirm or migrate; may be left out when only one open request takes the answer, but never for the proceed request"`
	Inputs    map[string]any        `json:"inputs,omitempty" jsonschema:"answers an inputs request: values for the input form's fields"`
	Text      *string               `json:"text,omitempty" jsonschema:"the answer's words, never its action: a question's answer, or an action's note: feedback for retry, why for skip, the agent's message for feedback or ask, a command or brief for fix or run_edited"`
	Action    *string               `json:"action,omitempty" jsonschema:"one of the request's choices: on a failure retry, skip, stop, feedback, ask or fix; finish or close only once the run ended with operator turns queued; run, run_edited or decline for operator_command"`
	Values    any                   `json:"values,omitempty" jsonschema:"answers a question with a question_kind in its kind's shape: a string for text, true or false, an option id, a list of ids, or an object of the form's fields; a human step's takes it alone"`
	Files     []string              `json:"files,omitempty" jsonschema:"the paths of files the answer gives an agent's question, absolute or relative to the project folder; each is copied into the run folder for the agent"`
	Continue  *bool                 `json:"continue,omitempty" jsonschema:"answers a checkpoint request: to checkpoint, true continues from it and false starts over; to proceed, named by id, true continues from a checkpoint that no longer matches and false ends the run"`
	Confirm   *events.ConfirmChoice `json:"confirm,omitempty" jsonschema:"answers the confirm request: start true starts the run and false cancels it; inputs, models, limits and kinds change what it showed, and one left out keeps it"`
	Authorize *authorizeIn          `json:"authorize,omitempty" jsonschema:"answers an authorize request, a sign-in: paste with url, the address the browser ended on, retry for a new link, or cancel; for agent harnesses also method with method, input with text, or skip"`
	Detail    string                `json:"detail,omitempty" jsonschema:"how much data: brief (state, counts, steps that run or failed, pending, next), normal (all steps, tokens, changes, outputs, operator) or full, adding the last output; default brief if live, else full"`
}

func (h *handlers) provide(ctx context.Context, _ *mcp.CallToolRequest, in provideIn) (*mcp.CallToolResult, *StatusOutput, error) {
	if _, err := parseDetail(in.Detail); err != nil {
		return nil, nil, err
	}
	files := make([]string, len(in.Files))
	for i, f := range in.Files {
		files[i] = h.abs(f)
	}
	a := answer{Inputs: in.Inputs, Text: in.Text, Action: in.Action, Values: in.Values, Files: files, Continue: in.Continue, Confirm: in.Confirm, Authorize: in.Authorize.choice()}
	rv, err := h.t.provide(ctx, in.RunID, in.ID, a)
	if err != nil {
		return nil, nil, err
	}
	res, out := runResult(rv, replyView(rv, in.Detail))
	return res, out, nil
}

type eventsIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id"`
	After *int   `json:"after,omitempty" jsonschema:"the cursor an earlier answer gave: the events after it, oldest first; the last events when left out"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many events, 50 by default, at most 500; a page also stops before 16 KiB, and holds one at least"`
}

func (h *handlers) events(_ context.Context, _ *mcp.CallToolRequest, in eventsIn) (*mcp.CallToolResult, any, error) {
	rv, page, err := h.t.events(in.RunID, in.After, pageLimit(in.Limit))
	if err != nil {
		return nil, nil, err
	}
	return textResult(asJSON(eventsOutput(rv, page))), nil, nil
}

func (h *handlers) capacity(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
	c := h.capacityOf()
	var b strings.Builder
	writeCapacity(&b, c)
	return textResult(b.String(), asJSON(c)), nil, nil
}

type askIn struct {
	RunID    string `json:"run_id" jsonschema:"the run whose operator to ask, running or ended, as start_looprail or get_looprail_status gave it"`
	Question string `json:"question" jsonschema:"the question to put to the run's operator, such as what is going on or why a step failed"`
}

func (h *handlers) reflect(ctx context.Context, _ *mcp.CallToolRequest, in runIn) (*mcp.CallToolResult, any, error) {
	dir, err := h.runDir(in.RunID)
	if err != nil {
		return nil, nil, err
	}
	reflection, path, note, err := h.o.Runs.Reflect(ctx, dir)
	if err != nil {
		return nil, nil, err
	}
	return textResult(reflection, "The reflection is in "+path+". "+note+" Show the user the reflection above."), nil, nil
}

// runDir is the folder of the run the server knows by id.
func (h *handlers) runDir(id string) (string, error) {
	if id == "" {
		return "", errors.New("name the run with run_id")
	}
	all, err := h.o.Runs.Runs(id)
	if err != nil {
		return "", err
	}
	if len(all) != 1 {
		return "", errors.New("name the run with run_id")
	}
	return all[0].Dir, nil
}

type specIn struct {
	Page string `json:"page,omitempty" jsonschema:"the page to return, such as file, kinds/api or rules/steps; the index, which names every page, when left out"`
}

func (h *handlers) spec(_ context.Context, _ *mcp.CallToolRequest, in specIn) (*mcp.CallToolResult, any, error) {
	s, err := SpecText(in.Page)
	if err != nil {
		return nil, nil, err
	}
	return textResult(s), nil, nil
}

func (h *handlers) guide(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
	return textResult(guide), nil, nil
}

type cliIn struct {
	Command string `json:"command,omitempty" jsonschema:"the command to describe, such as run or runs resume; every command when left out"`
}

func (h *handlers) cliText(ctx context.Context, command string) (string, error) {
	if h.o.CLI == nil {
		return "", errors.New("this server has no command line to describe")
	}
	return h.o.CLI(ctx, command)
}

func (h *handlers) cli(ctx context.Context, _ *mcp.CallToolRequest, in cliIn) (*mcp.CallToolResult, any, error) {
	s, err := h.cliText(ctx, in.Command)
	if err != nil {
		return nil, nil, err
	}
	return textResult(s), nil, nil
}

func (h *handlers) cliResource(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	s, err := h.cliText(ctx, "")
	if err != nil {
		return nil, err
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "application/json", Text: s}}}, nil
}

func (h *handlers) specResource(page string) mcp.ResourceHandler {
	return func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		s, err := SpecText(page)
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/markdown", Text: s}}}, nil
	}
}

func (h *handlers) guideResource(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/markdown", Text: guide}}}, nil
}

// authorizeIn is the authorize argument of provide_looprail_input: the
// answer to a sign-in, whose form is the request's id. A paste's url and
// an input's text go to the run's sign-in, and never into its replies.
type authorizeIn struct {
	Action string `json:"action" jsonschema:"paste, retry or cancel; on a sign-in to agent harnesses also method, input or skip"`
	URL    string `json:"url,omitempty" jsonschema:"with paste, the address the browser ended on"`
	Method string `json:"method,omitempty" jsonschema:"with method, the id of one of the acting harness's methods"`
	Text   string `json:"text,omitempty" jsonschema:"with input, the one line to type into the harness's terminal sign-in, as the user gave it"`
}

func (a *authorizeIn) choice() *events.AuthorizeChoice {
	if a == nil {
		return nil
	}
	return &events.AuthorizeChoice{Action: a.Action, URL: a.URL, Method: a.Method, Text: a.Text}
}
