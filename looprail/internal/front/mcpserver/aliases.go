package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

// AliasPrefix starts the name of every looprail's own tool, so an alias
// never takes a built-in tool's name.
const AliasPrefix = "looprail_"

const defaultRescan = 2 * time.Second

var unsafeToolRune = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

const maxToolName = 128

// AliasName is the tool name of the looprail called name. A name with no
// character a tool name can use, or one too long for a tool name, ends in
// a hash of the whole name instead, so two names never share a tool.
func AliasName(name string) string {
	safe := strings.Trim(unsafeToolRune.ReplaceAllString(name, "_"), "_")
	if safe != "" && len(AliasPrefix)+len(safe) <= maxToolName {
		return AliasPrefix + safe
	}
	sum := sha256.Sum256([]byte(name))
	tail := hex.EncodeToString(sum[:6])
	if safe == "" {
		return AliasPrefix + tail
	}
	keep := maxToolName - len(AliasPrefix) - len(tail) - 1
	return AliasPrefix + strings.TrimRight(safe[:keep], "_") + "_" + tail
}

type alias struct {
	tool     *mcp.Tool
	file     string
	looprail string
	// shown is the tool as the client sees it, to tell an edit that changes
	// nothing from one that does.
	shown string
}

// aliases keeps one tool per looprail of the server's scopes, and rescans
// the looprail folders when they change.
type aliases struct {
	h     *handlers
	s     *mcp.Server
	mu    sync.Mutex
	stamp string
	tools map[string]alias
	// known is tools as of the last sync, read without waiting for one.
	known atomic.Pointer[map[string]alias]
	watch sync.Once
}

// has tells whether the server has the looprail tool name, as of the last
// rescan.
func (a *aliases) has(name string) bool {
	tools := a.known.Load()
	if tools == nil {
		return false
	}
	_, ok := (*tools)[name]
	return ok
}

func (a *aliases) folders() []string {
	if a.h.o.Global {
		return []string{catalog.LooprailsDir(a.h.o.Home)}
	}
	return []string{catalog.LooprailsDir(a.h.o.Dir), catalog.LooprailsDir(a.h.o.Home)}
}

// fingerprint changes when a looprail file in the folders is added,
// removed or written.
func (a *aliases) fingerprint() string {
	var b strings.Builder
	for _, dir := range a.folders() {
		files, _ := catalog.Files(dir)
		fmt.Fprintf(&b, "%s:%d\n", dir, len(files))
		for _, f := range files {
			if st, err := os.Stat(f); err == nil {
				fmt.Fprintf(&b, "%s %d %d\n", f, st.Size(), st.ModTime().UnixNano())
			}
		}
	}
	return b.String()
}

// sync registers the tools the looprail folders call for and removes the
// others. It loads the looprails again only when the folders changed.
func (a *aliases) sync() {
	a.mu.Lock()
	defer a.mu.Unlock()
	stamp := a.fingerprint()
	if stamp == a.stamp && a.tools != nil {
		return
	}
	a.stamp = stamp
	res, err := catalog.List(a.h.o.Dir, a.h.o.Home, a.h.o.Global)
	if err != nil {
		a.h.logf("looprail: mcp: cannot list the looprails for their tools: %v\n", err)
		return
	}
	want := map[string]alias{}
	// held is the file that holds each tool name, a file that does not
	// load included, so it still shadows another scope's file of its name.
	held := map[string]string{}
	for _, l := range res.Looprails {
		name := AliasName(l.Name)
		if prev, taken := held[name]; taken {
			a.h.logf("looprail: mcp: %s is the tool of %s, so %s has none\n", name, prev, l.File)
			continue
		}
		held[name] = l.File
		if l.Errors != nil {
			a.h.logf("looprail: mcp: %s is not valid, so it has no tool: %s\n", l.File, errorSummary(l.Errors))
			continue
		}
		if slices.Contains(toolNames, name) {
			continue
		}
		if slices.ContainsFunc(l.Inputs, func(f events.Field) bool { return f.Name == "run_id" }) {
			a.h.logf("looprail: mcp: %s has an input called run_id, which its tool keeps for resuming, so it has no tool\n", l.File)
			continue
		}
		want[name] = newAlias(name, l)
	}
	var gone []string
	for name := range a.tools {
		if _, ok := want[name]; !ok {
			gone = append(gone, name)
		}
	}
	if len(gone) > 0 {
		a.s.RemoveTools(gone...)
	}
	for name, al := range want {
		if old, ok := a.tools[name]; ok && old.shown == al.shown && old.file == al.file {
			continue
		}
		a.s.AddTool(al.tool, a.handler(al))
	}
	a.tools = want
	a.known.Store(&want)
}

// watchFolders rescans the looprail folders every interval until the
// server has no session left.
func (a *aliases) watchFolders() {
	every := a.h.o.RescanEvery
	if every <= 0 {
		every = defaultRescan
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		live := false
		for range a.s.Sessions() {
			live = true
		}
		if !live {
			return
		}
		a.sync()
	}
}

// middleware starts the watch on the client's first request, since a
// client on the stateless protocol never sends initialized, and rescans
// before the client lists the tools or calls an alias, so neither is ever
// older than the folders.
func (a *aliases) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		a.watch.Do(func() { go a.watchFolders() })
		switch method {
		case "tools/list":
			a.sync()
		case "tools/call":
			if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && strings.HasPrefix(p.Name, AliasPrefix) {
				a.sync()
			}
		}
		return next(ctx, method, req)
	}
}

func errorSummary(errs []catalog.LoadError) string {
	parts := make([]string, len(errs))
	for i, e := range errs {
		parts[i] = e.Message
		if e.Field != "" {
			parts[i] = e.Field + ": " + e.Message
		}
	}
	return strings.Join(parts, "; ")
}

func newAlias(name string, l catalog.Listed) alias {
	desc := l.Description
	if desc != "" {
		desc += "\n\n"
	}
	desc += fmt.Sprintf("Runs the looprail %s (%s, %s). Without run_id this is start_looprail with that file and these inputs; with run_id it is resume_looprail for that run, which must be a run of this looprail.", l.Name, l.Scope, l.File)
	tool := &mcp.Tool{Name: name, Title: l.Name, Description: desc, InputSchema: inputSchema(l.Inputs)}
	b, _ := json.Marshal(tool)
	return alias{tool: tool, file: l.File, looprail: l.Name, shown: string(b)}
}

// inputSchema is the JSON Schema of a looprail's static inputs, each as its
// schema is written with the input's description and default beside it, and
// the alias's own run_id.
func inputSchema(fields []events.Field) map[string]any {
	props := map[string]any{
		"run_id": map[string]any{"type": "string", "description": "resume this stopped run of the looprail from its checkpoint instead of starting one; leave the inputs out"},
	}
	var required []string
	for _, f := range fields {
		// A copy, so the field's own table stays as it is.
		p := make(map[string]any, len(f.Schema)+2)
		for k, v := range f.Schema {
			p[k] = v
		}
		if f.Description != "" {
			p["description"] = f.Description
		}
		if f.Default != nil {
			p["default"] = f.Default
		} else {
			required = append(required, f.Name)
		}
		props[f.Name] = p
	}
	// if/then/else rather than oneOf: some clients, such as the Anthropic
	// API, refuse oneOf, anyOf and allOf at the top of a tool's schema.
	schema := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
		"if":                   map[string]any{"required": []string{"run_id"}},
		"then":                 map[string]any{"maxProperties": 1},
	}
	if len(required) > 0 {
		schema["else"] = map[string]any{"required": required}
	}
	return schema
}

func (a *aliases) handler(al alias) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := a.call(ctx, req, al, req.Params.Arguments)
		if err != nil {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil
		}
		return res, nil
	}
}

// call answers as start_looprail or resume_looprail would, structured
// content included, which marks it as a status answer for extConn.
func (a *aliases) call(ctx context.Context, req *mcp.CallToolRequest, al alias, raw json.RawMessage) (*mcp.CallToolResult, error) {
	res, out, err := a.run(ctx, req, al, raw)
	if res != nil && out != nil {
		res.StructuredContent = out
	}
	return res, err
}

func (a *aliases) run(ctx context.Context, req *mcp.CallToolRequest, al alias, raw json.RawMessage) (*mcp.CallToolResult, *StatusOutput, error) {
	args := map[string]any{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, nil, fmt.Errorf("the arguments are not a JSON object: %w", err)
		}
	}
	id, resume := args["run_id"]
	if !resume {
		return a.h.start(ctx, req, startIn{File: al.file, Inputs: args})
	}
	runID, ok := id.(string)
	if !ok || runID == "" {
		return nil, nil, errors.New("run_id is the id of a run, as a string")
	}
	if len(args) > 1 {
		return nil, nil, errors.New("run_id resumes a run with the inputs it started with; leave the inputs out")
	}
	rv, err := a.h.t.one(runID)
	if err != nil {
		return nil, nil, err
	}
	if filepath.Clean(rv.facts.File) != filepath.Clean(al.file) {
		return nil, nil, fmt.Errorf("run %s is a run of %s, not of %s; resume it with %s or resume_looprail", runID, runOf(rv), al.looprail, aliasHint(rv))
	}
	return a.h.resume(ctx, nil, resumeIn{RunID: runID})
}

func runOf(rv runView) string {
	name, file := looprailName(rv), rv.facts.File
	switch {
	case name != "" && file != "":
		return fmt.Sprintf("%s (%s)", name, file)
	case name != "":
		return name
	case file != "":
		return file
	}
	return "an unknown looprail"
}

func aliasHint(rv runView) string {
	if looprailName(rv) == "" {
		return "its looprail's tool"
	}
	return AliasName(looprailName(rv))
}

// looprailName is the name of the looprail rv runs, as its design says,
// empty before it came.
func looprailName(rv runView) string {
	if rv.m.Design == nil {
		return ""
	}
	return rv.m.Design.Looprail
}
