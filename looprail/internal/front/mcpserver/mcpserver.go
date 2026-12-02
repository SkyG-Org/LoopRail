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
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/docgen/specdoc"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/oprun"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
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

//go:embed guide.md
var guide string

const instructions = `looprail runs looprail files: each step a shell command, a gate, an agent, a person, or another looprail.

Tools:
- list_looprails finds the looprails of the project and of the home directory; validate_looprail says what is wrong with one file.
- start_looprail starts a run, waits a few seconds (wait_seconds, 5 by default) for its first change, and answers with its run_id and full status. It never waits for the run to finish.
- get_looprail_status reports a run, or with no run_id lists the runs, one line each. detail is brief, normal or full (the default); since, the cursor an earlier status of the run ended with, gives only what changed. With step, it also lists the files that step read and edited and the commands it ran. It waits up to wait_seconds (5 by default, 0 answers at once, at most 300) for a change, and wait_for (any, step, state or input) says which; pass 60 to 120 while a run goes instead of polling quickly. A client that sends a progressToken gets progress notifications while either call waits. get_looprail_events gives a run's events after a cursor.
- Every status answer starts with "## Show the user": show the user that part after each call. It ends with "## Next", the one call to make next; follow it. Its last block holds the line looprail-run: <id> <state> <done>/<total> and the run's cursor.
- A run in the state awaiting_inputs or needs_input does not move on until provide_looprail_input answers it: inputs for the input form (its schema is in the pending request), action (one of the question's choices) or text for a question, named by the question's id, or continue for a checkpoint. A step's agent's question has a kind (text, confirm, choice, multi_choice or form) and takes values in that kind's shape, files, or the action decline; the status shows its options or its form's schema, its attachments and the operator's proposal, which only a person decides to give.
- ask_operator puts a person's question to the operator of a running or ended run whose looprail has one, and reflect has it look back at an ended run; each answers with what the operator wrote, and the operator never answers the run's questions on its own.
- cancel_looprail stops a run and keeps its checkpoint; resume_looprail continues a cancelled or interrupted run from that checkpoint. Interrupted runs found in the runs folder are listed by get_looprail_status and are never restarted on their own. A run another process runs, such as looprail run --detach, is reported by get_looprail_status, by its id or its run folder, but only that process can cancel, resume or answer it.
- get_looprail_capacity shows the active runs, the steps of each kind running in your home against their kind limits, and the limit slots the runs hold. A looprail's limits.*.max_parallel caps each run on its own.
- Every looprail of the project and of the home directory also has its own tool, looprail_<name>, whose arguments are the looprail's inputs: it starts a run of that file, or with run_id resumes a stopped run of it. The list changes as the looprail files do.
- get_looprail_file_spec returns the looprail file format one page at a time: with no page the index, which says what a looprail is and names every page, and with page that page, such as kinds/api. The index is the resource ` + SpecURI + `, and each page the resource ` + SpecURI + `/<page>.
- get_looprail_guide returns the guide to running and writing looprails, the same text as the resource ` + GuideURI + `.
- get_looprail_migration returns the migration guides a looprail file needs, from the spec_version it declares to the spec this looprail reads; with from and to, the guides between two versions, and with nothing, their index. Each guide is the resource ` + SpecURI + `/migrations/<version>, and each proposal ` + SpecURI + `/proposals/<NNNN>. Call it when validate_looprail names it. With file, it first says which steps are automatic for that file, and each place left by hand with its line and guide step.
- migrate_looprail makes the automatic steps for a file of an older spec major and every looprail it runs: without write it answers with the diff and the places left by hand, and changes nothing; with write true it writes each file whole or not at all, keeping a copy of a file git does not track. Ask the user before you call it with write. start_looprail refuses such a file and names this call.
- get_looprail_cli returns the looprail command line as JSON, what looprail help --json prints: each command's arguments, flags, exit codes and the shape of its --json output. With command, such as run or runs resume, only that command. Every command is the resource ` + CLIURI + `. Read it before you call a looprail command you have not used.

Read the guide before you write or change a looprail file, and validate the file after.`

type Options struct {
	Version string
	// Dir is the project folder: list_looprails looks in its
	// .agents/looprails, and relative files are relative to it.
	Dir string
	// Home holds the global scope's .agents/looprails.
	Home string
	// Global makes list_looprails list only the global scope by default.
	Global     bool
	Supervisor *supervisor.Supervisor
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
	// onTelemetryTick, when set, is called after each interval's record,
	// so a test can wait for intervals to pass instead of sleeping.
	onTelemetryTick func()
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
	b, err := lrinfo.SpecPageText(cmp.Or(page, specdoc.IndexName))
	return string(b), err
}

// SpecPageURI is the resource of one page of the spec.
func SpecPageURI(page string) string {
	if page == specdoc.IndexName {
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
	h := &handlers{o: o}
	a := &aliases{h: h}
	s := mcp.NewServer(&mcp.Implementation{Name: "looprail", Version: o.Version}, &mcp.ServerOptions{
		Instructions: instructions,
		InitializedHandler: func(context.Context, *mcp.InitializedRequest) {
			go o.Supervisor.Discover()
		},
	})
	a.s = s
	s.AddReceivingMiddleware(a.middleware)
	for i, spec := range toolSpecs() {
		spec.add(s, h, toolNames[i], spec.desc)
	}
	s.AddResource(&mcp.Resource{URI: GuideURI, Name: "looprail-guide", Description: guideDesc, MIMEType: "text/markdown"}, h.guideResource)
	s.AddResource(&mcp.Resource{URI: CLIURI, Name: "looprail-cli", Description: cliDesc + " The same text as looprail help --json.", MIMEType: "application/json"}, h.cliResource)
	for _, p := range lrinfo.SpecPages() {
		uri := SpecPageURI(p.Name)
		desc := p.Title + ": " + p.Summary + " The same text as looprail spec " + p.Name + "."
		s.AddResource(&mcp.Resource{URI: uri, Name: "looprail-file-spec/" + p.Name, Title: p.Title, Description: desc, MIMEType: "text/markdown"}, h.specResource(p.Name))
	}
	return &Server{Server: s, h: h, a: a}
}

type handlers struct {
	o Options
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

func text(parts ...string) *mcp.CallToolResult {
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
	return text(s, string(v.JSON())), nil, nil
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
	return text(b.String(), string(res.JSON())), nil, nil
}

type startIn struct {
	File        string         `json:"file" jsonschema:"the looprail file, absolute or relative to the project folder"`
	Inputs      map[string]any `json:"inputs,omitempty" jsonschema:"the looprail's static inputs; leave out to have the run ask for them"`
	Mode        string         `json:"mode,omitempty" jsonschema:"fresh starts from the first step (the default); continue resumes the latest stopped run of this file with a checkpoint, and with these inputs when they are given"`
	WaitSeconds *int           `json:"wait_seconds,omitempty" jsonschema:"once the run has started and while it is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300"`
	Unattended  bool           `json:"unattended,omitempty" jsonschema:"true when nobody will answer the run, as in CI or cron: a failure that would ask a person, a human step and an agent's ask_human question stop the run instead, and missing inputs fail it; for this start only"`
	Detail      string         `json:"detail,omitempty" jsonschema:"how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default)"`
}

const startHint = "The run goes on after this answer. Tell the user it started, show them the part under \"## Show the user\", and follow \"## Next\"."

// waitFor is how long a call waits: the default when wait_seconds is left
// out, never below zero or above supervisor.MaxWait.
func (h *handlers) waitFor(seconds *int) time.Duration {
	if seconds == nil {
		return cmp.Or(h.o.DefaultWait, defaultWait)
	}
	return min(time.Duration(max(*seconds, 0))*time.Second, supervisor.MaxWait)
}

func (h *handlers) start(ctx context.Context, req *mcp.CallToolRequest, in startIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	mode := supervisor.Fresh
	switch in.Mode {
	case "", string(supervisor.Fresh):
	case string(supervisor.Continue):
		mode = supervisor.Continue
	default:
		return nil, nil, fmt.Errorf("mode is fresh or continue, not %q", in.Mode)
	}
	if err := h.olderMajor(in.File); err != nil {
		return nil, nil, err
	}
	st, err := h.o.Supervisor.Start(ctx, h.abs(in.File), in.Inputs, mode, in.Unattended)
	if err != nil {
		return nil, nil, err
	}
	if wait := h.waitFor(in.WaitSeconds); wait > 0 {
		if all, err := h.wait(ctx, req, st.ID, wait, supervisor.WaitAny); err == nil && len(all) == 1 {
			st = all[0]
		}
	}
	res, out := runResult(st, view{detail: detail})
	// The hint goes before the trailer, which stays the answer's last block.
	last := len(res.Content) - 1
	res.Content = slices.Insert(res.Content, last, mcp.Content(&mcp.TextContent{Text: startHint}))
	return res, out, nil
}

type runIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
}

type cancelIn struct {
	RunID  string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Detail string `json:"detail,omitempty" jsonschema:"how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default)"`
}

type resumeIn struct {
	RunID      string `json:"run_id" jsonschema:"the run's id, as start_looprail or get_looprail_status gave it"`
	Unattended bool   `json:"unattended,omitempty" jsonschema:"true when nobody will answer the run, as start_looprail's unattended says; for this resume only, as a run does not keep it"`
	Detail     string `json:"detail,omitempty" jsonschema:"how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default)"`
}

func (h *handlers) resume(ctx context.Context, _ *mcp.CallToolRequest, in resumeIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	st, err := h.o.Supervisor.Resume(ctx, in.RunID, in.Unattended)
	if err != nil {
		return nil, nil, err
	}
	res, out := runResult(st, view{detail: detail})
	return res, out, nil
}

func (h *handlers) cancel(ctx context.Context, _ *mcp.CallToolRequest, in cancelIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	st, err := h.o.Supervisor.Cancel(ctx, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	res, out := runResult(st, view{detail: detail})
	return res, out, nil
}

type statusIn struct {
	RunID       string `json:"run_id,omitempty" jsonschema:"the run to report, by its id or the path of its run folder in the project's runs folder, including a run another process started, such as looprail run --detach; when left out, one line per run the server owns and per live or interrupted one it found there"`
	Step        string `json:"step,omitempty" jsonschema:"with run_id, a step of the run, such as code or single[0]/review, whose files read and edited and commands run the status lists; no step lists them when left out"`
	WaitSeconds *int   `json:"wait_seconds,omitempty" jsonschema:"when the run is running and asks for nothing, wait up to this many seconds for a change before answering: default 5, 0 answers at once, at most 300"`
	WaitFor     string `json:"wait_for,omitempty" jsonschema:"what ends the wait before wait_seconds is up: any change of the run (any, the default), a step starting or finishing or the state changing (step), the state changing (state), or a request opening or the run ending (input)"`
	Detail      string `json:"detail,omitempty" jsonschema:"how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default); with no run_id, full gives every listed run's full status in place of one line each"`
	Since       *int   `json:"since,omitempty" jsonschema:"with run_id, the cursor an earlier status of the run ended with: the answer gives the head line, the steps on one line, the steps started or finished and the requests opened or answered since then, what the run waits for and Next, at once when something already changed; a cursor the run no longer knows gives the full status"`
	State       string `json:"state,omitempty" jsonschema:"with no run_id, list only the runs in this state, such as running or needs_input, or live for every run that is awaiting_inputs, running or needs_input"`
	Limit       int    `json:"limit,omitempty" jsonschema:"with no run_id, list at most this many runs, the latest; 20 by default"`
}

func (h *handlers) status(ctx context.Context, req *mcp.CallToolRequest, in statusIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	until, err := supervisor.ParseWaitFor(in.WaitFor)
	if err != nil {
		return nil, nil, err
	}
	if in.Since != nil {
		if in.RunID == "" || *in.Since < 0 {
			return nil, nil, errors.New("since takes run_id, and the cursor an earlier status of that run ended with")
		}
		return h.since(ctx, req, in, uint64(*in.Since), until)
	}
	all, err := h.wait(ctx, req, in.RunID, h.waitFor(in.WaitSeconds), until)
	if err != nil {
		return nil, nil, err
	}
	if in.RunID != "" && len(all) == 1 {
		res, out := runResult(all[0], view{detail: detail, step: in.Step})
		return res, out, nil
	}
	if len(all) == 0 {
		return text("The server owns no runs, and found no running or interrupted run in " + h.o.Supervisor.RunsDir() + ".\n"), &StatusOutput{Runs: []RunOutput{}, Next: "There is nothing to call."}, nil
	}
	kept, more, err := filterRuns(all, in.State, in.Limit)
	if err != nil {
		return nil, nil, err
	}
	if len(kept) == 0 {
		return text(fmt.Sprintf("No run is %s.\n", in.State)), &StatusOutput{Runs: []RunOutput{}, Next: "There is nothing to call."}, nil
	}
	if in.Detail == "" {
		detail = DetailBrief
	}
	res, out := listResult(kept, detail, more)
	return res, out, nil
}

// since answers a status call with since: at once when a step or a
// request changed since the cursor, or the run no longer knows it, else
// after the wait.
func (h *handlers) since(ctx context.Context, req *mcp.CallToolRequest, in statusIn, cursor uint64, until supervisor.WaitFor) (*mcp.CallToolResult, *StatusOutput, error) {
	sup := h.o.Supervisor
	st, changes, ok, err := sup.Since(in.RunID, cursor)
	if err != nil {
		return nil, nil, err
	}
	if ok && len(changes) == 0 {
		if _, err := h.wait(ctx, req, in.RunID, h.waitFor(in.WaitSeconds), until); err != nil {
			return nil, nil, err
		}
		if st, changes, ok, err = sup.Since(in.RunID, cursor); err != nil {
			return nil, nil, err
		}
	}
	v := view{since: &cursor, changes: changes, step: in.Step}
	if !ok {
		v = view{expired: &cursor, step: in.Step}
	}
	res, out := runResult(st, v)
	return res, out, nil
}

type provideIn struct {
	RunID    string         `json:"run_id" jsonschema:"the run that waits"`
	ID       string         `json:"id,omitempty" jsonschema:"the pending request's id, such as q2; may be left out when only one request of that kind is open"`
	Inputs   map[string]any `json:"inputs,omitempty" jsonschema:"answers an inputs request: values for the input form's fields"`
	Text     *string        `json:"text,omitempty" jsonschema:"answers a question with text; with action, a note beside the choice, the feedback a retry runs the step again with or the agent is told, or the question an ask puts to the agent; with fix, the command or brief that replaces the one the operator proposed; with values, a note beside them"`
	Action   *string        `json:"action,omitempty" jsonschema:"answers a question with one of its choices, such as retry, skip, stop, feedback or ask for a failed step, or fix once the run's operator proposed a fix step, or finish or close for the operator's question of the turns it has queued once the run ended; an agent's question also takes decline, which leaves the answer to the agent"`
	Values   any            `json:"values,omitempty" jsonschema:"answers an agent's question with a value of its kind: a string for text, true or false for confirm, an option id for choice, a list of option ids for multi_choice, an object of the schema's fields for form"`
	Files    []string       `json:"files,omitempty" jsonschema:"the paths of files the answer gives an agent's question, absolute or relative to the project folder; each is copied into the run folder for the agent"`
	Continue *bool          `json:"continue,omitempty" jsonschema:"answers a checkpoint request: true continues from the checkpoint, false starts from the first step"`
	Detail   string         `json:"detail,omitempty" jsonschema:"how much of the status the answer gives: brief (the head line, the steps on one line, what the run waits for and Next), normal (without the commands that follow the run, Details and the last output) or full (every part, the default)"`
}

func (h *handlers) provide(ctx context.Context, _ *mcp.CallToolRequest, in provideIn) (*mcp.CallToolResult, *StatusOutput, error) {
	detail, err := parseDetail(in.Detail)
	if err != nil {
		return nil, nil, err
	}
	files := make([]string, len(in.Files))
	for i, f := range in.Files {
		files[i] = h.abs(f)
	}
	a := supervisor.Answer{Inputs: in.Inputs, Text: in.Text, Action: in.Action, Values: in.Values, Files: files, Continue: in.Continue}
	st, err := h.o.Supervisor.Provide(ctx, in.RunID, in.ID, a)
	if err != nil {
		return nil, nil, err
	}
	res, out := runResult(st, view{detail: detail})
	return res, out, nil
}

type eventsIn struct {
	RunID string `json:"run_id" jsonschema:"the run's id"`
	After *int   `json:"after,omitempty" jsonschema:"the cursor an earlier answer gave: the events after it, oldest first; the last events when left out"`
	Limit int    `json:"limit,omitempty" jsonschema:"how many events, 50 by default"`
}

func (h *handlers) events(_ context.Context, _ *mcp.CallToolRequest, in eventsIn) (*mcp.CallToolResult, any, error) {
	limit := in.Limit
	if limit <= 0 {
		limit = taskEvents
	}
	d, err := h.o.Supervisor.Events(in.RunID, in.After, limit)
	if err != nil {
		return nil, nil, err
	}
	return text(asJSON(d)), nil, nil
}

func (h *handlers) capacity(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
	c := h.o.Supervisor.Capacity()
	var b strings.Builder
	writeCapacity(&b, c)
	return text(b.String(), asJSON(c)), nil, nil
}

type askIn struct {
	RunID    string `json:"run_id" jsonschema:"the run whose operator to ask, running or ended, as start_looprail or get_looprail_status gave it"`
	Question string `json:"question" jsonschema:"the question to put to the run's operator, such as what is going on or why a step failed"`
}

func (h *handlers) askOperator(ctx context.Context, _ *mcp.CallToolRequest, in askIn) (*mcp.CallToolResult, any, error) {
	dir, err := h.runDir(ctx, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	answer, path, err := oprun.AskRun(ctx, dir, in.Question, h.o.Supervisor.Command())
	if err != nil {
		return nil, nil, err
	}
	return text(answer, "The answer is in "+path+". Show the user the answer above."), nil, nil
}

func (h *handlers) reflect(ctx context.Context, _ *mcp.CallToolRequest, in runIn) (*mcp.CallToolResult, any, error) {
	dir, err := h.runDir(ctx, in.RunID)
	if err != nil {
		return nil, nil, err
	}
	reflection, path, err := oprun.ReflectRun(ctx, dir, h.o.Supervisor.Command())
	if err != nil {
		return nil, nil, err
	}
	return text(reflection, "The reflection is in "+path+". "+oprun.ReflectNote+" Show the user the reflection above."), nil, nil
}

// runDir is the folder of the run the server knows by id.
func (h *handlers) runDir(ctx context.Context, id string) (string, error) {
	all, err := h.o.Supervisor.Status(ctx, id, 0)
	if err != nil {
		return "", err
	}
	if id == "" || len(all) != 1 {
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
	return text(s), nil, nil
}

func (h *handlers) guide(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
	return text(guide), nil, nil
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
	return text(s), nil, nil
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
