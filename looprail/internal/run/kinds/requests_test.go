package kinds

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

const secret = "s3cr3t/t0ken+&x"

// noSecret fails when the secret, or its JSON or URL form, shows anywhere
// the run wrote: its output, its step states or its run folder.
func noSecret(t *testing.T, r runResult) {
	t.Helper()
	states, _ := json.Marshal(r.st.last)
	texts := map[string]string{"output": r.output, "states": string(states)}
	filepath.WalkDir(r.runDir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, _ := os.ReadFile(path)
			texts[path] = string(data)
		}
		return nil
	})
	for where, text := range texts {
		for _, form := range []string{secret, "s3cr3t%2Ft0ken"} {
			if strings.Contains(text, form) {
				t.Errorf("%s holds the secret:\n%s", where, text)
			}
		}
	}
}

// stepLog is the records the step wrote, by kind. It fails when the run
// folder holds an api.log or an mcp.log.
func stepLog(t *testing.T, r runResult, step string) map[string][]logs.Record {
	t.Helper()
	filepath.WalkDir(r.runDir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && (d.Name() == "api.log" || d.Name() == "mcp.log") {
			t.Errorf("the run folder holds %s", path)
		}
		return nil
	})
	recs, err := logs.Tail(r.runDir, math.MaxInt)
	if err != nil {
		t.Fatal(err)
	}
	byKind := map[string][]logs.Record{}
	for _, rec := range recs {
		if rec.Step == step {
			byKind[rec.Kind] = append(byKind[rec.Kind], rec)
		}
	}
	return byKind
}

// oneCall checks the step wrote one call record with the text want, from
// source, and one result record in the call's block, and returns the
// result's data.
func oneCall(t *testing.T, recs map[string][]logs.Record, source, want string, data any) {
	t.Helper()
	calls, results := recs[logs.KindCall], recs[logs.KindResult]
	if len(calls) != 1 || calls[0].Source != source || calls[0].Text != want {
		t.Fatalf("calls %+v, want one %q", calls, want)
	}
	if len(results) != 1 || results[0].Source != source {
		t.Fatalf("results %+v", results)
	}
	if b := calls[0].Block; b != strconv.FormatUint(calls[0].Seq, 10) || results[0].Block != b {
		t.Errorf("call block %q, result block %q, want both the call's seq %d", b, results[0].Block, calls[0].Seq)
	}
	if err := json.Unmarshal(results[0].Data, data); err != nil {
		t.Errorf("result data %s: %v", results[0].Data, err)
	}
}

// failedOutput is the text of the output records, which must share one
// block.
func failedOutput(t *testing.T, recs map[string][]logs.Record, source string) string {
	t.Helper()
	var b strings.Builder
	for _, rec := range recs[logs.KindOutput] {
		if rec.Source != source || rec.Block == "" || rec.Block != recs[logs.KindOutput][0].Block {
			t.Errorf("output record %+v", rec)
		}
		b.WriteString(rec.Text)
	}
	return b.String()
}

// asked records the questions and stops the run.
type asked struct {
	mu sync.Mutex
	qs []engine.Question
}

func (a *asked) Ask(_ context.Context, q engine.Question) (engine.Answer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.qs = append(a.qs, q)
	return engine.Answer{Action: "stop"}, nil
}

// namesTheLogFolder checks the one question names the step's log folder.
func (a *asked) namesTheLogFolder(t *testing.T, r runResult, recs map[string][]logs.Record) {
	t.Helper()
	if len(a.qs) != 1 || a.qs[0].Failure == nil {
		t.Fatalf("questions %+v", a.qs)
	}
	f := a.qs[0].Failure
	want := filepath.Join(r.runDir, "logs", "0001", fmt.Sprintf("post~%d", recs[logs.KindCall][0].Loop))
	if f.Log != want || strings.Contains(f.Error, "log:") {
		t.Errorf("failure %+v, want the log %s", f, want)
	}
}

func TestAPIStepSendsTheRequestAndSetsItsOutputs(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	var got struct {
		method, auth, path, contentType string
		body                            map[string]any
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.auth, got.path, got.contentType = r.Method, r.Header.Get("Authorization"), r.URL.Path, r.Header.Get("Content-Type")
		json.NewDecoder(r.Body).Decode(&got.body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id": "n-1", "count": 3, "echo": "`+r.Header.Get("Authorization")+`", "extra": true}`)
	}))
	defer srv.Close()
	r := runLooprail(t, `
[[step.list]]
kind = "shell"
description = "Lists the tags."
run = ["echo '{\"tags\": [\"a\", \"b\"]}' > $LOOPRAIL_OUTPUTS"]

[step.list.outputs]
tags = { description = "The tags.", schema = { type = "array" } }

[[step.post]]
kind = "api"
description = "Posts the note."
needs = ["list"]
method = "POST"
url = "{{ inputs.base }}/notes/{{ env.WF_TOKEN }}"
headers = { Authorization = "Bearer {{ env.WF_TOKEN }}" }
body = { title = "{{ inputs.title }}", tags = "{{ steps.list.outputs.tags }}", pinned = true }

[step.post.outputs]
id = { description = "The id.", schema = { type = "string" } }
count = { description = "The count.", schema = { type = "integer" } }
echo = { description = "What the server saw.", schema = { type = "string" } }
`, map[string]any{"base": srv.URL, "title": "Hello"})
	post := r.st.get("post")
	if r.code != 0 {
		t.Fatalf("exit %d: %+v %+v", r.code, post, r.st.get("list"))
	}
	if got.method != "POST" || got.auth != "Bearer "+secret || got.path != "/notes/"+secret || got.contentType != "application/json" {
		t.Errorf("the server got %+v", got)
	}
	if got.body["title"] != "Hello" || got.body["pinned"] != true || len(got.body["tags"].([]any)) != 2 {
		t.Errorf("the server got the body %v", got.body)
	}
	want := map[string]any{"id": "n-1", "count": int64(3), "echo": "Bearer [env.WF_TOKEN]", "status_code": int64(200),
		"body": `{"id": "n-1", "count": 3, "echo": "Bearer [env.WF_TOKEN]", "extra": true}`}
	for k, v := range want {
		if post.Outputs[k] != v {
			t.Errorf("output %s = %#v, want %#v", k, post.Outputs[k], v)
		}
	}
	if _, ok := post.Outputs["extra"]; ok {
		t.Errorf("an undeclared field became an output: %v", post.Outputs)
	}
	recs := stepLog(t, r, "post")
	var data logs.APIResultData
	oneCall(t, recs, logs.SourceAPI, "POST "+srv.URL+"/notes/[env.WF_TOKEN]", &data)
	if data.Status != 200 || recs[logs.KindResult][0].Text != "200" || len(recs[logs.KindOutput]) != 0 {
		t.Errorf("result %+v, output %+v", recs[logs.KindResult], recs[logs.KindOutput])
	}
	noSecret(t, r)
}

func TestAPIStepFailsOnAStatusOutside2xx(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, "token "+r.Header.Get("X-Token")+" is not allowed\nsee the docs")
	}))
	defer srv.Close()
	a := &asked{}
	r := runLooprailAsking(t, `
[[step.post]]
kind = "api"
description = "Posts."
url = "{{ inputs.base }}"
headers = { X-Token = "{{ env.WF_TOKEN }}" }
body = "plain {{ env.WF_TOKEN }}"
`, map[string]any{"base": srv.URL}, a)
	post := r.st.get("post")
	if r.code == 0 || post.Status != "failed" {
		t.Fatalf("exit %d: %+v %+v", r.code, post, r.st.get("list"))
	}
	if !strings.Contains(post.Error, "500 Internal Server Error: token [env.WF_TOKEN] is not allowed see the docs") {
		t.Errorf("error %q", post.Error)
	}
	recs := stepLog(t, r, "post")
	var data logs.APIResultData
	oneCall(t, recs, logs.SourceAPI, "GET "+srv.URL, &data)
	if data.Status != 500 {
		t.Errorf("result %+v", recs[logs.KindResult])
	}
	if got := failedOutput(t, recs, logs.SourceAPI); got != "token [env.WF_TOKEN] is not allowed\nsee the docs" {
		t.Errorf("output %q", got)
	}
	a.namesTheLogFolder(t, r, recs)
	if !strings.HasPrefix(a.qs[0].Failure.Error, "GET "+srv.URL+" answered 500 Internal Server Error: ") {
		t.Errorf("failure error %q", a.qs[0].Failure.Error)
	}
	noSecret(t, r)
}

// redirectToTarget starts a server that answers every request with a 307 to
// a second server. It returns the first one's address, and a func that
// reports each request the second one got, as its headers and body.
func redirectToTarget(t *testing.T) (string, func() []string) {
	t.Helper()
	hits := make(chan string, 16)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		hits <- fmt.Sprintf("%v %s", r.Header, body)
	}))
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/landed", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(origin.Close)
	return origin.URL, func() []string {
		target.Close()
		close(hits)
		var got []string
		for h := range hits {
			got = append(got, h)
		}
		return got
	}
}

func TestAPIStepDoesNotFollowARedirect(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	base, targetGot := redirectToTarget(t)
	r := runLooprail(t, `
[[step.post]]
kind = "api"
description = "Posts."
method = "POST"
url = "{{ inputs.base }}"
headers = { X-Api-Key = "{{ env.WF_TOKEN }}" }
body = "plain {{ env.WF_TOKEN }}"
`, map[string]any{"base": base})
	post := r.st.get("post")
	if post.Status != "failed" || !strings.Contains(post.Error, "307 Temporary Redirect") {
		t.Errorf("exit %d: %+v", r.code, post)
	}
	if got := targetGot(); len(got) != 0 {
		t.Errorf("the redirect target got %q", got)
	}
	noSecret(t, r)
}

func TestMCPStepDoesNotFollowARedirect(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	base, targetGot := redirectToTarget(t)
	r := runLooprail(t, `
[[step.post]]
kind = "mcp"
description = "Posts."
url = "{{ inputs.base }}"
headers = { X-Api-Key = "{{ env.WF_TOKEN }}" }
tool = "post"
arguments = { channel = "C1", text = "{{ env.WF_TOKEN }}" }
`, map[string]any{"base": base})
	if post := r.st.get("post"); post.Status != "failed" {
		t.Errorf("exit %d: %+v", r.code, post)
	}
	if got := targetGot(); len(got) != 0 {
		t.Errorf("the redirect target got %q", got)
	}
	noSecret(t, r)
}

func TestRequestStepFailsWhenAVariableIsUnset(t *testing.T) {
	r := runLooprail(t, `
[[step.post]]
kind = "api"
description = "Posts."
url = "http://127.0.0.1:1/{{ env.WF_NOT_SET_ANYWHERE }}"
`, nil)
	if post := r.st.get("post"); post.Status != "failed" || !strings.Contains(post.Error, "$WF_NOT_SET_ANYWHERE not set in looprail's environment") {
		t.Errorf("exit %d: %+v", r.code, post)
	}
}

type postIn struct {
	Channel string   `json:"channel"`
	Text    string   `json:"text"`
	Tags    []string `json:"tags,omitempty"`
}

type postOut struct {
	TS   string `json:"ts"`
	Seen string `json:"seen"`
}

// stubServer has one tool, post, that answers with what it was given and
// the Authorization header it came with. Text "fail" makes it fail.
func stubServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "stub", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "post"}, func(_ context.Context, req *mcp.CallToolRequest, in postIn) (*mcp.CallToolResult, postOut, error) {
		if in.Text == "fail" {
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no channel " + os.Getenv("MCP_STUB_SECRET")}}}, postOut{}, nil
		}
		seen := os.Getenv("MCP_STUB_SECRET")
		if req.Extra != nil && req.Extra.Header != nil {
			seen = req.Extra.Header.Get("Authorization")
		}
		return nil, postOut{TS: in.Channel + ":" + in.Text + ":" + strings.Join(in.Tags, ","), Seen: seen}, nil
	})
	return s
}

func TestMCPStepCallsAToolOverHTTP(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return stubServer() }, nil))
	defer srv.Close()
	r := runLooprail(t, `
[[step.post]]
kind = "mcp"
description = "Posts."
url = "{{ inputs.base }}"
headers = { Authorization = "Bearer {{ env.WF_TOKEN }}" }
tool = "post"
arguments = { channel = "C1", text = "{{ inputs.text }}", tags = ["a", "b"] }

[step.post.outputs]
ts = { description = "The timestamp.", schema = { type = "string" } }
seen = { description = "What the server saw.", schema = { type = "string" } }
`, map[string]any{"base": srv.URL, "text": "hi"})
	post := r.st.get("post")
	if r.code != 0 {
		t.Fatalf("exit %d: %+v %+v", r.code, post, r.st.get("list"))
	}
	if post.Outputs["ts"] != "C1:hi:a,b" || post.Outputs["seen"] != "Bearer [env.WF_TOKEN]" {
		t.Errorf("outputs %v", post.Outputs)
	}
	if text, _ := post.Outputs["text"].(string); !strings.Contains(text, `"seen":"Bearer [env.WF_TOKEN]"`) {
		t.Errorf("text %q", text)
	}
	recs := stepLog(t, r, "post")
	data := logs.MCPResultData{IsError: true}
	oneCall(t, recs, logs.SourceMCP, "post on "+srv.URL, &data)
	if data.IsError || recs[logs.KindResult][0].Text != "ok" || len(recs[logs.KindOutput]) != 0 {
		t.Errorf("result %+v, output %+v", recs[logs.KindResult], recs[logs.KindOutput])
	}
	noSecret(t, r)
}

func TestMCPStepFailsOnAToolError(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	t.Setenv("MCP_STUB_SECRET", secret)
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return stubServer() }, nil))
	defer srv.Close()
	a := &asked{}
	r := runLooprailAsking(t, `
[[step.post]]
kind = "mcp"
description = "Posts."
url = "{{ inputs.base }}"
headers = { Authorization = "Bearer {{ env.WF_TOKEN }}" }
tool = "post"
arguments = { channel = "C1", text = "fail" }
`, map[string]any{"base": srv.URL}, a)
	post := r.st.get("post")
	if post.Status != "failed" || !strings.Contains(post.Error, "post answered with an error: no channel [env.WF_TOKEN]") {
		t.Errorf("exit %d: %+v", r.code, post)
	}
	recs := stepLog(t, r, "post")
	var data logs.MCPResultData
	oneCall(t, recs, logs.SourceMCP, "post on "+srv.URL, &data)
	if !data.IsError || recs[logs.KindResult][0].Text != "error" {
		t.Errorf("result %+v", recs[logs.KindResult])
	}
	if got := failedOutput(t, recs, logs.SourceMCP); got != "no channel [env.WF_TOKEN]" {
		t.Errorf("output %q", got)
	}
	a.namesTheLogFolder(t, r, recs)
	if a.qs[0].Failure.Error != "post answered with an error: no channel [env.WF_TOKEN]" {
		t.Errorf("failure error %q", a.qs[0].Failure.Error)
	}
	noSecret(t, r)
}

// TestMCPStub is the stdio server TestMCPStepStartsAServer starts, by
// running this test binary again.
func TestMCPStub(t *testing.T) {
	if os.Getenv("MCP_STUB") != "1" {
		t.Skip("run by TestMCPStepStartsAServer")
	}
	fmt.Fprintf(os.Stderr, "stub up with %s\nready", os.Getenv("MCP_STUB_SECRET"))
	if err := stubServer().Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		t.Fatal(err)
	}
}

func TestMCPStepStartsAServer(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	t.Setenv("MCP_STUB_SECRET", secret)
	r := runLooprail(t, `
[[step.post]]
kind = "mcp"
description = "Posts."
command = ["{{ inputs.bin }}", "-test.run=^TestMCPStub$", "-test.count=1", "--", "{{ env.WF_TOKEN }}"]
env = { MCP_STUB = "1" }
tool = "post"
arguments = { channel = "C2", text = "{{ inputs.text }}" }

[step.post.outputs]
ts = { description = "The timestamp.", schema = { type = "string" } }
seen = { description = "What the server saw.", schema = { type = "string" } }
`, map[string]any{"bin": os.Args[0], "text": "yo"})
	post := r.st.get("post")
	if r.code != 0 {
		t.Fatalf("exit %d: %+v\n%s", r.code, post, r.output)
	}
	if post.Outputs["ts"] != "C2:yo:" || post.Outputs["seen"] != "[env.WF_TOKEN]" {
		t.Errorf("outputs %v", post.Outputs)
	}
	recs := stepLog(t, r, "post")
	var data logs.MCPResultData
	oneCall(t, recs, logs.SourceMCP, "post on "+os.Args[0]+" -test.run=^TestMCPStub$ -test.count=1 -- [env.WF_TOKEN]", &data)
	var stderr []string
	for _, rec := range recs[logs.KindStderr] {
		if rec.Source != logs.SourceMCP {
			t.Errorf("stderr record %+v", rec)
		}
		stderr = append(stderr, rec.Text)
	}
	if strings.Join(stderr, "|") != "stub up with [env.WF_TOKEN]|ready" || !strings.Contains(r.output, "stub up with [env.WF_TOKEN]\n") || !strings.HasSuffix(r.output, "ready") {
		t.Errorf("stderr records %q, output %q", stderr, r.output)
	}
	noSecret(t, r)
}

// A step that names a server of its file reaches it at the server's url,
// with its headers, as a step with its own url does (LRP-0046).
func TestMCPStepCallsTheServerItNames(t *testing.T) {
	t.Setenv("WF_TOKEN", secret)
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return stubServer() }, nil))
	defer srv.Close()
	r := runLooprail(t, `
[mcp-servers.chat]
url = "{{ inputs.base }}"
headers = { Authorization = "Bearer {{ env.WF_TOKEN }}" }

[[step.post]]
kind = "mcp"
description = "Posts."
server = "chat"
tool = "post"
arguments = { channel = "C1", text = "hi" }

[step.post.outputs]
seen = { description = "What the server saw.", schema = { type = "string" } }
`, map[string]any{"base": srv.URL})
	post := r.st.get("post")
	if r.code != 0 || post.Outputs["seen"] != "Bearer [env.WF_TOKEN]" {
		t.Fatalf("exit %d, outputs %v", r.code, post.Outputs)
	}
	noSecret(t, r)
}
