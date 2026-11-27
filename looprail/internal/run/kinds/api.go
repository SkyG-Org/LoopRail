package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// maxResponse caps how much of a response an api step reads.
const maxResponse = 16 << 20

// API runs api steps: one HTTP request, and another for each retry the
// step has. A status outside 2xx fails the step.
type API struct{}

func (API) Run(ctx context.Context, t *engine.Task) engine.Result {
	sec, err := lookupSecrets(t.Step.EnvRefs)
	if err != nil {
		return engine.Result{Err: err}
	}
	t.Log.Hide(sec.Hide)
	return sec.result(attempts(ctx, t, withTimeLimit, func(ctx context.Context, a attempt) (engine.Result, bool) {
		return request(ctx, t, sec, a)
	}))
}

// request sends the step's request once, and says whether a retry may mend
// a failure: one in sending, reading or the status may, one in rendering
// the request or reading its outputs will not.
func request(ctx context.Context, t *engine.Task, sec *secrets, a attempt) (engine.Result, bool) {
	sc := sec.scope(t.Scope)
	target, err := t.Step.URLT.Plain(sc)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("url: %w", err)}, false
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
			return engine.Result{Err: fmt.Errorf("body: %w", err)}, false
		}
		body = bytes.NewBufferString(text)
	default:
		v, err := spec.RenderValue(b, sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("body: %w", err)}, false
		}
		data, err := json.Marshal(v)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("body: %w", err)}, false
		}
		body, jsonBody = bytes.NewReader(data), true
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return engine.Result{Err: err}, false
	}
	for name, tpl := range t.Step.HeadersT {
		v, err := tpl.Plain(sc)
		if err != nil {
			return engine.Result{Err: fmt.Errorf("headers.%s: %w", name, err)}, false
		}
		req.Header.Set(name, v)
	}
	if jsonBody && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	line := sec.Hide(method + " " + target)
	call := logs.Entry{Source: logs.SourceAPI, Kind: logs.KindCall, Text: line}
	if n := a.logged(); n > 0 {
		call.Data = logs.APICallData{Attempt: n}
	}
	block := t.Log.Start(call)
	t.Hear(call)
	timeout := func(err error) error {
		if timedOut(ctx) {
			return fmt.Errorf("%s timed out after %s", line, a.timeout)
		}
		return err
	}
	resp, err := (&http.Client{CheckRedirect: noRedirects}).Do(req)
	if err != nil {
		err = timeout(err)
		res := logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Block: block, Text: err.Error()}
		if n := a.logged(); n > 0 {
			res.Data = logs.APIResultData{Attempt: n}
		}
		t.Log.Write(res)
		return engine.Result{Err: failed(t, err)}, true
	}
	defer resp.Body.Close()
	t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Block: block, Text: strconv.Itoa(resp.StatusCode),
		Data: logs.APIResultData{Status: resp.StatusCode, Attempt: a.logged()}})
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return engine.Result{Err: failed(t, timeout(fmt.Errorf("reading the response: %w", err)))}, true
	}
	text := sec.Hide(string(data))
	fmt.Fprintf(t.Output, "looprail: %s %s: %s\n", t.Step.Name, line, resp.Status)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		logOutput(t, logs.SourceAPI, text)
		return engine.Result{Err: failed(t, fmt.Errorf("%s answered %s: %s", line, resp.Status, clip(text, 300)))}, true
	}
	own := map[string]any{"status_code": int64(resp.StatusCode), "body": text}
	outputs, err := responseOutputs(t, own, func() (map[string]any, error) { return jsonObject(text) })
	if err != nil {
		return engine.Result{Err: err}, false
	}
	return engine.Result{Outputs: outputs}, false
}
