package parity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// ---- the MCP server of a recorded run

// mcpRunID is the id the replay gives a recorded run.
const mcpRunID = "parity-1"

// mcpOwner is the owner of the runs' processes, as the server sees it
// through its Runs interface: it knows one run, which no process of its
// own runs, and starts, stops and asks nothing.
type mcpOwner struct {
	facts   mcpserver.Facts
	changed chan struct{}
}

var errNoProcess = errors.New("the replay runs no process")

func (o *mcpOwner) Discover()       {}
func (o *mcpOwner) RunsDir() string { return "" }
func (o *mcpOwner) Start(context.Context, string, map[string]any, mcpserver.Mode, bool) (mcpserver.Facts, error) {
	return mcpserver.Facts{}, errNoProcess
}
func (o *mcpOwner) Resume(context.Context, string, bool) (mcpserver.Facts, error) {
	return mcpserver.Facts{}, errNoProcess
}
func (o *mcpOwner) Cancel(context.Context, string) (mcpserver.Facts, error) {
	return mcpserver.Facts{}, mcpserver.ErrNotRunning
}
func (o *mcpOwner) Runs(id string) ([]mcpserver.Facts, error) {
	if id != "" && id != o.facts.ID {
		return nil, mcpserver.ErrNoRun
	}
	return []mcpserver.Facts{o.facts}, nil
}
func (o *mcpOwner) Known() []mcpserver.Facts             { return []mcpserver.Facts{o.facts} }
func (o *mcpOwner) Refresh()                             {}
func (o *mcpOwner) Watching() bool                       { return false }
func (o *mcpOwner) PollEvery() time.Duration             { return time.Second }
func (o *mcpOwner) Changed() <-chan struct{}             { return o.changed }
func (o *mcpOwner) Capacity() mcpserver.Capacity         { return mcpserver.Capacity{} }
func (o *mcpOwner) CleanTitle(title string) string       { return title }
func (o *mcpOwner) DeclineCommand(dir, id string) string { return "decline " + id }
func (o *mcpOwner) AnswerCommand(dir, id, kind string, choices []string) string {
	return "answer " + id
}
func (o *mcpOwner) StepAnswerCommand(dir, id, kind string, choices []string) string {
	return "answer " + id
}
func (o *mcpOwner) CommandAnswers(dir, id string) (asked, edited, decline string) {
	return "asked " + id, "edited " + id, "decline " + id
}
func (o *mcpOwner) AskLive(context.Context, string, string, mcpserver.Sender) (string, string, bool, error) {
	return "", "", false, errNoProcess
}
func (o *mcpOwner) AskRun(context.Context, string, string) (string, string, error) {
	return "", "", errNoProcess
}
func (o *mcpOwner) Reflect(context.Context, string) (string, string, string, error) {
	return "", "", "", errNoProcess
}

// mcpClient is a client of the server, which speaks JSON-RPC on the wire
// itself, so it reads the answers as any client gets them, tasks/get too.
type mcpClient struct {
	t    *testing.T
	conn mcp.Connection
	mu   sync.Mutex
	next int64
}

// mcpSession serves the run folder dir, as the run id mcpRunID, to a
// client that declares the Tasks extension. live says a process still
// runs the run, as it did at the cut.
func mcpSession(t *testing.T, dir string, live bool) *mcpClient {
	t.Helper()
	owner := &mcpOwner{changed: make(chan struct{}), facts: mcpserver.Facts{
		ID: mcpRunID, Dir: dir, Events: dir, Live: live, Gen: 1, Started: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC),
	}}
	s := mcpserver.New(mcpserver.Options{Version: "parity", Dir: t.TempDir(), Home: t.TempDir(), Runs: owner, Log: io.Discard, DefaultWait: time.Millisecond})
	t.Cleanup(s.Close)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := ct.Connect(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		ss.Wait()
	})
	c := &mcpClient{t: t, conn: conn}
	c.call("initialize", map[string]any{
		"protocolVersion": "2025-11-25",
		"capabilities":    map[string]any{"tasks": map[string]any{}},
		"clientInfo":      map[string]any{"name": "parity", "version": "1"},
	})
	if err := conn.Write(t.Context(), &jsonrpc.Request{Method: "notifications/initialized", Params: json.RawMessage(`{}`)}); err != nil {
		t.Fatal(err)
	}
	return c
}

// send sends the request and gives its result, or its error.
func (c *mcpClient) send(method string, params any) (json.RawMessage, error) {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	id, err := jsonrpc.MakeID(float64(c.next))
	if err != nil {
		c.t.Fatal(err)
	}
	p, err := json.Marshal(params)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.conn.Write(c.t.Context(), &jsonrpc.Request{ID: id, Method: method, Params: p}); err != nil {
		c.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(c.t.Context(), 30*time.Second)
	defer cancel()
	for {
		msg, err := c.conn.Read(ctx)
		if err != nil {
			c.t.Fatalf("%s: %v", method, err)
		}
		if res, ok := msg.(*jsonrpc.Response); ok && res.ID == id {
			return res.Result, res.Error
		}
	}
}

// call is send, which fails the test on an error.
func (c *mcpClient) call(method string, params any) json.RawMessage {
	c.t.Helper()
	res, err := c.send(method, params)
	if err != nil {
		c.t.Fatalf("%s: %v", method, err)
	}
	return res
}

// tool is what the tool answers with: its data, the JSON of its
// structured content or of its first text block, or the text of its error.
func (c *mcpClient) tool(name string, args map[string]any) (data string, failed bool) {
	c.t.Helper()
	var res struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
		IsError    bool            `json:"isError"`
	}
	raw, err := c.send("tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return err.Error(), true
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		c.t.Fatalf("%s: %v", name, err)
	}
	if len(res.Structured) > 0 && string(res.Structured) != "null" && !res.IsError {
		return string(res.Structured), false
	}
	if len(res.Content) == 0 {
		c.t.Fatalf("%s answered nothing: %s", name, raw)
	}
	return res.Content[0].Text, res.IsError
}

// resource is the text of the resource uri, or the text of its error.
func (c *mcpClient) resource(uri string) (data string, failed bool) {
	c.t.Helper()
	raw, err := c.send("resources/read", map[string]any{"uri": uri})
	if err != nil {
		return err.Error(), true
	}
	var res struct {
		Contents []struct {
			Text string `json:"text"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || len(res.Contents) != 1 {
		c.t.Fatalf("read %s: %v %s", uri, err, raw)
	}
	return res.Contents[0].Text, false
}

// ---- the facts MCP gives

// mcpView is what the replay reads of a run through MCP: its status, its
// design and its trail, each as its tool answers.
type mcpView struct {
	run    mcpserver.RunOutput
	design *events.Design
	trail  []content.Record
}

func decode[T any](t *testing.T, what, data string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(data), &v); err != nil {
		t.Fatalf("%s: %v\n%s", what, err, data)
	}
	return v
}

// readMCP reads the run through its tools: get_looprail_status,
// get_looprail_design and get_looprail_trail, every record of it.
func readMCP(t *testing.T, c *mcpClient) mcpView {
	t.Helper()
	var v mcpView
	data, failed := c.tool("get_looprail_status", map[string]any{"run_id": mcpRunID, "wait_seconds": 0})
	if failed {
		t.Fatalf("get_looprail_status: %s", data)
	}
	status := decode[mcpserver.StatusOutput](t, "get_looprail_status", data)
	if len(status.Runs) != 1 {
		t.Fatalf("get_looprail_status gives %d runs", len(status.Runs))
	}
	v.run = status.Runs[0]
	if data, failed := c.tool("get_looprail_design", map[string]any{"run_id": mcpRunID}); !failed {
		d := decode[events.Design](t, "get_looprail_design", data)
		v.design = &d
	}
	after := ""
	for {
		args := map[string]any{"run_id": mcpRunID, "limit": 500}
		if after != "" {
			args["after"] = after
		}
		data, failed := c.tool("get_looprail_trail", args)
		if failed {
			break
		}
		page := decode[mcpserver.TrailOutput](t, "get_looprail_trail", data)
		v.trail = append(v.trail, page.Records...)
		if page.More == "" || page.More == after {
			break
		}
		after = page.More
	}
	return v
}

// The words of a step's state, as the TUI's steps pane and the page say
// them.
var stateWords = map[string]string{
	"": "waiting", "pending": "waiting", "running": "running", "passed": "passed",
	"failed": "failed", "skipped": "skipped", "asking": "needs input", "waiting": "waits",
}

// indexes are the indexes of a step's name, as in rollout[1].
var indexes = regexp.MustCompile(`\[\d+\]|@\d+`)

// pathOf is the path of a step's name: rollout for rollout[1], w/ci for
// w@3[0]/ci.
func pathOf(name string) string { return indexes.ReplaceAllString(name, "") }

func settled(status string) bool {
	return status == "passed" || status == "failed" || status == "skipped"
}

// mcpStep is one path of the run, as the steps pane shows a row: its
// executions, in order, and the words of its state.
type mcpStep struct {
	path  string
	execs []mcpserver.StepOutput
}

// steps are the run's paths: the design's, in its order, then any the
// status names that it does not.
func (v mcpView) steps() []mcpStep {
	var out []mcpStep
	at := map[string]int{}
	add := func(p string) {
		if _, ok := at[p]; !ok {
			at[p] = len(out)
			out = append(out, mcpStep{path: p})
		}
	}
	if v.design != nil {
		for _, d := range v.design.Steps {
			add(d.Step)
		}
	}
	for _, s := range v.run.Steps {
		p := pathOf(s.Name)
		add(p)
		out[at[p]].execs = append(out[at[p]].execs, s)
	}
	return out
}

// asks says a pending request names the step, or its item.
func (v mcpView) asks(step string, item *int) bool {
	return slices.ContainsFunc(v.run.Pending, func(r mcpserver.RequestOutput) bool {
		return r.Step != "" && r.Step == step && (item == nil || r.Item != nil && *r.Item == *item)
	})
}

// wait is the wait on a condition of the step, or its item.
func (v mcpView) wait(step string, item *int) *mcpserver.WaitOutput {
	for i, w := range v.run.Waiting {
		if w.Step == step && (item == nil && w.Item == nil || item != nil && w.Item != nil && *w.Item == *item) {
			return &v.run.Waiting[i]
		}
	}
	return nil
}

// word is the words of the state of the path s: it needs input when a
// request names it, waits on its condition when a wait does and none of
// its executions is at work, else the first of running, failed, pending,
// passed and skipped any execution is in.
func (v mcpView) word(s mcpStep) string {
	for _, r := range v.run.Pending {
		if r.Step != "" && pathOf(r.Step) == s.path {
			return stateWords["asking"]
		}
	}
	for _, w := range v.run.Waiting {
		if pathOf(w.Step) == s.path && !slices.ContainsFunc(s.execs, func(e mcpserver.StepOutput) bool {
			return e.Status == "running" && v.wait(e.Name, nil) == nil && w.Item == nil
		}) {
			if w.Until == "" {
				return stateWords["waiting"]
			}
			return stateWords["waiting"] + " on " + w.Until
		}
	}
	for _, st := range []string{"running", "failed", "pending", "passed", "skipped"} {
		if slices.ContainsFunc(s.execs, func(e mcpserver.StepOutput) bool { return e.Status == st }) {
			return stateWords[st]
		}
	}
	return stateWords[""]
}

// mcpItem is one item of a for_each step as its row shows it.
type mcpItem struct {
	label, status string
	stopped       bool
	notRun        bool
	tries         int
}

func (it mcpItem) group() string {
	switch {
	case it.notRun:
		return "notrun"
	case it.stopped:
		return "stopped"
	}
	return it.status
}

func (it mcpItem) words() string {
	switch {
	case it.notRun:
		return "not run"
	case it.stopped:
		return "stopped"
	}
	return stateWords[it.status]
}

// items are the items of the execution e of a for_each step: settled
// ones as they ended, the others running while they and their step run,
// asking when a request names them, and waiting on their condition.
func (v mcpView) items(e mcpserver.StepOutput) []mcpItem {
	var out []mcpItem
	for _, it := range e.Items {
		row := mcpItem{label: model.Label(it.Label, it.Index+1), status: it.Status, tries: it.Tries}
		if !settled(row.status) {
			row.status = "pending"
			if it.Status == "running" && e.Status == "running" {
				row.status = "running"
			}
		}
		idx := it.Index
		if v.asks(e.Name, &idx) {
			row.status = "asking"
		} else if w := v.wait(e.Name, &idx); w != nil && row.status == "running" {
			row.status = "waiting"
		}
		row.stopped = row.status == "failed" && strings.Contains(it.Error, "context canceled")
		row.notRun = row.status == "pending" && settled(e.Status)
		out = append(out, row)
	}
	return out
}

// The folding rules of the steps pane and the page: a list longer than
// eight folds what passed or waits, and puts what asks, failed, was
// stopped or runs first, in that order; a step that settled with no item
// failed or asking folds whole.
var (
	firstOrder = map[string]int{"asking": 0, "failed": 1, "stopped": 2, "running": 3, "waiting": 4}
	foldGroups = [][2]string{{"notrun", "did not run"}, {"pending", "waiting"}, {"passed", "passed"}, {"skipped", "skipped"}}
)

func itemRowsOf(name string, items []mcpItem, quiet bool) []string {
	if quiet {
		return []string{fmt.Sprintf("%s folded %d items", name, len(items))}
	}
	row := func(it mcpItem) string {
		w := it.words()
		if it.tries > 0 {
			w += fmt.Sprintf(", try %d", it.tries+1)
		}
		return name + " " + it.label + " " + w
	}
	if len(items) <= 8 {
		var out []string
		for _, it := range items {
			out = append(out, row(it))
		}
		return out
	}
	var first []mcpItem
	for _, it := range items {
		if _, ok := firstOrder[it.group()]; ok {
			first = append(first, it)
		}
	}
	slices.SortStableFunc(first, func(a, b mcpItem) int { return firstOrder[a.group()] - firstOrder[b.group()] })
	var out []string
	for _, it := range first {
		out = append(out, row(it))
	}
	for _, g := range foldGroups {
		n := 0
		for _, it := range items {
			if it.group() == g[0] {
				n++
			}
		}
		if n > 0 {
			out = append(out, fmt.Sprintf("%s folded %d %s", name, n, g[1]))
		}
	}
	return out
}

// choiceWords are the words of a failure's choice, as the page's button
// and the TUI's list say them.
func choiceWords(c string, r mcpserver.RequestOutput) string {
	name := r.Step
	if r.Item != nil {
		name += "[" + strconv.Itoa(*r.Item) + "]"
	}
	switch c {
	case "retry":
		return "Retry " + name
	case "fix":
		n := 1
		if r.Failure != nil && r.Failure.Operator != nil && r.Failure.Operator.Fix != nil {
			n = r.Failure.Operator.Fix.Number
		}
		return "Run fix-" + strconv.Itoa(n)
	case "skip":
		return "Skip"
	case "stop":
		return "Stop the run"
	case "feedback":
		return "Feedback"
	case "ask":
		return "Ask the agent"
	case "":
		return ""
	}
	return strings.ToUpper(c[:1]) + c[1:]
}

func requestName(r mcpserver.RequestOutput) string {
	if r.Item != nil {
		return fmt.Sprintf("%s[%d]", r.Step, *r.Item)
	}
	return r.Step
}

// mcpReaders read each fact off what MCP gives of the run, in the words
// the TUI and the page say it in.
var mcpReaders = map[string]func(v mcpView) []string{
	// The run's state, as the pill says it: how a run that ended ended,
	// pausing or paused, waiting while every step waits, starting before
	// its first step, or running.
	"run": func(v mcpView) []string {
		switch st := v.run.State; {
		case st == "passed" || st == "failed" || st == "cancelled" || st == "interrupted":
			return []string{st}
		case v.run.Pause != "":
			return []string{v.run.Pause}
		case st == "waiting":
			return []string{"waiting"}
		case v.run.Starting:
			return []string{"starting"}
		}
		return []string{"running"}
	},
	"steps": func(v mcpView) []string {
		var out []string
		for _, s := range v.steps() {
			out = append(out, s.path[strings.LastIndex(s.path, "/")+1:]+" "+v.word(s))
		}
		return out
	},
	"counts": func(v mcpView) []string {
		var out []string
		for _, s := range v.steps() {
			if len(s.execs) == 0 {
				continue
			}
			name := s.path[strings.LastIndex(s.path, "/")+1:]
			if len(s.execs) > 1 {
				out = append(out, fmt.Sprintf("%s %d executions", name, len(s.execs)))
			}
			switch e := s.execs[len(s.execs)-1]; {
			case len(e.Retries) > 0:
				out = append(out, fmt.Sprintf("%s retry %d", name, len(e.Retries)))
			case e.Loops > 1:
				out = append(out, fmt.Sprintf("%s run %d", name, e.Loops))
			}
		}
		return out
	},
	"items": func(v mcpView) []string {
		var out []string
		for _, s := range v.steps() {
			name := s.path[strings.LastIndex(s.path, "/")+1:]
			for _, e := range s.execs {
				if e.Status == "pending" || len(e.Items) == 0 {
					continue
				}
				items := v.items(e)
				quiet := settled(e.Status) && !slices.ContainsFunc(items, func(it mcpItem) bool { return it.group() == "failed" || it.group() == "asking" })
				out = append(out, itemRowsOf(name, items, quiet)...)
			}
		}
		return out
	},
	// The requests the box names: a failure or a question by its step, the
	// operator's queued turns, the inputs, the checkpoint, the proceed and
	// the confirmation. The offer to update the files is migrate's, and the
	// operator's command has no step.
	"requests": func(v mcpView) []string {
		var out []string
		for _, r := range v.run.Pending {
			switch {
			case r.Kind == "migrate":
			case r.Kind != "question":
				out = append(out, r.Kind)
			case r.Failure != nil:
				out = append(out, "failure "+requestName(r))
			case r.About == events.AboutOperatorQueue:
				out = append(out, "operator")
			case r.Command != nil:
			default:
				out = append(out, "question "+requestName(r))
			}
		}
		return out
	},
	// The open typed question: its kind, the ids of its options in the
	// order they show, under each group's heading, and proposal when the
	// operator proposes an answer.
	"asks": func(v mcpView) []string {
		for _, r := range v.run.Pending {
			if r.QuestionKind == "" {
				continue
			}
			words := []string{r.QuestionKind}
			if r.QuestionKind == "choice" || r.QuestionKind == "multi_choice" {
				var groups []string
				for _, o := range r.Options {
					if !slices.Contains(groups, o.Group) {
						groups = append(groups, o.Group)
					}
				}
				for _, g := range groups {
					for _, o := range r.Options {
						if o.Group == g {
							words = append(words, o.ID)
						}
					}
				}
			}
			if r.Proposal != nil {
				words = append(words, "proposal")
			}
			return []string{strings.Join(words, " ")}
		}
		return nil
	},
	// The offer to update the files: each file with its counts and what
	// runs it, each place left by hand with where it is and its guide step,
	// and each choice, sorted.
	"migrate": func(v mcpView) []string {
		for _, r := range v.run.Pending {
			if r.Kind != "migrate" || r.Migrate == nil {
				continue
			}
			var files, places, choices []string
			for _, f := range r.Migrate.Files {
				by := "the looprail"
				if f.Step != "" {
					by = "run by step " + f.Step
				}
				files = append(files, "file "+f.Path+": "+f.Counts()+", "+by)
				for _, pl := range f.Places {
					var at []string
					if pl.Line > 0 {
						at = append(at, fmt.Sprintf("line %d", pl.Line))
					}
					if pl.Field != "" {
						at = append(at, pl.Field)
					}
					places = append(places, "place "+f.Path+" "+cmpOr(strings.Join(at, ", "), "anywhere")+": guide step "+pl.Fix)
				}
			}
			for _, a := range r.Migrate.Actions() {
				choices = append(choices, "choice "+a.Label)
			}
			slices.Sort(choices)
			return slices.Concat(files, places, choices)
		}
		return nil
	},
	"choices": func(v mcpView) []string {
		for _, r := range v.run.Pending {
			if r.Failure == nil {
				continue
			}
			var out []string
			for _, c := range r.Choices {
				out = append(out, choiceWords(c, r))
			}
			return out
		}
		return nil
	},
	// The runs of steps the trail has records of, once each, sorted.
	"trail": func(v mcpView) []string {
		var out []string
		for _, r := range v.trail {
			if r.Step == "" || r.Loop == 0 {
				continue
			}
			name := r.Step
			if r.Item != nil {
				name += "[" + strconv.Itoa(*r.Item) + "]"
			}
			if s := name + " run " + strconv.Itoa(r.Loop); !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		slices.Sort(out)
		return out
	},
}

// mcpFacts are the facts of each element MCP shows, as mcpReaders read
// them off the run.
func mcpFacts(v mcpView, els []element) shown {
	out := shown{}
	for _, e := range els {
		out[e.Web] = map[string][]string{}
		for _, f := range e.Facts {
			out[e.Web][f] = mcpReaders[f](v)
		}
	}
	return out
}

// mcpDifferences says, for each element and fact, where MCP and the TUI
// show it differently: the first row they differ at, and both lists.
func mcpDifferences(els []element, got, screen shown) []string {
	var out []string
	for _, e := range els {
		for _, f := range e.Facts {
			m, s := got[e.Web][f], screen[e.Pane][f]
			if slices.Equal(m, s) {
				continue
			}
			i := 0
			for i < len(m) && i < len(s) && m[i] == s[i] {
				i++
			}
			at := func(l []string) string {
				if i < len(l) {
					return fmt.Sprintf("%q", l[i])
				}
				return "nothing"
			}
			out = append(out, fmt.Sprintf("data-el=%q, as MCP's %s shows it, and the TUI's %s pane differ on %s at row %d: MCP shows %s, the TUI %s\n  MCP:     %q\n  the TUI: %q",
				e.Web, splitNames(e.MCP)[0], e.Pane, f, i+1, at(m), at(s), m, s))
		}
	}
	return out
}

// mcpCompared are the elements whose facts the replay compares, of those
// MCP shows.
func mcpCompared(t *testing.T) []element {
	t.Helper()
	var out []element
	for _, e := range compared(t) {
		if e.MCP != "" {
			out = append(out, e)
		}
	}
	return out
}

// ---- each tool, its resource and the task

// relative are the fields of an answer that say how long ago, from the
// moment of the answer: two answers a moment apart may differ in them.
var relative = []string{"elapsed", "waited", "timeout_left", "estimate"}

// sameJSON says whether a and b are the same JSON, but for relative.
func sameJSON(a, b string) bool {
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return a == b
	}
	return reflect.DeepEqual(dropRelative(x), dropRelative(y))
}

func dropRelative(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			if slices.Contains(relative, k) {
				delete(v, k)
				continue
			}
			v[k] = dropRelative(e)
		}
	case []any:
		for i, e := range v {
			v[i] = dropRelative(e)
		}
	}
	return v
}

// toolResource is a tool, with its arguments, and the resource that gives
// the same answer.
type toolResource struct {
	tool string
	args map[string]any
	uri  string
}

// pairs are each tool of a run and its resource, for the run v: the whole
// run and each of its parts, each open request and each step.
func pairs(v mcpView) []toolResource {
	run := mcpserver.RunURI + mcpRunID
	args := func(kv ...any) map[string]any {
		out := map[string]any{"run_id": mcpRunID}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}
	out := []toolResource{
		{"get_looprail_status", args("wait_seconds", 0), run},
		{"get_looprail_design", args(), run + "/design"},
		{"get_looprail_steps", args(), run + "/steps"},
		{"get_looprail_requests", args(), run + "/requests"},
		{"get_looprail_state", args(), run + "/state"},
		{"get_looprail_operator", args(), run + "/operator"},
		{"get_looprail_trail", args(), run + "/trail"},
		{"get_looprail_limits", args(), run + "/limits"},
		{"get_looprail_inputs", args(), run + "/inputs"},
		{mcpserver.EventsTool, args(), run + "/events"},
	}
	for _, r := range v.run.Pending {
		out = append(out, toolResource{"get_looprail_requests", args("id", r.ID), run + "/requests/" + r.ID})
	}
	for _, s := range v.run.Steps {
		out = append(out, toolResource{"get_looprail_steps", args("step", s.Name), run + "/steps/" + s.Name})
	}
	return out
}

// toolsAndResources says where a tool's answer differs from its
// resource's, and where the run in the task's _meta differs from the run's
// resource.
func toolsAndResources(c *mcpClient, v mcpView) []string {
	var out []string
	for _, p := range pairs(v) {
		tool, toolFailed := c.tool(p.tool, p.args)
		res, resFailed := c.resource(p.uri)
		switch {
		case toolFailed != resFailed:
			out = append(out, fmt.Sprintf("%s %v answers %s, failed %v; %s gives %s, failed %v", p.tool, p.args, tool, toolFailed, p.uri, res, resFailed))
		case !toolFailed && !sameJSON(tool, res):
			out = append(out, fmt.Sprintf("%s %v answers\n%s\n%s gives\n%s", p.tool, p.args, tool, p.uri, res))
		}
	}
	raw := c.call("tasks/get", map[string]any{"taskId": mcpRunID})
	var task struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	if err := json.Unmarshal(raw, &task); err != nil {
		return append(out, fmt.Sprintf("tasks/get: %v %s", err, raw))
	}
	run, _ := c.resource(mcpserver.RunURI + mcpRunID)
	if got := string(task.Meta[mcpserver.MetaRun]); !sameJSON(got, run) {
		out = append(out, fmt.Sprintf("the run in the _meta of tasks/get is\n%s\n%s%s gives\n%s", got, mcpserver.RunURI, mcpRunID, run))
	}
	return out
}

// ended says the lines hold the run's done event.
func ended(t *testing.T, lines [][]byte) bool {
	t.Helper()
	for _, raw := range lines {
		l, err := events.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := l.Value.(*events.Done); ok {
			return true
		}
	}
	return false
}

// Each recorded run, replayed into the model the MCP server follows and
// read through its tools at each stop, shows the facts the TUI shows of
// it, element by element; at each stop each tool answers what its
// resource gives, and the run in a task's _meta is the run's resource.
func TestMCPShowsTheSameFactsAsTheTUI(t *testing.T) {
	els := mcpCompared(t)
	names := fixtureNames(t)
	if len(names) < 3 {
		t.Fatalf("testdata holds %d recorded runs, want at least 3", len(names))
	}
	for _, fixture := range names {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			lines := eventLines(t, fixture)
			for _, c := range cuts(t, lines) {
				t.Run(c.name, func(t *testing.T) {
					dir := runFolder(t, fixture, lines, c)
					screen := screenFacts(t, dir, els)
					client := mcpSession(t, dir, !ended(t, lines[:c.lines]))
					v := readMCP(t, client)
					if c.form && !slices.Contains(screen["requests"]["requests"], model.KindAuthorize) {
						t.Errorf("the sign-in form shows as no request: the TUI %q", screen["requests"]["requests"])
					}
					for _, d := range mcpDifferences(els, mcpFacts(v, els), screen) {
						t.Error(d)
					}
					for _, d := range toolsAndResources(client, v) {
						t.Error(d)
					}
				})
			}
		})
	}
}

// A projection that reports a step's state otherwise than the TUI fails,
// naming the element, the tool and the fact.
func TestMCPDifferencesNameTheElementAndTheFact(t *testing.T) {
	els := []element{{Web: "line", Pane: "steps", Facts: []string{"steps"}, shownBy: shownBy{MCP: "get_looprail_steps"}}}
	v := mcpView{run: mcpserver.RunOutput{Steps: []mcpserver.StepOutput{{Name: "build", Status: "passed"}, {Name: "test", Status: "passed"}}}}
	screen := shown{"steps": {"steps": {"build passed", "test failed"}}}
	got := mcpDifferences(els, mcpFacts(v, els), screen)
	want := `data-el="line", as MCP's get_looprail_steps shows it, and the TUI's steps pane differ on steps at row 2: MCP shows "test passed", the TUI "test failed"`
	if len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Errorf("differences %q, want one that starts %q", got, want)
	}
}
