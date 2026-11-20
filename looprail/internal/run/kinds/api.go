package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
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
	t.Log.SetHide(sec.Hide)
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
		text, err := spec.RenderText(b, sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("body: %w", err)}
		}
		body = bytes.NewBufferString(text)
	default:
		v, err := spec.RenderValue(b, sc)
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
	line := sec.Hide(method + " " + target)
	t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindCall, Text: method + " " + target})
	if t.Command != nil {
		t.Command(line)
	}
	resp, err := (&http.Client{CheckRedirect: noRedirects}).Do(req)
	if err != nil {
		t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Text: err.Error()})
		return engine.Result{Err: failed(t, err)}
	}
	defer resp.Body.Close()
	t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Text: strconv.Itoa(resp.StatusCode),
		Data: logs.APIResultData{Status: resp.StatusCode}})
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return engine.Result{Err: failed(t, fmt.Errorf("reading the response: %w", err))}
	}
	text := sec.Hide(string(data))
	fmt.Fprintf(t.Output, "looprail: %s %s: %s\n", t.Step.Name, line, resp.Status)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		logOutput(t, logs.SourceAPI, text)
		return engine.Result{Err: failed(t, fmt.Errorf("%s answered %s: %s", line, resp.Status, clip(text, 300)))}
	}
	own := map[string]any{"status_code": int64(resp.StatusCode), "body": text}
	outputs, err := responseOutputs(t, own, func() (map[string]any, error) { return jsonObject(text) })
	if err != nil {
		return engine.Result{Err: err}
	}
	return engine.Result{Outputs: outputs}
}
