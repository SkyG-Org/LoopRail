package mcpserver

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// AppMIMEType is the MIME type of an MCP App.
	AppMIMEType = "text/html;profile=mcp-app"
	RunsAppURI  = "ui://looprail/runs"
	RunAppURI   = "ui://looprail/run"
	appScheme   = "ui://looprail/"
	// EventsTool is the tool only the apps call, for a run's last events.
	EventsTool = "get_looprail_events"
)

//go:embed app.html
var appHTML string

// App is one UI resource.
type App struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	view        string
}

// Apps are the UI resources a client that declares the UI extension sees
// beside the text ones.
func Apps() []App {
	return []App{
		{RunsAppURI, "looprail-runs", "The looprails to start and the runs of the server, each opening its run view.", "runs"},
		{RunAppURI, "looprail-run", "One run, live: its state, steps, pending requests, checkpoint and last events, with start, answer, cancel and resume.", "run"},
	}
}

// AppHTML is the app the UI resource uri serves, or "" for none.
func AppHTML(uri string) string {
	for _, a := range Apps() {
		if a.URI == uri {
			return strings.NewReplacer("__VIEW__", a.view, "__EVENTS_TOOL__", EventsTool, "__FAVICON__", render.Favicon).Replace(appHTML)
		}
	}
	return ""
}

func (c *extConn) readApp(_ context.Context, _ string, params json.RawMessage) (any, error) {
	uri := uriOf(params)
	page := AppHTML(uri)
	if page == "" {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "no resource has the URI " + uri}
	}
	return map[string]any{"contents": []map[string]any{{"uri": uri, "mimeType": AppMIMEType, "text": page}}}, nil
}

// appTools are the tools whose results a UI client shows in an app.
var appTools = map[string]string{
	"list_looprails":         RunsAppURI,
	"start_looprail":         RunAppURI,
	"resume_looprail":        RunAppURI,
	"cancel_looprail":        RunAppURI,
	"get_looprail_status":    RunAppURI,
	"provide_looprail_input": RunAppURI,
}

func linkApp(tool map[string]any) {
	name, _ := tool["name"].(string)
	uri, ok := appTools[name]
	if !ok && strings.HasPrefix(name, AliasPrefix) {
		uri, ok = RunAppURI, true
	}
	if !ok {
		return
	}
	meta, _ := tool["_meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["ui"] = map[string]any{"resourceUri": uri}
	tool["_meta"] = meta
}

type eventsIn struct {
	RunID string `json:"run_id"`
	Limit int    `json:"limit"`
}

func eventsToolJSON() map[string]any {
	return map[string]any{
		"name":        EventsTool,
		"description": "Report a run with its static inputs and its last events, oldest first. The run view calls it; it is not for the model.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"run_id": map[string]any{"type": "string", "description": "the run's id"},
				"limit":  map[string]any{"type": "integer", "description": "how many of the last events, 50 by default"},
			},
			"required": []string{"run_id"},
		},
		"_meta": map[string]any{"ui": map[string]any{"visibility": []string{"app"}}},
	}
}

func (c *extConn) eventsCall(_ context.Context, _ string, params json.RawMessage) (any, error) {
	var p struct {
		Arguments eventsIn `json:"arguments"`
	}
	json.Unmarshal(params, &p)
	limit := p.Arguments.Limit
	if limit <= 0 {
		limit = taskEvents
	}
	d, err := c.h.o.Supervisor.Detail(p.Arguments.RunID, limit)
	if err != nil {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}, nil
	}
	return text(asJSON(d)), nil
}
