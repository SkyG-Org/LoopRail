package optools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/gittest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// fixture is a working folder with a run folder in it, as a run that
// failed at its step code leaves them.
type fixture struct {
	project string
	runDir  string
	// outside is a file next to the working folder, which the fs tools
	// read as any other file.
	outside string
}

const (
	codeLines   = 600
	fixtureFile = "loop.toml"
	fixtureLoop = `[metadata]
spec_version = "1.0.0"
name = "loop"
`
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	base := t.TempDir()
	f := fixture{project: filepath.Join(base, "project"), outside: filepath.Join(base, "secret.txt")}
	f.runDir = filepath.Join(f.project, ".looprail", "runs", "loop-1")
	writeFile(t, f.outside, "outside\n")
	writeFile(t, filepath.Join(f.project, fixtureFile), fixtureLoop)
	writeFile(t, filepath.Join(f.project, "briefs", "code.md"), "Fix the bug.\nRun the tests.\n")
	writeFile(t, filepath.Join(f.project, "src", "main.go"), "package main\n\nfunc main() {}\n")
	if err := os.Symlink(f.outside, filepath.Join(f.project, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.project, "src", "main.go"), filepath.Join(f.project, "inside")); err != nil {
		t.Fatal(err)
	}

	started := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	finished := started.Add(90 * time.Second)
	sum := sha256.Sum256([]byte(fixtureLoop))
	st := rundir.State{
		Looprail: "loop", File: fixtureFile, Project: f.project, Hash: hex.EncodeToString(sum[:]),
		Inputs:  map[string]any{"issue": 7, "slug": "fix-it"},
		Started: started,
		Limits:  map[string]engine.Usage{"agent": {Max: 2, InUse: 1}},
		Steps: []engine.StepState{
			{Name: "code", Kind: spec.KindAgent, Status: engine.Failed, Loops: 0, Error: "the agent stopped",
				Started: &started, Finished: &finished, Model: "claude-agent-acp/opus",
				Brief:   filepath.Join(f.project, "briefs", "code.md"),
				Outputs: map[string]any{"summary": "half done"}, Tokens: &engine.Tokens{In: 1200, Out: 300}},
			{Name: "test", Kind: spec.KindShellGate, Status: engine.Pending},
		},
		Operator: &rundir.OperatorState{State: rundir.OperatorRunning, Notes: map[string]string{"code": "It stopped early."}},
	}
	if err := os.MkdirAll(f.runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.runDir, rundir.StateFile), string(b)+"\n")
	writeFile(t, filepath.Join(f.runDir, "steps", "code", "0", engine.FailureSummaryFile), "The tests were never run.\n")
	writeFile(t, filepath.Join(f.runDir, rundir.EventsFile), fixtureEvents(t, started, finished))

	l, err := logs.Open(f.runDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := l.Run(nil)
	run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Step: "code", Text: engine.Running,
		Data: logs.StepData{Status: engine.Running}})
	step := l.Step("code", 0, nil, nil)
	for i := 1; i <= codeLines; i++ {
		source, kind := logs.SourceAgent, logs.KindMessage
		if i%10 == 0 {
			source, kind = logs.SourceShell, logs.KindOutput
		}
		step.Write(logs.Entry{Source: source, Kind: kind, Text: fmt.Sprintf("line %d", i)})
	}
	step.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: "FAIL: fixture missing"})
	step.Close()
	run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindStep, Step: "code", Text: engine.Failed,
		Data: logs.StepData{Status: engine.Failed, Error: "the agent stopped"}})
	run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "code", Text: "code failed: what now?",
		Data: logs.QuestionData{ID: "1-1", Choices: []string{"retry", "skip", "stop", "feedback", "ask"},
			Failure: "the agent stopped", Output: "FAIL: fixture missing", Summary: "The tests were never run."}})
	fix := l.Step("fix-1", 0, nil, nil)
	fix.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "cp testdata/fixture.json .tmp/"})
	fix.Close()
	run.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return f
}

// fixtureEvents are the events of the fixture's run, one JSON line each:
// code ran from started and failed at finished, and test never ran.
func fixtureEvents(t *testing.T, started, finished time.Time) string {
	t.Helper()
	var b strings.Builder
	for _, ev := range []map[string]any{
		{"event": "design", "looprail": "loop", "steps": []map[string]any{{"step": "code", "kind": spec.KindAgent}, {"step": "test", "kind": spec.KindShellGate}}},
		{"event": "run", "state": "running"},
		{"event": "limits", "limits": map[string]any{"agent": map[string]any{"max": 2, "in_use": 1, "waiting": 0}}},
		{"event": "step", "step": "code", "status": engine.Running, "loops": 1, "started_at": started},
		{"event": "step", "step": "test", "status": engine.Pending, "loops": 0},
		{"event": "step", "step": "code", "status": engine.Failed, "loops": 1, "started_at": started, "finished_at": finished, "error": "the agent stopped"},
	} {
		line, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// gitInit makes the working folder a git repository with one commit.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	gittest.Isolate(t)
	gitRun(t, dir, "init", "-q", "-b", "main")
	gitRun(t, dir, "config", "maintenance.auto", "false")
	gitRun(t, dir, "config", "gc.auto", "0")
	gitRun(t, dir, "add", fixtureFile, "src")
	gitRun(t, dir, "commit", "-q", "-m", "first")
}

// gitRun runs git in dir as the user t, and fails the test when it fails.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// The steps of the large fixture whose values and log are large.
const (
	bigStep   = "big"
	eachStep  = "each"
	noisyStep = "noisy"
	bigScript = "big"
	bigFile   = "src/big.txt"
	manyDir   = "many"
)

// bigText is a text of n bytes that starts with characters JSON escapes,
// so a value cut short is escaped twice, and is plain after, so the run
// folder stays small enough to read quickly.
func bigText(n int) string { return strings.Repeat("<&>", 100) + strings.Repeat("a", n-300) }

// valueBytes is the size of each input, output and entry of the large and
// paging fixtures: just past maxValueBytes, so a tool cuts each value, and
// small, since each run tool reads the whole of state.json.
const valueBytes = maxValueBytes + 1<<10

// writeMany fills the folder manyDir of the working folder with n entries,
// every other one a symlink with a long target.
func writeMany(t *testing.T, project string, n int) {
	t.Helper()
	for i := range n {
		name := filepath.Join(project, manyDir, fmt.Sprintf("f%03d", i))
		if i%2 == 0 {
			writeFile(t, name, "x\n")
		} else if err := os.Symlink(strings.Repeat("l/", 1500), name); err != nil {
			t.Fatal(err)
		}
	}
}

// growState adds to the run record values inputs, values outputs of the
// step big and values entries of the step each, each valueBytes long, and
// failed steps up to steps in all, each with a long error and a note.
func growState(t *testing.T, runDir string, values, steps int) {
	t.Helper()
	lt := strings.Repeat("<", 2000)
	var st rundir.State
	b, err := os.ReadFile(filepath.Join(runDir, rundir.StateFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	for i := range values {
		st.Inputs[fmt.Sprintf("in%03d", i)] = bigText(valueBytes)
	}
	outputs := map[string]any{}
	var entries []any
	for i := range values {
		outputs[fmt.Sprintf("out%03d", i)] = bigText(valueBytes)
		entries = append(entries, map[string]any{"diff": bigText(valueBytes)})
	}
	st.Steps = append(st.Steps,
		engine.StepState{Name: bigStep, Kind: spec.KindAgent, Status: engine.Passed, Outputs: outputs},
		engine.StepState{Name: eachStep, Kind: spec.KindShell, Status: engine.Passed, Entries: entries},
		engine.StepState{Name: noisyStep, Kind: spec.KindAgent, Status: engine.Failed, Error: lt})
	for i := len(st.Steps); i < steps; i++ {
		name := fmt.Sprintf("s%03d", i)
		st.Steps = append(st.Steps, engine.StepState{Name: name, Kind: spec.KindShell, Status: engine.Failed, Error: lt})
		st.Operator.Notes[name] = strings.Repeat("n", 300)
	}
	b, err = json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(runDir, rundir.StateFile), string(b))
}

// writeOperatorEvents writes n long operator events to the run's own log.
func writeOperatorEvents(run *logs.Writer, n int) {
	for i := range n {
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindOperator, Step: "code", Text: fmt.Sprintf("event %d %s", i, bigText(10<<10)),
			Data: map[string]string{"text": bigText(10 << 10)}})
	}
}

// appendNotes adds n long notes, each with two long issues, to the
// operator's notes.
func appendNotes(t *testing.T, folder *operator.Folder, n int) {
	t.Helper()
	for i := range n {
		if err := folder.AppendNote(operator.Note{Step: "code", Text: fmt.Sprintf("note %d %s", i, bigText(20<<10)),
			Issues: []string{bigText(10 << 10), bigText(10 << 10)}}); err != nil {
			t.Fatal(err)
		}
	}
}

// newLargeFixture is the fixture of a run past every cap: long steps,
// values, events, questions, summaries, logs, files, notes, a script's
// result and a git diff, many of them full of characters JSON escapes. A
// turn is marked, so the own tools work.
func newLargeFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)

	// A 2 MB file, committed and then changed, for fs.read and a large
	// diff.
	var file strings.Builder
	for i := range 500 {
		fmt.Fprintf(&file, "%04d %s\n", i, strings.Repeat("b", 4000))
	}
	writeFile(t, filepath.Join(f.project, bigFile), file.String())
	gitInit(t, f.project)
	writeFile(t, filepath.Join(f.project, bigFile), strings.ReplaceAll(file.String(), "b", "c"))
	writeMany(t, f.project, 300)

	growState(t, f.runDir, 120, 300)
	for i := 1; i <= 25; i++ {
		writeFile(t, filepath.Join(f.runDir, "steps", "code", strconv.Itoa(i), engine.FailureSummaryFile), bigText(30<<10))
	}

	l, err := logs.Open(f.runDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := l.Run(nil)
	writeOperatorEvents(run, 500)
	for i := range 5 {
		run.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindQuestion, Step: "code", Text: bigText(50 << 10),
			Data: logs.QuestionData{ID: fmt.Sprintf("2-%d", i), Choices: engine.FailureChoices,
				Failure: bigText(50 << 10), Output: bigText(50 << 10), Summary: bigText(50 << 10)}})
	}
	step := l.Step(noisyStep, 0, nil, nil)
	for i := range 300 {
		step.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: fmt.Sprintf("noise %d %s", i, bigText(10<<10))})
	}
	step.Close()
	run.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	folder, err := operator.Open(f.runDir)
	if err != nil {
		t.Fatal(err)
	}
	appendNotes(t, folder, 60)
	src := "def main(input):\n    for i in range(60):\n        print(\"p\" * 1000)\n    return \"y\" * 200000\n"
	if _, err := folder.WriteScript(bigScript, src); err != nil {
		t.Fatal(err)
	}
	startTurn(t, f.runDir, operator.TurnInvestigation)
	return f
}

// newPagingFixture is the fixture of a run whose long lists, its values,
// steps, notes, files and events, each take a few pages. Paging to the end
// calls a tool once a page, and each run tool reads the whole of
// state.json, so it holds far fewer of each than the large fixture. A turn
// is marked, as in the large fixture.
func newPagingFixture(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	writeMany(t, f.project, 120)
	growState(t, f.runDir, 20, 40)

	l, err := logs.Open(f.runDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := l.Run(nil)
	writeOperatorEvents(run, 60)
	run.Close()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	folder, err := operator.Open(f.runDir)
	if err != nil {
		t.Fatal(err)
	}
	appendNotes(t, folder, 12)
	startTurn(t, f.runDir, operator.TurnInvestigation)
	return f
}

// startTurn marks a new turn of kind as the one in progress.
func startTurn(t *testing.T, runDir string, kind operator.TurnKind) operator.Turn {
	t.Helper()
	folder, err := operator.Open(runDir)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := folder.NewTurn(kind)
	if err != nil {
		t.Fatal(err)
	}
	if err := folder.SetCurrent("", turn); err != nil {
		t.Fatal(err)
	}
	return turn
}

func journal(t *testing.T, runDir string, turn operator.Turn) []operator.Entry {
	t.Helper()
	folder, err := operator.Open(runDir)
	if err != nil {
		t.Fatal(err)
	}
	j, err := folder.Journal(turn.N)
	if err != nil {
		t.Fatal(err)
	}
	entries, _, err := j.Since(0)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// client is an MCP session on a Server for the fixture's run folder.
type client struct {
	t    *testing.T
	sess *mcp.ClientSession
	srv  *Server
}

func connect(t *testing.T, runDir string) *client {
	t.Helper()
	return connectWith(t, runDir, nil)
}

// connectWith connects to a Server for runDir whose MCP server extra, when
// set, adds more tools to.
func connectWith(t *testing.T, runDir string, extra func(*Server, *mcp.Server)) *client {
	t.Helper()
	ctx := context.Background()
	srv, err := New(ctx, runDir)
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "optools-test", Version: "1"}, nil)
	srv.Register(server)
	if extra != nil {
		extra(srv, server)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sess.Close()
		ss.Wait()
	})
	return &client{t: t, sess: sess, srv: srv}
}

// call calls the tool LRP-0025 names lrpName, and decodes its result into
// out. It fails the test when the tool fails.
func (c *client) call(lrpName string, args any, out any) {
	c.t.Helper()
	text, isErr := c.try(lrpName, args)
	if isErr {
		c.t.Fatalf("%s %v: %s", lrpName, args, text)
	}
	if out != nil {
		reflect.ValueOf(out).Elem().SetZero()
		if err := json.Unmarshal([]byte(text), out); err != nil {
			c.t.Fatalf("%s: %v\n%s", lrpName, err, text)
		}
	}
}

// fails calls a tool that must fail, and returns its error text.
func (c *client) fails(lrpName string, args any) string {
	c.t.Helper()
	text, isErr := c.try(lrpName, args)
	if !isErr {
		c.t.Fatalf("%s %v did not fail: %s", lrpName, args, text)
	}
	return text
}

func (c *client) try(lrpName string, args any) (string, bool) {
	c.t.Helper()
	res, err := c.sess.CallTool(context.Background(), &mcp.CallToolParams{Name: Name(lrpName), Arguments: args})
	if err != nil {
		c.t.Fatalf("%s: %v", lrpName, err)
	}
	var b strings.Builder
	for _, content := range res.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

// tree is every file and symlink under dir but skip, with its content, mode
// and time, and every folder.
func tree(t *testing.T, dir, skip string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == skip {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(dir, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			out[rel] = "dir " + info.Mode().String()
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			out[rel] = "link " + target
		default:
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			out[rel] = fmt.Sprintf("file %s %s %s", info.Mode(), info.ModTime().UTC().Format(time.RFC3339Nano), hex.EncodeToString(sum[:]))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
