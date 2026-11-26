package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// fakeSearchDriver runs after the live prelude, in the same script, so the
// prelude's top-level search is in scope. It reads the records, oldest
// first, and the queries from stdin, and prints the fake's answer to each.
const fakeSearchDriver = `
const input = JSON.parse(require('node:fs').readFileSync(0, 'utf8'));
window.searchRecords = input.records;
process.stdout.write(JSON.stringify(input.queries.map(q => search(new URLSearchParams(q)))));
`

// fakeSearchStubs are the little of window and document the prelude needs
// to define its fakes, outside a browser.
const fakeSearchStubs = `
globalThis.window = { addEventListener() {} };
globalThis.document = { addEventListener() {} };
`

// fakeSearchRun writes a run folder whose records differ in each field a
// search filters on, and is a Web attached to it.
func fakeSearchRun(t *testing.T) *Web {
	t.Helper()
	dir := t.TempDir()
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	zero, one := 0, 1
	type entry struct {
		step         string
		loop         int
		item         *int
		source, kind string
		text         string
	}
	for _, e := range []entry{
		{"", 0, nil, logs.SourceLooprail, logs.KindStep, "run started"},
		{"plan", 0, nil, logs.SourceAgent, logs.KindThought, "plan the deploy"},
		{"plan", 0, nil, logs.SourceAgent, logs.KindMessage, "the plan is to push the image"},
		{"plan", 0, nil, logs.SourceAgent, logs.KindFile, "docs/deploy.md"},
		{"", 0, nil, logs.SourceLooprail, logs.KindStep, "plan passed"},
		{"deploy", 0, nil, logs.SourceShell, logs.KindCall, "make image"},
		{"deploy", 0, nil, logs.SourceShell, logs.KindResult, "exit 0"},
		{"deploy/push", 0, nil, logs.SourceShell, logs.KindCall, "docker push the image"},
		{"deploy/push", 0, nil, logs.SourceShell, logs.KindOutput, "denied: push the IMAGE"},
		{"deploy/push", 0, nil, logs.SourceShell, logs.KindResult, "exit 1"},
		{"", 0, nil, logs.SourceLooprail, logs.KindQuestion, "deploy failed: retry?"},
		{"", 0, nil, logs.SourceHuman, logs.KindAnswer, "retry"},
		{"deploy/push", 1, nil, logs.SourceShell, logs.KindCall, "docker push the image again"},
		{"deploy/push", 1, nil, logs.SourceShell, logs.KindResult, "exit 0"},
		{"deployment", 0, nil, logs.SourceAPI, logs.KindCall, "GET the deploy status"},
		{"deployment", 0, nil, logs.SourceAPI, logs.KindResult, "200"},
		{"region[0]", 0, &zero, logs.SourceMCP, logs.KindCall, "probe on region"},
		{"region[0]", 0, &zero, logs.SourceMCP, logs.KindResult, "ok"},
		{"region[1]", 0, &one, logs.SourceMCP, logs.KindCall, "probe on region"},
		{"region[1]", 0, &one, logs.SourceHarness, logs.KindStderr, "region probe slow"},
		{"region[1]", 0, &one, logs.SourceMCP, logs.KindResult, "ok"},
		{"review", 0, nil, logs.SourceAgent, logs.KindThought, "review the deploy"},
		{"review", 0, nil, logs.SourceAgent, logs.KindMessage, "the push looks wrong"},
		{"review", 0, nil, logs.SourceAgent, logs.KindTask, "task: lint"},
		{"", 0, nil, logs.SourceLooprail, logs.KindStep, "review failed"},
		{"review", 1, nil, logs.SourceAgent, logs.KindThought, "review the deploy again"},
		{"review", 1, nil, logs.SourceAgent, logs.KindMessage, "the push looks right"},
		{"review", 1, nil, logs.SourceAgent, logs.KindFile, "deploy/push.sh"},
		{"", 0, nil, logs.SourceLooprail, logs.KindStep, "review passed"},
		{"", 0, nil, logs.SourceOperator, logs.KindOperator, "the operator notes the push"},
		{"", 0, nil, logs.SourceLooprail, logs.KindState, "set region done"},
		{"", 0, nil, logs.SourceLooprail, logs.KindStep, "run passed"},
	} {
		w := l.Run(nil)
		if e.step != "" {
			w = l.Step(e.step, e.loop, e.item, nil)
		}
		w.Write(logs.Entry{Source: e.source, Kind: e.kind, Text: e.text})
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	a := attachTo(t, dir)
	a.w.Sync()
	return a.w
}

// searchAnswer is a search's answer, from the server or the fake, with
// the keys it compares kept as JSON, so a string and a number differ.
type searchAnswer struct {
	Status int
	Body   struct {
		Records []struct {
			ID string `json:"id"`
		} `json:"records"`
		Before json.RawMessage `json:"before"`
		After  json.RawMessage `json:"after"`
		Count  json.RawMessage `json:"count"`
		Capped json.RawMessage `json:"capped"`
		Error  string          `json:"error"`
	}
}

func (a searchAnswer) ids() []string {
	var out []string
	for _, r := range a.Body.Records {
		out = append(out, r.ID)
	}
	return out
}

// TestTheLivePreludeSearchesAsTheServerDoes asks the fake search of the
// live page's browser tests, run under node, and the server's search the
// same queries over the same records, and compares their answers.
func TestTheLivePreludeSearchesAsTheServerDoes(t *testing.T) {
	node := nodePath(t)
	w := fakeSearchRun(t)
	rec := get(w, "content?of=search&limit=1000", "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("search everything: %d %s", rec.Code, rec.Body)
	}
	var all struct {
		Records []json.RawMessage `json:"records"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range all.Records {
		var id struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(r, &id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id.ID)
	}
	if len(ids) != 32 {
		t.Fatalf("the run holds %d records", len(ids))
	}
	slices.Reverse(all.Records)
	first, middle, last := ids[len(ids)-1], ids[len(ids)/2], ids[0]

	cases := []struct {
		query url.Values
		// sameError says the two give the same error text.
		sameError bool
	}{
		{query: url.Values{}},
		{query: url.Values{"q": {"Push the image"}}},
		{query: url.Values{"q": {"deploy"}, "limit": {"5"}}},
		{query: url.Values{"step": {"plan"}}},
		{query: url.Values{"step": {"deploy"}}},
		{query: url.Values{"step": {"deploy/push"}}},
		{query: url.Values{"step": {"region"}}},
		{query: url.Values{"step": {"region[1]"}}},
		{query: url.Values{"item": {"0"}}},
		{query: url.Values{"loop": {"1"}}},
		{query: url.Values{"loop": {"1"}, "step": {"review"}}},
		{query: url.Values{"source": {"agent"}}},
		{query: url.Values{"source": {"shell,mcp"}}},
		{query: url.Values{"source": {"!looprail,agent"}}},
		{query: url.Values{"kind": {"call"}}},
		{query: url.Values{"kind": {"call,result"}, "step": {"deploy"}}},
		{query: url.Values{"kind": {"!step"}, "q": {"review"}}},
		{query: url.Values{"step": {"nothing"}, "count": {"1"}}},
		{query: url.Values{"limit": {"1"}}},
		{query: url.Values{"before": {first}}},
		{query: url.Values{"before": {middle}, "limit": {"4"}}},
		{query: url.Values{"before": {last}, "limit": {"3"}}},
		{query: url.Values{"after": {first}, "limit": {"4"}}},
		{query: url.Values{"after": {middle}, "limit": {"3"}}},
		{query: url.Values{"after": {last}}},
		{query: url.Values{"around": {first}, "limit": {"5"}}},
		{query: url.Values{"around": {middle}, "limit": {"5"}}},
		{query: url.Values{"around": {middle}, "limit": {"4"}}},
		{query: url.Values{"around": {last}, "limit": {"5"}}},
		{query: url.Values{"around": {middle}, "limit": {"1"}}},
		{query: url.Values{"count": {"1"}}},
		{query: url.Values{"count": {"1"}, "limit": {"2"}, "source": {"shell"}, "before": {last}}},
		{query: url.Values{"around": {middle}, "limit": {"3"}, "kind": {"result"}, "count": {"1"}}},
		{query: url.Values{"after": {middle}, "limit": {"2"}, "step": {"review"}}},
		{query: url.Values{"limit": {"0"}}, sameError: true},
		{query: url.Values{"limit": {"1001"}}, sameError: true},
		{query: url.Values{"item": {"x"}}},
		{query: url.Values{"before": {middle}, "after": {first}}},
		{query: url.Values{"around": {"nonsense"}}},
	}
	var queries []string
	for _, c := range cases {
		queries = append(queries, c.query.Encode())
	}

	prelude, err := os.ReadFile(filepath.Join("..", "render", "testdata", "live-prelude.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "fakesearch.cjs")
	if err := os.WriteFile(script, []byte(fakeSearchStubs+string(prelude)+fakeSearchDriver), 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"records": all.Records, "queries": queries})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script)
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var fakes []searchAnswer
	if err := json.Unmarshal(out, &fakes); err != nil {
		t.Fatalf("the fake's answers %s: %v", out, err)
	}
	if len(fakes) != len(cases) {
		t.Fatalf("the fake gave %d answers to %d queries", len(fakes), len(cases))
	}

	for i, c := range cases {
		q := queries[i]
		rec := get(w, "content?of=search&"+q, "127.0.0.1:1")
		real := searchAnswer{Status: rec.Code}
		if err := json.Unmarshal(rec.Body.Bytes(), &real.Body); err != nil {
			t.Fatalf("%s: the server's answer %s: %v", q, rec.Body, err)
		}
		fake := fakes[i]
		if fake.Status != real.Status {
			t.Errorf("%s: the fake answers %d %s, the server %d %s", q, fake.Status, fake.Body.Error, real.Status, real.Body.Error)
			continue
		}
		if real.Status != http.StatusOK {
			if c.sameError && fake.Body.Error != real.Body.Error {
				t.Errorf("%s: the fake refuses with %q, the server with %q", q, fake.Body.Error, real.Body.Error)
			}
			continue
		}
		if !slices.Equal(fake.ids(), real.ids()) {
			t.Errorf("%s: the fake finds %v, the server %v", q, at(ids, fake.ids()), at(ids, real.ids()))
		}
		for _, k := range []struct {
			name       string
			fake, real json.RawMessage
		}{
			{"before", fake.Body.Before, real.Body.Before},
			{"after", fake.Body.After, real.Body.After},
			{"count", fake.Body.Count, real.Body.Count},
			{"capped", fake.Body.Capped, real.Body.Capped},
		} {
			if !bytes.Equal(k.fake, k.real) {
				t.Errorf("%s: the fake's %s is %s, the server's %s", q, k.name, k.fake, k.real)
			}
		}
	}
}

// nodePath is node from PATH, which the dev shell provides.
func nodePath(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not found; nix develop provides it")
		}
		t.Skip("node not found; run the test in nix develop")
	}
	return node
}

// at is where each of got lies in ids, the run's ids newest first, so a
// difference reads as positions rather than ids.
func at(ids, got []string) []int {
	out := []int{}
	for _, id := range got {
		out = append(out, slices.Index(ids, id))
	}
	return out
}
