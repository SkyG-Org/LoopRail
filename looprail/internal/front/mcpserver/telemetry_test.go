package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// tapTransport keeps every message the server writes, as it goes on the
// wire.
type tapTransport struct {
	mcp.Transport
	out *syncBuffer
}

func (t tapTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	c, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return tapConn{Connection: c, out: t.out}, nil
}

type tapConn struct {
	mcp.Connection
	out *syncBuffer
}

func (c tapConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	if b, err := jsonrpc.EncodeMessage(msg); err == nil {
		c.out.Write(append(b, '\n'))
	}
	return c.Connection.Write(ctx, msg)
}

type telemetryHarness struct {
	t    *testing.T
	sup  *supervisor.Supervisor
	ss   *mcp.ServerSession
	sess *mcp.ClientSession
	out  *syncBuffer
	once sync.Once
	// ticks counts the intervals the session's timer has passed.
	ticks atomic.Int64
}

// startSession serves project to a client called client, recording its
// counts every interval.
func startSession(t *testing.T, project, home, client string, every time.Duration) *telemetryHarness {
	t.Helper()
	h := &telemetryHarness{t: t, out: &syncBuffer{}}
	h.sup = supervisor.New(supervisor.Config{Scope: project, Cwd: project, Command: []string{"false"}})
	s := New(Options{Version: "test", Dir: project, Home: home, Supervisor: h.sup, Log: &syncBuffer{}, DefaultWait: time.Millisecond, TelemetryEvery: every, CLI: stubCLI,
		onTelemetryTick: func() { h.ticks.Add(1) }})
	st, ct := mcp.NewInMemoryTransports()
	var err error
	h.ss, err = s.Connect(context.Background(), tapTransport{Transport: st, out: h.out}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.sess, err = mcp.NewClient(&mcp.Implementation{Name: client, Version: "1"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.end()
		h.sup.Shutdown()
	})
	return h
}

func stubCLI(context.Context, string) (string, error) { return "{}\n", nil }

// end closes the session and waits for the server to end it.
func (h *telemetryHarness) end() {
	h.once.Do(func() {
		h.sess.Close()
		h.ss.Wait()
	})
}

func (h *telemetryHarness) call(name string, args map[string]any) (*mcp.CallToolResult, error) {
	return h.callMeta(name, args, nil)
}

// callMeta calls the tool name with meta as the request's _meta.
func (h *telemetryHarness) callMeta(name string, args map[string]any, meta mcp.Meta) (*mcp.CallToolResult, error) {
	return h.sess.CallTool(context.Background(), &mcp.CallToolParams{Meta: meta, Name: name, Arguments: args})
}

// waitTicks waits until the session's timer has passed n intervals.
func (h *telemetryHarness) waitTicks(n int64) {
	h.t.Helper()
	waitfor.WaitFor(h.t, fmt.Sprintf("%d telemetry intervals", n), func() bool { return h.ticks.Load() >= n })
}

func (h *telemetryHarness) read(uri string) {
	h.t.Helper()
	if _, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: uri}); err != nil {
		h.t.Fatal(err)
	}
}

func queuedOf(t *testing.T, event string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, ev := range telemetrytest.Queued(t) {
		if ev["event"] == event {
			out = append(out, ev)
		}
	}
	return out
}

func counts(v any) map[string]int {
	out := map[string]int{}
	m, _ := v.(map[string]any)
	for k, n := range m {
		f, _ := n.(float64)
		out[k] = int(f)
	}
	return out
}

func wantCounts(t *testing.T, field string, got any, want map[string]int) {
	t.Helper()
	if g := counts(got); !reflect.DeepEqual(g, want) {
		t.Errorf("%s = %v, want %v", field, g, want)
	}
}

func TestMCPEventCountsTheSession(t *testing.T) {
	telemetrytest.On(t)
	project, home := t.TempDir(), t.TempDir()
	file := writeLooprail(t, project, "secret.toml", looprailText("secret-release", "Ships it.", releaseInputs))
	h := startSession(t, project, home, "claude-code", 0)
	for range 3 {
		if _, err := h.call("get_looprail_status", map[string]any{"wait_seconds": 0}); err != nil {
			t.Fatal(err)
		}
	}
	if res, err := h.call("validate_looprail", map[string]any{"file": ""}); err != nil || !res.IsError {
		t.Fatalf("validate_looprail with no file: %v, %v; want an error", res, err)
	}
	if res, err := h.call(AliasName("secret-release"), map[string]any{"version": "9.9.9-hidden"}); err != nil || res.IsError {
		t.Fatalf("the alias failed: %v, %v", res, err)
	}
	h.read(SpecPageURI("kinds/api"))
	runs, err := h.sup.Status(context.Background(), "", 0)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %v, %v; want the alias's one run", runs, err)
	}
	if got := queuedOf(t, "mcp"); len(got) != 0 {
		t.Fatalf("recorded before the session ended: %v", got)
	}
	h.end()

	mcpEvents := queuedOf(t, "mcp")
	if len(mcpEvents) != 1 {
		t.Fatalf("mcp events = %v, want one", mcpEvents)
	}
	ev := mcpEvents[0]
	if ev["client"] != "claude-code" {
		t.Errorf("client = %v, want claude-code", ev["client"])
	}
	wantCounts(t, "calls", ev["calls"], map[string]int{"get_looprail_status": 3, "validate_looprail": 1, "looprail_<file>": 1})
	wantCounts(t, "errors", ev["errors"], map[string]int{"validate_looprail": 1})
	wantCounts(t, "pages", ev["pages"], map[string]int{"kinds/api": 1})

	errs := queuedOf(t, "error")
	if len(errs) != 1 || errs[0]["class"] != string(telemetry.ClassMCPToolError) || errs[0]["where"] != "validate_looprail" {
		t.Errorf("error events = %v, want one mcp_tool_error for validate_looprail", errs)
	}
	all, _ := json.Marshal(telemetrytest.Queued(t))
	for _, secret := range []string{"secret", "9.9.9", project, file, runs[0].ID} {
		if strings.Contains(string(all), secret) {
			t.Errorf("the queue holds %q: %s", secret, all)
		}
	}
}

func TestMCPToolErrorIsRecordedOncePerTool(t *testing.T) {
	telemetrytest.On(t)
	h := startSession(t, t.TempDir(), t.TempDir(), "Some Client/2 ünïcode with a name far longer than forty characters", 0)
	for range 3 {
		if res, err := h.call("validate_looprail", nil); err != nil || !res.IsError {
			t.Fatalf("validate_looprail with no file: %v, %v; want an error", res, err)
		}
	}
	for range 2 {
		if _, err := h.call("looprail_nothing_here", nil); err == nil {
			t.Fatal("a tool the server does not have answered")
		}
	}
	h.end()

	ev := queuedOf(t, "mcp")
	if len(ev) != 1 {
		t.Fatalf("mcp events = %v, want one", ev)
	}
	if want := "some_client_2__n_code_with_a_name_far_lo"; ev[0]["client"] != want {
		t.Errorf("client = %v, want %s", ev[0]["client"], want)
	}
	wantCounts(t, "calls", ev[0]["calls"], map[string]int{"validate_looprail": 3, "unknown": 2})
	wantCounts(t, "errors", ev[0]["errors"], map[string]int{"validate_looprail": 3, "unknown": 2})
	where := map[string]int{}
	for _, e := range queuedOf(t, "error") {
		where[e["where"].(string)]++
	}
	if want := map[string]int{"validate_looprail": 1, "unknown": 1}; !reflect.DeepEqual(where, want) {
		t.Errorf("mcp_tool_error events by tool = %v, want %v", where, want)
	}
}

func TestMCPPagesNameOnlyPagesTheServerHas(t *testing.T) {
	telemetrytest.On(t)
	h := startSession(t, t.TempDir(), t.TempDir(), "test", 0)
	for _, page := range []string{"", "kinds/api", "no/such/page"} {
		h.call("get_looprail_file_spec", map[string]any{"page": page})
	}
	h.call("get_looprail_guide", nil)
	h.call("get_looprail_migration", nil)
	h.call("get_looprail_cli", map[string]any{"command": "run"})
	h.read(GuideURI)
	h.read(SpecURI)
	h.read(CLIURI)
	if _, err := h.sess.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: SpecURI + "/kinds/api.md"}); err == nil {
		t.Fatal("a resource the server does not have was read")
	}
	h.end()

	ev := queuedOf(t, "mcp")
	if len(ev) != 1 {
		t.Fatalf("mcp events = %v, want one", ev)
	}
	wantCounts(t, "pages", ev[0]["pages"], map[string]int{"index": 2, "kinds/api": 1, "unknown": 2, "guide": 2, "migration": 1, "cli": 2})
}

func TestMCPSessionWithNoCallsRecordsNothing(t *testing.T) {
	telemetrytest.On(t)
	h := startSession(t, t.TempDir(), t.TempDir(), "claude-code", 10*time.Millisecond)
	if _, err := h.sess.ListTools(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	h.waitTicks(3)
	h.end()
	if got := telemetrytest.Queued(t); len(got) != 0 {
		t.Errorf("queued %v, want nothing", got)
	}
}

func TestMCPEventPerIntervalWithCalls(t *testing.T) {
	c := telemetrytest.On(t)
	const every = 30 * time.Millisecond
	h := startSession(t, t.TempDir(), t.TempDir(), "claude-code", every)
	sent := func() []telemetrytest.Item {
		var out []telemetrytest.Item
		for _, it := range c.Items() {
			if it.Payload.Name == "mcp" {
				out = append(out, it)
			}
		}
		return out
	}
	h.call("get_looprail_capacity", nil)
	waitfor.WaitFor(t, "the first interval's event to be sent", func() bool { return len(sent()) == 1 })
	h.waitTicks(h.ticks.Load() + 3)
	if got := len(sent()) + len(queuedOf(t, "mcp")); got != 1 {
		t.Fatalf("%d mcp events after idle intervals, want 1", got)
	}
	h.call("get_looprail_guide", nil)
	waitfor.WaitFor(t, "the second busy interval's event to be sent", func() bool { return len(sent()) == 2 })
	h.end()
	if got := len(sent()) + len(queuedOf(t, "mcp")); got != 2 {
		t.Fatalf("%d mcp events after the session ended, want 2", got)
	}
	first, second := sent()[0].Payload.Data, sent()[1].Payload.Data
	if first["calls_get_looprail_capacity"] != float64(1) || second["calls_get_looprail_guide"] != float64(1) || second["calls_get_looprail_capacity"] != nil {
		t.Errorf("the events are %v and %v; want each to count only its own interval", first, second)
	}
}

// scriptedSession runs the same calls against project and returns what the server
// wrote.
func scriptedSession(t *testing.T, project, home string) string {
	t.Helper()
	h := startSession(t, project, home, "claude-code", time.Millisecond)
	h.call("validate_looprail", map[string]any{"file": "missing.toml"})
	h.call("validate_looprail", nil)
	h.call("list_looprails", nil)
	h.call("get_looprail_file_spec", map[string]any{"page": "kinds/api"})
	h.call("get_looprail_guide", nil)
	h.call("get_looprail_migration", map[string]any{"from": "0.1.0"})
	h.call("no_such_tool", nil)
	h.read(SpecURI)
	h.read(GuideURI)
	h.waitTicks(2)
	h.end()
	return h.out.String()
}

func TestMCPBytesAreTheSameWithTelemetryOnAndOff(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	off := scriptedSession(t, project, home)
	c := telemetrytest.On(t)
	c.Reply(telemetrytest.Hang)
	on := scriptedSession(t, project, home)
	if off != on {
		t.Errorf("the server wrote other bytes with telemetry on:\noff:\n%s\non:\n%s", off, on)
	}
	// A batch the flush took from the queue may not have reached the
	// collector yet, so neither holds it for that moment.
	waitfor.WaitFor(t, "telemetry to record something, without which the test proves nothing", func() bool {
		return len(queuedOf(t, "mcp"))+len(c.Batches()) > 0
	})
	if !strings.Contains(off, `"isError":true`) {
		t.Errorf("the session had no failing call: %s", off)
	}
}

// TestMCPAliasErrorCountsUnderTheAliasKey checks a failing call of a
// looprail's own tool counts, and is recorded as an error, under the one
// alias key, never under the looprail's name.
func TestMCPAliasErrorCountsUnderTheAliasKey(t *testing.T) {
	telemetrytest.On(t)
	project, home := t.TempDir(), t.TempDir()
	writeLooprail(t, project, "secret.toml", looprailText("secret-release", "Ships it.", releaseInputs))
	h := startSession(t, project, home, "claude-code", 0)
	for _, args := range []map[string]any{{"run_id": "no-such-run"}, {"run_id": "no-such-run"}, {"run_id": "no-such-run", "version": "9.9.9-hidden"}} {
		if res, err := h.call(AliasName("secret-release"), args); err != nil || !res.IsError {
			t.Fatalf("the alias with %v: %v, %v; want an error", args, res, err)
		}
	}
	h.end()

	ev := queuedOf(t, "mcp")
	if len(ev) != 1 {
		t.Fatalf("mcp events = %v, want one", ev)
	}
	wantCounts(t, "calls", ev[0]["calls"], map[string]int{aliasKey: 3})
	wantCounts(t, "errors", ev[0]["errors"], map[string]int{aliasKey: 3})
	errs := queuedOf(t, "error")
	if len(errs) != 1 || errs[0]["class"] != string(telemetry.ClassMCPToolError) || errs[0]["where"] != aliasKey {
		t.Errorf("error events = %v, want one mcp_tool_error for %s", errs, aliasKey)
	}
	all, _ := json.Marshal(telemetrytest.Queued(t))
	for _, secret := range []string{"secret", "no-such-run", "9.9.9", project} {
		if strings.Contains(string(all), secret) {
			t.Errorf("the queue holds %q: %s", secret, all)
		}
	}
}

// TestMCPEventsToolCountsUnderItsOwnNameOnlyWithUI checks the App UI's
// events tool counts under its own name once a request's _meta turns the
// UI layer on, and as unknown while it is off.
func TestMCPEventsToolCountsUnderItsOwnNameOnlyWithUI(t *testing.T) {
	uiMeta := mcp.Meta{metaClientCapabilities: map[string]any{
		"extensions": map[string]any{UIExtension: map[string]any{"mimeTypes": []string{AppMIMEType}}},
	}}
	for _, tc := range []struct {
		name string
		meta mcp.Meta
		key  string
	}{
		{"off", nil, unknownKey},
		{"on", uiMeta, EventsTool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			telemetrytest.On(t)
			h := startSession(t, t.TempDir(), t.TempDir(), "test", 0)
			res, err := h.callMeta(EventsTool, map[string]any{"run_id": "x"}, tc.meta)
			if err == nil && !res.IsError {
				t.Fatalf("%s of a run that does not exist answered %v", EventsTool, res)
			}
			h.end()

			ev := queuedOf(t, "mcp")
			if len(ev) != 1 {
				t.Fatalf("mcp events = %v, want one", ev)
			}
			wantCounts(t, "calls", ev[0]["calls"], map[string]int{tc.key: 1})
			wantCounts(t, "errors", ev[0]["errors"], map[string]int{tc.key: 1})
			errs := queuedOf(t, "error")
			if len(errs) != 1 || errs[0]["class"] != string(telemetry.ClassMCPToolError) || errs[0]["where"] != tc.key {
				t.Errorf("error events = %v, want one mcp_tool_error for %s", errs, tc.key)
			}
		})
	}
}

// TestMCPClientNameComesFromMetaWhenInitializeHasNone checks a client that
// names itself only in a request's _meta is recorded by that name, and that
// the last name a session gives is the one its event holds.
func TestMCPClientNameComesFromMetaWhenInitializeHasNone(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"Some Host/3"}, "some_host_3"},
		{[]string{"Some Host/3", "Other"}, "other"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			telemetrytest.On(t)
			h := startSession(t, t.TempDir(), t.TempDir(), "", 0)
			for _, name := range tc.names {
				if _, err := h.callMeta("get_looprail_capacity", nil, mcp.Meta{metaClientInfo: map[string]any{"name": name}}); err != nil {
					t.Fatal(err)
				}
			}
			h.end()

			ev := queuedOf(t, "mcp")
			if len(ev) != 1 {
				t.Fatalf("mcp events = %v, want one", ev)
			}
			if ev[0]["client"] != tc.want {
				t.Errorf("client = %v, want %s", ev[0]["client"], tc.want)
			}
			wantCounts(t, "calls", ev[0]["calls"], map[string]int{"get_looprail_capacity": len(tc.names)})
		})
	}
}
