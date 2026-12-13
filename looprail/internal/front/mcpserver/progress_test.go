package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/web2"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

type progressHarness struct {
	t    *testing.T
	dir  string
	file string
	sess *mcp.ClientSession

	mu    sync.Mutex
	notes []mcp.ProgressNotificationParams
}

// startProgress serves the server with a runner that reports step a
// running and step b pending, then step a passed once the file go exists,
// and ends once end exists.
func startProgress(t *testing.T, o Options) *progressHarness {
	t.Helper()
	h := &progressHarness{t: t, dir: t.TempDir()}
	h.file = filepath.Join(h.dir, "wf.toml")
	if err := os.WriteFile(h.file, []byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"wf\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sup := supervisor.New(supervisor.Config{Scope: h.dir, Cwd: h.dir, Command: []string{self, fakeRunner, h.dir}})
	o.Version, o.Dir, o.Home, o.Runs = "test", h.dir, t.TempDir(), supervised{sup: sup}
	s := New(o)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(context.Background(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.notes = append(h.notes, *req.Params)
		},
	})
	h.sess, err = client.Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.sess.Close()
		ss.Wait()
		sup.Shutdown()
		s.Close()
	})
	return h
}

// call makes the call, and answers its text blocks and its run.
func (h *progressHarness) call(name string, args map[string]any, token any) (string, RunOutput) {
	h.t.Helper()
	p := &mcp.CallToolParams{Name: name, Arguments: args}
	if token != nil {
		p.SetProgressToken(token)
	}
	res, err := h.sess.CallTool(context.Background(), p)
	if err != nil {
		h.t.Fatalf("%s: %v", name, err)
	}
	var parts []string
	for _, c := range res.Content {
		parts = append(parts, c.(*mcp.TextContent).Text)
	}
	if data, err := json.Marshal(res.StructuredContent); err == nil {
		parts = append([]string{string(data)}, parts...)
	}
	text := strings.Join(parts, "\n")
	if res.IsError {
		h.t.Fatalf("%s: %s", name, text)
	}
	out, err := statusData(res)
	if err != nil || len(out.Runs) != 1 {
		h.t.Fatalf("%s: %v %+v", name, err, out)
	}
	return text, out.Runs[0]
}

// statusData is a status answer's data, which a client that takes
// structured content gets there alone.
func statusData(res *mcp.CallToolResult) (StatusOutput, error) {
	var out StatusOutput
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok && isJSONObject(t.Text) {
			return out, fmt.Errorf("the data is also a text block: %s", t.Text)
		}
	}
	b, err := json.Marshal(res.StructuredContent)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}

// started starts the run without waiting and waits until both steps show.
func (h *progressHarness) started() RunOutput {
	h.t.Helper()
	_, st := h.call("start_looprail", map[string]any{"file": h.file, "wait_seconds": 0}, nil)
	waitfor.WaitFor(h.t, "both steps to show", func() bool {
		_, st = h.call("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 0}, nil)
		return len(st.Steps) == 2
	})
	return st
}

func (h *progressHarness) touch(name string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.dir, name), nil, 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *progressHarness) seen(match func(mcp.ProgressNotificationParams) bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, n := range h.notes {
		if match(n) {
			return true
		}
	}
	return false
}

func TestStatusWaitsByDefault(t *testing.T) {
	h := startProgress(t, Options{DefaultWait: time.Second})
	st := h.started()
	begin := time.Now()
	_, st = h.call("get_looprail_status", map[string]any{"run_id": st.ID}, nil)
	if waited := time.Since(begin); waited < 900*time.Millisecond || st.State != runRunning {
		t.Errorf("without wait_seconds an unchanging run answered after %s, %s", waited, st.State)
	}
	begin = time.Now()
	h.call("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 0}, nil)
	if waited := time.Since(begin); waited >= 900*time.Millisecond {
		t.Errorf("wait_seconds 0 answered after %s", waited)
	}
}

func TestStartAnswersWithTheStatus(t *testing.T) {
	h := startProgress(t, Options{DefaultWait: time.Second})
	text, st := h.call("start_looprail", map[string]any{"file": h.file}, nil)
	if len(st.Steps) != 2 || st.Steps[0].Name != "a" || st.Steps[0].Status != "running" || st.Steps[0].Model != "sonnet" || st.Follow == nil {
		t.Errorf("start gives %+v", st)
	}
	for _, want := range []string{fmt.Sprintf(`get_looprail_status {\"run_id\":\"%s\",\"since\":`, st.ID), startHint} {
		if !strings.Contains(text, want) {
			t.Errorf("start lacks %q:\n%s", want, text)
		}
	}
	for _, gone := range []string{"## Show the user", "| Step |", "## Details", "## Next"} {
		if strings.Contains(text, gone) {
			t.Errorf("start renders %q:\n%s", gone, text)
		}
	}
	// The machine line and the cursor are the last block, after the hint.
	tail := text[strings.LastIndex(text, startHint)+len(startHint):]
	if want := "\n" + MachineLinePrefix + " " + st.ID + " "; !strings.HasPrefix(tail, want) || !regexp.MustCompile(`\ncursor: \d+\n$`).MatchString(tail) {
		t.Errorf("start does not end with the machine line and the cursor after the hint:\n%q", tail)
	}
}

func TestProgressNotificationsNeedAToken(t *testing.T) {
	h := startProgress(t, Options{DefaultWait: time.Minute, ProgressEvery: time.Hour})
	st := h.started()
	done := make(chan RunOutput, 1)
	go func() {
		p := &mcp.CallToolParams{Name: "get_looprail_status", Arguments: map[string]any{"run_id": st.ID, "wait_seconds": 60}}
		p.SetProgressToken("p1")
		res, err := h.sess.CallTool(context.Background(), p)
		var out StatusOutput
		if err == nil {
			out, _ = statusData(res)
		}
		var got RunOutput
		if len(out.Runs) == 1 {
			got = out.Runs[0]
		}
		done <- got
	}()
	waitfor.WaitFor(t, "a progress notification while step a runs", func() bool {
		return h.seen(func(n mcp.ProgressNotificationParams) bool {
			return n.ProgressToken == "p1" && n.Progress == 0 && n.Total == 2 && strings.HasPrefix(n.Message, "a step 1 of 2")
		})
	})
	h.touch("go")
	if got := <-done; len(got.Steps) != 2 || got.Steps[0].Status != "passed" {
		t.Fatalf("the waiting call answered %+v", got)
	}
	waitfor.WaitFor(t, "a progress notification once step a passed", func() bool {
		return h.seen(func(n mcp.ProgressNotificationParams) bool {
			return n.ProgressToken == "p1" && n.Progress >= 1 && n.Progress < 2 && n.Total == 2 && strings.HasPrefix(n.Message, "Starting")
		})
	})

	begin := time.Now()
	h.touch("end")
	h.call("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 60}, nil)
	if waited := time.Since(begin); waited > 30*time.Second {
		t.Errorf("the ended run answered after %s", waited)
	}
	if h.seen(func(n mcp.ProgressNotificationParams) bool { return n.ProgressToken != "p1" }) {
		t.Error("a call without a token got progress notifications")
	}
}

func TestNextSaysWhatToCall(t *testing.T) {
	req := func(r *model.Request) *model.Run { return &model.Run{Requests: []*model.Request{r}} }
	for _, c := range []struct {
		state string
		f     Facts
		m     *model.Run
		want  string
	}{
		{runRunning, Facts{}, nil,
			`The run is still going. Call get_looprail_status {"run_id":"r-1","since":0,"wait_for":"step","wait_seconds":10} now, then tell the user what changed.`},
		{runAwaitingInputs, Facts{}, req(&model.Request{ID: "inputs", Kind: model.KindInputs}),
			`provide_looprail_input {"run_id":"r-1","inputs":{...}}`},
		{runNeedsInput, Facts{}, req(&model.Request{ID: "q2", Kind: model.KindQuestion, Item: ptr(1)}),
			`Ask the user what the run's pending request q2 asks, unless they already answered it, then call provide_looprail_input {"run_id":"r-1","id":"q2","text":"..."}`},
		{runNeedsInput, Facts{}, req(&model.Request{ID: "checkpoint", Kind: model.KindCheckpoint}),
			`provide_looprail_input {"continue":true,"id":"checkpoint","run_id":"r-1"}`},
		{runNeedsInput, Facts{}, req(&model.Request{ID: "proceed", Kind: model.KindProceed}),
			`provide_looprail_input {"continue":true,"id":"proceed","run_id":"r-1"}`},
		{runPassed, Facts{}, nil, "The run passed. Show the user its steps once more, with the tokens spent and the changes. There is nothing more to call."},
		{runFailed, Facts{}, nil, "There is nothing more to call."},
		{runFailed, Facts{Resumable: true}, nil, `resume_looprail {"run_id":"r-1"}`},
		{runCancelled, Facts{Resumable: true}, nil, `The run was cancelled. Show the user its steps once more. It left a checkpoint; resume_looprail continues it: resume_looprail {"run_id":"r-1"}`},
		{runInterrupted, Facts{Resumable: true}, nil, `It stopped before it finished. Show the user its steps once more. It left a checkpoint; resume_looprail continues it`},
	} {
		if got := nextStep(fixture(c.state, c.f, c.m)); !strings.Contains(got, c.want) {
			t.Errorf("%s: next is %q, want %q in it", c.state, got, c.want)
		}
	}
}

// A progress notification says what the status bar says of the same run
// at the same time: the step that runs, or the wait step and what it
// waits for, and the estimate; with more than one run, each after its id.
func TestProgressSaysWhatTheStatusBarSays(t *testing.T) {
	now := time.Now()
	began := now.Add(-130 * time.Second)
	design := func(steps ...string) *events.Design {
		d := &events.Design{Looprail: "wf"}
		for _, s := range steps {
			d.Steps = append(d.Steps, events.DesignStep{Step: s, Kind: "agent"})
		}
		return d
	}
	bar := func(rv runView) string {
		return web2.Build(web2.Input{Run: rv.m, Now: now, Waits: rv.waits}).Text()
	}
	m := model.New()
	for _, ev := range []any{
		design("code", "plan", "review", "ship"),
		&events.Step{Step: "code", Status: "passed"}, &events.Step{Step: "plan", Status: "skipped"},
		&events.Step{Step: "review", Status: "running", Model: "sonnet", Started: &began}, &events.Step{Step: "ship", Status: "pending"},
	} {
		m.Apply(ev)
	}
	running := fixture(runRunning, Facts{}, m)
	done, total, msg := progressOf([]runView{running}, now)
	if done != 2 || total != 4 || msg != bar(running) || !strings.HasPrefix(msg, "review for 2 min") {
		t.Errorf("progress %d/%d %q, the status bar says %q", done, total, msg, bar(running))
	}

	w := model.New()
	w.Apply(design("devqueue"))
	w.Apply(&events.Step{Step: "devqueue", Status: "running", Started: &began})
	ends := now.Add(50 * time.Minute)
	w.Waits = []*model.Wait{{ID: "q1", Step: "devqueue", Path: "devqueue", Description: "the CI build", Until: "api", Since: &began, Attempt: 2, Attempts: 3, Timeout: "90m", TimeoutAt: &ends,
		API: &events.WaitAPI{Requests: 9, Status: 503, Unanswered: 3, MaxUnanswered: 5}}}
	waiting := fixture(runWaiting, Facts{ID: "r-2"}, w)
	_, _, msg = progressOf([]runView{waiting}, now)
	if msg != bar(waiting) || !strings.Contains(msg, "devqueue is waiting for: the CI build") || !strings.Contains(msg, "attempt 2 of 3") {
		t.Errorf("a waiting step %q, the status bar says %q", msg, bar(waiting))
	}

	if _, _, msg := progressOf([]runView{running, waiting}, now); msg != "r-1: "+bar(running)+"; r-2: "+bar(waiting) {
		t.Errorf("two runs %q", msg)
	}
}

func TestProgressAlwaysGrows(t *testing.T) {
	p := &progress{}
	var got []float64
	for _, done := range []int{0, 0, 0, 1, 1, 0, 2} {
		got = append(got, p.next(done))
	}
	for i := 1; i < len(got); i++ {
		if got[i] <= got[i-1] {
			t.Fatalf("progress went %v", got)
		}
	}
	if got[0] != 0 || got[3] != 1 || got[6] != 2 {
		t.Errorf("a step that finishes should send the whole count: %v", got)
	}
}

// A status since a cursor waits for a step and gives only what changed,
// and every status carries its structured content and cursor.
func TestStatusSinceACursorGivesWhatChanged(t *testing.T) {
	h := startProgress(t, Options{DefaultWait: time.Second})
	st := h.started()
	callRaw := func(args map[string]any) (*mcp.CallToolResult, error) {
		return h.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "get_looprail_status", Arguments: args})
	}
	res, err := callRaw(map[string]any{"run_id": st.ID, "detail": "brief", "wait_seconds": 0})
	if err != nil || res.IsError {
		t.Fatalf("brief status: %v %+v", err, res)
	}
	out, err := statusData(res)
	if err != nil || out.Cursor == nil || !strings.Contains(res.Content[len(res.Content)-1].(*mcp.TextContent).Text, fmt.Sprintf("looprail-run: %s running 0/2\ncursor: %d\n", st.ID, *out.Cursor)) {
		t.Fatalf("structured %+v %v, content %v", out, err, res.Content)
	}
	cursor := *out.Cursor
	done := make(chan *mcp.CallToolResult, 1)
	go func() {
		res, _ := callRaw(map[string]any{"run_id": st.ID, "since": cursor, "wait_for": "step", "wait_seconds": 60})
		done <- res
	}()
	h.touch("go")
	res = <-done
	if res == nil || res.IsError {
		t.Fatalf("since %v: %+v", cursor, res)
	}
	since, err := statusData(res)
	if err != nil || len(since.Changes) == 0 || since.Changes[0].Text != "step a passed" || *since.Since != cursor {
		t.Errorf("since %v: %+v %v", cursor, since, err)
	}
	if run := since.Runs[0]; slices.ContainsFunc(run.Steps, func(s StepOutput) bool { return s.Name == "a" }) || run.Follow != nil {
		t.Errorf("since %v gives the whole status: %+v", cursor, run)
	}
	res, _ = callRaw(map[string]any{"run_id": st.ID, "since": *out.Cursor ^ 1<<51, "wait_seconds": 0})
	brief, err := statusData(res)
	if err != nil || brief.Expired == nil || brief.Since != nil || brief.Runs[0].Follow != nil || slices.ContainsFunc(brief.Runs[0].Steps, func(s StepOutput) bool { return s.Name == "a" }) {
		t.Errorf("an unknown cursor gives more than the brief status: %+v %v", brief, err)
	}
}
