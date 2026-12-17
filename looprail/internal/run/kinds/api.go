package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/SkyG-Org/Looprail/looprail/internal/httpx"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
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
	s := t.Step
	req, err := renderRequest(requestFields{url: s.URLT, method: s.Method, headers: s.HeadersT, body: s.Body}, sec, t.Scope)
	if err != nil {
		return engine.Result{Err: err}, false
	}
	ans, err := req.send(ctx, t, a.logged(), a.timeout, nil)
	if err != nil {
		return engine.Result{Err: failed(t, err)}, true
	}
	if !ans.ok() {
		logOutput(t, logs.SourceAPI, ans.text)
		return engine.Result{Err: failed(t, fmt.Errorf("%s answered %s: %s", req.line, ans.status, text.ClipHard(text.OneLine(ans.text), quoteMost)))}, true
	}
	outputs, err := ans.outputs(t)
	if err != nil {
		return engine.Result{Err: err}, false
	}
	return engine.Result{Outputs: outputs}, false
}

// requestFields are the request fields of an api step or of a wait step's
// until.api, parsed.
type requestFields struct {
	url     tmpl.Template
	method  string
	headers map[string]tmpl.Template
	body    any
}

// apiRequest is a request rendered once, which may be sent again and again
// as it is.
type apiRequest struct {
	method, target string
	header         http.Header
	body           []byte
	sec            *secrets
	// line names the request in the log, its secrets hidden.
	line string
	// transport sends the request; nil is Go's default.
	transport http.RoundTripper
}

// renderRequest renders the request fields, resolving env from sec and the
// rest from r.
func renderRequest(f requestFields, sec *secrets, r tmpl.Resolver) (*apiRequest, error) {
	sc := sec.scope(r)
	target, err := f.url.Plain(sc)
	if err != nil {
		return nil, fmt.Errorf("url: %w", err)
	}
	req := &apiRequest{method: f.method, target: target, header: http.Header{}, sec: sec}
	if req.method == "" {
		req.method = http.MethodGet
	}
	jsonBody := false
	switch b := f.body.(type) {
	case nil:
	case string:
		rendered, err := spec.RenderText(b, sc)
		if err != nil {
			return nil, fmt.Errorf("body: %w", err)
		}
		req.body = []byte(rendered)
	default:
		v, err := spec.RenderValue(b, sc)
		if err != nil {
			return nil, fmt.Errorf("body: %w", err)
		}
		if req.body, err = json.Marshal(v); err != nil {
			return nil, fmt.Errorf("body: %w", err)
		}
		jsonBody = true
	}
	for name, tpl := range f.headers {
		v, err := tpl.Plain(sc)
		if err != nil {
			return nil, fmt.Errorf("headers.%s: %w", name, err)
		}
		req.header.Set(name, v)
	}
	if jsonBody && req.header.Get("Content-Type") == "" {
		req.header.Set("Content-Type", "application/json")
	}
	if _, err := req.build(context.Background()); err != nil {
		return nil, err
	}
	req.line = sec.Hide(req.method + " " + req.target)
	return req, nil
}

func (r *apiRequest) build(ctx context.Context) (*http.Request, error) {
	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.target, body)
	if err != nil {
		return nil, err
	}
	req.Header = r.header.Clone()
	return req, nil
}

// reply is what a server answered a request: its status, and its body as
// text, its secrets hidden.
type reply struct {
	code   int
	status string
	text   string
}

// ok tells whether the status is 2xx.
func (a *reply) ok() bool { return a.code >= 200 && a.code <= 299 }

// outputs are the step's outputs from the answer: status_code and body,
// plus the declared ones picked from the JSON object the body holds.
func (a *reply) outputs(t *engine.Task) (map[string]any, error) {
	own := map[string]any{"status_code": int64(a.code), "body": a.text}
	return responseOutputs(t, own, func() (map[string]any, error) { return jsonObject(a.text) })
}

// send sends the request once, never following a redirect, and logs the
// call and its result as one block. attempt numbers the call in the log, 0
// for none, and timeout is the step's, which names a request ctx dropped
// as it ran out. notYet, when not nil, tells whether an answer is one a
// wait keeps waiting on, which its result shows as no failure. The error is set when no answer came: the
// request failed, or reading the answer did.
func (r *apiRequest) send(ctx context.Context, t *engine.Task, attempt int, timeout string, notYet func(*reply) bool) (*reply, error) {
	req, err := r.build(ctx)
	if err != nil {
		return nil, err
	}
	call := logs.Entry{Source: logs.SourceAPI, Kind: logs.KindCall, Text: r.line}
	if attempt > 0 {
		call.Data = logs.APICallData{Attempt: attempt}
	}
	block := t.Log.Start(call)
	t.Hear(call)
	timedOutAs := func(err error) error {
		if timedOut(ctx) {
			return fmt.Errorf("%s timed out after %s", r.line, timeout)
		}
		return err
	}
	resp, err := (&http.Client{Transport: r.transport, CheckRedirect: httpx.NoRedirects}).Do(req)
	if err != nil {
		err = timedOutAs(err)
		res := logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Block: block, Text: r.sec.Hide(err.Error())}
		if attempt > 0 {
			res.Data = logs.APIResultData{Attempt: attempt}
		}
		t.Log.Write(res)
		return nil, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	ans := &reply{code: resp.StatusCode, status: resp.Status, text: r.sec.Hide(string(body))}
	data := logs.APIResultData{Status: resp.StatusCode, Attempt: attempt}
	if readErr == nil && notYet != nil {
		data.NotYet = notYet(ans)
	}
	t.Log.Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindResult, Block: block, Text: strconv.Itoa(resp.StatusCode), Data: data})
	if readErr != nil {
		return nil, timedOutAs(fmt.Errorf("reading the response: %w", readErr))
	}
	fmt.Fprintf(t.Output, "looprail: %s %s: %s\n", t.Step.Name, r.line, resp.Status)
	return ans, nil
}
