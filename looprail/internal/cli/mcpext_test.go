package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// rawMCP speaks JSON-RPC lines to the server, as a client the SDK has no
// options for, such as one that declares capabilities.tasks, would.
type rawMCP struct {
	t      *testing.T
	in     *io.PipeWriter
	stderr *lockedBuffer
	code   chan int

	mu      sync.Mutex
	next    int
	answers map[int]chan rawAnswer
	notes   []rawNote
}

type rawAnswer struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type rawNote struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// startRawMCP serves the server for dir and initializes it with the
// client capabilities caps, returning the initialize result.
func startRawMCP(t *testing.T, dir, caps string) (*rawMCP, map[string]any) {
	t.Helper()
	return startRawMCPAs(t, dir, caps, "raw")
}

// startRawMCPAs is startRawMCP for a client that names itself client.
func startRawMCPAs(t *testing.T, dir, caps, client string) (*rawMCP, map[string]any) {
	t.Helper()
	return startRawMCPOn(t, dir, caps, client, "2025-11-25")
}

// startRawMCPOn is startRawMCPAs for a client that asks for the protocol
// version protocol.
func startRawMCPOn(t *testing.T, dir, caps, client, protocol string) (*rawMCP, map[string]any) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &rawMCP{t: t, in: inW, stderr: &lockedBuffer{}, code: make(chan int, 1), answers: map[int]chan rawAnswer{}}
	self := selfCommand(t)
	go func() {
		code := serveMCP(context.Background(), processEnviron(), []string{"--project", dir}, inR, outW, c.stderr, self, nil)
		outW.Close()
		c.code <- code
	}()
	go c.read(outR)
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-c.code:
		case <-time.After(30 * time.Second):
			t.Errorf("the server did not stop\nstderr: %s", c.stderr)
		}
	})
	var init map[string]any
	c.ok("initialize", `{"protocolVersion":"`+protocol+`","clientInfo":{"name":`+strconv.Quote(client)+`,"version":"1"},"capabilities":`+caps+`}`, &init)
	c.write(`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`)
	return c, init
}

func (c *rawMCP) read(out io.Reader) {
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var msg struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
			rawAnswer
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		c.mu.Lock()
		switch {
		case msg.ID != nil && msg.Method == "":
			if ch := c.answers[*msg.ID]; ch != nil {
				ch <- msg.rawAnswer
			}
		case msg.ID == nil:
			c.notes = append(c.notes, rawNote{Method: msg.Method, Params: msg.Params})
		}
		c.mu.Unlock()
	}
}

func (c *rawMCP) write(line string) {
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

// send sends a call without waiting for its answer, which comes on ch.
func (c *rawMCP) send(method, params string) (id int, ch chan rawAnswer) {
	c.mu.Lock()
	c.next++
	id = c.next
	ch = make(chan rawAnswer, 1)
	c.answers[id] = ch
	c.mu.Unlock()
	c.write(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params))
	return id, ch
}

func (c *rawMCP) call(method, params string) rawAnswer {
	c.t.Helper()
	_, ch := c.send(method, params)
	select {
	case a := <-ch:
		return a
	case <-time.After(60 * time.Second):
		c.t.Fatalf("%s got no answer\nstderr: %s", method, c.stderr)
	}
	return rawAnswer{}
}

func (c *rawMCP) ok(method, params string, out any) {
	c.t.Helper()
	a := c.call(method, params)
	if a.Error != nil {
		c.t.Fatalf("%s %s: %d %s", method, params, a.Error.Code, a.Error.Message)
	}
	if out != nil {
		if err := json.Unmarshal(a.Result, out); err != nil {
			c.t.Fatalf("%s: %v\n%s", method, err, a.Result)
		}
	}
}

func (c *rawMCP) fails(method, params string) string {
	c.t.Helper()
	a := c.call(method, params)
	if a.Error == nil {
		c.t.Fatalf("%s %s did not fail: %s", method, params, a.Result)
	}
	return a.Error.Message
}

// tool calls a tool that must succeed and decodes its JSON block.
func (c *rawMCP) tool(name string, args any, out any) {
	c.t.Helper()
	b, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
	var res struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		Structured json.RawMessage `json:"structuredContent"`
	}
	c.ok("tools/call", string(b), &res)
	if res.IsError {
		c.t.Fatalf("%s: %+v", name, res)
	}
	if out == nil {
		return
	}
	// A status answer's data, which a client that takes structured content
	// gets there alone.
	if len(res.Structured) > 0 && json.Unmarshal([]byte(runData(string(res.Structured))), out) == nil {
		return
	}
	for i := len(res.Content) - 1; i >= 0; i-- {
		if s := res.Content[i].Text; strings.HasPrefix(s, "{") && json.Unmarshal([]byte(runData(s)), out) == nil {
			return
		}
	}
	c.t.Fatalf("%s has no JSON block: %+v", name, res)
}

// statuses are the task statuses the server notified for task id, in order.
func (c *rawMCP) statuses(id string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, n := range c.notes {
		var task mcpserver.Task
		if n.Method == "notifications/tasks/status" && json.Unmarshal(n.Params, &task) == nil && task.ID == id {
			out = append(out, task.Status)
		}
	}
	return out
}

func (c *rawMCP) waitStatus(id, status string) {
	c.t.Helper()
	waitfor.WaitFor(c.t, fmt.Sprintf("task %s to be notified %s", id, status), func() bool {
		return slices.Contains(c.statuses(id), status)
	})
}

func capsOf(init map[string]any) map[string]any {
	caps, _ := init["capabilities"].(map[string]any)
	return caps
}

func extensionOf(init map[string]any, name string) any {
	exts, _ := capsOf(init)["extensions"].(map[string]any)
	return exts[name]
}

func TestMCPTasksFollowARunThatAsks(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "ask.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[inputs.static]\nwho = { description = \"Who.\", schema = { type = \"string\" } }\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it, {{ inputs.who }}?\"\n")
	c, init := startRawMCP(t, project, `{"tasks":{}}`)
	if capsOf(init)["tasks"] == nil || extensionOf(init, mcpserver.TasksExtension) == nil {
		t.Fatalf("capabilities %v", capsOf(init))
	}
	var st mcpserver.RunOutput
	c.tool("start_looprail", map[string]any{"file": ".agents/looprails/ask.toml", "inputs": map[string]any{"who": "ari"}}, &st)
	c.waitStatus(st.ID, "input_required")

	var task mcpserver.Task
	c.ok("tasks/get", `{"taskId":"`+st.ID+`"}`, &task)
	// The run in _meta is the run resource, at its URI.
	b, _ := json.Marshal(task.Meta[mcpserver.MetaRun])
	var s mcpserver.StatusOutput
	json.Unmarshal(b, &s)
	if task.Status != "input_required" || task.Meta[mcpserver.MetaState] != "needs_input" || task.Meta[mcpserver.MetaURI] != mcpserver.RunURI+st.ID || len(s.Runs) != 1 {
		t.Fatalf("tasks/get %+v\nrun %s", task, b)
	}
	if d := s.Runs[0]; d.ID != st.ID || d.Inputs[""]["who"] != "ari" || d.Looprail != "ask" || len(d.Pending) != 1 {
		t.Fatalf("tasks/get run %s", b)
	}
	if want := "waits for question " + s.Runs[0].Pending[0].ID + " about step approve: call provide_looprail_input "; !strings.HasPrefix(task.StatusMessage, want) {
		t.Errorf("status message %q, want it to start %q", task.StatusMessage, want)
	}
	var list struct{ Tasks []mcpserver.Task }
	c.ok("tasks/list", `{}`, &list)
	if len(list.Tasks) != 1 || list.Tasks[0].ID != st.ID {
		t.Errorf("tasks/list %+v", list)
	}

	c.tool("provide_looprail_input", map[string]any{"run_id": st.ID, "text": "yes"}, nil)
	var res struct {
		Meta       map[string]map[string]string  `json:"_meta"`
		Content    []struct{ Type, Text string } `json:"content"`
		Structured map[string]any                `json:"structuredContent"`
	}
	c.ok("tasks/result", `{"taskId":"`+st.ID+`"}`, &res)
	if res.Meta["io.modelcontextprotocol/related-task"]["taskId"] != st.ID {
		t.Errorf("tasks/result %+v", res)
	}
	if res.Structured != nil || jsonBlocks(res.Content) != 1 || !strings.HasPrefix(res.Content[0].Text, "{") {
		t.Errorf("tasks/result does not carry its data once: %+v", res)
	}
	c.waitStatus(st.ID, "completed")
	if got := c.statuses(st.ID); !slices.Equal(got, []string{"working", "input_required", "working", "completed"}) {
		t.Errorf("notified %v", got)
	}
	c.ok("tasks/get", `{"taskId":"`+st.ID+`"}`, &task)
	if task.Status != "completed" || task.Meta[mcpserver.MetaRetryable] != false {
		t.Errorf("after the run %+v", task)
	}
	c.fails("tasks/get", `{"taskId":"nope"}`)
}

func TestMCPTasksResultStopsWhenCancelled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "ask.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it?\"\n")
	c, _ := startRawMCP(t, project, `{"tasks":{}}`)
	var st mcpserver.RunOutput
	c.tool("start_looprail", map[string]any{"file": ".agents/looprails/ask.toml"}, &st)
	c.waitStatus(st.ID, "input_required")

	id, result := c.send("tasks/result", `{"taskId":"`+st.ID+`"}`)
	c.write(fmt.Sprintf(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d}}`, id))
	var task mcpserver.Task
	c.ok("tasks/get", `{"taskId":"`+st.ID+`"}`, &task)
	if task.Status != "input_required" {
		t.Errorf("tasks/get %+v", task)
	}
	c.ok("tasks/cancel", `{"taskId":"`+st.ID+`"}`, &task)
	if task.Status != "cancelled" {
		t.Errorf("tasks/cancel %+v", task)
	}
	c.waitStatus(st.ID, "cancelled")
	// The run has ended, so a tasks/result still waiting would answer now.
	c.ok("tasks/get", `{"taskId":"`+st.ID+`"}`, &task)
	select {
	case a := <-result:
		t.Errorf("the cancelled tasks/result was answered: %s", a.Result)
	case <-time.After(time.Second):
	}
}

func TestMCPTasksCancelKeepsTheCheckpoint(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	c, init := startRawMCP(t, project, `{"extensions":{"`+mcpserver.TasksExtension+`":{}}}`)
	if capsOf(init)["tasks"] == nil {
		t.Fatalf("capabilities %v", capsOf(init))
	}
	var st mcpserver.RunOutput
	c.tool("start_looprail", map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}}, &st)
	waitFile(t, filepath.Join(work, "waiting"))
	shell := readPID(t, filepath.Join(work, "shellpid"))
	var task mcpserver.Task
	c.ok("tasks/cancel", `{"taskId":"`+st.ID+`"}`, &task)
	if task.Status != "cancelled" || task.Meta[mcpserver.MetaRetryable] != true {
		t.Errorf("tasks/cancel %+v", task)
	}
	// The shell is the run's child, which init reaps once the run's process
	// went before it did, so it may be a zombie.
	if !waitfor.Gone(st.PID) || !waitfor.Exited(shell) {
		t.Errorf("after tasks/cancel: looprail run gone %v, its shell exited %v", waitfor.Gone(st.PID), waitfor.Exited(shell))
	}
	if !rundir.HasCheckpoint(st.Dir) {
		t.Error("the cancelled task left no checkpoint")
	}
	// The run takes controls, so the kill ended it with its own done event.
	c.ok("tasks/get", `{"taskId":"`+st.ID+`"}`, &task)
	b, _ := json.Marshal(task.Meta[mcpserver.MetaRun])
	var s mcpserver.StatusOutput
	if json.Unmarshal(b, &s) != nil || len(s.Runs) != 1 || s.Runs[0].End != "cancelled" || task.Status != "cancelled" {
		t.Errorf("after tasks/cancel %+v\nrun %s", task, b)
	}
	if msg := c.fails("tasks/cancel", `{"taskId":"`+st.ID+`"}`); !strings.Contains(msg, "already cancelled") {
		t.Errorf("a second cancel: %s", msg)
	}
	c.waitStatus(st.ID, "cancelled")

	c.tool("resume_looprail", map[string]any{"run_id": st.ID}, &st)
	c.waitStatus(st.ID, "completed")
	if got := c.statuses(st.ID); !slices.Equal(got, []string{"working", "cancelled", "working", "completed"}) {
		t.Errorf("notified %v", got)
	}
}

func TestMCPRunStoppedFromOutsideIsCancelled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	c, _ := startRawMCP(t, project, `{"tasks":{}}`)
	var st mcpserver.RunOutput
	c.tool("start_looprail", map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}}, &st)
	waitFile(t, filepath.Join(work, "waiting"))
	if err := syscall.Kill(st.PID, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	c.waitStatus(st.ID, "cancelled")
	c.tool("get_looprail_status", map[string]any{"run_id": st.ID}, &st)
	if st.State != "cancelled" || !st.Resumable {
		t.Errorf("after SIGINT from outside: %s, resumable %v", st.State, st.Resumable)
	}
	var task mcpserver.Task
	c.ok("tasks/get", `{"taskId":"`+st.ID+`"}`, &task)
	if task.Status != "cancelled" {
		t.Errorf("tasks/get %+v", task)
	}
}

func TestMCPWithoutLayersIsUnchanged(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "good.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"good\"\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n")
	c, init := startRawMCP(t, project, `{}`)
	if capsOf(init)["tasks"] != nil || capsOf(init)["extensions"] != nil {
		t.Errorf("capabilities %v", capsOf(init))
	}
	if msg := c.fails("tasks/list", `{}`); !strings.Contains(strings.ToLower(msg), "method not found") {
		t.Errorf("tasks/list: %s", msg)
	}
	var resources struct{ Resources []struct{ URI string } }
	c.ok("resources/list", `{}`, &resources)
	// The runs resource, the guide, the command line and each spec page.
	if len(resources.Resources) != 3+len(lrinfo.SpecPages()) {
		t.Errorf("resources %+v", resources)
	}
	c.fails("resources/read", `{"uri":"`+mcpserver.RunAppURI+`"}`)
	var tools struct{ Tools []map[string]any }
	c.ok("tools/list", `{}`, &tools)
	events := false
	for _, tool := range tools.Tools {
		if tool["_meta"] != nil {
			t.Errorf("tool %v", tool)
		}
		events = events || tool["name"] == mcpserver.EventsTool
	}
	if !events {
		t.Errorf("no %s for the model", mcpserver.EventsTool)
	}
}

func TestMCPAppsBesideTheTextResources(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "ask.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it?\"\n")
	c, init := startRawMCP(t, project, `{"extensions":{"`+mcpserver.UIExtension+`":{"mimeTypes":["`+mcpserver.AppMIMEType+`"]}}}`)
	if extensionOf(init, mcpserver.UIExtension) == nil || capsOf(init)["tasks"] != nil {
		t.Fatalf("capabilities %v", capsOf(init))
	}
	var resources struct {
		Resources []struct{ URI, MIMEType string }
	}
	c.ok("resources/list", `{}`, &resources)
	var uris []string
	for _, r := range resources.Resources {
		uris = append(uris, r.URI)
	}
	slices.Sort(uris)
	want := []string{mcpserver.RunsURI, mcpserver.GuideURI, mcpserver.CLIURI, mcpserver.RunAppURI, mcpserver.RunsAppURI}
	for _, p := range lrinfo.SpecPages() {
		want = append(want, mcpserver.SpecPageURI(p.Name))
	}
	slices.Sort(want)
	if !slices.Equal(uris, want) {
		t.Errorf("resources %v", uris)
	}
	for _, app := range mcpserver.Apps() {
		var read struct {
			Contents []struct{ URI, MIMEType, Text string }
		}
		c.ok("resources/read", `{"uri":"`+app.URI+`"}`, &read)
		if len(read.Contents) != 1 || read.Contents[0].MIMEType != mcpserver.AppMIMEType || !strings.Contains(read.Contents[0].Text, "ui/initialize") || strings.Contains(read.Contents[0].Text, "__VIEW__") {
			t.Errorf("%s: %+v", app.URI, read.Contents)
		}
	}
	index, err := lrinfo.Spec()
	if err != nil {
		t.Fatal(err)
	}
	for uri, text := range map[string]string{mcpserver.SpecURI: string(index), mcpserver.GuideURI: mcpserver.Guide()} {
		var read struct{ Contents []struct{ Text string } }
		c.ok("resources/read", `{"uri":"`+uri+`"}`, &read)
		if read.Contents[0].Text != text {
			t.Errorf("%s changed for a UI client", uri)
		}
	}

	var tools struct {
		Tools []struct {
			Name string
			Meta map[string]map[string]any `json:"_meta"`
		}
	}
	c.ok("tools/list", `{}`, &tools)
	links := map[string]any{}
	for _, tool := range tools.Tools {
		links[tool.Name] = tool.Meta["ui"]["resourceUri"]
	}
	if links["start_looprail"] != mcpserver.RunAppURI || links["list_looprails"] != mcpserver.RunsAppURI || links["looprail_ask"] != mcpserver.RunAppURI || links["get_looprail_guide"] != nil {
		t.Errorf("app links %v", links)
	}
	if _, ok := links[mcpserver.EventsTool]; !ok {
		t.Errorf("no %s for the apps", mcpserver.EventsTool)
	}

	var st mcpserver.RunOutput
	c.tool("start_looprail", map[string]any{"file": ".agents/looprails/ask.toml", "inputs": map[string]any{}}, &st)
	var d mcpserver.EventsOutput
	waitfor.WaitFor(t, "the run to ask", func() bool {
		c.tool(mcpserver.EventsTool, map[string]any{"run_id": st.ID}, &d)
		return d.State == "needs_input"
	})
	if len(d.Events) == 0 || d.Pending[0].Kind != "question" {
		t.Errorf("events %+v", d)
	}
	c.tool("provide_looprail_input", map[string]any{"run_id": st.ID, "text": "yes"}, nil)
	waitfor.WaitFor(t, "the run to pass", func() bool {
		c.tool(mcpserver.EventsTool, map[string]any{"run_id": st.ID}, &d)
		return d.State == "passed"
	})
}

// A status answer carries its data once for each client: a client that
// asks for a protocol from before structured content, Claude Code, which
// shows only structuredContent when an answer has it, and pi, which shows
// only the content, get it as the first text block, with no structured
// content and no output schema; with the App UI extension, whose App reads
// that block, a client gets both, the same data; any other client gets the
// structured content alone. The structured content is decoded as the
// status, so an answer that leaves it out, or holds less than the status,
// fails. Claude Code and pi show every block as it is: unless they declare
// the App UI extension, they get no JSON copy of another answer's text.
func TestMCPStatusDataComesOnce(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	writeProjectLooprail(t, project, "good.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"good\"\ndescription = \"Says hi.\"\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n")
	ui := `{"extensions":{"` + mcpserver.UIExtension + `":{"mimeTypes":["` + mcpserver.AppMIMEType + `"]}}}`
	status := []string{"get_looprail_status", mcpserver.AliasName("good")}
	for _, tc := range []struct {
		client, caps, protocol       string
		copies, dataText, structured bool
	}{
		{"claude-code", `{}`, "2025-11-25", false, true, false},
		{"claude-code", ui, "2025-11-25", true, true, true},
		{"pi", `{}`, "2025-11-25", false, true, false},
		{"raw", `{}`, "2025-11-25", true, false, true},
		{"raw", `{}`, "2025-03-26", true, true, false},
	} {
		c, _ := startRawMCPOn(t, project, tc.caps, tc.client, tc.protocol)
		for _, tool := range append([]string{"list_looprails", "get_looprail_capacity"}, status...) {
			var res struct {
				Content    []struct{ Type, Text string } `json:"content"`
				Structured json.RawMessage               `json:"structuredContent"`
			}
			c.ok("tools/call", `{"name":"`+tool+`","arguments":{}}`, &res)
			blocks := jsonBlocks(res.Content)
			structured := len(res.Structured) > 0 && string(res.Structured) != "null"
			if !slices.Contains(status, tool) {
				if (blocks == 1) != tc.copies || structured {
					t.Errorf("%s %s %s %s: %d JSON blocks, structured %s: %+v", tc.client, tc.caps, tc.protocol, tool, blocks, res.Structured, res.Content)
				}
				continue
			}
			data := len(res.Content) > 0 && strings.HasPrefix(res.Content[0].Text, "{")
			if data != tc.dataText || blocks != map[bool]int{true: 1}[tc.dataText] {
				t.Errorf("%s %s %s %s: %d JSON blocks, want the data as text %v: %+v", tc.client, tc.caps, tc.protocol, tool, blocks, tc.dataText, res.Content)
			}
			if structured != tc.structured {
				t.Errorf("%s %s %s %s: structured content %s, want %v", tc.client, tc.caps, tc.protocol, tool, res.Structured, tc.structured)
				continue
			}
			if !structured {
				continue
			}
			var out mcpserver.StatusOutput
			if err := json.Unmarshal(res.Structured, &out); err != nil || out.Runs == nil || out.Next == "" {
				t.Errorf("%s %s %s %s: structured content is not the status: %v %s", tc.client, tc.caps, tc.protocol, tool, err, res.Structured)
			}
			if data {
				var text, got any
				if json.Unmarshal([]byte(res.Content[0].Text), &text) != nil || json.Unmarshal(res.Structured, &got) != nil || !reflect.DeepEqual(text, got) {
					t.Errorf("%s %s %s %s: the first text block and the structured content differ:\n%s\n%s", tc.client, tc.caps, tc.protocol, tool, res.Content[0].Text, res.Structured)
				}
			}
		}
		var tools struct{ Tools []map[string]any }
		c.ok("tools/list", `{}`, &tools)
		for _, tool := range tools.Tools {
			if tool["name"] == "get_looprail_status" && (tool["outputSchema"] != nil) != tc.structured {
				t.Errorf("%s %s %s: output schema %v", tc.client, tc.caps, tc.protocol, tool["outputSchema"])
			}
		}
	}
}

func jsonBlocks(content []struct{ Type, Text string }) int {
	n := 0
	for _, block := range content {
		if strings.HasPrefix(strings.TrimSpace(block.Text), "{") {
			n++
		}
	}
	return n
}

// otherProcessRun is a run another process runs in the shared runs folder,
// for which the test's process holds run.lock.
type otherProcessRun struct {
	t      *testing.T
	dir    string
	st     rundir.State
	claim  *rundir.Claim
	events *rundir.EventsWriter
}

func startOtherProcessRun(t *testing.T, project string) *otherProcessRun {
	t.Helper()
	runs := t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	r := &otherProcessRun{t: t, dir: filepath.Join(runs, "code-1"), st: rundir.State{Looprail: "code", File: "code.toml", Project: project, Started: time.Now().UTC()}}
	claim, err := rundir.ClaimRun(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	r.claim = claim
	t.Cleanup(func() { claim.Release() })
	r.write()
	w, err := rundir.OpenEvents(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	r.events = w
	t.Cleanup(func() { w.Close() })
	abs, _ := filepath.Abs(r.dir)
	emitEvents(t, w,
		events.Design{Event: "design", Looprail: "code", Steps: []events.DesignStep{{Step: "ci", Kind: "shell"}}},
		events.Run{Event: "run", State: events.RunRunning, Dir: abs, Logs: "logs", Checkpoint: rundir.CheckpointFile})
	return r
}

func (r *otherProcessRun) write() {
	b, err := json.Marshal(r.st)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, rundir.StateFile), b, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// ask has the run ask a person a question.
func (r *otherProcessRun) ask() {
	l, err := logs.Open(r.dir, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	run := l.Run(nil)
	run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "ci", Text: "Go on?", Data: logs.QuestionData{ID: "1-1"}})
	run.Close()
	if err := l.Close(); err != nil {
		r.t.Fatal(err)
	}
	emitEvents(r.t, r.events, events.Question{Event: "question", ID: "1-1", Step: "ci", Ask: "Go on?"})
}

// end has the run pass, and its process let go of the folder.
func (r *otherProcessRun) end() {
	now, exit := time.Now().UTC(), 0
	r.st.Finished, r.st.Exit, r.st.End = &now, &exit, rundir.EndPassed
	r.write()
	emitEvents(r.t, r.events, events.Run{Event: "run", State: events.RunDone}, events.Done{Event: "done", Exit: 0, End: rundir.EndPassed})
	r.claim.Release()
}

func TestMCPTasksResultEndsWhenARunAnotherProcessRunsEnds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	run := startOtherProcessRun(t, project)
	c, _ := startRawMCP(t, project, `{"tasks":{}}`)
	var task mcpserver.Task
	c.ok("tasks/get", `{"taskId":"code-1"}`, &task)
	if task.Status != "working" {
		t.Fatalf("tasks/get %+v", task)
	}
	_, result := c.send("tasks/result", `{"taskId":"code-1"}`)
	run.end()
	// No other call: the server follows the run's folder on its own.
	select {
	case a := <-result:
		var res struct {
			Meta map[string]map[string]string `json:"_meta"`
		}
		if a.Error != nil || json.Unmarshal(a.Result, &res) != nil || res.Meta["io.modelcontextprotocol/related-task"]["taskId"] != "code-1" {
			t.Errorf("tasks/result %s, %+v", a.Result, a.Error)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("tasks/result did not answer when the run ended\nstderr: %s", c.stderr)
	}
}

func TestMCPTasksNotifyTheStatesOfARunAnotherProcessRuns(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	run := startOtherProcessRun(t, project)
	c, _ := startRawMCP(t, project, `{"tasks":{}}`)
	c.ok("tasks/get", `{"taskId":"code-1"}`, nil)
	c.waitStatus("code-1", "working")
	// No other call from here on.
	run.ask()
	c.waitStatus("code-1", "input_required")
	run.end()
	c.waitStatus("code-1", "completed")
	if got := c.statuses("code-1"); !slices.Equal(got, []string{"working", "input_required", "completed"}) {
		t.Errorf("notified %v", got)
	}
}

// logs are the notifications/message the server sent.
func (c *rawMCP) logs() []rawLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []rawLog
	for _, n := range c.notes {
		var l rawLog
		if n.Method == "notifications/message" && json.Unmarshal(n.Params, &l) == nil {
			out = append(out, l)
		}
	}
	return out
}

type rawLog struct {
	Level, Logger string
	Data          any
}

// waitState waits until get_looprail_status reports run id in state.
func (c *rawMCP) waitState(id string, state string) {
	c.t.Helper()
	waitfor.WaitFor(c.t, fmt.Sprintf("run %s to be %s", id, state), func() bool {
		var st mcpserver.RunOutput
		c.tool("get_looprail_status", map[string]any{"run_id": id, "wait_seconds": 0}, &st)
		return st.State == state
	})
}

// A client without the Tasks extension gets a log message when a run needs
// a person or fails, at or above the level it set, warning by default. One
// with the extension gets only notifications/tasks/status.
func TestMCPRunLogsForAClientWithoutTasks(t *testing.T) {
	for _, tc := range []struct {
		name, caps, level string
		want              []string
	}{
		{"no level set", `{}`, "", []string{"warning", "error"}},
		{"debug", `{}`, "debug", []string{"warning", "error"}},
		{"error", `{}`, "error", []string{"error"}},
		{"tasks", `{"tasks":{}}`, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			project := t.TempDir()
			writeProjectLooprail(t, project, "ask.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it?\"\n")
			writeProjectLooprail(t, project, "boom.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"boom\"\n[[step.boom]]\nkind = \"shell\"\ndescription = \"Runs boom.\"\nrun = [\"false\"]\n")
			c, _ := startRawMCP(t, project, tc.caps)
			if tc.level != "" {
				c.ok("logging/setLevel", `{"level":"`+tc.level+`"}`, nil)
			}
			var ask, boom mcpserver.RunOutput
			c.tool("start_looprail", map[string]any{"file": ".agents/looprails/ask.toml"}, &ask)
			c.waitState(ask.ID, "needs_input")
			c.tool("provide_looprail_input", map[string]any{"run_id": ask.ID, "text": "yes"}, nil)
			c.waitState(ask.ID, "passed")
			c.tool("start_looprail", map[string]any{"file": ".agents/looprails/boom.toml", "unattended": true}, &boom)
			c.waitState(boom.ID, "failed")
			// The server notifies the changes in order, so once it notified
			// the failed run, it has dealt with every change before it.
			if tc.want == nil {
				c.waitStatus(boom.ID, "failed")
			} else {
				waitfor.WaitFor(t, "the failed run's log message", func() bool {
					logs := c.logs()
					return len(logs) > 0 && strings.Contains(fmt.Sprint(logs[len(logs)-1].Data), boom.ID)
				})
			}
			logs := c.logs()
			var levels []string
			for _, l := range logs {
				levels = append(levels, l.Level)
				data, _ := l.Data.(string)
				id, next := boom.ID, "resume_looprail"
				if l.Level == "warning" {
					id, next = ask.ID, "provide_looprail_input"
				}
				if l.Logger != mcpserver.RunLogger || !strings.HasPrefix(data, "run "+id+": ") || !strings.Contains(data, next) {
					t.Errorf("log message %+v", l)
				}
			}
			if !slices.Equal(levels, tc.want) {
				t.Errorf("log levels %v, want %v: %+v", levels, tc.want, logs)
			}
		})
	}
}
