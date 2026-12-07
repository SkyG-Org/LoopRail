package kinds

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// TestAskToolsServe is ask_human's tool server, as the looprail command ask-tools
// serves it, when TestACPContractClaudeAskHuman runs this test binary as
// the server: its arguments, after --, are the command and the socket.
func TestAskToolsServe(t *testing.T) {
	args := flag.Args()
	if len(args) != 2 || args[0] != AskToolsCommand {
		t.Skip("run by TestACPContractClaudeAskHuman")
	}
	tools, err := NewAskTools(args[1])
	if err != nil {
		t.Fatal(err)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: AskToolsServerName, Version: "test"}, nil)
	tools.Register(server)
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil && err != io.EOF {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

// TestACPContractClaudeAskHuman runs an agent step on the real
// claude-agent-acp, against the fake Anthropic API, whose model calls
// ask_human: the person's answer must reach the model as the tool's result.
func TestACPContractClaudeAskHuman(t *testing.T) {
	bin := acptest.ClaudeACP(t)
	api := &acptest.Claude{Answer: "{}"}
	srv := httptest.NewServer(api)
	t.Cleanup(srv.Close)
	api.Script(acptest.Call{Tool: "mcp__" + AskToolsServerName + "__" + AskHumanTool,
		Input: `{"prompt":"Which colour?","kind":"choice","options":[{"id":"red"},{"id":"blue"}]}`})
	f, err := spec.Parse([]byte(fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
name = "t"

[[step.paint]]
kind = "agent"
description = "Paints."
agent = { name = "claude" }
brief = "brief.md"
cwd = %q

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
command = [%q]
`, t.TempDir(), bin)), spec.Source{Dir: briefDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	// It runs before the temp dirs are removed, as it is registered after
	// the first of them.
	t.Cleanup(func() { killStragglers(t, home) })
	var stderr lockedBuffer
	agent := Agent{
		self: []string{self, "-test.run=^TestAskToolsServe$", "--"},
		spawn: func(ctx context.Context, sp harness.Spec) (conversation, error) {
			sp.Env = acptest.ClaudeEnv(home, srv.URL)
			return startSession(ctx, sp)
		},
	}
	p := &person{answer: func(_ context.Context, q engine.Question) (engine.Answer, error) {
		if q.Ask == "" || len(q.Choices) != 2 {
			return engine.Answer{}, fmt.Errorf("question %+v", q)
		}
		return engine.Answer{Values: "blue"}, nil
	}}
	runners := Runners()
	runners[spec.KindAgent] = agent
	st := &states{}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: runners, Attention: p, Observer: st, RunDir: t.TempDir(), Output: &stderr}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if code := e.Run(ctx); code != 0 {
		t.Fatalf("exit %d: %+v\n%s", code, st.get("paint"), stderr.String())
	}
	if qs := p.questions(); len(qs) != 1 || qs[0].Kind != "choice" {
		t.Errorf("questions %+v", qs)
	}
	if sent := api.Sent(); !strings.Contains(sent, `\"status\":\"answered\",\"value\":\"blue\"`) {
		t.Errorf("the answer did not reach the model:\n%s", sent[max(0, len(sent)-4000):])
	}
}

// killStragglers kills each process whose environment has home as its HOME,
// such as a claude CLI that claude-agent-acp started and that outlives the
// session, still writing to home/.claude, and waits for them to exit. They
// are not the test's children, so it cannot reap them, and a zombie counts
// as exited. It reads
// /proc, so it does nothing where there is none.
func killStragglers(t *testing.T, home string) {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	mark := []byte("\x00HOME=" + home + "\x00")
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		env, err := os.ReadFile(filepath.Join("/proc", e.Name(), "environ"))
		if err != nil || !bytes.Contains(append([]byte{0}, env...), mark) {
			continue
		}
		syscall.Kill(pid, syscall.SIGKILL)
		waitfor.WaitFor(t, fmt.Sprintf("process %d to go after SIGKILL", pid), func() bool { return waitfor.Exited(pid) })
	}
}
