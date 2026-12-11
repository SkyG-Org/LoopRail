package mcpserver

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The optional layers a client turns on by declaring them: the Tasks
// extension, as capabilities.tasks or as this extension, and the App UI
// extension.
const (
	TasksExtension = "io.modelcontextprotocol/tasks"
	UIExtension    = "io.modelcontextprotocol/ui"
)

const (
	metaClientCapabilities = "io.modelcontextprotocol/clientCapabilities"
	metaClientInfo         = "io.modelcontextprotocol/clientInfo"
)

// Server is looprail's MCP server: the SDK's server, with the Tasks and App
// UI layers on each connection whose client declares them. A client that
// declares neither sees only the SDK's server, and a notifications/message
// when a run needs a person or fails.
type Server struct {
	*mcp.Server
	h *handlers
	a *aliases
}

func (s *Server) Connect(ctx context.Context, t mcp.Transport, opts *mcp.ServerSessionOptions) (*mcp.ServerSession, error) {
	return s.Server.Connect(ctx, &extTransport{t: t, h: s.h, a: s.a}, opts)
}

func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	return s.Server.Run(ctx, &extTransport{t: t, h: s.h, a: s.a})
}

type extTransport struct {
	t mcp.Transport
	h *handlers
	a *aliases
}

func (t *extTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := t.t.Connect(ctx)
	if err != nil {
		return nil, err
	}
	c := &extConn{Connection: conn, h: t.h, extend: map[jsonrpc.ID]string{}, calls: map[jsonrpc.ID]context.CancelFunc{}, listens: map[jsonrpc.ID]bool{},
		usage: newUsage(t.a, t.h.o.TelemetryEvery, t.h.o.onTelemetryTick)}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	t.h.connected(c, true)
	return c, nil
}

// extConn serves the layers on one connection: it answers their methods
// itself, and adds to the SDK's answers what the layers add to them.
type extConn struct {
	mcp.Connection
	h      *handlers
	ctx    context.Context
	cancel context.CancelFunc
	watch  sync.Once
	// usage counts the session's calls for telemetry. It only reads what
	// passes, and never changes an answer.
	usage *usage

	mu    sync.Mutex
	tasks bool
	ui    bool
	// textOnly is set for a client that shows the model and the user every
	// content block as it is, so the JSON copy of an answer is noise there.
	textOnly bool
	// oldProtocol is set for a client that asked for a protocol version
	// from before structured content, 2025-06-18.
	oldProtocol bool
	// logLevel is the level the client last set with logging/setLevel, or
	// empty while it has set none.
	logLevel string
	// extend holds the calls whose answer the layers add to, by method.
	extend map[jsonrpc.ID]string
	// calls cancels each call a layer is answering, by its id, when the
	// client sends notifications/cancelled for it.
	calls map[jsonrpc.ID]context.CancelFunc
	// initialized is set once the server answered the session's initialize,
	// and listens holds the subscriptions/listen streams that opted in to
	// notifications/resources/list_changed, by their id.
	initialized bool
	listens     map[jsonrpc.ID]bool
}

// Close ends the session, once every call it was answering is done.
func (c *extConn) Close() error {
	c.cancel()
	c.h.connected(c, false)
	err := c.Connection.Close()
	c.usage.end()
	return err
}

func (c *extConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	for {
		msg, err := c.Connection.Read(ctx)
		if err != nil {
			return msg, err
		}
		req, ok := msg.(*jsonrpc.Request)
		if !ok || !c.take(req) {
			return msg, nil
		}
	}
}

// take answers req when it is a layer's own, and notes the calls whose
// answer a layer adds to.
func (c *extConn) take(req *jsonrpc.Request) bool {
	c.declared(req.Params)
	c.client(req.Params)
	if req.Method == "notifications/cancelled" {
		// The SDK still sees it, for the calls it answers itself.
		c.cancelCall(req.Params)
	}
	if req.Method == "subscriptions/listen" && req.IsCall() {
		c.listen(req)
	}
	if !req.IsCall() {
		return false
	}
	c.mu.Lock()
	tasks, ui := c.tasks, c.ui
	c.mu.Unlock()
	c.usage.request(req)
	switch req.Method {
	case "initialize", "server/discover", "tools/list", "resources/list", "tools/call":
		c.mu.Lock()
		if req.Method == "initialize" {
			c.oldProtocol = protocolOf(req.Params) < structuredSince
		}
		c.extend[req.ID] = req.Method
		c.mu.Unlock()
		return false
	case "tasks/get", "tasks/list", "tasks/cancel", "tasks/result":
		if !tasks {
			return false
		}
		c.watchRuns()
		c.answer(req, c.taskCall)
		return true
	case "logging/setLevel":
		// The SDK still answers it.
		c.setLevel(req.Params)
		return false
	case "resources/read":
		if !ui || !strings.HasPrefix(uriOf(req.Params), appScheme) {
			return false
		}
		c.answer(req, c.readApp)
		return true
	}
	return false
}

// structuredSince is the protocol version that brought structured content.
const structuredSince = "2025-06-18"

// plain says the client gets no structured content and no output schema:
// one that asked for an older protocol, or one that shows the model and
// the user only structured content when an answer has it, unless it
// declares the App UI extension. It must be called with c.mu held.
func (c *extConn) plain() bool {
	return c.oldProtocol || c.textOnly && !c.ui
}

// setLevel notes the level logging/setLevel's params set, when it is one
// of the MCP log levels.
func (c *extConn) setLevel(params json.RawMessage) {
	var p struct {
		Level string `json:"level"`
	}
	if json.Unmarshal(params, &p) != nil || !slices.Contains(logLevels, p.Level) {
		return
	}
	c.mu.Lock()
	c.logLevel = p.Level
	c.mu.Unlock()
}

// logs says the client gets a log message at level: one it set with
// logging/setLevel or above, or warning and above while it has set none.
// It must be called with c.mu held.
func (c *extConn) logs(level string) bool {
	return level != "" && slices.Index(logLevels, level) >= slices.Index(logLevels, cmp.Or(c.logLevel, defaultLogLevel))
}

// protocolOf is the protocol version initialize's params ask for.
func protocolOf(params json.RawMessage) string {
	var p struct {
		Version string `json:"protocolVersion"`
	}
	json.Unmarshal(params, &p)
	return p.Version
}

// declared turns a layer on once the client's capabilities, in initialize
// or in a request's _meta, declare it.
func (c *extConn) declared(params json.RawMessage) {
	if !bytes.Contains(params, []byte("apabilities")) {
		return
	}
	var p struct {
		Capabilities json.RawMessage            `json:"capabilities"`
		Meta         map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	for _, raw := range []json.RawMessage{p.Capabilities, p.Meta[metaClientCapabilities]} {
		var caps struct {
			Tasks      json.RawMessage            `json:"tasks"`
			Extensions map[string]json.RawMessage `json:"extensions"`
		}
		if len(raw) == 0 || json.Unmarshal(raw, &caps) != nil {
			continue
		}
		c.mu.Lock()
		c.tasks = c.tasks || isSet(caps.Tasks) || isSet(caps.Extensions[TasksExtension])
		c.ui = c.ui || isSet(caps.Extensions[UIExtension])
		c.mu.Unlock()
	}
}

// textOnlyClients name the clients that put every text block of an answer
// in front of the model and the user, and draw none of them. Each gets a
// status answer's data as its JSON block, and the hint and machine line
// beside it: Claude Code shows only structuredContent when an answer has
// it, and pi shows the model only the content, and its looprail extension
// reads a status from the JSON block.
var textOnlyClients = map[string]bool{"claude-code": true, "pi": true}

// client notes the client's name, from initialize or from a request's _meta.
func (c *extConn) client(params json.RawMessage) {
	if !bytes.Contains(params, []byte("lientInfo")) {
		return
	}
	type info struct {
		Name string `json:"name"`
	}
	var p struct {
		ClientInfo *info                      `json:"clientInfo"`
		Meta       map[string]json.RawMessage `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	if p.ClientInfo == nil {
		p.ClientInfo = &info{}
		if json.Unmarshal(p.Meta[metaClientInfo], p.ClientInfo) != nil {
			return
		}
	}
	c.mu.Lock()
	c.textOnly = textOnlyClients[p.ClientInfo.Name]
	c.mu.Unlock()
	c.usage.named(p.ClientInfo.Name)
}

// toolResult makes a tool's answer carry its data once for the client. A
// status answer is the only one with a top-level structuredContent, and its
// first text block holds the same data: a plain client keeps only that
// block, an App UI client keeps both, as the App reads the block, and any
// other client keeps only the structured content its outputSchema declares.
// Another answer's JSON blocks copy its text, and a text-only client that
// does not declare the App UI extension gets none of them.
func toolResult(raw json.RawMessage, plain, textOnly, ui bool) (json.RawMessage, error) {
	if !textOnly && !bytes.Contains(raw, []byte(`"structuredContent"`)) {
		// Not a status answer, and nothing to drop.
		return raw, nil
	}
	var res map[string]json.RawMessage
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	data, status := res["structuredContent"]
	status = status && string(data) != "null"
	switch {
	case status && plain:
		delete(res, "structuredContent")
		return json.Marshal(res)
	case status && ui, !status && !textOnly:
		return raw, nil
	}
	// The structured content is a status answer's data even when its JSON
	// block was all its content, as for an empty listing.
	content, err := dropJSON(res["content"], status)
	if err != nil || content == nil {
		return raw, err
	}
	res["content"] = content
	return json.Marshal(res)
}

// dropJSON is content without its text blocks that hold only a JSON object,
// or nil when it has none, or nothing else and not mayEmpty.
func dropJSON(raw json.RawMessage, mayEmpty bool) (json.RawMessage, error) {
	var content []map[string]any
	if err := json.Unmarshal(raw, &content); err != nil {
		return nil, err
	}
	kept := content[:0:0]
	for _, block := range content {
		if s, _ := block["text"].(string); block["type"] == "text" && isJSONObject(s) {
			continue
		}
		kept = append(kept, block)
	}
	if len(kept) == 0 && !mayEmpty || len(kept) == len(content) {
		return nil, nil
	}
	// kept is never nil here, so it is [] when it is empty.
	return json.Marshal(kept)
}

func isJSONObject(s string) bool {
	s = strings.TrimSpace(s)
	return strings.HasPrefix(s, "{") && json.Valid([]byte(s))
}

func isSet(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null" && string(raw) != "false"
}

func (c *extConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	resp, ok := msg.(*jsonrpc.Response)
	if !ok {
		return c.Connection.Write(ctx, msg)
	}
	// A listen stream ends with its answer.
	c.unlisten(resp.ID)
	c.mu.Lock()
	method, extend := c.extend[resp.ID]
	delete(c.extend, resp.ID)
	tasks, ui, plain, textOnly := c.tasks, c.ui, c.plain(), c.textOnly
	c.mu.Unlock()
	switch {
	case !extend || resp.Error != nil:
	case method == "tools/call":
		if res, err := toolResult(resp.Result, plain, textOnly && !ui, ui); err == nil {
			resp.Result = res
		}
	case tasks || ui || plain && method == "tools/list":
		if res, err := c.extendResult(method, resp.Result, tasks, ui, plain); err == nil {
			resp.Result = res
		}
	}
	// The answer is counted before it is sent: a client that ends the
	// session as soon as it has the answer would otherwise end it, and
	// record the session's counts, before this call is in them.
	c.usage.answered(resp)
	err := c.Connection.Write(ctx, msg)
	if method == "initialize" || method == "server/discover" {
		if method == "initialize" && resp.Error == nil && err == nil {
			c.mu.Lock()
			c.initialized = true
			c.mu.Unlock()
		}
		c.watchRuns()
	}
	return err
}

func (c *extConn) extendResult(method string, raw json.RawMessage, tasks, ui, plain bool) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var res map[string]any
	if err := dec.Decode(&res); err != nil || res == nil {
		return nil, errors.New("not an object")
	}
	switch method {
	case "initialize", "server/discover":
		caps, _ := res["capabilities"].(map[string]any)
		if caps == nil {
			caps = map[string]any{}
			res["capabilities"] = caps
		}
		exts, _ := caps["extensions"].(map[string]any)
		if exts == nil {
			exts = map[string]any{}
		}
		if tasks {
			caps["tasks"] = map[string]any{"list": map[string]any{}, "cancel": map[string]any{}}
			exts[TasksExtension] = map[string]any{}
		}
		if ui {
			exts[UIExtension] = map[string]any{"mimeTypes": []string{AppMIMEType}}
		}
		caps["extensions"] = exts
	case "tools/list":
		tools, _ := res["tools"].([]any)
		for _, t := range tools {
			tool, ok := t.(map[string]any)
			if !ok {
				continue
			}
			if ui {
				linkApp(tool)
			}
			if plain {
				delete(tool, "outputSchema")
			}
		}
	case "resources/list":
		if !ui || res["nextCursor"] != nil {
			return raw, nil
		}
		list, _ := res["resources"].([]any)
		for _, a := range Apps() {
			list = append(list, map[string]any{"uri": a.URI, "name": a.Name, "description": a.Description, "mimeType": AppMIMEType})
		}
		res["resources"] = list
	}
	return json.Marshal(res)
}

// cancelCall cancels the call a layer is answering that the params of
// notifications/cancelled name.
func (c *extConn) cancelCall(params json.RawMessage) {
	var p struct {
		RequestID any `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	id, err := jsonrpc.MakeID(p.RequestID)
	if err != nil || !id.IsValid() {
		return
	}
	c.unlisten(id)
	c.mu.Lock()
	cancel := c.calls[id]
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// answer answers a call a layer takes, apart from the connection's reads.
// The call's context ends when the client cancels it, and then no answer is
// written, as the spec asks. It is registered before Read reads on, so a
// notifications/cancelled right behind the call finds it.
func (c *extConn) answer(req *jsonrpc.Request, call func(ctx context.Context, method string, params json.RawMessage) (any, error)) {
	ctx, cancel := context.WithCancel(c.ctx)
	c.mu.Lock()
	c.calls[req.ID] = cancel
	c.mu.Unlock()
	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.calls, req.ID)
			c.mu.Unlock()
			cancel()
		}()
		c.respond(ctx, req, call)
	}()
}

func (c *extConn) respond(ctx context.Context, req *jsonrpc.Request, call func(ctx context.Context, method string, params json.RawMessage) (any, error)) {
	resp := &jsonrpc.Response{ID: req.ID}
	res, err := call(ctx, req.Method, req.Params)
	if ctx.Err() != nil && c.ctx.Err() == nil {
		c.usage.cancelled(req.ID)
		return
	}
	if err == nil {
		resp.Result, err = json.Marshal(res)
	}
	if err != nil {
		var wire *jsonrpc.Error
		if !errors.As(err, &wire) {
			wire = &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: err.Error()}
		}
		resp.Result, resp.Error = nil, wire
	}
	// Counted before it is sent, as in Write.
	c.usage.answered(resp)
	c.Connection.Write(c.ctx, resp)
}

func (c *extConn) notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.Connection.Write(c.ctx, &jsonrpc.Request{Method: method, Params: raw})
}

func uriOf(params json.RawMessage) string {
	var p struct {
		URI string `json:"uri"`
	}
	json.Unmarshal(params, &p)
	return p.URI
}

func toolOf(params json.RawMessage) string {
	var p struct {
		Name string `json:"name"`
	}
	json.Unmarshal(params, &p)
	return p.Name
}

// Close stops following the runs. Call it once the server ended.
func (s *Server) Close() {
	s.h.t.close()
}
