package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/text"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// The compaction contract tests force a compaction on each built-in harness
// in a read-only session, as a gate's is, and check that it is allowed, that
// OnCompaction hears it and that no notice of it is left in the last message
// of the turn after it. Each forces it with the harness's /compact command
// after a first turn. A test logs what the harness sent, its session updates
// and its other notifications and requests, when it fails, and with -v when
// it passes, so the weekly job's issue names what the harness did.
//
// Claude's runs against fakeClaude and needs no login. The others prompt the
// harness's real model with the developer's own login, so they run only with
// LOOPRAIL_PAID_TESTS=1.

const (
	// compactPrompt is the command every built-in harness takes to compact
	// its context at once.
	compactPrompt = "/compact"
	firstPrompt   = "Answer with the word one and nothing else."
	afterPrompt   = "Answer with the word two and nothing else."
	// paidTurnWait caps one turn of a real model, a compaction's included.
	paidTurnWait = 3 * time.Minute
)

// wireLog records what a harness writes to stdout, one entry per JSON-RPC
// message it sends: each session update, with the message chunks of one kind
// in a row joined into one entry, and each other notification or request.
// The answers to looprail's requests are left out.
type wireLog struct {
	mu      sync.Mutex
	partial []byte
	entries []string
	// chunk is the kind of the last entry when it holds message chunks, and
	// text their text so far.
	chunk string
	text  string
}

func (w *wireLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.partial = append(w.partial, p...)
	for {
		i := bytes.IndexByte(w.partial, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.add(w.partial[:i])
		w.partial = w.partial[i+1:]
	}
}

// mark records where the test is, such as the turn it starts.
func (w *wireLog) mark(what string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.chunk = ""
	w.entries = append(w.entries, "-- "+what)
}

func (w *wireLog) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.entries, "\n")
}

// wireFields are the fields of a session update the log names, in order.
var wireFields = []string{"toolCallId", "title", "kind", "status", "_meta", "rawOutput", "used", "size", "cost"}

// add records one line of the harness's stdout. w.mu must be held.
func (w *wireLog) add(line []byte) {
	var msg struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
		Params json.RawMessage `json:"params"`
	}
	if json.Unmarshal(line, &msg) != nil {
		w.chunk = ""
		w.entries = append(w.entries, "not JSON-RPC: "+text.ClipBytes(string(line), 300, nil))
		return
	}
	if msg.Method == "" {
		return
	}
	if msg.Method != "session/update" {
		w.chunk = ""
		what := "notification"
		if msg.ID != nil {
			what = "request"
		}
		params := text.ClipBytes(string(msg.Params), 1000, nil)
		if strings.HasPrefix(msg.Method, "_auth/") {
			params = "(left out: they name the account)"
		}
		w.entries = append(w.entries, fmt.Sprintf("%s %s %s", what, msg.Method, params))
		return
	}
	var p struct {
		Update map[string]any `json:"update"`
	}
	_ = json.Unmarshal(msg.Params, &p)
	kind, _ := p.Update["sessionUpdate"].(string)
	switch kind {
	case "agent_message_chunk", "agent_thought_chunk", "user_message_chunk":
		content, _ := p.Update["content"].(map[string]any)
		chunk, _ := content["text"].(string)
		if w.chunk == kind {
			w.text += chunk
			w.entries[len(w.entries)-1] = fmt.Sprintf("update %s %q", kind, text.ClipBytes(w.text, 500, nil))
			return
		}
		w.chunk, w.text = kind, chunk
		w.entries = append(w.entries, fmt.Sprintf("update %s %q", kind, text.ClipBytes(chunk, 500, nil)))
		return
	case "available_commands_update":
		w.chunk = ""
		var names []string
		commands, _ := p.Update["availableCommands"].([]any)
		for _, c := range commands {
			if m, ok := c.(map[string]any); ok {
				name, _ := m["name"].(string)
				names = append(names, name)
			}
		}
		w.entries = append(w.entries, "update available_commands_update "+strings.Join(names, " "))
		return
	}
	w.chunk = ""
	entry := "update " + kind
	for _, f := range wireFields {
		if v, ok := p.Update[f]; ok {
			b, _ := json.Marshal(v)
			entry += " " + f + "=" + text.ClipBytes(string(b), 500, nil)
		}
	}
	var rest []string
	for k := range p.Update {
		if k != "sessionUpdate" && !slices.Contains(wireFields, k) {
			rest = append(rest, k)
		}
	}
	if len(rest) > 0 {
		slices.Sort(rest)
		entry += " (also " + strings.Join(rest, ", ") + ")"
	}
	w.entries = append(w.entries, entry)
}

// compactSession starts a read-only session with start, runs a first turn,
// forces a compaction with compactPrompt and runs a turn after it. It fails
// the test when a turn fails, a permission above all, when OnCompaction hears
// no completed compaction, or when the last message of the turn after it
// holds a compaction notice. It returns what OnCompaction heard.
func compactSession(t *testing.T, provider string, wait time.Duration, start func(Spec) *Session) []Compaction {
	t.Helper()
	heard, wire := &compactions{}, &wireLog{}
	t.Cleanup(func() {
		if t.Failed() || testing.Verbose() {
			t.Logf("OnCompaction heard %+v", heard.all())
			t.Logf("what %s sent:\n%s", provider, wire)
		}
	})
	s := start(Spec{ReadOnly: true, OnCompaction: heard.add, wire: wire})
	t.Logf("%s %s, ACP %d", s.Agent, s.Version, s.Protocol)
	prompt := func(name, words string) Turn {
		t.Helper()
		wire.mark("the " + name + " turn: " + words)
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		turn, err := s.Prompt(ctx, words)
		var perr *PermissionError
		if errors.As(err, &perr) {
			t.Fatalf("the %s turn was refused a permission: %v", name, err)
		}
		if err != nil {
			t.Fatalf("the %s turn failed: %v (stop %q, text %q)", name, err, turn.Stop, turn.Text)
		}
		t.Logf("the %s turn: stop %q, text %q", name, turn.Stop, turn.Text)
		return turn
	}
	prompt("first", firstPrompt)
	prompt("compaction", compactPrompt)
	completed := func() bool {
		return slices.ContainsFunc(heard.all(), func(c Compaction) bool { return c.Status == CompactionCompleted })
	}
	if !waitfor.Until(completed) {
		t.Errorf("OnCompaction heard no completed compaction")
	}
	after := prompt("after", afterPrompt)
	for line := range strings.SplitSeq(after.Text, "\n") {
		if isNotice(line) || strings.Contains(strings.ToLower(line), "compact") {
			t.Errorf("the last message of the turn after the compaction holds a notice: %q", after.Text)
			break
		}
	}
	return heard.all()
}

// TestACPContractClaudeCompaction runs the real claude-agent-acp against
// fakeClaude, whose answer is the summary the compaction asks for: its
// compaction call must be allowed and carry its tokens.
func TestACPContractClaudeCompaction(t *testing.T) {
	command := recipeCommand(t, "claude")
	api := &fakeClaude{Answer: "{}"}
	heard := compactSession(t, "claude-agent-acp", contractWait, func(spec Spec) *Session {
		spec.Command = command
		s, _ := startClaudeSpec(t, api, spec)
		return s
	})
	if !slices.ContainsFunc(heard, func(c Compaction) bool {
		return c.Status == CompactionCompleted && !c.Inferred && c.Before > 0
	}) {
		t.Errorf("no compaction call ended with its tokens: %+v", heard)
	}
}

// checkPaidCompaction runs compactSession on the built-in recipe of
// provider with the developer's own login. It runs only with
// LOOPRAIL_PAID_TESTS=1, as it spends tokens.
func checkPaidCompaction(t *testing.T, provider string) {
	t.Helper()
	command := recipeCommand(t, provider)
	if os.Getenv(paidTestsVar) != "1" {
		t.Skipf("calls %s's real model; set %s=1 to run it", provider, paidTestsVar)
	}
	t.Parallel()
	compactSession(t, provider, paidTurnWait, func(spec Spec) *Session {
		stderr := &syncBuffer{}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		t.Cleanup(cancel)
		spec.Command, spec.Cwd, spec.Env, spec.Stderr = command, t.TempDir(), os.Environ(), stderr
		s, err := Start(ctx, spec)
		if err != nil {
			t.Fatalf("%s did not start: %v\n%s", provider, err, stderr.String())
		}
		t.Cleanup(func() {
			s.Close()
			killGroup(t, s.group.ID())
			if t.Failed() {
				t.Logf("%s output:\n%s", strings.Join(command, " "), stderr.String())
			}
		})
		return s
	})
}

func TestACPContractCodexCompaction(t *testing.T) { checkPaidCompaction(t, "codex") }

func TestACPContractGrokCompaction(t *testing.T) { checkPaidCompaction(t, "grok") }

func TestACPContractGooseCompaction(t *testing.T) { checkPaidCompaction(t, "goose") }

func TestACPContractPiCompaction(t *testing.T) { checkPaidCompaction(t, "pi") }
