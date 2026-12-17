package mcpserver

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// resourceSession serves runs to a client, with page resources a page of
// resources/list, or the default for 0.
func resourceSession(t *testing.T, runs Runs, page int) (*Server, *mcp.ClientSession) {
	t.Helper()
	return resourceSessionAt(t, runs, page, "")
}

// resourceSessionAt is resourceSession for a client that asks for the
// protocol version, the latest when empty.
func resourceSessionAt(t *testing.T, runs Runs, page int, version string) (*Server, *mcp.ClientSession) {
	t.Helper()
	s := New(Options{Version: "test", Dir: t.TempDir(), Home: t.TempDir(), Runs: runs, Log: &syncBuffer{}, DefaultWait: time.Millisecond, CLI: stubCLI, resourcePage: page})
	t.Cleanup(s.Close)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), ct, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cs.Close()
		ss.Wait()
	})
	return s, cs
}

// recordedRuns are the recorded runs of front/parity/testdata as runs the
// server found, each by the name of its folder: every other one foreign,
// so both are read the same way.
func recordedRuns(t *testing.T) []Facts {
	t.Helper()
	entries, err := os.ReadDir(parityData)
	if err != nil {
		t.Fatal(err)
	}
	var out []Facts
	for i, e := range entries {
		dir, err := filepath.Abs(filepath.Join(parityData, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, rundir.EventsFile)); err != nil {
			continue
		}
		out = append(out, Facts{ID: e.Name(), Dir: dir, Events: dir, Started: time.Date(2026, 11, 24, 0, i, 0, 0, time.UTC), Foreign: i%2 == 1})
	}
	return out
}

func readText(t *testing.T, cs *mcp.ClientSession, uri string) string {
	t.Helper()
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		t.Fatalf("read %s: %v", uri, err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("read %s: %d contents", uri, len(res.Contents))
	}
	return res.Contents[0].Text
}

func readJSON(t *testing.T, cs *mcp.ClientSession, uri string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(readText(t, cs, uri)), &v); err != nil {
		t.Fatalf("read %s: %v", uri, err)
	}
	return v
}

// wantNotFound reads uri and wants a resource-not-found error that says
// what.
func wantNotFound(t *testing.T, cs *mcp.ClientSession, uri, what string) {
	t.Helper()
	_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
	var wire *jsonrpc.Error
	if !errors.As(err, &wire) || wire.Code != jsonrpc.CodeInvalidParams || !strings.Contains(wire.Message, what) {
		t.Errorf("read %s: %v, want a resource-not-found error that names %s", uri, err, what)
	}
}

func asValue(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return v
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || res.IsError {
		msg := ""
		if res != nil && len(res.Content) > 0 {
			if tc, ok := res.Content[0].(*mcp.TextContent); ok {
				msg = tc.Text
			}
		}
		t.Fatalf("%s: %v %v %s", name, err, res, msg)
	}
	return res
}

// The data of a status answer, as its structured content.
func structured(t *testing.T, res *mcp.CallToolResult) any {
	t.Helper()
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	return asValue(t, string(b))
}

// resources/list and resources/templates/list name the runs resource, the
// documentation, each run, and the parts of a run as templates; the
// capability says a client may subscribe to them and be told the list
// changed.
func TestTheResourcesNameEveryPartOfARun(t *testing.T) {
	runs := recordedRuns(t)
	_, cs := resourceSession(t, newFakeRuns(runs...), 0)
	caps := cs.InitializeResult().Capabilities.Resources
	if caps == nil || !caps.Subscribe || !caps.ListChanged {
		t.Errorf("the resources capability is %+v, want subscribe and listChanged", caps)
	}
	var templates []string
	for rt, err := range cs.ResourceTemplates(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		templates = append(templates, rt.URITemplate+" "+rt.MIMEType)
	}
	want := []string{
		"looprail://run/{id} application/json",
		"looprail://run/{id}/design application/json",
		"looprail://run/{id}/steps application/json",
		"looprail://run/{id}/steps/{+path} application/json",
		"looprail://run/{id}/requests application/json",
		"looprail://run/{id}/requests/{request} application/json",
		"looprail://run/{id}/state application/json",
		"looprail://run/{id}/state/{+key} application/json",
		"looprail://run/{id}/operator application/json",
		"looprail://run/{id}/operator/turns/{turn} application/json",
		"looprail://run/{id}/trail application/json",
		"looprail://run/{id}/logs/{+step} application/json",
		"looprail://run/{id}/output/{+step} text/plain",
		"looprail://run/{id}/events application/json",
		"looprail://run/{id}/limits application/json",
		"looprail://run/{id}/inputs application/json",
		"looprail://run/{id}/inputs/{+prefix} application/json",
	}
	slices.Sort(templates)
	slices.Sort(want)
	if !slices.Equal(templates, want) {
		t.Errorf("the templates are\n%q\nwant\n%q", templates, want)
	}
	var uris []string
	for r, err := range cs.Resources(context.Background(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		uris = append(uris, r.URI)
	}
	for _, u := range []string{RunsURI, GuideURI, CLIURI, SpecURI, SpecPageURI("file")} {
		if !slices.Contains(uris, u) {
			t.Errorf("resources/list has no %s", u)
		}
	}
	// The runs come after the rest, newest first.
	var listed []string
	for _, u := range uris {
		if strings.HasPrefix(u, RunURI) {
			listed = append(listed, u)
		}
	}
	var wantRuns []string
	for _, f := range slices.Backward(runs) {
		wantRuns = append(wantRuns, RunURI+f.ID)
	}
	if !slices.Equal(listed, wantRuns) {
		t.Errorf("the runs listed are %q, want %q", listed, wantRuns)
	}
}

// For each recorded run, a run's resource is the JSON of the tool that
// shows the same part: the run that of get_looprail_status, its events
// that of get_looprail_events, and every run that of the listing. Foreign
// runs and the server's own are read the same way.
func TestARunResourceIsTheJSONOfItsTool(t *testing.T) {
	runs := recordedRuns(t)
	_, cs := resourceSession(t, newFakeRuns(runs...), 0)
	for _, f := range runs {
		t.Run(f.ID, func(t *testing.T) {
			status := callTool(t, cs, "get_looprail_status", map[string]any{"run_id": f.ID, "wait_seconds": 0})
			if got, want := asValue(t, readText(t, cs, RunURI+f.ID)), structured(t, status); !reflect.DeepEqual(got, want) {
				t.Errorf("the run's resource differs from its status:\n%v\n%v", got, want)
			}
			ev := callTool(t, cs, "get_looprail_events", map[string]any{"run_id": f.ID})
			// The events answer keeps the keys it always had: the looprail's name
			// as loop, and the raw lines as events.
			if e := asValue(t, ev.Content[0].(*mcp.TextContent).Text).(map[string]any); e["loop"] != e["looprail"] {
				t.Errorf("the events answer gives loop %v, want the looprail %v", e["loop"], e["looprail"])
			} else if _, ok := e["events"].([]any); !ok {
				t.Errorf("the events answer gives events %T, want its raw lines", e["events"])
			}
			if got, want := asValue(t, readText(t, cs, RunURI+f.ID+"/events")), asValue(t, ev.Content[0].(*mcp.TextContent).Text); !reflect.DeepEqual(got, want) {
				t.Errorf("the events resource differs from get_looprail_events:\n%v\n%v", got, want)
			}
		})
	}
	list := callTool(t, cs, "get_looprail_status", map[string]any{"wait_seconds": 0, "limit": len(runs)})
	if got, want := asValue(t, readText(t, cs, RunsURI)), structured(t, list); !reflect.DeepEqual(got, want) {
		t.Errorf("the runs resource differs from the listing:\n%v\n%v", got, want)
	}
}

// Each part of a run reads what the run has, and a part the run does not
// have is a resource-not-found error that names it.
func TestEachPartOfARecordedRunReads(t *testing.T) {
	// The foreach run, with a [state] and an output log of its own.
	foreach := appendedRun(t, "foreach", `{"event":"state","run":"","values":{"n":1},"change":{"step":"plan","loop":1,"op":"set","name":"n","at":"2026-11-24T23:42:26Z"}}`)
	// The passed run, with a looprail step w on its second loop, whose
	// first loop's run had a [state].
	looped := appendedRun(t, "passed",
		`{"event":"step","step":"w","status":"running","loops":1}`,
		`{"event":"step","step":"w[0]/probe","loop_path":"w@1[0]/probe","status":"passed","loops":1}`,
		`{"event":"state","run":"w[0]/","loop_path":"w@1[0]","values":{"seen":2},"change":{"step":"w[0]/probe","loop":1,"op":"set","name":"seen","at":"2026-11-24T23:42:26Z"}}`,
		`{"event":"step","step":"w","status":"running","loops":2}`,
		`{"event":"step","step":"w[0]/probe","loop_path":"w@2[0]/probe","status":"running","loops":1}`,
	)
	runs := recordedRuns(t)
	for i := range runs {
		if runs[i].ID == "foreach" {
			runs[i].Dir, runs[i].Events = foreach, foreach
		}
	}
	runs = append(runs, Facts{ID: "looped", Dir: looped, Events: looped, Started: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)})
	_, cs := resourceSession(t, newFakeRuns(runs...), 0)
	run := func(id, part string) string { return RunURI + id + part }
	item := readJSON(t, cs, run("foreach", "/steps/rollout[1]"))
	it := item["item"].(map[string]any)
	if it["index"] != 1.0 || it["label"] != `"us"` {
		t.Errorf("rollout[1] is %v", it)
	}
	out := filepath.Join(foreach, filepath.FromSlash(it["output_log"].(string)))
	os.MkdirAll(filepath.Dir(out), 0o755)
	long := strings.Repeat("a line of output\n", outputBytes/10)
	if err := os.WriteFile(out, []byte(long+"the last line\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if d := readJSON(t, cs, run("foreach", "/design")); d["looprail"] != "regions" {
		t.Errorf("the design is %v", d)
	}
	steps := readJSON(t, cs, run("foreach", "/steps"))
	if n := len(steps["steps"].([]any)); n != 3 {
		t.Errorf("the run has %d steps, want 3", n)
	}
	step := readJSON(t, cs, run("foreach", "/steps/rollout"))
	if items := step["step"].(map[string]any)["items"].([]any); len(items) != 3 {
		t.Errorf("rollout has %d items, want 3", len(items))
	}
	wantNotFound(t, cs, run("foreach", "/steps/nope[7]"), `"nope[7]"`)
	wantNotFound(t, cs, run("foreach", "/steps/rollout[9]"), `"rollout[9]"`)

	if st := readJSON(t, cs, run("foreach", "/state")); st["values"].(map[string]any)["n"] != 1.0 || st["entries"].(map[string]any)["n"] == nil {
		t.Errorf("the state is %v", st)
	}
	wantNotFound(t, cs, run("foreach", "/state/w@1[0]"), `"w@1[0]"`)
	if st := readJSON(t, cs, run("looped", "/state/w@1[0]")); st["key"] != "w@1[0]" || st["values"].(map[string]any)["seen"] != 2.0 ||
		!reflect.DeepEqual(st["entries"].(map[string]any)["seen"].(map[string]any)["writers"], []any{"w[0]/probe"}) {
		t.Errorf("the state of w's first loop is %v", st)
	}
	for path, status := range map[string]string{"w@1[0]/probe": "passed", "w[0]/probe": "running"} {
		if s := readJSON(t, cs, run("looped", "/steps/"+path))["step"].(map[string]any); s["name"] != path || s["status"] != status {
			t.Errorf("the step %s is %v, want it %s", path, s, status)
		}
	}
	wantNotFound(t, cs, run("passed", "/state"), "[state]")

	if trail := readJSON(t, cs, run("foreach", "/trail")); len(trail["records"].([]any)) == 0 {
		t.Errorf("the trail has no records")
	}
	if logs := readJSON(t, cs, run("foreach", "/logs/rollout[1]")); logs["log"] != "logs/0001/rollout~1~1" || len(logs["records"].([]any)) == 0 {
		t.Errorf("the item's logs are %v", logs)
	}
	text := readText(t, cs, run("foreach", "/output/rollout[1]"))
	if !strings.HasPrefix(text, "[looprail: the first ") || !strings.Contains(text, out) || !strings.HasSuffix(text, "the last line\n") || len(text) > outputBytes+300 {
		t.Errorf("the output is cut wrong: %q…", text[:min(len(text), 200)])
	}
	wantNotFound(t, cs, run("foreach", "/output/plan"), "output log")
	if lim := readJSON(t, cs, run("foreach", "/limits")); len(lim["limits"].(map[string]any)) != 0 {
		t.Errorf("a run that ended holds limits %v", lim)
	}

	reqs := readJSON(t, cs, run("migrate", "/requests"))["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("the migrate run has %d requests, want 1", len(reqs))
	}
	id := reqs[0].(map[string]any)["id"].(string)
	if r := readJSON(t, cs, run("migrate", "/requests/"+id)); r["request"].(map[string]any)["kind"] != "migrate" {
		t.Errorf("the request is %v", r)
	}
	wantNotFound(t, cs, run("migrate", "/requests/q99"), `"q99"`)

	op := readJSON(t, cs, run("failure", "/operator"))
	if turns := op["turns"].([]any); len(turns) == 0 {
		t.Fatalf("the operator has no turns: %v", op)
	}
	if turn := readJSON(t, cs, run("failure", "/operator/turns/1")); turn["turn"].(map[string]any)["dir"] != "operator/turns/1" {
		t.Errorf("turn 1 is %v", turn)
	}
	wantNotFound(t, cs, run("failure", "/operator/turns/99"), `"99"`)
	wantNotFound(t, cs, run("passed", "/operator"), "no operator")

	wantNotFound(t, cs, run("gone", ""), `"gone"`)
	wantNotFound(t, cs, run("passed", "/bogus"), "bogus")
}

// appendedRun is a copy of the recorded run from, in a folder of its own,
// with lines added to its events.
func appendedRun(t *testing.T, from string, lines ...string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join(parityData, from))); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(dir, rundir.EventsFile), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, l := range lines {
		if _, err := fmt.Fprintln(f, l); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// resources/list pages the runs with a cursor, and following it lists each
// run once, newest first.
func TestResourcesListPagesTheRuns(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join(parityData, "passed"))
	if err != nil {
		t.Fatal(err)
	}
	var runs []Facts
	for i := range 7 {
		runs = append(runs, Facts{ID: fmt.Sprintf("r-%d", i), Dir: dir, Events: dir, Started: time.Date(2026, 11, 24, 0, i, 0, 0, time.UTC)})
	}
	s, cs := resourceSession(t, newFakeRuns(runs...), 3)
	var listed []string
	pages := 0
	cursor := ""
	for {
		res, err := cs.ListResources(context.Background(), &mcp.ListResourcesParams{Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if len(res.Resources) > 3 {
			t.Fatalf("a page holds %d resources, more than 3", len(res.Resources))
		}
		for _, r := range res.Resources {
			listed = append(listed, r.URI)
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	var gotRuns []string
	for _, u := range listed {
		if strings.HasPrefix(u, RunURI) {
			gotRuns = append(gotRuns, strings.TrimPrefix(u, RunURI))
		}
	}
	want := []string{"r-6", "r-5", "r-4", "r-3", "r-2", "r-1", "r-0"}
	if !slices.Equal(gotRuns, want) {
		t.Errorf("the runs listed are %q, want %q", gotRuns, want)
	}
	if n := len(listed) - len(gotRuns); n != len(s.h.listed) {
		t.Errorf("%d other resources listed, want %d", n, len(s.h.listed))
	}
	if wantPages := (len(listed) + 2) / 3; pages != wantPages {
		t.Errorf("%d pages, want %d", pages, wantPages)
	}
	for _, bad := range []string{"nonsense", listCursor{Fixed: len(s.h.listed) + 1}.encode(), listCursor{Fixed: 1, ID: "r-3"}.encode()} {
		if _, err := cs.ListResources(context.Background(), &mcp.ListResourcesParams{Cursor: bad}); err == nil {
			t.Errorf("the cursor %q, which resources/list never gave, lists", bad)
		}
	}
}

// A client subscribes to each resource of a run and unsubscribes, and the
// server records what it watches: with resources/subscribe, and with the
// subscriptions/listen stream of the latest protocol, which subscribes
// once the stream is open and unsubscribes once it ends.
func TestAClientSubscribesToEachResource(t *testing.T) {
	uris := []string{RunsURI, GuideURI}
	for _, r := range RunResources() {
		u := strings.NewReplacer("{id}", "foreach", "{+path}", "rollout[1]", "{request}", "q1", "{+key}", "w@1[0]", "{turn}", "1", "{+step}", "plan").Replace(r.URITemplate)
		uris = append(uris, u)
	}
	ctx := context.Background()
	for _, version := range []string{"2025-11-25", ""} {
		t.Run(cmp.Or(version, "latest"), func(t *testing.T) {
			s, cs := resourceSessionAt(t, newFakeRuns(recordedRuns(t)...), 0, version)
			for _, u := range uris {
				if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: u}); err != nil {
					t.Errorf("subscribe %s: %v", u, err)
				}
				waitfor.WaitFor(t, "the subscription to "+u, func() bool { return len(s.h.subs.watching(u)) == 1 })
				if err := cs.Unsubscribe(ctx, &mcp.UnsubscribeParams{URI: u}); err != nil {
					t.Errorf("unsubscribe %s: %v", u, err)
				}
				waitfor.WaitFor(t, "the end of the subscription to "+u, func() bool { return len(s.h.subs.watching(u)) == 0 })
			}
			if version == "" {
				return
			}
			// A session subscribes to at most maxSubscriptions resources,
			// made-up runs too, and may subscribe again to one it watches.
			s.h.o.maxSubscriptions = 2
			for _, u := range []string{RunURI + "made-up-1", RunURI + "made-up-2", RunURI + "made-up-2"} {
				if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: u}); err != nil {
					t.Errorf("subscribe %s: %v", u, err)
				}
			}
			if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: RunURI + "made-up-3"}); err == nil || !strings.Contains(err.Error(), "2 resources") {
				t.Errorf("a third subscription: %v, want it refused", err)
			}
			if err := cs.Unsubscribe(ctx, &mcp.UnsubscribeParams{URI: RunURI + "made-up-1"}); err != nil {
				t.Fatal(err)
			}
			if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: RunURI + "made-up-3"}); err != nil {
				t.Errorf("a subscription after an unsubscribe: %v", err)
			}
			if err := cs.Subscribe(ctx, &mcp.SubscribeParams{URI: "looprail://nothing"}); err == nil {
				t.Errorf("a subscription to a resource the server does not have was taken")
			}
		})
	}
}

// brokenRuns is fakeRuns whose runs folder cannot be read for one run.
type brokenRuns struct{ *fakeRuns }

func (r brokenRuns) Runs(id string) ([]Facts, error) {
	if id != "" {
		return nil, errors.New("read runs folder: input/output error")
	}
	return r.fakeRuns.Runs(id)
}

// A run that cannot be read is an internal error that says why, not a run
// the server does not know.
func TestAnUnreadableRunIsAnInternalError(t *testing.T) {
	_, cs := resourceSession(t, brokenRuns{newFakeRuns(recordedRuns(t)...)}, 0)
	for _, part := range []string{"", "/steps", "/events"} {
		uri := RunURI + "passed" + part
		_, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
		var wire *jsonrpc.Error
		if !errors.As(err, &wire) || wire.Code != jsonrpc.CodeInternalError || !strings.Contains(wire.Message, "input/output error") || strings.Contains(wire.Message, "knows no run") {
			t.Errorf("read %s: %v, want an internal error that says why", uri, err)
		}
	}
}
