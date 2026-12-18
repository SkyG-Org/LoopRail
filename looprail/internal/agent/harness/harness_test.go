package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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

func TestEditAllowedOutsideGate(t *testing.T) {
	s, _, err := start(t, "", false, "-edit", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "code"); err != nil {
		t.Fatal(err)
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
		{name: "server_error with a 500 in the message", flags: []string{"-error-kind", "server_error", "-error", "API Error: 500 quota service down"}, want: limited},
		{name: "kind wins over text", flags: []string{"-error-kind", "server_error", "-error", "You've hit your limit"}, want: crash},
		{name: "GLM paused, status 500 in data", flags: []string{"-error-status", "500", "-error", "Failed after 3 attempts. Last error: GLM 5.3 Flash is temporarily paused. Please retry after the interval in the Retry-After header."}, want: limited},
		{name: "status 503 in data", flags: []string{"-error-status", "503", "-error", "upstream unavailable"}, want: limited},
		{name: "status 429 in data", flags: []string{"-error-status", "429", "-error", "slow down"}, want: limited},
		{name: "status 400 in the message", flags: []string{"-error", "API Error: 400 {\"type\":\"invalid_request_error\"}"}, want: limited},
		{name: "status in data wins over kind", flags: []string{"-error-kind", "server_error", "-error-status", "502", "-error", "bad gateway"}, want: limited},
		{name: "no status", flags: []string{"-error", "upstream unavailable"}, want: crash},
		{name: "status 200 in data", flags: []string{"-error-status", "200", "-error", "upstream unavailable"}, want: crash},
		{name: "status 302 in data", flags: []string{"-error-status", "302", "-error", "moved"}, want: crash},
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

func TestACancelledPromptHasUnknownUsage(t *testing.T) {
	play := filepath.Join(t.TempDir(), "play.json")
	acptest.WritePlays(t, play, acptest.Plays{Plays: []acptest.Play{
		{When: "hang-none", Context: 4321, Hang: true, Cancelled: "none"},
		{When: "hang-zero", Context: 4321, Hang: true, Cancelled: "zero"},
		{When: "replies-none", Context: 4321, Cancelled: "none"},
		{When: "replies-zero", Context: 4321, Cancelled: "zero"},
		{When: "ends", Context: 4321, Reply: "done"},
	}})
	// Each case has a session of its own: a harness may read the
	// session/cancel of one prompt after the next one came, and cancel that
	// one instead, as stopDropped says.
	for _, c := range []struct {
		prompt  string
		cancel  bool
		unknown bool
	}{
		{"hang-none", true, true},
		{"hang-zero", true, true},
		{"replies-none", false, true},
		{"replies-zero", false, true},
		{"ends", false, false},
	} {
		heard := make(chan struct{}, 8)
		s, _, err := startSpec(t, Spec{OnContext: func(int, int) { heard <- struct{}{} }}, "-play", play)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if c.cancel {
			go func() {
				select {
				case <-heard:
				case <-ctx.Done():
				}
				cancel()
			}()
		}
		turn, _ := s.Prompt(ctx, c.prompt)
		cancel()
		if !c.cancel {
			<-heard
		}
		if turn.Usage.Unknown != c.unknown || turn.Usage.ContextUsed != 4321 {
			t.Errorf("%s: usage %+v, want unknown %v and context 4321", c.prompt, turn.Usage, c.unknown)
		}
		if !c.unknown && turn.Usage.InputTokens != 10 {
			t.Errorf("%s: usage %+v, want the reported tokens", c.prompt, turn.Usage)
		}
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

func TestAHarnessThatExitsAtOnceFailsToStart(t *testing.T) {
	for range 20 {
		_, err := Start(context.Background(), Spec{Command: []string{"/bin/sh", "-c", "exit 3"}, Cwd: t.TempDir()})
		if err == nil {
			t.Fatal("a harness that exits at once started")
		}
	}
}

// A call a read-only session may not make is rejected, and the agent goes on
// and answers: up to gateRefusals of them, each listed in the turn.
func TestReadOnlyRefusesAllButReading(t *testing.T) {
	for _, times := range []int{1, 3, gateRefusals} {
		t.Run(fmt.Sprintf("%d refused", times), func(t *testing.T) {
			s, stderr, err := start(t, "", true, "-edit", "-ask-times", fmt.Sprint(times), "-reply", "{}")
			if err != nil {
				t.Fatal(err)
			}
			turn, err := s.Prompt(context.Background(), "review")
			if err != nil {
				t.Fatalf("%d refused calls ended the turn: %v", times, err)
			}
			if !strings.Contains(turn.Text, "{}") {
				t.Errorf("last message %q", turn.Text)
			}
			if n := strings.Count(stderr.String(), `looprail: refused "Edit main.go": a gate may only read, search and fetch`); n != times {
				t.Errorf("%d refusals logged, want %d: %s", n, times, stderr)
			}
			if len(turn.Refused) != times || turn.Refused[0].Tool != `"Edit main.go"` || !strings.Contains(turn.Refused[0].Why, "may only read, search and fetch") {
				t.Errorf("the turn lists %+v, want %d calls", turn.Refused, times)
			}
		})
	}
}

// An agent that keeps asking for refused calls ends the turn once it asked
// for more than gateRefusals, with an error that lists them.
func TestReadOnlyEndsTheTurnPastTheRefusalLimit(t *testing.T) {
	s, stderr, err := start(t, "", true, "-edit", "-ask-times", fmt.Sprint(gateRefusals+1), "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	turn, err := s.Prompt(context.Background(), "review")
	var perr *PermissionError
	if !errors.As(err, &perr) || !strings.Contains(err.Error(), "may only read, search and fetch") || len(perr.Calls) != gateRefusals+1 {
		t.Fatalf("err %v", err)
	}
	if len(turn.Refused) != gateRefusals+1 || !strings.Contains(stderr.String(), "so the turn ends") {
		t.Errorf("the turn lists %d calls: %s", len(turn.Refused), stderr)
	}
	if time.Since(began) > 10*time.Second {
		t.Errorf("the refusal took %v", time.Since(began))
	}
}

// A call that runs although it was rejected, or that was never asked for,
// cannot be taken back, and counts as a refused one.
func TestReadOnlyCountsACallThatRanAnyway(t *testing.T) {
	for _, tt := range []struct {
		name  string
		flags []string
		want  int
	}{
		{"started without asking", []string{"-call", "edit"}, 1},
		{"run although refused", []string{"-edit", "-run-anyway"}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, _, err := start(t, "", true, append(tt.flags, "-reply", "{}")...)
			if err != nil {
				t.Fatal(err)
			}
			turn, err := s.Prompt(context.Background(), "review")
			if err != nil || !strings.Contains(turn.Text, "{}") {
				t.Fatalf("turn %q, err %v", turn.Text, err)
			}
			if len(turn.Refused) != tt.want || !turn.Refused[0].Ran || !strings.Contains(turn.Refused[0].Why, "ran without being allowed") {
				t.Errorf("the turn lists %+v", turn.Refused)
			}
		})
	}
	s, _, err := start(t, "", true, "-edit", "-run-anyway", "-ask-times", fmt.Sprint(gateRefusals+1), "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	var perr *PermissionError
	if _, err := s.Prompt(context.Background(), "review"); !errors.As(err, &perr) {
		t.Errorf("calls that ran past the limit ended the turn with %v", err)
	}
}

// A refused write is an error for the agent, which goes on, and the file is
// never written.
func TestReadOnlyWriteDoesNotEndTheTurn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	s, _, err := start(t, "", true, "-write", path, "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "review")
	if err != nil || !strings.Contains(turn.Text, "{}") {
		t.Fatalf("turn %q, err %v", turn.Text, err)
	}
	if len(turn.Refused) != 1 || turn.Refused[0].Tool != "writing "+path {
		t.Errorf("the turn lists %+v", turn.Refused)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the gate wrote the file")
	}
}

func TestGateWithCommandsRunsACommandAnnouncedAsAnotherKind(t *testing.T) {
	s, stderr, err := startSpec(t, Spec{ReadOnly: true, Commands: true}, "-ask", "execute", "-announce-as", "other", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Errorf("a command announced as another kind, then allowed: %v", err)
	}
	if strings.Contains(stderr.String(), "refused") {
		t.Errorf("the command was refused: %s", stderr)
	}
}

func TestPersonOverridesARefusal(t *testing.T) {
	var asked []RefusedCall
	gate := Spec{ReadOnly: true, Override: func(_ context.Context, c RefusedCall) (Allowance, error) {
		asked = append(asked, c)
		return AllowKind, nil
	}}
	s, stderr, err := startSpec(t, gate, "-ask", "execute", "-ask-times", "3", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prompt(context.Background(), "review"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0].Kind != "execute" || asked[0].Tool != `"Use execute"` {
		t.Errorf("asked %+v", asked)
	}
	if got := stderr.String(); strings.Contains(got, "looprail: refused") || !strings.Contains(got, "looprail: a person allowed") {
		t.Errorf("stderr %q", got)
	}
}

func TestGateMay(t *testing.T) {
	kind := func(k acp.ToolKind) *acp.ToolKind { return &k }
	for k, want := range map[*acp.ToolKind]bool{
		kind(acp.ToolKindRead): true, kind(acp.ToolKindSearch): true, kind(acp.ToolKindFetch): true,
		kind(acp.ToolKindExecute): false, kind(acp.ToolKindEdit): false, kind(acp.ToolKindDelete): false, kind(acp.ToolKindMove): false,
		kind(acp.ToolKindOther): false, kind(acp.ToolKindSwitchMode): false, kind(""): false, nil: false,
	} {
		if readOnlyKind(k) != want || (&client{}).gateMay(k, "Use "+kindName(k), nil) != want {
			t.Errorf("kind %s: want %v", kindName(k), want)
		}
	}
	gate, commands := &client{}, &client{commands: true}
	allowed := &client{allowed: map[string]bool{"execute": true, "none": true}}
	for _, c := range []struct {
		name  string
		c     *client
		kind  *acp.ToolKind
		title string
		want  bool
	}{
		{"gate", gate, kind(acp.ToolKindOther), "ToolSearch", true},
		{"gate", gate, nil, "ToolSearch", true},
		{"gate", gate, kind(acp.ToolKindExecute), "ToolSearch", false},
		{"gate", gate, kind(acp.ToolKindEdit), "ToolSearch", false},
		{"gate", gate, kind(acp.ToolKindOther), "toolsearch", false},
		{"gate", gate, kind(acp.ToolKindOther), "mcp__x__ToolSearch", false},
		{"gate", gate, kind(acp.ToolKindOther), "Skill", false},
		{"gate", gate, kind(acp.ToolKindThink), "Use think", true},
		{"commands", commands, kind(acp.ToolKindExecute), "Bash", true},
		{"commands", commands, kind(acp.ToolKindEdit), "Edit main.go", false},
		{"commands", commands, kind(acp.ToolKindOther), "Use other", false},
		{"commands", commands, nil, "Use none", false},
		{"allowed", allowed, kind(acp.ToolKindExecute), "Bash", true},
		{"allowed", allowed, nil, "Use none", true},
		{"allowed", allowed, kind(""), "Use none", true},
		{"allowed", allowed, kind(acp.ToolKindEdit), "Edit main.go", false},
	} {
		if got := c.c.gateMay(c.kind, c.title, nil); got != c.want {
			t.Errorf("%s gateMay(%s, %q) = %v", c.name, kindName(c.kind), c.title, got)
		}
	}
	if got := commands.gateOnly(); got != "a gate may only read, search, fetch and run commands" {
		t.Errorf("gateOnly with commands %q", got)
	}
}

func TestAGateAsksThePersonOnlyWhatItWouldRefuse(t *testing.T) {
	ask := func(c *client, kind acp.ToolKind, times int) (refused int) {
		title := "Use " + string(kind)
		for i := range times {
			resp, err := c.RequestPermission(context.Background(), acp.RequestPermissionRequest{
				ToolCall: acp.ToolCallUpdate{ToolCallId: acp.ToolCallId(fmt.Sprint(i)), Title: &title, Kind: &kind},
				Options: []acp.PermissionOption{
					{OptionId: "allow", Kind: acp.PermissionOptionKindAllowOnce},
					{OptionId: "reject", Kind: acp.PermissionOptionKindRejectOnce},
				},
			})
			if err != nil || resp.Outcome.Selected == nil {
				t.Fatalf("%s: %+v %v", kind, resp, err)
			}
			if resp.Outcome.Selected.OptionId == "reject" {
				refused++
			}
		}
		return refused
	}
	for _, tt := range []struct {
		answer   Allowance
		kind     acp.ToolKind
		asked    int
		refusals int
	}{
		{answer: AllowOnce, kind: acp.ToolKindExecute, asked: 3},
		{answer: AllowKind, kind: acp.ToolKindExecute, asked: 1},
		{answer: Refuse, kind: acp.ToolKindExecute, asked: 3, refusals: 3},
		{answer: Refuse, kind: acp.ToolKindRead},
	} {
		asked := 0
		c := &client{readOnly: true, log: io.Discard, allowed: map[string]bool{}, permitted: map[acp.ToolCallId]bool{}, banned: map[acp.ToolCallId]bool{},
			override: func(context.Context, RefusedCall) (Allowance, error) {
				asked++
				return tt.answer, nil
			}}
		if n := ask(c, tt.kind, 3); asked != tt.asked || n != tt.refusals {
			t.Errorf("answer %d to %s: asked %d times, %d refused", tt.answer, tt.kind, asked, n)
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

func TestASessionToLoadContinuesOrOpensAnew(t *testing.T) {
	sessions := filepath.Join(t.TempDir(), "sessions")
	first, _, err := start(t, "big", false, "-models", "small,big", "-sessions", sessions)
	if err != nil {
		t.Fatal(err)
	}
	id := first.ID()
	first.Close()
	for _, c := range []struct {
		name, load string
		flags      []string
		why        string
	}{
		{name: "loaded", load: id, flags: []string{"-sessions", sessions}},
		{name: "unknown to the harness", load: "s-0", flags: []string{"-sessions", sessions}, why: "session/load: Resource not found: s-0"},
		{name: "not offered", load: id, why: "the harness does not offer session/load"},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := filepath.Join(t.TempDir(), "calls")
			var heard syncBuffer
			s, _, err := startSpec(t, Spec{Model: "big", Load: c.load, OnMessage: func(text string) { heard.Write([]byte(text)) }},
				append([]string{"-models", "small,big", "-reply", "ok", "-log", log}, c.flags...)...)
			if err != nil {
				t.Fatal(err)
			}
			if s.NotLoaded() != c.why || (c.why == "") != (s.ID() == c.load) {
				t.Fatalf("not loaded %q, id %s; want %q", s.NotLoaded(), s.ID(), c.why)
			}
			want := []string{"session/new", "session/set_config_option model=big"}
			if c.why == "" {
				want = []string{"session/load " + id, "session/set_config_option model=big"}
			} else if len(c.flags) > 0 {
				want = append([]string{"session/load " + c.load}, want...)
			}
			if got := acptest.Calls(t, log); !slices.Equal(got, want) {
				t.Errorf("calls %q, want %q", got, want)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := s.Prompt(ctx, "go on"); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(heard.String(), "replayed") {
				t.Errorf("the replayed history reached OnMessage: %q", heard.String())
			}
		})
	}
}
