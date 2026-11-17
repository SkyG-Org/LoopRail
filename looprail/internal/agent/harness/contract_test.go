package harness

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// contractWait caps a handshake, and brokenWait one that speaks no ACP,
// so a harness that never answers initialize fails the test instead of
// hanging it.
const (
	contractWait = 30 * time.Second
	brokenWait   = 5 * time.Second
)

// recipeCommand is the built-in argv of provider. A missing binary skips
// the test, or fails it when LOOPRAIL_HARNESS_TESTS=1.
func recipeCommand(t *testing.T, provider string) []string {
	t.Helper()
	i := slices.IndexFunc(Recipes(), func(r Recipe) bool { return r.Provider == provider })
	if i < 0 {
		t.Fatalf("no built-in recipe for %s", provider)
	}
	command := Recipes()[i].Command
	if _, err := exec.LookPath(command[0]); err != nil {
		if os.Getenv("LOOPRAIL_HARNESS_TESTS") == "1" {
			t.Fatalf("%s is not on PATH, and LOOPRAIL_HARNESS_TESTS=1", command[0])
		}
		t.Skipf("%s is not on PATH", command[0])
	}
	return command
}

// handshake starts command as Start does for a step, in a temporary
// directory, and returns the open session or the error that stopped it.
func handshake(t *testing.T, command []string, wait time.Duration) (*Session, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	t.Cleanup(cancel)
	stderr := &syncBuffer{}
	s, err := Start(ctx, Spec{Command: command, Cwd: t.TempDir(), Stderr: stderr})
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("%s output:\n%s", strings.Join(command, " "), stderr.String())
		}
	})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		s.Close()
		killGroup(t, s.cmd.Process.Pid)
	})
	return s, nil
}

// checkContract runs the built-in recipe of provider and asserts the part
// of ACP every step needs: initialize agrees on the SDK's protocol version
// and session/new returns a session id. A harness that is not logged in
// may refuse session/new with ACP's auth_required error, which still shows
// initialize worked.
func checkContract(t *testing.T, provider string) {
	t.Helper()
	s, err := handshake(t, recipeCommand(t, provider), contractWait)
	var rerr *acp.RequestError
	if errors.As(err, &rerr) && rerr.Code == acp.NewAuthRequired(nil).Code && strings.HasPrefix(err.Error(), "session/new: ") {
		t.Logf("%s is not logged in: %v", provider, err)
		return
	}
	if err != nil {
		t.Fatalf("%s did not start: %v", provider, err)
	}
	if s.Protocol != acp.ProtocolVersionNumber {
		t.Errorf("%s agreed to ACP version %d, the SDK speaks %d", provider, s.Protocol, acp.ProtocolVersionNumber)
	}
	if s.id == "" {
		t.Errorf("%s returned no session id", provider)
	}
	t.Logf("%s %s, ACP %d, session %s", s.Agent, s.Version, s.Protocol, s.id)
}

func TestACPContractClaude(t *testing.T) {
	api := &fakeClaude{answer: "{}"}
	command := recipeCommand(t, "claude")
	s, _ := startClaudeSpec(t, api, Spec{ReadOnly: true, Command: command})
	if s.Protocol != acp.ProtocolVersionNumber {
		t.Errorf("claude-agent-acp agreed to ACP version %d, the SDK speaks %d", s.Protocol, acp.ProtocolVersionNumber)
	}
	if s.id == "" {
		t.Error("claude-agent-acp returned no session id")
	}
	ctx, cancel := context.WithTimeout(context.Background(), contractWait)
	defer cancel()
	turn, err := s.Prompt(ctx, "Answer with {} and nothing else.")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(turn.Text) != "{}" {
		t.Errorf("last message %q", turn.Text)
	}
}

func TestACPContractCodex(t *testing.T) { checkContract(t, "codex") }

func TestACPContractGrok(t *testing.T) { checkContract(t, "grok") }

func TestACPContractGoose(t *testing.T) { checkContract(t, "goose") }

func TestACPContractPi(t *testing.T) { checkContract(t, "pi") }

// TestACPContractFailsOnABrokenCommand runs grok without "agent stdio",
// which speaks no ACP: the handshake must fail instead of hanging.
func TestACPContractFailsOnABrokenCommand(t *testing.T) {
	command := recipeCommand(t, "grok")
	start := time.Now()
	if _, err := handshake(t, command[:1], brokenWait); err == nil {
		t.Fatal("grok with no agent stdio opened a session")
	}
	if took := time.Since(start); took > brokenWait+closeWait+killWait {
		t.Errorf("the broken handshake took %s", took)
	}
}
