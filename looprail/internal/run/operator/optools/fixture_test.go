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
	// outside is a file next to the working folder, which no repo tool may
	// read.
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

// gitInit makes the working folder a git repository with one commit.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	gittest.Isolate(t)
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "maintenance.auto", "false"},
		{"config", "gc.auto", "0"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "add", fixtureFile, "src"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "first"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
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
	ctx := context.Background()
	srv, err := New(ctx, runDir)
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "optools-test", Version: "1"}, nil)
	srv.Register(server)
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
