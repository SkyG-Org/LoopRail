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
	"path/filepath"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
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
	log, err := os.Create(filepath.Join(t.Dir, "mcp.log"))
	if err != nil {
		return engine.Result{Err: err}
	}
	defer log.Close()
	stderr := &hidingWriter{s: sec, w: io.MultiWriter(log, t.Output)}
	defer stderr.Close()
	transport, server, err := mcpTransport(ctx, t, sc, stderr)
	if err != nil {
		return engine.Result{Err: err}
	}
	line := sec.Hide(fmt.Sprintf("%s on %s", t.Step.Tool, server))
	fmt.Fprintf(log, "> %s\n", line)
	if t.Command != nil {
		t.Command(line)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "looprail", Version: "1"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		fmt.Fprintf(log, "error: %s\n", sec.Hide(err.Error()))
		return engine.Result{Err: fmt.Errorf("connecting to %s: %w", server, err)}
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: t.Step.Tool, Arguments: args})
	if err != nil {
		fmt.Fprintf(log, "error: %s\n", sec.Hide(err.Error()))
		return engine.Result{Err: fmt.Errorf("calling %s: %w", t.Step.Tool, err)}
	}
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	text := sec.Hide(strings.Join(texts, "\n"))
	fmt.Fprintf(log, "< %s\n", text)
	if res.IsError {
		fmt.Fprintf(t.Output, "looprail: %s %s: error\n", t.Step.Name, line)
		return engine.Result{Err: fmt.Errorf("%s answered with an error: %s", t.Step.Tool, clip(text, 300))}
	}
	fmt.Fprintf(t.Output, "looprail: %s %s: ok\n", t.Step.Name, line)
	outputs, err := responseOutputs(t, map[string]any{"text": text}, func() (map[string]any, error) {
		if res.StructuredContent == nil {
			return jsonObject(text)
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

// mcpTransport reaches the step's server, and names it for the log.
func mcpTransport(ctx context.Context, t *engine.Task, sc envScope, stderr io.Writer) (mcp.Transport, string, error) {
	if t.Step.URLT != nil {
		endpoint, err := t.Step.URLT.Plain(sc)
		if err != nil {
			return nil, "", fmt.Errorf("url: %w", err)
		}
		headers := http.Header{}
		for name, tpl := range t.Step.HeadersT {
			v, err := tpl.Plain(sc)
			if err != nil {
				return nil, "", fmt.Errorf("headers.%s: %w", name, err)
			}
			headers.Set(name, v)
		}
		client := &http.Client{Transport: headerTransport{base: http.DefaultTransport, headers: headers}, CheckRedirect: noRedirects}
		return &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1}, endpoint, nil
	}
	argv := make([]string, len(t.Step.CommandT))
	for i, tpl := range t.Step.CommandT {
		v, err := tpl.Plain(sc)
		if err != nil {
			return nil, "", fmt.Errorf("command[%d]: %w", i, err)
		}
		argv[i] = v
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env, cmd.Stderr = t.Cwd, harness.MergeEnv(os.Environ(), t.Step.Env), stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killWait
	return &mcp.CommandTransport{Command: cmd}, strings.Join(argv, " "), nil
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
