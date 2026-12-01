package harness

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	acp "github.com/coder/acp-go-sdk"
)

// contractWait caps a handshake, and brokenWait one that speaks no ACP,
// so a harness that never answers initialize fails the test instead of
// hanging it.
//
// piWait is pi's. pi-acp starts two Node processes, and pi loads its
// TypeScript extension through jiti, which transforms it with Babel unless
// TMPDIR already caches the result. That costs about 1.5 CPU seconds: under a
// second on an idle machine, but the race tests oversubscribe the runner, and
// with 30 busy processes per core pi's handshake took 17s to 59s, where
// grok's and goose's took under 3s.
const (
	contractWait = 30 * time.Second
	piWait       = 2 * time.Minute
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
// directory with an empty home, and returns the open session or the error
// that stopped it.
func handshake(t *testing.T, command []string, wait time.Duration) (*Session, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	t.Cleanup(cancel)
	stderr := &syncBuffer{}
	s, err := Start(ctx, Spec{Command: command, Cwd: t.TempDir(), Env: acptest.IsolatedEnv(t.TempDir()), Stderr: stderr})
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

// notLoggedIn reports whether err is how a harness with no login or no
// provider refuses session/new: ACP's auth_required, or goose's internal
// error for a missing GOOSE_PROVIDER, which names it in its data. The text
// matters, as -32603 is every internal error's code.
func notLoggedIn(err error) bool {
	var rerr *acp.RequestError
	if !errors.As(err, &rerr) {
		return false
	}
	if rerr.Code == acp.NewAuthRequired(nil).Code {
		return true
	}
	return rerr.Code == acp.NewInternalError(nil).Code && strings.Contains(rerr.Error(), "Configuration value not found")
}

// checkContract runs the built-in recipe of provider and asserts the part
// of ACP every step needs: initialize agrees on the SDK's protocol version
// and session/new returns a session id. With handshake's empty home every
// harness is not logged in, so what it proves is initialize and that
// session/new is refused the way notLoggedIn knows. TestACPContractClaude
// is the one that runs a turn, against its fake API.
func checkContract(t *testing.T, provider string, wait time.Duration) {
	t.Helper()
	s, err := handshake(t, recipeCommand(t, provider), wait)
	var serr *StartError
	if errors.As(err, &serr) && serr.Stage == "session/new" && notLoggedIn(serr.Err) {
		if serr.Protocol != acp.ProtocolVersionNumber {
			t.Errorf("%s agreed to ACP version %d, the SDK speaks %d", provider, serr.Protocol, acp.ProtocolVersionNumber)
		}
		t.Logf("%s %s, ACP %d, is not logged in: %v", serr.Agent, serr.Version, serr.Protocol, err)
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
	api := &fakeClaude{Answer: "{}"}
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

func TestACPContractCodex(t *testing.T) { checkContract(t, "codex", contractWait) }

func TestACPContractGrok(t *testing.T) { checkContract(t, "grok", contractWait) }

func TestACPContractGoose(t *testing.T) { checkContract(t, "goose", contractWait) }

func TestACPContractPi(t *testing.T) { checkContract(t, "pi", piWait) }

// TestACPContractFailsOnABrokenCommand runs grok without "agent stdio",
// which speaks no ACP: the handshake must fail instead of hanging.
func TestACPContractFailsOnABrokenCommand(t *testing.T) {
	command := recipeCommand(t, "grok")
	start := time.Now()
	_, err := handshake(t, command[:1], brokenWait)
	var serr *StartError
	switch {
	case err == nil:
		t.Fatal("grok with no agent stdio opened a session")
	case !errors.As(err, &serr) || serr.Stage != "initialize":
		t.Errorf("grok with no agent stdio failed past initialize: %v", err)
	case serr.Protocol != 0:
		t.Errorf("grok with no agent stdio agreed to ACP version %d", serr.Protocol)
	}
	if took := time.Since(start); took > brokenWait+closeWait+killWait {
		t.Errorf("the broken handshake took %s", took)
	}
}

func TestNotLoggedIn(t *testing.T) {
	goose := acp.NewInternalError("Failed to resolve provider: Configuration value not found: GOOSE_PROVIDER")
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "auth_required", err: fmt.Errorf("session/new: %w", acp.NewAuthRequired(nil)), want: true},
		{name: "goose with no provider", err: fmt.Errorf("session/new: %w", goose), want: true},
		{name: "another internal error", err: fmt.Errorf("session/new: %w", acp.NewInternalError("usage limit reached"))},
		{name: "another request error", err: fmt.Errorf("session/new: %w", acp.NewInvalidParams(nil))},
		{name: "no request error", err: errors.New("session/new: the harness exited")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := notLoggedIn(tc.err); got != tc.want {
				t.Errorf("notLoggedIn(%v) = %t, want %t", tc.err, got, tc.want)
			}
		})
	}
}

func TestIsolatedEnvHidesTheDevelopersHome(t *testing.T) {
	t.Setenv("HOME", "/home/dev")
	t.Setenv("XDG_DATA_HOME", "/home/dev/.local/share")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant")
	t.Setenv("GOOSE_PROVIDER", "anthropic")
	t.Setenv("PI_CODING_AGENT_DIR", "/home/dev/.pi")
	t.Setenv("COMMAND_CODE_API_KEY", "user_dev")
	t.Setenv("COMMANDCODE_API_KEY", "user_dev")
	t.Setenv("COMMANDCODE_MODELS_URL", "https://api.commandcode.ai/models")
	home := t.TempDir()
	env := acptest.IsolatedEnv(home)
	vars := map[string][]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = append(vars[k], v)
	}
	for k, want := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "PATH": os.Getenv("PATH"), "COMMANDCODE_MODELS_URL": acptest.ClosedCatalog} {
		if !slices.Equal(vars[k], []string{want}) {
			t.Errorf("%s is %q, want %q", k, vars[k], want)
		}
	}
	for _, k := range []string{"XDG_DATA_HOME", "ANTHROPIC_API_KEY", "GOOSE_PROVIDER", "PI_CODING_AGENT_DIR", "COMMAND_CODE_API_KEY", "COMMANDCODE_API_KEY"} {
		if v, ok := vars[k]; ok {
			t.Errorf("%s survived as %q", k, v)
		}
	}
}
