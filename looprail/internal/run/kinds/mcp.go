package kinds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// MCP runs mcp steps: one tool call on an MCP server, reached at url over
// streamable HTTP or started with command over stdio. A result marked as an
// error fails the step.
type MCP struct{}

func (MCP) Run(ctx context.Context, t *engine.Task) engine.Result {
	sec, err := lookupSecrets(t.Step.EnvRefs)
	if err != nil {
		return engine.Result{Err: err}
	}
	if srv := t.Step.MCPServer; srv.OAuth() && t.MCPAuth != nil {
		sec = sec.and(func() map[string]string { return t.MCPAuth.Secrets(srv.Name) })
	}
	t.Log.Hide(sec.Hide)
	return sec.result(callTool(ctx, t, sec))
}

func callTool(ctx context.Context, t *engine.Task, sec *secrets) engine.Result {
	sc := sec.scope(t.Scope)
	var args any
	if t.Step.Arguments != nil {
		v, err := spec.RenderValue(t.Step.Arguments, sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("arguments: %w", err)}
		}
		args = v
	}
	stderr := &hidingWriter{hide: sec.Hide, w: t.Output, line: func(l string) {
		t.Log.Write(logs.Entry{Source: logs.SourceMCP, Kind: logs.KindStderr, Text: l})
	}}
	defer stderr.Close()
	transport, server, release, err := mcpTransport(ctx, t, sc, stderr)
	if err != nil {
		return engine.Result{Err: err}
	}
	defer release()
	call := fmt.Sprintf("%s on %s", t.Step.Tool, server)
	line := sec.Hide(call)
	called := logs.Entry{Source: logs.SourceMCP, Kind: logs.KindCall, Text: line}
	block := t.Log.Start(called)
	t.Hear(called)
	// fail ends the call with an error result, and keeps out as its output.
	fail := func(out string, err error) engine.Result {
		t.Log.Write(logs.Entry{Source: logs.SourceMCP, Kind: logs.KindResult, Block: block, Text: "error", Data: logs.MCPResultData{IsError: true}})
		logOutput(t, logs.SourceMCP, out)
		return engine.Result{Err: failed(t, err)}
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "looprail", Version: "1"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return fail(err.Error(), fmt.Errorf("connecting to %s: %w", server, err))
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: t.Step.Tool, Arguments: args})
	if err != nil {
		return fail(err.Error(), fmt.Errorf("calling %s: %w", t.Step.Tool, err))
	}
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	body := sec.Hide(strings.Join(texts, "\n"))
	if res.IsError {
		fmt.Fprintf(t.Output, "looprail: %s %s: error\n", t.Step.Name, line)
		return fail(body, fmt.Errorf("%s answered with an error: %s", t.Step.Tool, text.ClipHard(text.OneLine(body), quoteMost)))
	}
	t.Log.Write(logs.Entry{Source: logs.SourceMCP, Kind: logs.KindResult, Block: block, Text: "ok", Data: logs.MCPResultData{}})
	fmt.Fprintf(t.Output, "looprail: %s %s: ok\n", t.Step.Name, line)
	outputs, err := responseOutputs(t, map[string]any{"text": body}, func() (map[string]any, error) {
		if res.StructuredContent == nil {
			return jsonObject(body)
		}
		data, err := json.Marshal(res.StructuredContent)
		if err != nil {
			return nil, err
		}
		m, err := jsonObject(sec.Hide(string(data)))
		if err != nil {
			return nil, errors.New("the declared outputs are read from the structured content, and it is not a JSON object")
		}
		return m, nil
	})
	if err != nil {
		return engine.Result{Err: err}
	}
	return engine.Result{Outputs: outputs}
}

// mcpTransport reaches the step's server, and names it for the log. Call
// release once the session is closed.
func mcpTransport(ctx context.Context, t *engine.Task, sc envScope, stderr io.Writer) (transport mcp.Transport, server string, release func(), err error) {
	if srv := t.Step.MCPServer; srv != nil {
		return serverTransport(t, srv, sc)
	}
	if t.Step.URLT != nil {
		return httpTransport(t.Step.URLT, t.Step.HeadersT, sc, nil, "")
	}
	argv := make([]string, len(t.Step.CommandT))
	for i, tpl := range t.Step.CommandT {
		v, err := tpl.Plain(sc)
		if err != nil {
			return nil, "", nil, fmt.Errorf("command[%d]: %w", i, err)
		}
		argv[i] = v
	}
	group, err := procgroup.New()
	if err != nil {
		return nil, "", nil, err
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env, cmd.Stderr = t.Cwd, harness.MergeEnv(harness.MergeEnv(os.Environ(), t.Tmpdirs.Env()), t.Step.Env), stderr
	group.Join(cmd)
	stopGroup(ctx, cmd, group, 0, nil)
	return &mcp.CommandTransport{Command: cmd}, strings.Join(argv, " "), group.Release, nil
}

// serverTransport reaches the [mcp-servers.<name>] the step names, at its
// url with its headers, with the grant signed in to before the steps
// started when it sets auth (LRP-0046).
func serverTransport(t *engine.Task, srv *spec.MCPServer, sc envScope) (mcp.Transport, string, func(), error) {
	var handler auth.OAuthHandler
	if srv.OAuth() {
		if t.MCPAuth != nil {
			handler = t.MCPAuth.Handler(srv.Name, t.Step.Name)
		}
		if handler == nil {
			return nil, "", nil, fmt.Errorf("server %s sets auth, and the run signed in to it nowhere", srv.Name)
		}
	}
	return httpTransport(srv.URLT, srv.HeadersT, sc, handler, "mcp-servers."+tmpl.QuoteName(srv.Name)+".")
}

// httpTransport reaches the server at url over streamable HTTP, with
// headers on every request, authorized by handler when it is not nil.
// field is where a template's error names it from.
func httpTransport(url tmpl.Template, headersT map[string]tmpl.Template, sc envScope, handler auth.OAuthHandler, field string) (mcp.Transport, string, func(), error) {
	endpoint, err := url.Plain(sc)
	if err != nil {
		return nil, "", nil, fmt.Errorf("%surl: %w", field, err)
	}
	headers := http.Header{}
	for name, tpl := range headersT {
		v, err := tpl.Plain(sc)
		if err != nil {
			return nil, "", nil, fmt.Errorf("%sheaders.%s: %w", field, name, err)
		}
		headers.Set(name, v)
	}
	client := &http.Client{Transport: headerTransport{base: http.DefaultTransport, headers: headers}, CheckRedirect: noRedirects}
	return &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1, OAuthHandler: handler}, endpoint, func() {}, nil
}

// noRedirects hands a redirect back as the answer. Following it would send
// the step's headers, which may hold secrets, and its body to another host.
func noRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

type headerTransport struct {
	base    http.RoundTripper
	headers http.Header
}

func (h headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for name, values := range h.headers {
		req.Header[name] = values
	}
	return h.base.RoundTrip(req)
}
