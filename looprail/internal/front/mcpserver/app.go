package mcpserver

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

const (
	// AppMIMEType is the MIME type of an MCP App.
	AppMIMEType = "text/html;profile=mcp-app"
	RunsAppURI  = "ui://looprail/runs"
	RunAppURI   = "ui://looprail/run"
	appScheme   = "ui://looprail/"
	// EventsTool is the tool that gives a run's events, which the run view
	// calls too.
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
			return strings.NewReplacer("__VIEW__", a.view, "__EVENTS_TOOL__", EventsTool, "__FAVICON__", render.Favicon,
				"__JSON_CSS__", string(render.JSONStyle()), "__JSON_JS__", render.JSONScript()).Replace(appHTML)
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
