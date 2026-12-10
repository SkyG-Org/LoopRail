package harness

import (
	"context"
	"reflect"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
)

func TestLineDiff(t *testing.T) {
	for _, c := range []struct {
		before, after  string
		added, removed int
	}{
		{"", "a\nb\n", 2, 0},
		{"a\nb\n", "", 0, 2},
		{"a\nb\nc\n", "a\nb\nc\n", 0, 0},
		{"a\nb\nc\n", "a\nx\nc\n", 1, 1},
		{"a\nb\nc\nd\n", "a\nc\nd\ne\nf\n", 2, 1},
		{"a\nb", "a\nb\n", 0, 0},
		{"x\ny\nx\ny\n", "y\nx\ny\nx\n", 1, 1},
	} {
		added, removed := lineDiff(c.before, c.after)
		if added != c.added || removed != c.removed {
			t.Errorf("lineDiff(%q, %q) = +%d -%d, want +%d -%d", c.before, c.after, added, removed, c.added, c.removed)
		}
	}
}

func TestLineDiffPastTheCap(t *testing.T) {
	before := strings.Repeat("a\n", 3000)
	after := strings.Repeat("b\n", 3000)
	if added, removed := lineDiff("x\n"+before+"y\n", "x\n"+after+"y\n"); added != 3000 || removed != 3000 {
		t.Errorf("a diff past the cap counted +%d -%d, want +3000 -3000", added, removed)
	}
}

func TestToolChangeCountsOnceWhenCompleted(t *testing.T) {
	c := &client{}
	edit, read := acp.ToolKindEdit, acp.ToolKindRead
	pending, completed, failed := acp.ToolCallStatusPending, acp.ToolCallStatusCompleted, acp.ToolCallStatusFailed
	old := "a\nb\n"
	updates := []acp.SessionUpdate{
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "e", Kind: edit, Status: pending,
			Content: []acp.ToolCallContent{acp.ToolDiffContent("/w/f", "a\nc\nd\n", old)}}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "r", Kind: read, Status: pending}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "r", Locations: []acp.ToolCallLocation{{Path: "/w/g"}}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "e", Status: &completed}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "r", Status: &completed}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "e", Status: &completed}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "x", Kind: edit, Status: pending,
			Content: []acp.ToolCallContent{acp.ToolDiffContent("/w/h", "z\n")}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "x", Status: &failed}},
	}
	var got []Change
	for _, u := range updates {
		if e := c.toolEvent(u); e.counts() {
			got = append(got, e.change)
		}
	}
	want := []Change{{Added: 2, Removed: 1, Edited: []string{"/w/f"}}, {Read: []string{"/w/g"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changes %+v, want %+v", got, want)
	}
}

func TestToolEventLinesAndFiles(t *testing.T) {
	c := &client{}
	edit, read := acp.ToolKindEdit, acp.ToolKindRead
	pending, completed, failed := acp.ToolCallStatusPending, acp.ToolCallStatusCompleted, acp.ToolCallStatusFailed
	title := "Read /w/g"
	updates := []acp.SessionUpdate{
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "e", Title: "Edit /w/f", Kind: edit, Status: pending,
			Content: []acp.ToolCallContent{acp.ToolDiffContent("/w/f", "a\nc\n", "a\n")}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "e", Status: &completed}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "e", Status: &completed}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "r", Kind: read, Status: pending}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "r", Title: &title, Status: &completed,
			Locations: []acp.ToolCallLocation{{Path: "/w/g"}}, Content: []acp.ToolCallContent{acp.ToolContent(acp.TextBlock(strings.Repeat("x", fileExcerpt+5)))}}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "x", Title: "Run make", Status: pending}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "x", Status: &failed}},
	}
	var lines, files []string
	for _, u := range updates {
		e := c.toolEvent(u)
		if l := e.tool.Line(); l != "" {
			lines = append(lines, l)
		}
		for _, f := range e.files {
			files = append(files, f.Text())
		}
	}
	want := []string{"call: Edit /w/f", "done: Edit /w/f (+1 -0)", "call: tool call r", "done: Read /w/g", "call: Run make", "failed: Run make"}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("lines %q, want %q", lines, want)
	}
	if len(files) != 2 || files[0] != "/w/f\na\nc\n" || files[1] != "/w/g\n"+strings.Repeat("x", fileExcerpt)+"\n…" {
		t.Errorf("files %q", files)
	}
}

func TestSessionUpdateReportsToolAndFileEvents(t *testing.T) {
	var tools []ToolEvent
	var files []FileEvent
	c := &client{tasks: bgtask.New(), onTool: func(e ToolEvent) { tools = append(tools, e) }, onFile: func(f FileEvent) { files = append(files, f) }}
	edit, read := acp.ToolKindEdit, acp.ToolKindRead
	pending, inProgress, completed, failed := acp.ToolCallStatusPending, acp.ToolCallStatusInProgress, acp.ToolCallStatusCompleted, acp.ToolCallStatusFailed
	updates := []acp.SessionUpdate{
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "e", Title: "Edit /w/f", Kind: edit, Status: pending,
			Meta:    map[string]any{"claudeCode": map[string]any{"toolName": "Edit"}},
			Content: []acp.ToolCallContent{acp.ToolDiffContent("/w/f", "a\nc\nd\n", "a\nb\n")}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "e", Status: &inProgress}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "e", Status: &completed}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "r", Title: "Read /w/g", Kind: read, Status: pending,
			Locations: []acp.ToolCallLocation{{Path: "/w/g"}}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "r", Status: &completed,
			Content: []acp.ToolCallContent{acp.ToolContent(acp.TextBlock("text\n"))}}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "x", Title: "Run make", Kind: acp.ToolKindExecute, Status: pending}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "x", Status: &failed}},
	}
	for _, u := range updates {
		if err := c.SessionUpdate(context.Background(), acp.SessionNotification{Update: u}); err != nil {
			t.Fatal(err)
		}
	}
	wantTools := []ToolEvent{
		{ID: "e", Title: "Edit /w/f", Name: "Edit", State: ToolStarted},
		{ID: "e", Title: "Edit /w/f", Name: "Edit", State: ToolEnded, Added: 2, Removed: 1},
		{ID: "r", Title: "Read /w/g", Name: "read", State: ToolStarted},
		{ID: "r", Title: "Read /w/g", Name: "read", State: ToolEnded},
		{ID: "x", Title: "Run make", Name: "execute", State: ToolStarted},
		{ID: "x", Title: "Run make", Name: "execute", State: ToolFailed},
	}
	if !reflect.DeepEqual(tools, wantTools) {
		t.Errorf("tool events %+v, want %+v", tools, wantTools)
	}
	wantFiles := []FileEvent{{Path: "/w/f", Excerpt: "a\nc\nd\n", Access: FileEdited}, {Path: "/w/g", Excerpt: "text\n", Access: FileRead}}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Errorf("file events %+v, want %+v", files, wantFiles)
	}
}

func TestAFailedCallsEventHoldsItsErrorText(t *testing.T) {
	c := &client{}
	pending, completed, failed := acp.ToolCallStatusPending, acp.ToolCallStatusCompleted, acp.ToolCallStatusFailed
	text := func(s string) acp.ToolCallContent { return acp.ToolContent(acp.TextBlock(s)) }
	long := strings.Repeat("é", errorLimit+10)
	for _, tc := range []struct {
		name    string
		status  acp.ToolCallStatus
		content []acp.ToolCallContent
		want    string
	}{
		{"text", failed, []acp.ToolCallContent{text("  refused\n"), acp.ToolDiffContent("/w/f", "x"), text("read-only\n")}, "refused\n\nread-only"},
		{"long", failed, []acp.ToolCallContent{text(long)}, strings.Repeat("é", errorLimit-3) + "..."},
		{"no content", failed, nil, ""},
		{"completed", completed, []acp.ToolCallContent{text("fine")}, ""},
	} {
		c.toolEvent(acp.SessionUpdate{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: acp.ToolCallId(tc.name), Title: "state_set", Status: pending}})
		status := tc.status
		e := c.toolEvent(acp.SessionUpdate{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: acp.ToolCallId(tc.name), Status: &status, Content: tc.content}})
		if e.tool.Error != tc.want {
			t.Errorf("%s: the error is %q, want %q", tc.name, e.tool.Error, tc.want)
		}
		if n := len([]rune(e.tool.Error)); n > errorLimit {
			t.Errorf("%s: the error has %d characters", tc.name, n)
		}
		if tc.status == failed && e.tool.Line() != "failed: state_set" {
			t.Errorf("%s: the line is %q", tc.name, e.tool.Line())
		}
	}
}

func TestExecuteCallsReportTheirCommand(t *testing.T) {
	c := &client{}
	execute := acp.ToolKindExecute
	pending, completed, failed := acp.ToolCallStatusPending, acp.ToolCallStatusCompleted, acp.ToolCallStatusFailed
	updates := []acp.SessionUpdate{
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "a", Title: "`go test ./...`", Kind: execute, Status: pending,
			RawInput: map[string]any{"command": "go test ./...", "description": "Run the tests"}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "a", Status: &completed}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "b", Title: "`make lint`", Kind: execute, Status: pending}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "b", Status: &failed}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "c", Title: "x", Kind: execute, Status: pending,
			RawInput: map[string]any{"command": []any{"ls", "-la"}}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "c", Status: &completed}},
		{ToolCall: &acp.SessionUpdateToolCall{ToolCallId: "d", Title: "Search", Kind: acp.ToolKindSearch, Status: pending,
			RawInput: map[string]any{"command": "not a command"}}},
		{ToolCallUpdate: &acp.SessionToolCallUpdate{ToolCallId: "d", Status: &completed}},
	}
	var got []Change
	for _, u := range updates {
		if e := c.toolEvent(u); e.counts() {
			got = append(got, e.change)
		}
	}
	want := []Change{{Commands: []string{"go test ./..."}}, {Commands: []string{"make lint"}}, {Commands: []string{"ls -la"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changes %+v, want %+v", got, want)
	}
}
