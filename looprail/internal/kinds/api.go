package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// maxResponse caps how much of a response an api step reads.
const maxResponse = 16 << 20

// API runs api steps: one HTTP request. A status outside 2xx fails the step.
type API struct{}

func (API) Run(ctx context.Context, t *engine.Task) engine.Result {
	sec, err := lookupSecrets(t.Step.EnvRefs)
	if err != nil {
		return engine.Result{Err: err}
	}
	return sec.result(request(ctx, t, sec))
}

func request(ctx context.Context, t *engine.Task, sec *secrets) engine.Result {
	sc := sec.scope(t.Scope)
	target, err := t.Step.URLT.Plain(sc)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("url: %w", err)}
	}
	method := t.Step.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	jsonBody := false
	switch b := t.Step.Body.(type) {
	case nil:
	case string:
		text, err := looprail.RenderText(b, sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("body: %w", err)}
		}
		body = bytes.NewBufferString(text)
	default:
		v, err := looprail.RenderValue(b, sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("body: %w", err)}
		}
		data, err := json.Marshal(v)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("body: %w", err)}
		}
		body, jsonBody = bytes.NewReader(data), true
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return engine.Result{Err: err}
	}
	for name, tpl := range t.Step.HeadersT {
		v, err := tpl.Plain(sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("headers.%s: %w", name, err)}
		}
		req.Header.Set(name, v)
	}
	if jsonBody && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	log, err := os.Create(filepath.Join(t.Dir, "api.log"))
	if err != nil {
		return engine.Result{Err: err}
	}
	defer log.Close()
	line := sec.Hide(method + " " + target)
	fmt.Fprintf(log, "> %s\n", line)
	if t.Command != nil {
		t.Command(line)
	}
	resp, err := (&http.Client{CheckRedirect: noRedirects}).Do(req)
	if err != nil {
		fmt.Fprintf(log, "error: %s\n", sec.Hide(err.Error()))
		return engine.Result{Err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return engine.Result{Err: fmt.Errorf("reading the response: %w", err)}
	}
	text := sec.Hide(string(data))
	fmt.Fprintf(log, "< %s\n%s\n", resp.Status, text)
	fmt.Fprintf(t.Output, "looprail: %s %s: %s\n", t.Step.Name, line, resp.Status)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return engine.Result{Err: fmt.Errorf("%s answered %s: %s", line, resp.Status, clip(text, 300))}
	}
	own := map[string]any{"status_code": int64(resp.StatusCode), "body": text}
	outputs, err := responseOutputs(t, own, func() (map[string]any, error) { return jsonObject(text) })
	if err != nil {
		return engine.Result{Err: err}
	}
	return engine.Result{Outputs: outputs}
}
