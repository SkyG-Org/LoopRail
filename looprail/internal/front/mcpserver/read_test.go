package mcpserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolJSON calls a tool that reads a part of a run, and gives its answer,
// one JSON block.
func toolJSON(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	res := callTool(t, cs, name, args)
	if len(res.Content) != 1 {
		t.Fatalf("%s answered %d blocks, want its JSON alone", name, len(res.Content))
	}
	return asValue(t, res.Content[0].(*mcp.TextContent).Text).(map[string]any)
}

// On every recorded run, each tool that reads a part of a run gives the
// JSON of that part's resource, and is refused where the resource is not
// found.
func TestEachReadToolGivesItsPartsResource(t *testing.T) {
	runs := recordedRuns(t)
	_, cs := resourceSession(t, newFakeRuns(runs...), 0)
	parts := []struct{ tool, part string }{
		{"get_looprail_design", "/design"}, {"get_looprail_steps", "/steps"}, {"get_looprail_requests", "/requests"},
		{"get_looprail_state", "/state"}, {"get_looprail_operator", "/operator"}, {"get_looprail_limits", "/limits"},
	}
	for _, f := range runs {
		for _, p := range parts {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: p.tool, Arguments: map[string]any{"run_id": f.ID}})
			if err != nil {
				t.Fatal(err)
			}
			read, rerr := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: RunURI + f.ID + p.part})
			if rerr != nil || read.Contents[0].Text == "null" {
				if !res.IsError {
					t.Errorf("%s of %s answered, but its resource has nothing: %v", p.tool, f.ID, rerr)
				}
				continue
			}
			if res.IsError {
				t.Errorf("%s of %s: %v", p.tool, f.ID, res.Content)
				continue
			}
			if got, want := asValue(t, res.Content[0].(*mcp.TextContent).Text), asValue(t, read.Contents[0].Text); !reflect.DeepEqual(got, want) {
				t.Errorf("%s of %s differs from its resource:\n%v\n%v", p.tool, f.ID, got, want)
			}
		}
	}
}

// A for_each run's steps list each item with its state, a step's logs are
// its log folder's records, the trail pages by record id to its end, and
// the output log from a byte offset is only what follows it.
func TestTheReadToolsPageAForEachRun(t *testing.T) {
	foreach := t.TempDir()
	if err := os.CopyFS(foreach, os.DirFS(filepath.Join(parityData, "foreach"))); err != nil {
		t.Fatal(err)
	}
	runs := recordedRuns(t)
	for i := range runs {
		if runs[i].ID == "foreach" {
			runs[i].Dir, runs[i].Events = foreach, foreach
		}
	}
	_, cs := resourceSession(t, newFakeRuns(runs...), 0)
	id := map[string]any{"run_id": "foreach"}

	var rollout map[string]any
	for _, s := range toolJSON(t, cs, "get_looprail_steps", id)["steps"].([]any) {
		if s := s.(map[string]any); s["name"] == "rollout" {
			rollout = s
		}
	}
	items, _ := rollout["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("rollout lists %d items, want 3: %v", len(items), rollout)
	}
	for i, it := range items {
		it := it.(map[string]any)
		if it["index"] != float64(i) || it["label"] == nil || it["status"] == nil {
			t.Errorf("item %d is %v", i, it)
		}
	}
	item := toolJSON(t, cs, "get_looprail_steps", map[string]any{"run_id": "foreach", "step": "rollout[1]"})
	if got, want := item, readJSON(t, cs, RunURI+"foreach/steps/rollout[1]"); !reflect.DeepEqual(got, want) {
		t.Errorf("the item differs from its resource:\n%v\n%v", got, want)
	}

	logs := toolJSON(t, cs, "get_looprail_logs", map[string]any{"run_id": "foreach", "step": "rollout", "item": 1})
	if want := readJSON(t, cs, RunURI+"foreach/logs/rollout[1]"); !reflect.DeepEqual(logs, want) {
		t.Errorf("the item's logs differ from its resource:\n%v\n%v", logs, want)
	}
	if all := toolJSON(t, cs, "get_looprail_logs", id); all["log"] != "logs" || len(all["records"].([]any)) == 0 {
		t.Errorf("the run's logs are %v", all)
	}

	// The whole trail, a page at a time from its start, holds each record
	// once, in the order of one page that holds them all.
	whole := toolJSON(t, cs, "get_looprail_trail", map[string]any{"run_id": "foreach", "limit": maxRecords})["records"].([]any)
	if len(whole) < 3 {
		t.Fatalf("the trail holds %d records", len(whole))
	}
	first := toolJSON(t, cs, "get_looprail_trail", map[string]any{"run_id": "foreach", "limit": 2})
	if len(first["records"].([]any)) != 2 || !strings.Contains(first["more"].(string), `"after"`) {
		t.Fatalf("the newest page is %v", first)
	}
	var paged []any
	after := asValue(t, strings.TrimSuffix(strings.SplitN(first["more"].(string), "get_looprail_trail ", 2)[1], " to read it from its start, a page at a time.")).(map[string]any)["after"].(string)
	for range len(whole) {
		page := toolJSON(t, cs, "get_looprail_trail", map[string]any{"run_id": "foreach", "after": after, "limit": 2})
		paged = append(paged, page["records"].([]any)...)
		next, _ := page["after"].(string)
		if next == "" {
			break
		}
		after = next
	}
	if !reflect.DeepEqual(paged, whole) {
		t.Errorf("the trail read a page at a time holds %d records, want the %d of one page", len(paged), len(whole))
	}

	rel := item["item"].(map[string]any)["output_log"].(string)
	out := filepath.Join(foreach, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(out), 0o755)
	if err := os.WriteFile(out, []byte("first line\nsecond line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tail := toolJSON(t, cs, "get_looprail_output", map[string]any{"run_id": "foreach", "step": "rollout", "item": 1})
	if tail["text"] != "first line\nsecond line\n" || tail["from"] != 0.0 || tail["next"] != 23.0 {
		t.Errorf("the output log is %v", tail)
	}
	from := toolJSON(t, cs, "get_looprail_output", map[string]any{"run_id": "foreach", "step": "rollout", "item": 1, "from": 11})
	if from["text"] != "second line\n" || from["from"] != 11.0 || from["next"] != 23.0 {
		t.Errorf("the output log from byte 11 is %v", from)
	}
	f, _ := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprint(f, "third line\n")
	f.Close()
	if more := toolJSON(t, cs, "get_looprail_output", map[string]any{"run_id": "foreach", "step": "rollout", "item": 1, "from": from["next"]}); more["text"] != "third line\n" {
		t.Errorf("what followed is %v", more)
	}

	// A page ends on a character's edge, and the next starts there.
	wide := strings.Repeat("a", outputBytes-1) + "é and on\n"
	if err := os.WriteFile(out, []byte(wide), 0o644); err != nil {
		t.Fatal(err)
	}
	page := toolJSON(t, cs, "get_looprail_output", map[string]any{"run_id": "foreach", "step": "rollout", "item": 1, "from": 0})
	if page["text"] != strings.Repeat("a", outputBytes-1) || page["next"] != float64(outputBytes-1) || page["size"] != float64(len(wide)) {
		t.Errorf("the first page ends at %v of %v", page["next"], page["size"])
	}
	if rest := toolJSON(t, cs, "get_looprail_output", map[string]any{"run_id": "foreach", "step": "rollout", "item": 1, "from": page["next"]}); rest["text"] != "é and on\n" {
		t.Errorf("the next page is %q", rest["text"])
	}
}

// Each tool that reads a part of a run from its model keeps the answer it
// gives of the golden run, testdata/<tool>.json, unless the format changes:
// go test -run TestEachReadToolKeepsItsGolden -update rewrites them.
func TestEachReadToolKeepsItsGolden(t *testing.T) {
	rv := goldenRun()
	// The tracker serves a clone of a run's model, which indexes it.
	rv.m = rv.m.Clone()
	now := time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC)
	for tool, ref := range map[string]runRef{
		"get_looprail_design": {part: partDesign}, "get_looprail_steps": {part: partSteps}, "get_looprail_requests": {part: partRequests},
		"get_looprail_state": {part: partState}, "get_looprail_operator": {part: partOperator}, "get_looprail_limits": {part: partLimits},
	} {
		v, err := partValue(rv, ref, now)
		if err != nil {
			t.Errorf("%s: %v", tool, err)
			continue
		}
		got, file := asJSON(v)+"\n", filepath.Join("testdata", tool+".json")
		if *updateGolden {
			if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if got != string(want) {
			t.Errorf("%s changed:\n%s", tool, got)
		}
	}
}
