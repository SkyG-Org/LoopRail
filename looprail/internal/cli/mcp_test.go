package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

const processMarker = "looprail-process"

// TestLooprailProcess is looprail itself when the test binary is started by
// selfCommand: the MCP server, or a run the server started.
func TestLooprailProcess(t *testing.T) {
	args := flag.Args()
	if len(args) < 2 || args[0] != processMarker {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var code int
	if args[1] == "mcp" {
		code = serveMCP(ctx, processEnviron(), args[2:], os.Stdin, os.Stdout, os.Stderr, selfCommand(t), nil)
	} else {
		code = Run(ctx, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	stop()
	os.Exit(code)
}

func selfCommand(t testing.TB) []string {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{self, "-test.run=^TestLooprailProcess$", "--", processMarker}
}

type mcpHarness struct {
	t      *testing.T
	dir    string
	sess   *mcp.ClientSession
	code   chan int
	stderr *lockedBuffer
	// stdout holds the bytes the server wrote, as the client read them.
	stdout *lockedBuffer
}

// homeEnviron is this process's environment with a home of the test's own,
// none of the notify variables, and the variables kv, KEY=value, so the
// test's servers, runs, kind limits and notifications share nothing with
// another test's or the person's, and the test can run in parallel.
func homeEnviron(t *testing.T, kv ...string) environ {
	t.Helper()
	env := processEnviron()
	env.vars = slices.DeleteFunc(env.vars, func(v string) bool {
		k, _, _ := strings.Cut(v, "=")
		return k == "HOME" || k == notify.EnvNotify || k == notify.EnvNotifyCommand || k == notify.EnvTestSink
	})
	env.vars = slices.Concat(env.vars, []string{"HOME=" + t.TempDir()}, kv)
	return env
}

// startMCP serves the MCP server for the project folder dir over pipes, as
// looprail mcp does over stdin and stdout, and connects the SDK's client.
func startMCP(t *testing.T, dir string, args ...string) *mcpHarness {
	t.Helper()
	return startMCPIn(t, processEnviron(), dir, args...)
}

// startMCPIn is startMCP with the server in the environment env.
func startMCPIn(t *testing.T, env environ, dir string, args ...string) *mcpHarness {
	t.Helper()
	return startMCPWith(t, env, nil, dir, args...)
}

// startMCPWith is startMCPIn with wrap wrapping the front end of each run
// the server follows.
func startMCPWith(t *testing.T, env environ, wrap frontWrap, dir string, args ...string) *mcpHarness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	h := &mcpHarness{t: t, dir: dir, code: make(chan int, 1), stderr: &lockedBuffer{}, stdout: &lockedBuffer{}}
	self := selfCommand(t)
	go func() {
		code := serveMCP(context.Background(), env, append([]string{"--project", dir}, args...), inR, io.MultiWriter(outW, h.stdout), h.stderr, self, wrap)
		outW.Close()
		h.code <- code
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.sess = sess
	t.Cleanup(func() { h.close() })
	return h
}

// close ends the server's stdin and waits for it to stop its runs.
func (h *mcpHarness) close() int {
	h.t.Helper()
	h.sess.Close()
	select {
	case code := <-h.code:
		h.code <- code
		return code
	case <-time.After(30 * time.Second):
		h.t.Fatalf("the server did not stop after its stdin closed\nstderr: %s", h.stderr)
	}
	return -1
}

func (h *mcpHarness) call(name string, args any) *mcp.CallToolResult {
	h.t.Helper()
	res, err := h.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		h.t.Fatalf("%s: %v", name, err)
	}
	return res
}

func resultText(res *mcp.CallToolResult, i int) string {
	if i >= len(res.Content) {
		return ""
	}
	if tc, ok := res.Content[i].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

// ok calls a tool that must succeed and decodes its JSON block into out:
// for an answer about one run, the run in its data. It answers a status
// answer's data, indented as its JSON block is, or else the first block.
func (h *mcpHarness) ok(name string, args, out any) string {
	h.t.Helper()
	res := h.call(name, args)
	if res.IsError {
		h.t.Fatalf("%s %v: %s\nstderr: %s", name, args, resultText(res, 0), h.stderr)
	}
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero()
		data := jsonBlock(res)
		if _, whole := out.(*mcpserver.StatusOutput); whole {
			data = statusData(res)
		}
		if err := json.Unmarshal([]byte(data), out); err != nil {
			h.t.Fatalf("%s: the JSON block does not decode: %v\n%s", name, err, data)
		}
	}
	if res.StructuredContent != nil {
		return statusData(res)
	}
	return resultText(res, 0)
}

// jsonBlock is a status answer's data, or else the first block of res that
// holds a JSON object, as runData gives it.
func jsonBlock(res *mcp.CallToolResult) string {
	return runData(statusData(res))
}

// statusData is the JSON of a status answer's structured content, which a
// client that takes it gets alone, or else the first block of res that
// holds a JSON object.
func statusData(res *mcp.CallToolResult) string {
	if res.StructuredContent != nil {
		b, _ := json.MarshalIndent(res.StructuredContent, "", "  ")
		return string(b)
	}
	for i := range res.Content {
		if s := resultText(res, i); strings.HasPrefix(s, "{") {
			return s
		}
	}
	return ""
}

// runData is the run in the JSON data s of an answer about one run, which
// has a cursor, and s as it is for any other answer.
func runData(s string) string {
	var data struct {
		Runs   []json.RawMessage `json:"runs"`
		Cursor *uint64           `json:"cursor"`
	}
	if json.Unmarshal([]byte(s), &data) == nil && data.Cursor != nil && len(data.Runs) == 1 {
		return string(data.Runs[0])
	}
	return s
}

// fails calls a tool that must fail and returns its message.
func (h *mcpHarness) fails(name string, args any) string {
	h.t.Helper()
	res := h.call(name, args)
	if !res.IsError {
		h.t.Fatalf("%s %v did not fail: %s", name, args, resultText(res, 0))
	}
	return resultText(res, 0)
}

func (h *mcpHarness) start(args map[string]any) mcpserver.RunOutput {
	h.t.Helper()
	var st mcpserver.RunOutput
	if _, ok := args["wait_seconds"]; !ok {
		args["wait_seconds"] = 0
	}
	h.ok("start_looprail", args, &st)
	return st
}

func (h *mcpHarness) status(id string) mcpserver.RunOutput {
	h.t.Helper()
	var st mcpserver.RunOutput
	h.ok("get_looprail_status", map[string]any{"run_id": id, "wait_seconds": 0}, &st)
	return st
}

// waitState long-polls the run until it is in state.
func (h *mcpHarness) waitState(id string, state string) mcpserver.RunOutput {
	h.t.Helper()
	var st mcpserver.RunOutput
	waitfor.WaitFor(h.t, fmt.Sprintf("run %s to be %s", id, state), func() bool {
		h.ok("get_looprail_status", map[string]any{"run_id": id, "wait_seconds": 1}, &st)
		return st.State == state
	})
	return st
}

func (h *mcpHarness) provide(args map[string]any) mcpserver.RunOutput {
	h.t.Helper()
	var st mcpserver.RunOutput
	h.ok("provide_looprail_input", args, &st)
	return st
}

func writeProjectLooprail(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, ".agents", "looprails", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	var pid int
	if _, err := fmt.Sscan(readLog(t, path), &pid); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return pid
}

var toolNames = []string{
	"ask_operator", "cancel_looprail", "control_looprail_run", "get_looprail_capacity", "get_looprail_cli", "get_looprail_design", "get_looprail_events", "get_looprail_file_spec",
	"get_looprail_guide", "get_looprail_inputs", "get_looprail_limits", "get_looprail_logs", "get_looprail_migration", "get_looprail_operator", "get_looprail_output", "get_looprail_requests",
	"get_looprail_state", "get_looprail_status", "get_looprail_steps", "get_looprail_trail",
	"list_looprails", "migrate_looprail", "provide_looprail_input", "reflect", "resume_looprail", "set_looprail_title", "signal_looprail", "start_looprail", "stop_operator_turn", "validate_looprail",
}

func TestMCPToolsAndResources(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project := t.TempDir()
	good := writeProjectLooprail(t, project, "good.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"good\"\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n")
	bad := writeProjectLooprail(t, project, "bad.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"bad\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ inputs.tag }}\"]\n")
	h := startMCPIn(t, env, project)

	if !strings.Contains(h.sess.InitializeResult().Instructions, "provide_looprail_input") {
		t.Errorf("instructions %q", h.sess.InitializeResult().Instructions)
	}
	tools, err := h.sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	wantNames := append(slices.Clone(toolNames), "looprail_good")
	sort.Strings(wantNames)
	if !reflect.DeepEqual(names, wantNames) {
		t.Errorf("tools %v", names)
	}
	if !strings.Contains(h.stderr.String(), bad+" is not valid, so it has no tool") {
		t.Errorf("stderr %q", h.stderr)
	}
	resources, err := h.sess.ListResources(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// The runs resource, the guide, the command line and each spec page; the
	// project has no run.
	pages := lrinfo.SpecPages()
	if len(resources.Resources) != 3+len(pages) || resources.Resources[0].URI != mcpserver.RunsURI {
		t.Errorf("resources %v", resources.Resources)
	}

	guide, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: mcpserver.GuideURI})
	if err != nil {
		t.Fatalf("%s: %v", mcpserver.GuideURI, err)
	}
	if twin := h.ok("get_looprail_guide", map[string]any{}, nil); guide.Contents[0].Text != twin || twin == "" {
		t.Errorf("%s and get_looprail_guide differ", mcpserver.GuideURI)
	}
	var help strings.Builder
	Run(context.Background(), []string{"help", "--json"}, nil, &help, io.Discard)
	cli, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: mcpserver.CLIURI})
	if err != nil {
		t.Fatalf("%s: %v", mcpserver.CLIURI, err)
	}
	if twin := h.ok("get_looprail_cli", map[string]any{}, nil); cli.Contents[0].Text != twin || twin != help.String() {
		t.Errorf("%s and get_looprail_cli differ, or are not what looprail help --json prints", mcpserver.CLIURI)
	}
	help.Reset()
	Run(context.Background(), []string{"help", "--json", "runs", "resume"}, nil, &help, io.Discard)
	if text := h.ok("get_looprail_cli", map[string]any{"command": "runs resume"}, nil); text != help.String() {
		t.Errorf("get_looprail_cli runs resume is not what looprail help --json runs resume prints: %q", text)
	}
	if text := h.fails("get_looprail_cli", map[string]any{"command": "nope"}); !strings.Contains(text, `"nope" is not a command; the commands are `+strings.Join(commandNames(), ", ")) {
		t.Errorf("an unknown command: %q", text)
	}
	for _, p := range pages {
		want, err := lrinfo.SpecPageText(p.Name)
		if err != nil {
			t.Fatal(err)
		}
		args := map[string]any{"page": p.Name}
		if p.Name == "index" {
			args = map[string]any{}
		}
		uri := mcpserver.SpecPageURI(p.Name)
		res, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri})
		if err != nil {
			t.Fatalf("%s: %v", uri, err)
		}
		if twin := h.ok("get_looprail_file_spec", args, nil); res.Contents[0].Text != twin || twin != string(want) {
			t.Errorf("%s and get_looprail_file_spec %v differ, or are not what looprail spec %s prints", uri, args, p.Name)
		}
	}
	if index, _ := lrinfo.Spec(); h.ok("get_looprail_file_spec", map[string]any{"page": "index"}, nil) != string(index) {
		t.Error("get_looprail_file_spec with page index is not the index")
	}
	if text := h.fails("get_looprail_file_spec", map[string]any{"page": "nope"}); !strings.Contains(text, `the spec has no page "nope"; its pages are index, file,`) {
		t.Errorf("an unknown page: %q", text)
	}

	var v struct {
		Valid  bool `json:"valid"`
		Errors []struct {
			Field string `json:"field"`
			Rule  string `json:"rule"`
		} `json:"errors"`
	}
	text := h.ok("validate_looprail", map[string]any{"file": bad}, &v)
	if v.Valid || len(v.Errors) != 1 || v.Errors[0].Field != "step.a.run[0]" || v.Errors[0].Rule != "no-such-input" {
		t.Errorf("validate: %+v", v)
	}
	var out, errOut strings.Builder
	Run(context.Background(), []string{"validate", bad}, nil, &out, &errOut)
	if out.String() != "" || "looprail: "+text != errOut.String() {
		t.Errorf("validate_looprail says %q, looprail validate %q, stderr %q", text, out.String(), errOut.String())
	}
	if text := h.ok("validate_looprail", map[string]any{"file": good}, nil); text != good+" is valid\n" {
		t.Errorf("validate good: %q", text)
	}
	h.fails("validate_looprail", map[string]any{"file": 3})

	var listing struct {
		Looprails []struct {
			Name  string `json:"name"`
			Scope string `json:"scope"`
		} `json:"loops"`
	}
	text = h.ok("list_looprails", map[string]any{}, &listing)
	out.Reset()
	if home, err := env.home(); err == nil {
		if res, err := catalog.List(project, home, false); err == nil {
			res.WriteText(&out)
		}
	}
	if text != out.String() || len(listing.Looprails) != 2 {
		t.Errorf("list_looprails says %q (%+v), the catalog's text %q", text, listing, out.String())
	}
	h.ok("list_looprails", map[string]any{"scope": "global"}, &listing)
	if len(listing.Looprails) != 0 {
		t.Errorf("global scope %+v", listing)
	}
	if code := h.close(); code != 0 {
		t.Errorf("exit %d", code)
	}
}

func TestMCPOverStdio(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project := t.TempDir()
	wf := writeProjectLooprail(t, project, "ask.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it?\"\n")
	args := append(selfCommand(t), "mcp", "--project", project)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = env.vars
	stderr := &lockedBuffer{}
	cmd.Stderr = stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd, TerminateDuration: 20 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &mcpHarness{t: t, dir: project, sess: sess, stderr: stderr}
	st := h.start(map[string]any{"file": wf})
	st = h.waitState(st.ID, "needs_input")
	pid := st.PID
	if pid == 0 {
		t.Fatalf("no pid: %+v", st)
	}
	if err := sess.Close(); err != nil {
		t.Errorf("close: %v\nstderr: %s", err, stderr)
	}
	if code := cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("the server exited %d\nstderr: %s", code, stderr)
	}
	if !waitfor.Gone(pid) {
		t.Errorf("the run's process %d is still there after the server's stdin closed", pid)
	}
	if !strings.Contains(stderr.String(), "ended cancelled") {
		t.Errorf("stderr %s", stderr)
	}
}

const inputsLooprail = `
[metadata]
spec_version = "1.0.0"
name = "greet"

[inputs.static]
work = { description = "The work.", schema = { type = "string" } }
who = { description = "The who.", schema = { type = "string", minLength = 1 } }

[[step.write]]
kind = "shell"
description = "Runs write."
cwd = "{{ inputs.work }}"
run = ["echo hello {{ inputs.who }} > out"]
`

func TestMCPInputsThenRun(t *testing.T) {
	t.Parallel()
	shared := t.TempDir()
	env := homeEnviron(t, rundir.RunDirEnv+"="+shared)
	project, work := t.TempDir(), t.TempDir()
	wf := writeProjectLooprail(t, project, "greet.toml", inputsLooprail)
	h := startMCPIn(t, env, project)
	st := h.start(map[string]any{"file": ".agents/looprails/greet.toml"})
	if st.State != "awaiting_inputs" || len(st.Pending) != 1 || st.Pending[0].Kind != "inputs" {
		t.Fatalf("after start: %+v", st)
	}
	var fields []map[string]any
	raw, _ := json.Marshal(st.Pending[0].Schema)
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 2 || fields[0]["name"] != "work" || fields[1]["schema"].(map[string]any)["minLength"] != 1.0 {
		t.Fatalf("schema %s", st.Pending[0].Schema)
	}
	if !strings.HasPrefix(st.Dir, filepath.Join(shared, "greet-")) || filepath.Base(st.Dir) != st.ID {
		t.Errorf("run folder %s for run %s", st.Dir, st.ID)
	}
	if st.File != wf {
		t.Errorf("file %s", st.File)
	}

	h.fails("provide_looprail_input", map[string]any{"run_id": st.ID, "text": "hi"})
	h.fails("provide_looprail_input", map[string]any{"run_id": st.ID})
	st = h.provide(map[string]any{"run_id": st.ID, "inputs": map[string]any{"work": work, "who": ""}})
	waitfor.WaitFor(t, "the bad input to be reported", func() bool {
		st = h.status(st.ID)
		return len(st.Pending) == 1 && len(st.Pending[0].Errors) > 0
	})
	if st.State != "awaiting_inputs" || st.Pending[0].Errors[0].Field != "who" {
		t.Fatalf("after a bad input: %+v", st)
	}
	h.provide(map[string]any{"run_id": st.ID, "inputs": map[string]any{"work": work, "who": "world"}})
	st = h.waitState(st.ID, "passed")
	if *st.Exit != 0 || len(st.Steps) != 1 || st.Steps[0].Status != "passed" || st.Resumable {
		t.Errorf("at the end: %+v", st)
	}
	if got := readLog(t, filepath.Join(work, "out")); got != "hello world\n" {
		t.Errorf("out holds %q", got)
	}
	h.fails("provide_looprail_input", map[string]any{"run_id": st.ID, "inputs": map[string]any{}})
}

func TestMCPQuestionsByID(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project := t.TempDir()
	writeProjectLooprail(t, project, "ids.toml", `
[metadata]
spec_version = "1.0.0"
name = "ids"

[[step.list]]
kind = "shell"
description = "Runs list."
run = ["""echo '{"names":["a","b"]}' > $LOOPRAIL_OUTPUTS"""]

[step.list.outputs]
names = { description = "The names.", schema = { type = "array" } }

[[step.review]]
kind = "human"
description = "Runs review."
needs = ["list"]
for_each = "{{ steps.list.outputs.names }}"
ask = "Review {{ each }}?"
`)
	h := startMCPIn(t, env, project)
	st := h.start(map[string]any{"file": ".agents/looprails/ids.toml"})
	waitfor.WaitFor(t, "two questions", func() bool {
		st = h.status(st.ID)
		return len(st.Pending) == 2
	})
	if st.State != "needs_input" {
		t.Fatalf("state %s", st.State)
	}
	ids := map[int]string{}
	for _, req := range st.Pending {
		if req.Kind != "question" || req.Step != "review" || req.Item == nil {
			t.Fatalf("request %+v", req)
		}
		ids[*req.Item] = req.ID
	}
	if msg := h.fails("provide_looprail_input", map[string]any{"run_id": st.ID, "text": "which?"}); !strings.Contains(msg, "name one with id") {
		t.Errorf("an answer with no id: %s", msg)
	}
	h.fails("provide_looprail_input", map[string]any{"run_id": st.ID, "id": "q9", "text": "no"})
	st = h.provide(map[string]any{"run_id": st.ID, "id": ids[1], "text": "second"})
	if len(st.Pending) != 1 || st.Pending[0].ID != ids[0] {
		t.Fatalf("after one answer: %+v", st.Pending)
	}
	h.provide(map[string]any{"run_id": st.ID, "id": ids[0], "text": "first"})
	h.waitState(st.ID, "passed")
	recs := runRecords(t, st.Dir)
	if countRecords(recs, logs.KindAnswer, "review", 0, "first") != 1 || countRecords(recs, logs.KindAnswer, "review", 1, "second") != 1 {
		t.Errorf("the run's log has not both answers:\n%+v", recs)
	}
}

func TestMCPRunsDoNotCollide(t *testing.T) {
	t.Parallel()
	shared := t.TempDir()
	env := homeEnviron(t, rundir.RunDirEnv+"="+shared)
	wf := writeLooprail(t, "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it?\"\n")
	one, two := t.TempDir(), t.TempDir()
	h1, h2 := startMCPIn(t, env, one), startMCPIn(t, env, two)
	a := h1.start(map[string]any{"file": wf, "inputs": map[string]any{}})
	b := h2.start(map[string]any{"file": wf, "inputs": map[string]any{}})
	c := h1.start(map[string]any{"file": wf, "inputs": map[string]any{}})
	for _, run := range []struct {
		h  *mcpHarness
		st mcpserver.RunOutput
	}{{h1, a}, {h2, b}, {h1, c}} {
		st := run.h.waitState(run.st.ID, "needs_input")
		if !strings.HasPrefix(st.Dir, shared+string(filepath.Separator)) {
			t.Errorf("run %s is in %s, outside %s", st.ID, st.Dir, shared)
		}
		run.h.provide(map[string]any{"run_id": st.ID, "text": "ok"})
	}
	if a.Dir == c.Dir || a.ID == c.ID {
		t.Errorf("two runs in one folder share %s", a.Dir)
	}
	for _, run := range []struct {
		h  *mcpHarness
		st mcpserver.RunOutput
	}{{h1, a}, {h2, b}, {h1, c}} {
		st := run.h.waitState(run.st.ID, "passed")
		if countRecords(runRecords(t, st.Dir), logs.KindAnswer, "approve", -1, "ok") != 1 {
			t.Errorf("run %s's record has no answer", st.ID)
		}
	}
}

const cancelLooprail = `
[metadata]
spec_version = "1.0.0"
name = "ck"

[inputs.static]
work = { description = "The work.", schema = { type = "string" } }

[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["echo a >> log"]

[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
cwd = "{{ inputs.work }}"
run = ["echo b >> log; if [ ! -f flag ]; then touch flag; echo $$ > shellpid; touch waiting; sleep 60; fi"]
`

func TestMCPCancelThenResume(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	h := startMCPIn(t, env, project)
	st := h.start(map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}})
	waitFile(t, filepath.Join(work, "waiting"))
	st = h.status(st.ID)
	pid, shell := st.PID, readPID(t, filepath.Join(work, "shellpid"))
	if st.State != "running" || pid == 0 {
		t.Fatalf("before the cancel: %+v", st)
	}
	h.ok("cancel_looprail", map[string]any{"run_id": st.ID}, &st)
	if st.State != "cancelled" || !st.Resumable || st.PID != 0 {
		t.Fatalf("after the cancel: %+v", st)
	}
	if !rundir.HasCheckpoint(st.Dir) {
		t.Fatal("the cancelled run has no checkpoint")
	}
	// The server reaps the run's process; the shell is its child, which init
	// reaps once the run's process went before it did, so it may be a zombie.
	if !waitfor.Gone(pid) || !waitfor.Exited(shell) {
		t.Errorf("after the cancel: looprail run gone %v, its shell exited %v", waitfor.Gone(pid), waitfor.Exited(shell))
	}
	h.fails("cancel_looprail", map[string]any{"run_id": st.ID})
	h.fails("cancel_looprail", map[string]any{"run_id": "nope"})

	h.ok("resume_looprail", map[string]any{"run_id": st.ID}, &st)
	st = h.waitState(st.ID, "passed")
	if got := readLog(t, filepath.Join(work, "log")); got != "a\nb\nb\n" {
		t.Errorf("log %q", got)
	}
	if st.Resumable {
		t.Error("a run that passed is resumable")
	}
	h.fails("resume_looprail", map[string]any{"run_id": st.ID})
}

func TestMCPLooprailAliasStartsAndResumes(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	writeProjectLooprail(t, project, "other.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"other\"\n[[step.hi]]\nkind = \"shell\"\ndescription = \"Runs hi.\"\nrun = [\"true\"]\n")
	h := startMCPIn(t, env, project)

	var st mcpserver.RunOutput
	text := h.ok("looprail_ck", map[string]any{"work": work}, &st)
	var run mcpserver.RunOutput
	if err := json.Unmarshal([]byte(runData(text)), &run); err != nil {
		t.Fatal(err)
	}
	if run.Looprail != "ck" || st.File != filepath.Join(project, ".agents", "looprails", "ck.toml") || !strings.Contains(resultText(h.call("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 0}), 0), st.ID) {
		t.Fatalf("the alias started %+v", st)
	}
	if !strings.Contains(text, st.ID) {
		t.Errorf("the alias's text %q", text)
	}
	waitFile(t, filepath.Join(work, "waiting"))
	h.ok("cancel_looprail", map[string]any{"run_id": st.ID}, &st)
	if st.State != "cancelled" {
		t.Fatalf("after the cancel: %+v", st)
	}

	if msg := h.fails("looprail_other", map[string]any{"run_id": st.ID}); !strings.Contains(msg, "is a run of ck") || !strings.Contains(msg, "looprail_ck") {
		t.Errorf("another looprail's alias resumed it: %q", msg)
	}
	h.ok("looprail_ck", map[string]any{"run_id": st.ID}, &st)
	st = h.waitState(st.ID, "passed")
	if got := readLog(t, filepath.Join(work, "log")); got != "a\nb\nb\n" {
		t.Errorf("log %q", got)
	}

	var missing mcpserver.RunOutput
	h.ok("looprail_ck", map[string]any{}, &missing)
	if missing.State != "awaiting_inputs" {
		t.Errorf("without its inputs the alias's run is %s", missing.State)
	}
}

func TestMCPFindsInterruptedRun(t *testing.T) {
	t.Parallel()
	shared := t.TempDir()
	env := homeEnviron(t, rundir.RunDirEnv+"="+shared)
	project, work := t.TempDir(), t.TempDir()
	wf := writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	dir := filepath.Join(shared, "ck-earlier")
	stop := runStdIn(t, env, project, "--dir", dir, wf, fmt.Sprintf(`{"work":%q}`, work))
	waitFile(t, filepath.Join(work, "waiting"))
	stop()
	unfinish(t, dir)

	h := startMCPIn(t, env, project)
	var all struct {
		Runs []mcpserver.RunOutput `json:"runs"`
	}
	text := h.ok("get_looprail_status", map[string]any{}, &all)
	if len(all.Runs) != 1 || all.Runs[0].ID != "ck-earlier" {
		t.Fatalf("runs %+v\n%s", all.Runs, text)
	}
	// The listing gives each run in short; the run's full status gives all of it.
	var st mcpserver.RunOutput
	h.ok("get_looprail_status", map[string]any{"run_id": "ck-earlier", "wait_seconds": 0}, &st)
	steps := map[string]string{}
	for _, s := range st.Steps {
		steps[s.Name] = s.Status
	}
	if st.ID != "ck-earlier" || st.State != "interrupted" || !st.Resumable || st.Looprail != "ck" || st.File != wf ||
		steps["a"] != "passed" || steps["b"] == "passed" || len(steps) != 2 {
		t.Fatalf("the interrupted run: %+v", st)
	}
	if !all.Runs[0].Resumable || !strings.Contains(text, `"resumable": true`) {
		t.Errorf("status text %s", text)
	}
	h.ok("resume_looprail", map[string]any{"run_id": st.ID}, &st)
	h.waitState(st.ID, "passed")
	if got := readLog(t, filepath.Join(work, "log")); got != "a\nb\nb\n" {
		t.Errorf("log %q", got)
	}
}

// A run stopped by a signal ends cancelled with its checkpoint, as its
// record says: the next server must still be able to resume it.
func TestMCPResumesARunThatEndedWithItsCheckpoint(t *testing.T) {
	t.Parallel()
	shared := t.TempDir()
	env := homeEnviron(t, rundir.RunDirEnv+"="+shared)
	project, work := t.TempDir(), t.TempDir()
	wf := writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	dir := filepath.Join(shared, "ck-stopped")
	stop := runStdIn(t, env, project, "--dir", dir, wf, fmt.Sprintf(`{"work":%q}`, work))
	waitFile(t, filepath.Join(work, "waiting"))
	stop()
	if st, err := rundir.Read(dir); err != nil || st.Finished == nil || !rundir.HasCheckpoint(dir) {
		t.Fatalf("the stopped run: %+v, %v, checkpoint %v", st, err, rundir.HasCheckpoint(dir))
	}

	h := startMCPIn(t, env, project)
	var all struct {
		Runs []mcpserver.RunOutput `json:"runs"`
	}
	text := h.ok("get_looprail_status", map[string]any{}, &all)
	if len(all.Runs) != 1 || all.Runs[0].ID != "ck-stopped" || all.Runs[0].State != "cancelled" || !all.Runs[0].Resumable {
		t.Fatalf("runs %+v\n%s", all.Runs, text)
	}
	var st mcpserver.RunOutput
	h.ok("resume_looprail", map[string]any{"run_id": "ck-stopped"}, &st)
	h.waitState(st.ID, "passed")
	if got := readLog(t, filepath.Join(work, "log")); got != "a\nb\nb\n" {
		t.Errorf("log %q", got)
	}
}

// runStdIn starts looprail run --std with args in another process, in the
// environment env and the working directory wd, which the run records as
// its project. stop interrupts it, as Ctrl-C does, and waits for it to
// exit.
func runStdIn(t *testing.T, env environ, wd string, args ...string) (stop func()) {
	t.Helper()
	argv := slices.Concat(selfCommand(t), []string{"run", "--std"}, args)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = wd, env.vars
	_, wait := startAnother(t, cmd)
	return func() {
		t.Helper()
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		wait()
	}
}

// unfinish makes the record in dir look like its process died: no
// finished time and no exit.
func unfinish(t *testing.T, dir string) {
	t.Helper()
	path := filepath.Join(dir, rundir.StateFile)
	var st map[string]any
	if err := json.Unmarshal([]byte(readLog(t, path)), &st); err != nil {
		t.Fatal(err)
	}
	delete(st, "finished")
	delete(st, "exit")
	b, _ := json.Marshal(st)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	// A process that died wrote no last run event and no done event.
	events := filepath.Join(dir, rundir.EventsFile)
	var kept []byte
	for line := range bytes.Lines([]byte(readLog(t, events))) {
		if bytes.Contains(line, []byte(`"event":"done"`)) {
			break
		}
		kept = append(kept, line...)
	}
	if i := bytes.LastIndex(kept[:len(kept)-1], []byte("\n")); bytes.Contains(kept[i+1:], []byte(`"event":"run","state":"done"`)) {
		kept = kept[:i+1]
	}
	if err := os.WriteFile(events, kept, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMCPStartContinue(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	h := startMCPIn(t, env, project)
	file := ".agents/looprails/ck.toml"
	inputs := map[string]any{"work": work}
	first := h.start(map[string]any{"file": file, "inputs": inputs, "mode": "continue"})
	if !strings.Contains(first.Note, "starts from the first step") {
		t.Errorf("note %q", first.Note)
	}
	waitFile(t, filepath.Join(work, "waiting"))
	h.ok("cancel_looprail", map[string]any{"run_id": first.ID}, nil)
	again := h.start(map[string]any{"file": file, "inputs": inputs, "mode": "continue"})
	if again.ID != first.ID {
		t.Fatalf("continue started %s, not %s", again.ID, first.ID)
	}
	h.waitState(first.ID, "passed")
	h.fails("start_looprail", map[string]any{"file": file, "mode": "sideways"})
}

func TestMCPCapacity(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project := t.TempDir()
	wf := limitsLooprail(t, false)
	h := startMCPIn(t, env, project, "--kind-limit", "shell=4")
	works := []string{t.TempDir(), t.TempDir()}
	var ids []string
	for _, work := range works {
		st := h.start(map[string]any{"file": wf, "inputs": map[string]any{"work": work}})
		ids = append(ids, st.ID)
	}
	var c mcpserver.CapacityOutput
	var text string
	waitfor.WaitFor(t, "both runs to hold a shell slot and wait for another", func() bool {
		text = h.ok("get_looprail_capacity", map[string]any{}, &c)
		u := c.Limits["shell"]
		return u.InUse == 2 && u.Waiting == 2
	})
	if c.Active != 2 || len(c.Runs) != 2 || c.Kinds["shell"] != (mcpserver.KindCapacity{Running: 2, Max: 4}) || c.Kinds["agent"].Max != 30 {
		t.Errorf("capacity %+v", c)
	}
	shares := c.Limits["shell"].Runs
	slices.SortFunc(shares, func(a, b mcpserver.RunShare) int { return strings.Compare(a.ID, b.ID) })
	sort.Strings(ids)
	want := []mcpserver.RunShare{{ID: ids[0], InUse: 1, Waiting: 1, Max: 1}, {ID: ids[1], InUse: 1, Waiting: 1, Max: 1}}
	if !reflect.DeepEqual(shares, want) {
		t.Errorf("shell shares %+v", shares)
	}
	for _, line := range []string{"2 runs of this server are active", "shell steps: 2 of 4 running in your home", "shell: 2 in use, 2 waiting", "max 1 in that run"} {
		if !strings.Contains(text, line) {
			t.Errorf("capacity text has no %q:\n%s", line, text)
		}
	}
	for _, work := range works {
		if err := os.WriteFile(filepath.Join(work, "go"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		h.waitState(id, "passed")
	}
	h.ok("get_looprail_capacity", map[string]any{}, &c)
	if c.Active != 0 || len(c.Limits) != 0 || c.Kinds["shell"].Running != 0 {
		t.Errorf("after the runs: %+v", c)
	}
}

func TestMCPStatusWaits(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	h := startMCPIn(t, env, project)
	st := h.start(map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}})
	waitFile(t, filepath.Join(work, "waiting"))
	// The supervisor reads the run's events on its own, and each ends a wait
	// early. The step event that lists the command b runs may come after b
	// touched the file. A limits event goes out at most once every 250 ms, so
	// one may still be due, and until it comes the status can show the slot a
	// held as if it were b's. Once the supervisor shows b's command and one
	// shell slot taken, and has had no event for twice that span, no limits
	// event is still due, and the run sends nothing until b ends.
	const quiet = 500 * time.Millisecond
	waitfor.WaitFor(t, "the supervisor to show the command b runs and its slot taken, and no event for a while", func() bool {
		var b mcpserver.RunOutput
		h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "step": "b", "wait_seconds": 0}, &b)
		return b.LastEvent != nil && time.Since(*b.LastEvent) > quiet &&
			b.Limits["shell"].InUse == 1 && b.Limits["shell"].Max == 0 && (b.Limits["shell"].Waiting == nil || *b.Limits["shell"].Waiting == 0) &&
			slices.ContainsFunc(b.Steps, func(s mcpserver.StepOutput) bool {
				return s.Name == "b" && s.Status == "running" && s.Files != nil && len(s.Files.Commands) > 0
			})
	})
	begin := time.Now()
	h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 1}, &st)
	if waited := time.Since(begin); waited < 900*time.Millisecond || st.State != "running" {
		t.Errorf("a running run with nothing new answered after %s, %s", waited, st.State)
	}
	h.ok("cancel_looprail", map[string]any{"run_id": st.ID}, nil)
	begin = time.Now()
	h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 30}, &st)
	if waited := time.Since(begin); waited > 5*time.Second {
		t.Errorf("an ended run answered after %s", waited)
	}
	h.fails("get_looprail_status", map[string]any{"run_id": "nope"})
}

func TestMCPServersShareTheKindLimits(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	work := t.TempDir()
	wf := writeLooprail(t, "[metadata]\nspec_version = \"1.0.0\"\nname = \"wait\"\n[inputs.static]\nwork = { description = \"The work.\", schema = { type = \"string\" } }\n"+
		"[[step.wait]]\nkind = \"shell\"\ndescription = \"Runs wait.\"\ncwd = \"{{ inputs.work }}\"\nrun = [\"while [ ! -f go ]; do sleep 0.05; done\"]\n")
	h1 := startMCPIn(t, env, t.TempDir(), "--kind-limit", "shell=1")
	h2 := startMCPIn(t, env, t.TempDir(), "--kind-limit", "shell=1")
	a := h1.start(map[string]any{"file": wf, "inputs": map[string]any{"work": work}})
	waitfor.WaitFor(t, "the first run's step to run", func() bool {
		st := h1.status(a.ID)
		return len(st.Steps) == 1 && st.Steps[0].Status == "running"
	})
	b := h2.start(map[string]any{"file": wf, "inputs": map[string]any{"work": work}})
	var st mcpserver.RunOutput
	waitfor.WaitFor(t, "the second run to say its step waits for a shell slot", func() bool {
		st = h2.status(b.ID)
		return slices.ContainsFunc(st.LastOutput, func(l string) bool { return strings.Contains(l, "waits for a free shell slot") })
	})
	if st.State != "running" || slices.ContainsFunc(st.Steps, func(s mcpserver.StepOutput) bool { return s.Status != "pending" }) {
		t.Errorf("the second run, past the other server's shell slot: %s, steps %+v", st.State, st.Steps)
	}
	var c mcpserver.CapacityOutput
	text := h2.ok("get_looprail_capacity", map[string]any{}, &c)
	if c.Active != 1 || c.Kinds["shell"] != (mcpserver.KindCapacity{Running: 1, Max: 1}) || !strings.Contains(text, "shell steps: 1 of 1 running in your home") {
		t.Errorf("the other server's capacity %+v:\n%s", c, text)
	}
	if err := os.WriteFile(filepath.Join(work, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	h1.waitState(a.ID, "passed")
	h2.waitState(b.ID, "passed")
}

func TestMCPRunStopsWhenItsServerIsKilled(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	args := append(selfCommand(t), "mcp", "--project", project)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = env.vars
	cmd.Stderr = &lockedBuffer{}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd, TerminateDuration: 20 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "start_looprail", Arguments: map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}}})
	if err != nil || res.IsError {
		t.Fatalf("start: %v %s", err, resultText(res, 0))
	}
	var st mcpserver.RunOutput
	if err := json.Unmarshal([]byte(jsonBlock(res)), &st); err != nil {
		t.Fatal(err)
	}
	waitFile(t, filepath.Join(work, "waiting"))
	shell := readPID(t, filepath.Join(work, "shellpid"))
	cmd.Process.Kill()
	waitfor.WaitFor(t, "the run and its shell to stop after their server was killed", func() bool {
		return waitfor.Gone(st.PID) && waitfor.Gone(shell)
	})
	if !rundir.HasCheckpoint(st.Dir) {
		t.Error("the run left no checkpoint")
	}
}

// A run whose server was killed stops on its own, and the next server
// lists it as interrupted, never starting it again.
func TestMCPNextServerFindsTheRunOfAKilledServerInterrupted(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project, work := t.TempDir(), t.TempDir()
	writeProjectLooprail(t, project, "ck.toml", cancelLooprail)
	args := append(selfCommand(t), "mcp", "--project", project)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = env.vars
	cmd.Stderr = &lockedBuffer{}
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd, TerminateDuration: 20 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "start_looprail", Arguments: map[string]any{"file": ".agents/looprails/ck.toml", "inputs": map[string]any{"work": work}}})
	if err != nil || res.IsError {
		t.Fatalf("start: %v %s", err, resultText(res, 0))
	}
	var st mcpserver.RunOutput
	if err := json.Unmarshal([]byte(jsonBlock(res)), &st); err != nil {
		t.Fatal(err)
	}
	waitFile(t, filepath.Join(work, "waiting"))
	cmd.Process.Kill()
	waitfor.WaitFor(t, "the run to stop after its server was killed", func() bool { return waitfor.Gone(st.PID) })

	h := startMCPIn(t, env, project)
	got := h.status(st.ID)
	if got.State != "interrupted" || !got.Resumable || got.PID != 0 {
		t.Fatalf("the next server found %+v", got)
	}
	if log := readLog(t, filepath.Join(work, "log")); log != "a\nb\n" {
		t.Errorf("the run started again on its own: log %q", log)
	}
}

// A second front end attached to a run the server started sees its
// events, and the question it answers shows answered in the status.
func TestMCPRunTakesTheAnswerOfAnotherFrontEnd(t *testing.T) {
	t.Parallel()
	env := homeEnviron(t)
	project := t.TempDir()
	writeProjectLooprail(t, project, "ask.toml", "[metadata]\nspec_version = \"1.0.0\"\nname = \"ask\"\n[[step.approve]]\nkind = \"human\"\ndescription = \"Runs approve.\"\nask = \"Ship it?\"\n[[step.after]]\nkind = \"shell\"\ndescription = \"Runs after.\"\nneeds = [\"approve\"]\nrun = [\"sleep 30\"]\n")
	h := startMCPIn(t, env, project)
	st := h.start(map[string]any{"file": ".agents/looprails/ask.toml"})
	st = h.waitState(st.ID, "needs_input")
	if len(st.Pending) != 1 {
		t.Fatalf("pending %+v", st.Pending)
	}
	q := st.Pending[0]

	out := &lockedBuffer{}
	front := attach.NewPassThrough(out, "web")
	ctx, cancel := context.WithCancel(context.Background())
	attached := make(chan struct{})
	go func() {
		defer close(attached)
		attach.Attach(ctx, st.Dir, front)
	}()
	defer func() { cancel(); <-attached }()
	waitfor.WaitFor(t, "the second front end to see the question", func() bool {
		return strings.Contains(out.String(), `"event":"question"`)
	})
	if err := front.Reply(fmt.Appendf(nil, `{"id":"r-web","answer":%q,"text":"yes"}`, q.ID)); err != nil {
		t.Fatal(err)
	}
	st = h.waitState(st.ID, "running")
	if len(st.Pending) != 0 {
		t.Errorf("the answered question still waits: %+v", st.Pending)
	}
	waitfor.WaitFor(t, "the second front end to see the question closed", func() bool {
		return strings.Contains(out.String(), `"reply":"r-web"`)
	})
	if steps := st.Steps; len(steps) == 0 || steps[0].Name != "approve" || steps[0].Status != "passed" {
		t.Errorf("steps %+v", steps)
	}
	h.ok("cancel_looprail", map[string]any{"run_id": st.ID}, &st)
	if st.State != "cancelled" {
		t.Errorf("after the cancel: %+v", st)
	}
}
