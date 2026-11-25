package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func start(t *testing.T, model string, readOnly bool, flags ...string) (*Session, *syncBuffer, error) {
	t.Helper()
	return startSpec(t, Spec{Model: model, ReadOnly: readOnly}, flags...)
}

func startSpec(t *testing.T, spec Spec, flags ...string) (*Session, *syncBuffer, error) {
	t.Helper()
	stderr := &syncBuffer{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	spec.Command, spec.Cwd, spec.Stderr = acptest.Command(t, "TestFakeAgent", flags...), t.TempDir(), stderr
	s, err := Start(ctx, spec)
	if s != nil {
		t.Cleanup(func() { s.Close() })
	}
	return s, stderr, err
}

func TestOpaqueArgv(t *testing.T) {
	want := "spaces 'quotes' \"double\" ; $(echo expanded) $HOME * \\ backslash\nsecond line"
	s, _, err := start(t, "", false, "-reply", want)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	turn, err := s.Prompt(ctx, "hello")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(turn.Text); got != "Done.\n"+want {
		t.Fatalf("reply passed through argv = %q, want %q", got, "Done.\n"+want)
	}
}

func TestModelApplied(t *testing.T) {
	s, stderr, err := start(t, "big", false, "-models", "small,big", "-reply", `{"a":1}`)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(turn.Text) != `Done.
{"a":1}` {
		t.Errorf("last message %q", turn.Text)
	}
	if turn.Usage.TotalTokens != 115 || turn.Usage.CachedRead != 100 || !turn.Usage.LowerBound {
		t.Errorf("usage %+v", turn.Usage)
	}
	if !strings.Contains(stderr.String(), "fake agent: started") {
		t.Errorf("stderr %q", stderr)
	}
}

func TestModelNotOffered(t *testing.T) {
	_, _, err := start(t, "huge", false, "-models", "small,big")
	if err == nil || !strings.Contains(err.Error(), "model huge is not offered") || !strings.Contains(err.Error(), "small, big") {
		t.Fatalf("err %v", err)
	}
}

func TestAStartErrorNamesTheStage(t *testing.T) {
	_, _, err := start(t, "", false, "-auth-required")
	var serr *StartError
	if !errors.As(err, &serr) {
		t.Fatalf("err %v, want a *StartError", err)
	}
	if serr.Stage != "session/new" || serr.Agent != "fake" || serr.Version != "1" || serr.Protocol != acp.ProtocolVersionNumber {
		t.Errorf("start error %+v, want session/new after fake 1 agreed to ACP %d", serr, acp.ProtocolVersionNumber)
	}
	var rerr *acp.RequestError
	if !errors.As(err, &rerr) || rerr.Code != acp.NewAuthRequired(nil).Code {
		t.Errorf("err %v, want it to wrap auth_required", err)
	}
	if !strings.HasPrefix(err.Error(), "session/new: ") {
		t.Errorf("err %q, want it to name session/new", err)
	}

	_, err = Start(context.Background(), Spec{Command: []string{"/bin/sh", "-c", "exit 3"}, Cwd: t.TempDir()})
	if !errors.As(err, &serr) || serr.Stage != "initialize" || serr.Protocol != 0 || serr.Agent != "" {
		t.Errorf("err %v (%+v), want an initialize failure with nothing agreed", err, serr)
	}

	_, _, err = start(t, "huge", false, "-models", "small,big")
	var bad *ModelNotOfferedError
	if !errors.As(err, &bad) || bad.Model != "huge" {
		t.Errorf("err %v, want it to wrap a ModelNotOfferedError", err)
	}
	if !errors.As(err, &serr) || serr.Stage != "model" {
		t.Errorf("err %v, want a model stage", err)
	}

	_, _, err = startSpec(t, Spec{Config: map[string]string{"mode": "fast"}})
	var config *ConfigNotOfferedError
	if !errors.As(err, &config) || !errors.As(err, &serr) || serr.Stage != "config" {
		t.Errorf("err %v, want a config stage wrapping a ConfigNotOfferedError", err)
	}
}

func TestModelNotApplied(t *testing.T) {
	_, _, err := start(t, "big", false, "-models", "small,big", "-no-apply")
	if err == nil || !strings.Contains(err.Error(), "model big was not applied") {
		t.Fatalf("err %v", err)
	}
}

func TestNoModelOption(t *testing.T) {
	_, _, err := start(t, "big", false)
	if err == nil || !strings.Contains(err.Error(), "offers no model option") {
		t.Fatalf("err %v", err)
	}
}

func TestReadOnlyRefusesEditAndGoesOn(t *testing.T) {
	s, stderr, err := start(t, "", true, "-edit", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "review")
	if err != nil {
		t.Fatalf("a refused call ended the turn: %v", err)
	}
	if turn.Text != "{}" && !strings.Contains(turn.Text, "{}") {
		t.Errorf("last message %q", turn.Text)
	}
	if !strings.Contains(stderr.String(), `looprail: refused "Edit main.go": a gate may only read, search and fetch`) {
		t.Errorf("the refusal was not logged: %s", stderr)
	}
}

func TestEditAllowedOutsideGate(t *testing.T) {
	s, _, err := start(t, "", false, "-edit", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "code"); err != nil {
		t.Fatal(err)
	}
}

func TestReadOnlyRefusesWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	s, _, err := start(t, "", true, "-write", path, "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Prompt(context.Background(), "review")
	var perr *PermissionError
	if !errors.As(err, &perr) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the gate wrote the file")
	}
}

func TestUsageLimit(t *testing.T) {
	const (
		passed  = "passed"
		limited = "limited"
		crash   = "crash"
	)
	tests := []struct {
		name  string
		flags []string
		want  string
	}{
		{name: "usage limit message", flags: []string{"-limit"}, want: limited},
		{name: "rate limit kind", flags: []string{"-error-kind", "rate_limit", "-error", "API Error"}, want: limited},
		{name: "overloaded kind", flags: []string{"-error-kind", "overloaded", "-error", "API Error"}, want: limited},
		{name: "billing kind", flags: []string{"-error-kind", "billing_error"}, want: limited},
		{name: "529 sent as server_error", flags: []string{"-error-kind", "server_error", "-error", "API Error: 529 Overloaded. This is a server-side issue, usually temporary — try again in a moment."}, want: limited},
		{name: "end_turn with a limit notice", flags: []string{"-reply", "You've hit your limit · resets 3pm"}, want: limited},
		{name: "end_turn with JSON then a limit notice", flags: []string{"-reply", "{\"verdict\":\"no blockers\"}\nYou've hit your limit · resets 3pm"}, want: limited},
		{name: "end_turn mentioning a limit", flags: []string{"-reply", "The tests hit HTTP 429 and a rate limit.\n{}"}, want: passed},
		{name: "crash mentioning 429", flags: []string{"-error", "upstream answered 429 while replaying the log"}, want: crash},
		{name: "crash mentioning quota", flags: []string{"-error", "disk quota exceeded writing the transcript"}, want: crash},
		{name: "crash mentioning a rate limit", flags: []string{"-error", "failed to parse the rate limit header"}, want: crash},
		{name: "server_error mentioning 529", flags: []string{"-error-kind", "server_error", "-error", "upstream answered 529 while replaying the log"}, want: crash},
		{name: "server_error mentioning a quota", flags: []string{"-error-kind", "server_error", "-error", "API Error: 500 quota service down"}, want: crash},
		{name: "kind wins over text", flags: []string{"-error-kind", "server_error", "-error", "You've hit your limit"}, want: crash},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _, err := start(t, "", false, tt.flags...)
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.Prompt(context.Background(), "x")
			if got := outcome(err); got != tt.want {
				t.Fatalf("%s, want %s: %v", got, tt.want, err)
			}
		})
	}
}

func outcome(err error) string {
	var lerr *LimitedError
	switch {
	case err == nil:
		return "passed"
	case errors.As(err, &lerr):
		return "limited"
	}
	return "crash"
}

func TestLimitText(t *testing.T) {
	tests := map[string]bool{
		"You've hit your limit · resets 5pm (UTC)":               true,
		"Working on it.\nYou've reached your usage limit.":       true,
		"Claude AI usage limit reached|1794089495":               true,
		"API Error: 429 {\"type\":\"error\"}":                    true,
		"API Error: 529 Overloaded. This is a server-side issue": true,
		"Done. The tests hit HTTP 429 twice; I added a backoff.": false,
		"I checked the quota code and it is fine.":               false,
		"error: exit status 429":                                 false,
	}
	for text, want := range tests {
		if got := isLimitText(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

func TestCrash(t *testing.T) {
	s, _, err := start(t, "", false, "-crash")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Prompt(context.Background(), "x")
	if err == nil || !strings.Contains(err.Error(), "the harness exited") {
		t.Fatalf("err %v", err)
	}
	var lerr *LimitedError
	if errors.As(err, &lerr) {
		t.Error("a crash reads as a usage limit")
	}
}

func TestReadOnlyRefusesAllButReading(t *testing.T) {
	for _, kind := range []string{"execute", "edit", "delete", "move", "other", "think", "switch_mode", "none"} {
		t.Run(kind, func(t *testing.T) {
			s, stderr, err := start(t, "", true, "-ask", kind, "-reply", "{}")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Prompt(context.Background(), "review"); err != nil {
				t.Fatalf("asking: %v", err)
			}
			if !strings.Contains(stderr.String(), "looprail: refused") {
				t.Errorf("the call was not refused: %s", stderr)
			}
			for name, flags := range map[string][]string{
				"started without asking":           {"-call", kind},
				"run although refused":             {"-ask", kind, "-run-anyway"},
				"asked for past the refusal limit": {"-ask", kind, "-ask-times", fmt.Sprint(gateRefusals + 1)},
			} {
				s, _, err := start(t, "", true, append(flags, "-reply", "{}")...)
				if err != nil {
					t.Fatal(err)
				}
				began := time.Now()
				_, err = s.Prompt(context.Background(), "review")
				var perr *PermissionError
				if !errors.As(err, &perr) || !strings.Contains(err.Error(), "may only read, search and fetch") {
					t.Errorf("%s: err %v", name, err)
				}
				if time.Since(began) > 10*time.Second {
					t.Errorf("%s: the refusal took %v", name, time.Since(began))
				}
			}
		})
	}
}

func TestReadOnlyGoesOnUpToTheRefusalLimit(t *testing.T) {
	s, _, err := start(t, "", true, "-ask", "execute", "-ask-times", fmt.Sprint(gateRefusals), "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Fatalf("%d refusals ended the turn: %v", gateRefusals, err)
	}
}

func TestGateWithCommandsRunsThemButNoEdits(t *testing.T) {
	gate := Spec{ReadOnly: true, Commands: true}
	s, stderr, err := startSpec(t, gate, "-ask", "execute", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stderr.String(), "refused") {
		t.Errorf("the command was refused: %s", stderr)
	}
	s, _, err = startSpec(t, gate, "-ask", "execute", "-announce-as", "other", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Errorf("a command announced as another kind, then allowed: %v", err)
	}
	s, stderr, err = startSpec(t, gate, "-edit", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), `looprail: refused "Edit main.go": a gate may only read, search, fetch and run commands`) {
		t.Errorf("the edit was not refused: %s", stderr)
	}
	path := filepath.Join(t.TempDir(), "f")
	s, _, err = startSpec(t, gate, "-write", path, "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	var perr *PermissionError
	if _, err := s.Prompt(context.Background(), "review"); !errors.As(err, &perr) {
		t.Errorf("writing: err %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the gate wrote the file")
	}
}

func TestPersonOverridesARefusal(t *testing.T) {
	for _, tt := range []struct {
		answer   Allowance
		asked    int
		refusals int
	}{
		{answer: AllowOnce, asked: 3},
		{answer: AllowKind, asked: 1},
		{answer: Refuse, asked: 3, refusals: 3},
	} {
		var asked []RefusedCall
		gate := Spec{ReadOnly: true, Override: func(_ context.Context, c RefusedCall) (Allowance, error) {
			asked = append(asked, c)
			return tt.answer, nil
		}}
		s, stderr, err := startSpec(t, gate, "-ask", "execute", "-ask-times", "3", "-reply", "{}")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Prompt(context.Background(), "review"); err != nil {
			t.Errorf("answer %d: %v", tt.answer, err)
		}
		if len(asked) != tt.asked || asked[0].Kind != "execute" || asked[0].Tool != `"Use execute"` {
			t.Errorf("answer %d: asked %+v", tt.answer, asked)
		}
		if n := strings.Count(stderr.String(), "looprail: refused"); n != tt.refusals {
			t.Errorf("answer %d: %d refusals: %s", tt.answer, n, stderr)
		}
	}
}

func TestOnContextHearsTheContextSize(t *testing.T) {
	heard := make(chan [2]int, 4)
	s, _, err := startSpec(t, Spec{OnContext: func(used, size int) { heard <- [2]int{used, size} }}, "-context", "4321", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "go")
	if err != nil {
		t.Fatal(err)
	}
	if got := <-heard; got != [2]int{4321, 200000} || turn.Usage.ContextUsed != 4321 {
		t.Errorf("heard %v, usage %+v", got, turn.Usage)
	}
}

func TestOnThoughtHearsTheThinking(t *testing.T) {
	var mu sync.Mutex
	var heard strings.Builder
	thought := "First I read the code.\nThen I change it."
	s, _, err := startSpec(t, Spec{OnThought: func(c string) {
		mu.Lock()
		heard.WriteString(c)
		mu.Unlock()
	}}, "-think", thought, "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if heard.String() != thought {
		t.Errorf("heard %q, want %q", heard.String(), thought)
	}
}

func TestOnMessageHearsWhatTheAgentSays(t *testing.T) {
	var mu sync.Mutex
	var heard strings.Builder
	s, _, err := startSpec(t, Spec{OnMessage: func(c string) {
		mu.Lock()
		heard.WriteString(c)
		mu.Unlock()
	}}, "-reply", `{"ok":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := "Working on it.\nDone.\n" + `{"ok":true}`; heard.String() != want {
		t.Errorf("heard %q, want %q", heard.String(), want)
	}
}

func TestCommandsAllowedOutsideGate(t *testing.T) {
	s, _, err := start(t, "", false, "-ask", "execute", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "code"); err != nil {
		t.Fatal(err)
	}
}

func TestReadOnlyAllowsReading(t *testing.T) {
	for _, kind := range []string{"read", "search", "fetch"} {
		s, _, err := start(t, "", true, "-ask", kind, "-reply", "{}")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Prompt(context.Background(), "review"); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestAHarnessThatExitsAtOnceFailsToStart(t *testing.T) {
	for range 20 {
		_, err := Start(context.Background(), Spec{Command: []string{"/bin/sh", "-c", "exit 3"}, Cwd: t.TempDir()})
		if err == nil {
			t.Fatal("a harness that exits at once started")
		}
	}
}

func TestReadOnlyAllowsToolSearch(t *testing.T) {
	s, _, err := start(t, "", true, "-tool-search", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Fatalf("a gate was refused ToolSearch: %v", err)
	}
}

func TestGateMayOnlyToolSearchByName(t *testing.T) {
	kind := func(k acp.ToolKind) *acp.ToolKind { return &k }
	for _, c := range []struct {
		kind  *acp.ToolKind
		title string
		want  bool
	}{
		{kind(acp.ToolKindOther), "ToolSearch", true},
		{nil, "ToolSearch", true},
		{kind(acp.ToolKindExecute), "ToolSearch", false},
		{kind(acp.ToolKindEdit), "ToolSearch", false},
		{kind(acp.ToolKindOther), "toolsearch", false},
		{kind(acp.ToolKindOther), "mcp__x__ToolSearch", false},
		{kind(acp.ToolKindOther), "Skill", false},
		{kind(acp.ToolKindRead), "Read", true},
	} {
		if got := (&client{}).gateMay(c.kind, c.title, nil); got != c.want {
			t.Errorf("gateMay(%v, %q) = %v", c.kind, c.title, got)
		}
	}
}

func TestGateMayCallTheToolsOfItsServers(t *testing.T) {
	other := acp.ToolKindOther
	named := func(tool string) map[string]any {
		return map[string]any{"claudeCode": map[string]any{"toolName": tool}}
	}
	served := func(server string) map[string]any {
		return map[string]any{"claudeCode": map[string]any{"mcpServer": map[string]any{"name": server, "source": "config"}}}
	}
	for _, c := range []struct {
		name  string
		title string
		meta  map[string]any
		want  bool
	}{
		{"by the tool name in the metadata", "notes_read", named("mcp__ops__notes_read"), true},
		{"by the server of a permission", "Notes read", served("ops"), true},
		{"by the title", "mcp__ops__notes_read", nil, true},
		{"another server's tool", "mcp__other__notes_read", named("mcp__other__notes_read"), false},
		{"another server's permission", "Notes read", served("other"), false},
		{"a server whose name only starts the same", "mcp__opsx__notes_read", nil, false},
		{"a tool that is no MCP tool", "Write", named("Write"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := (&client{serverTools: []string{"ops"}}).gateMay(&other, c.title, c.meta); got != c.want {
				t.Errorf("gateMay(%q, %v) = %v", c.title, c.meta, got)
			}
		})
	}
	if (&client{}).gateMay(&other, "mcp__ops__notes_read", named("mcp__ops__notes_read")) {
		t.Error("a session with no ServerTools may call an MCP tool")
	}
}

func TestResolveCommand(t *testing.T) {
	extra := map[string][]string{"mine": {"my-acp", "--stdio"}, "codex": {"codex-acp", "--beta"}}
	for _, tt := range []struct {
		provider string
		command  []string
		extra    map[string][]string
		want     []string
	}{
		{provider: "claude", want: []string{"claude-agent-acp"}},
		{provider: "codex", want: []string{"codex-acp"}},
		{provider: "grok", want: []string{"grok", "agent", "stdio"}},
		{provider: "goose", want: []string{"goose", "acp"}},
		{provider: "pi", want: []string{"pi-acp"}},
		{provider: "mine", extra: extra, want: []string{"my-acp", "--stdio"}},
		{provider: "codex", extra: extra, want: []string{"codex-acp", "--beta"}},
		{provider: "grok", command: []string{"fake-acp", "-x"}, extra: extra, want: []string{"fake-acp", "-x"}},
	} {
		got, err := ResolveCommand(tt.provider, tt.command, tt.extra)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%s %v: %v %v, want %v", tt.provider, tt.command, got, err, tt.want)
		}
	}
	if _, err := ResolveCommand("nosuch", nil, extra); err == nil || !strings.Contains(err.Error(), `"nosuch"`) || !strings.Contains(err.Error(), "[harnesses.nosuch]") {
		t.Errorf("unknown provider: %v", err)
	}
}

func TestResolveCommandDoesNotShareRecipes(t *testing.T) {
	got, _ := ResolveCommand("grok", nil, nil)
	got[0] = "changed"
	Recipes()[0].Command[0] = "changed"
	if again, _ := ResolveCommand("grok", nil, nil); again[0] != "grok" {
		t.Errorf("recipe changed: %v", again)
	}
	if Recipes()[0].Command[0] != "claude-agent-acp" {
		t.Errorf("recipes changed: %v", Recipes())
	}
}

func TestProvidersAreACopy(t *testing.T) {
	got := Providers()
	if len(got) != len(Recipes()) || got[0] != Recipes()[0].Provider {
		t.Fatalf("providers %v, recipes %v", got, Recipes())
	}
	got[0] = "changed"
	if Providers()[0] != Recipes()[0].Provider {
		t.Errorf("providers changed: %v", Providers())
	}
}

// Kill ends a harness that ignores session/cancel and the end of its stdin
// at once, with no closeWait, and the turn it was in ends with it.
func TestKillEndsAHangingHarnessAtOnce(t *testing.T) {
	s, _, err := startSpec(t, Spec{}, "-hang")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	turn := make(chan error, 1)
	go func() {
		_, err := s.Prompt(ctx, "x")
		turn <- err
	}()
	cancel()
	start := time.Now()
	s.Kill()
	if took := time.Since(start); took >= closeWait {
		t.Errorf("Kill took %s, as long as closeWait", took)
	}
	if err := syscall.Kill(s.cmd.Process.Pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the harness still runs after Kill: %v", err)
	}
	select {
	case <-turn:
	case <-time.After(closeWait):
		t.Error("the turn did not end with the harness")
	}
}

func TestAReadOnlySessionCallsItsServersToolsAndNothingElse(t *testing.T) {
	dir := t.TempDir()
	called, edited := filepath.Join(dir, "called"), filepath.Join(dir, "edited")
	play := filepath.Join(dir, "play.json")
	acptest.WritePlays(t, play, acptest.Plays{Plays: []acptest.Play{{When: "go", Reply: "done", Calls: []acptest.PlayCall{
		{Tool: "mcp__ops__notes_read", Append: called, Line: "notes"},
		{Tool: "Edit main.go", Kind: string(acp.ToolKindEdit), Append: edited, Line: "edit"},
		{Tool: "mcp__other__notes_write", Append: edited, Line: "other"},
	}}}})
	s, stderr, err := startSpec(t, Spec{ReadOnly: true, ServerTools: []string{"ops"}}, "-play", play)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.Prompt(ctx, "go"); err != nil {
		t.Fatalf("the refused calls ended the turn: %v\n%s", err, stderr.String())
	}
	if _, err := os.Stat(called); err != nil {
		t.Errorf("the server's tool was not called: %v", err)
	}
	if _, err := os.Stat(edited); err == nil {
		t.Error("a call that is not the server's ran")
	}
	if got := stderr.String(); strings.Count(got, "looprail: refused") != 2 || !strings.Contains(got, "call the tools of ops") {
		t.Errorf("stderr %q", got)
	}
}
