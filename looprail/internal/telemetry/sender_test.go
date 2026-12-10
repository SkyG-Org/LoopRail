package telemetry_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestABatchArrivesInUmamiShape(t *testing.T) {
	c := telemetrytest.On(t)
	telemetry.Record(telemetry.RunEndEvent{
		Via:       telemetry.ViaMCP,
		Mode:      telemetry.ModeFresh,
		Outcome:   telemetry.OutcomePassed,
		Ms:        742,
		Steps:     map[string]int{"agent": 3, "agent-gate": 1},
		Harnesses: []string{"codex", "claude"},
	})
	telemetry.Record(telemetry.MCPEvent{Client: "claude-code", Calls: map[string]int{"get_looprail_status": 5}})
	want := telemetry.Batch()
	telemetry.Start()
	telemetry.Start()
	telemetry.WaitForTest()

	batches := c.Batches()
	if len(batches) != 1 {
		t.Fatalf("got %d batches, want 1", len(batches))
	}
	b := batches[0]
	if b.Method != http.MethodPost || b.Path != "/t/v1" {
		t.Errorf("request = %s %s", b.Method, b.Path)
	}
	headers := map[string]string{
		"Content-Type":      "application/json",
		"User-Agent":        "looprail/" + telemetrytest.Version,
		telemetry.KeyHeader: telemetry.Key,
	}
	for k, v := range headers {
		if got := b.Header.Get(k); got != v {
			t.Errorf("header %s = %q, want %q", k, got, v)
		}
	}
	if string(b.Body) != string(want) {
		t.Errorf("sent %s\nbut Batch showed %s", b.Body, want)
	}
	if len(b.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(b.Items))
	}
	run := b.Items[0]
	if run.Type != "event" || run.Payload.Website != telemetry.Website || run.Payload.Hostname != "looprail" ||
		run.Payload.URL != "/run_end" || run.Payload.Name != "run_end" {
		t.Errorf("item = %+v", run)
	}
	data := run.Payload.Data
	wantData := map[string]any{
		"v": 1.0, "id": telemetry.Status().ID, "version": telemetrytest.Version, "os": runtime.GOOS, "arch": runtime.GOARCH,
		"via": "mcp", "mode": "fresh", "outcome": "passed", "exit": 0.0, "ms": 742.0,
		"steps_agent": 3.0, "steps_agent_gate": 1.0, "harnesses": "claude,codex",
		"gate_rejects": 0.0, "loops_used": 0.0, "loops_exhausted": false, "questions": 0.0, "wait_ms": 0.0, "nested": 0.0,
	}
	at, _ := data["at"].(string)
	if _, err := time.Parse(time.RFC3339, at); err != nil || !strings.HasSuffix(at, "Z") {
		t.Errorf("at = %q, want UTC RFC 3339", at)
	}
	delete(data, "at")
	if !reflect.DeepEqual(data, wantData) {
		t.Errorf("data = %v\nwant %v", data, wantData)
	}
	if got := b.Items[1].Payload.Data["calls_get_looprail_status"]; got != 5.0 {
		t.Errorf("calls_get_looprail_status = %v, want 5", got)
	}
	if files := filesIn(t, telemetryDir(t)); slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, "queue.") }) {
		t.Errorf("queue files remain after a 2xx: %v", files)
	}
}

// The collector holds each reply until Start and a Record made while the
// send is out have returned, so neither can have waited on the network. Only
// the hang is ended by the client's timeout, which
// TestSetSendTimeoutForTestBoundsAHang times: the other sends get a timeout
// they never reach, so their reply alone ends them.
func TestAFailedSendKeepsTheEventsQuietly(t *testing.T) {
	cases := map[string]struct {
		reply   telemetrytest.Reply
		timeout time.Duration
	}{
		"hang":    {telemetrytest.Hang, telemetrytest.SendTimeout},
		"500":     {telemetrytest.Fail, time.Minute},
		"garbage": {telemetrytest.Garbage, time.Minute},
		"reset":   {telemetrytest.Reset, time.Minute},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := telemetrytest.On(t)
			telemetrytest.SetSendTimeout(t, tc.timeout)
			c.Reply(tc.reply)
			release := c.Hold()
			t.Cleanup(release)
			var started, recorded bool
			out := captureOutput(t, func() {
				for i := range 3 {
					telemetry.Record(telemetry.CommandEvent{Command: "run", Ms: int64(i)})
				}
				started = returns(telemetry.Start)
				if started && waitfor.Until(func() bool { return len(c.Batches()) == 1 }) {
					recorded = returns(func() { telemetry.Record(telemetry.CommandEvent{Command: "run", Ms: 3}) })
				}
				release()
				telemetry.WaitForTest()
			})
			if out != "" {
				t.Errorf("telemetry wrote %q", out)
			}
			if !started || !recorded {
				t.Fatalf("with the reply held, Start returned: %v, and a Record during the send returned: %v", started, recorded)
			}
			if len(c.Batches()) != 1 {
				t.Errorf("the collector got %d batches, want 1", len(c.Batches()))
			}
			if n := len(telemetrytest.Queued(t)); n != 4 {
				t.Errorf("%d events are in the queue, want the 3 sent back and the one recorded since", n)
			}
			if files := filesIn(t, telemetryDir(t)); slices.ContainsFunc(files, func(f string) bool { return strings.HasSuffix(f, ".sending") }) {
				t.Errorf("a claim remains: %v", files)
			}
		})
	}
}

// returns runs fn on its own goroutine and reports whether it returned
// within waitfor's bound.
func returns(fn func()) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	return waitfor.Until(func() bool {
		select {
		case <-done:
			return true
		default:
			return false
		}
	})
}

// TestAFailedSendDeliversOnTheNextWorkingSend fails a send, then lets the
// collector answer, and checks the events kept arrive exactly once, ahead of
// the one recorded since.
func TestAFailedSendDeliversOnTheNextWorkingSend(t *testing.T) {
	replies := map[string]telemetrytest.Reply{
		"hang":  telemetrytest.Hang,
		"500":   telemetrytest.Fail,
		"reset": telemetrytest.Reset,
	}
	for name, reply := range replies {
		t.Run(name, func(t *testing.T) {
			c := telemetrytest.On(t)
			c.Reply(reply)
			for i := range 3 {
				telemetry.Record(telemetry.CommandEvent{Command: "run", Ms: int64(i)})
			}
			telemetry.Start()
			telemetry.WaitForTest()
			if n := len(c.Batches()); n != 1 {
				t.Fatalf("the collector got %d batches, want 1", n)
			}
			if n := len(telemetrytest.Queued(t)); n != 3 {
				t.Fatalf("%d events are back in the queue, want 3", n)
			}
			if files := filesIn(t, telemetryDir(t)); slices.ContainsFunc(files, func(f string) bool { return strings.HasSuffix(f, ".sending") }) {
				t.Fatalf("a claim remains: %v", files)
			}

			c.Reply(telemetrytest.OK)
			telemetry.Record(telemetry.CommandEvent{Command: "run", Ms: 3})
			telemetry.Flush()
			telemetry.WaitForTest()
			batches := c.Batches()
			if len(batches) != 2 {
				t.Fatalf("the collector got %d batches, want 2", len(batches))
			}
			var second []float64
			for _, it := range batches[1].Items {
				second = append(second, it.Payload.Data["ms"].(float64))
			}
			if !reflect.DeepEqual(second, []float64{0, 1, 2, 3}) {
				t.Errorf("the working send carried ms %v, want [0 1 2 3]", second)
			}
			if q := telemetrytest.Queued(t); len(q) != 0 {
				t.Errorf("%d events were left in the queue", len(q))
			}
		})
	}
}

func TestSetSendTimeoutForTestBoundsAHang(t *testing.T) {
	c := telemetrytest.On(t)
	c.Reply(telemetrytest.Hang)
	const timeout = 200 * time.Millisecond
	telemetrytest.SetSendTimeout(t, timeout)
	if got := telemetry.SendTimeoutForTest(); got != timeout {
		t.Fatalf("the send timeout is %v, want %v", got, timeout)
	}
	telemetry.Record(telemetry.CommandEvent{Command: "run"})
	began := time.Now()
	telemetry.Start()
	// The collector never answers before the test ends, so only the
	// timeout ends the send.
	telemetry.WaitForTest()
	if took := time.Since(began); took < timeout {
		t.Errorf("a hanging send ended after %v, before its %v timeout", took, timeout)
	}
	if len(c.Batches()) != 1 || len(telemetrytest.Queued(t)) != 1 {
		t.Errorf("got %d batches and %d queued, want 1 and 1", len(c.Batches()), len(telemetrytest.Queued(t)))
	}
}

func TestDisableStopsThisVersion(t *testing.T) {
	c := telemetrytest.On(t)
	c.Reply(telemetrytest.Disable)
	telemetry.Record(telemetry.CommandEvent{Command: "run"})
	telemetry.Start()
	telemetry.WaitForTest()
	if st := telemetry.Status(); st.On || st.Switch != telemetry.SwitchDisabledVersion {
		t.Fatalf("after disable, status = %+v", st)
	}
	if q := telemetrytest.Queued(t); len(q) != 0 {
		t.Fatalf("the queue was kept: %v", q)
	}
	telemetry.Record(telemetry.CommandEvent{Command: "run"})
	telemetry.Flush()
	telemetry.WaitForTest()
	if len(telemetrytest.Queued(t)) != 0 || len(c.Batches()) != 1 {
		t.Fatalf("a disabled version recorded or sent again")
	}

	c.Reply(telemetrytest.OK)
	newer := "2026.02.01-000000-1111111"
	telemetry.SetVersion(newer)
	telemetry.Record(telemetry.CommandEvent{Command: "run"})
	telemetry.Flush()
	telemetry.WaitForTest()
	items := c.Items()
	if len(c.Batches()) != 2 || len(items) != 2 || items[1].Payload.Data["version"] != newer {
		t.Fatalf("a newer version did not send: %+v", items)
	}
}

func TestTwoSendersDeliverEachEventOnce(t *testing.T) {
	c := telemetrytest.On(t)
	a := telemetry.NewTestClient(1001, http.DefaultTransport, nil)
	b := telemetry.NewTestClient(1002, http.DefaultTransport, nil)
	for _, s := range []*telemetry.Client{a, b} {
		s.SetVersion(telemetrytest.Version)
		t.Cleanup(s.Wait)
	}
	const rounds, perRound = 5, 10
	for r := range rounds {
		for i := range perRound {
			a.Record(telemetry.CommandEvent{Command: "run", Ms: int64(r*perRound + i)})
		}
		var wg sync.WaitGroup
		for _, s := range []*telemetry.Client{a, b} {
			wg.Go(s.Flush)
		}
		wg.Wait()
	}
	a.Wait()
	b.Wait()
	a.Flush()
	a.Wait()

	seen := map[float64]int{}
	for _, it := range c.Items() {
		seen[it.Payload.Data["ms"].(float64)]++
	}
	for i := range rounds * perRound {
		if seen[float64(i)] != 1 {
			t.Errorf("event %d arrived %d times", i, seen[float64(i)])
		}
	}
	if q := telemetrytest.Queued(t); len(q) != 0 {
		t.Errorf("%d events were left in the queue", len(q))
	}
}

func TestClaimsComeBackByAge(t *testing.T) {
	c := telemetrytest.On(t)
	dir := telemetryDir(t)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	write := func(name string, age time.Duration, lines ...string) {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	write("queue.999.sending", 10*time.Minute, commandLine(1, now))
	write("queue.998.sending", time.Minute, commandLine(2, now))
	write(fmt.Sprintf("queue.%d.sending", os.Getpid()), time.Second, commandLine(3, now))
	write("queue.997.sending", 31*24*time.Hour, commandLine(4, now))
	write("queue.jsonl", 0, commandLine(5, now), commandLine(6, now.Add(-31*24*time.Hour)))

	telemetry.Start()
	telemetry.WaitForTest()
	var sent []float64
	for _, it := range c.Items() {
		sent = append(sent, it.Payload.Data["ms"].(float64))
	}
	slices.Sort(sent)
	if !reflect.DeepEqual(sent, []float64{1, 3, 5}) {
		t.Fatalf("sent %v, want the stale claim, this pid's claim and the fresh queue", sent)
	}
	if files := filesIn(t, dir); !slices.Contains(files, "queue.998.sending") || slices.Contains(files, "queue.997.sending") {
		t.Fatalf("files = %v, want the fresh claim kept and the month-old one gone", files)
	}
}

func TestABodyStaysUnderItsCap(t *testing.T) {
	c := telemetrytest.On(t)
	// The collector reads and parses a body near the cap before it answers,
	// which takes longer than SendTimeout on a slow -race runner. It answers
	// OK, so the send never hangs and a long bound costs nothing.
	telemetrytest.SetSendTimeout(t, 30*time.Second)
	now := time.Now()
	var lines []string
	for i := range telemetry.MaxQueueLines - 1 {
		lines = append(lines, commandLine(i, now))
	}
	writeQueue(t, lines)
	telemetry.Start()
	telemetry.WaitForTest()

	batches := c.Batches()
	if len(batches) != 1 {
		t.Fatalf("got %d batches, want 1", len(batches))
	}
	if n := len(batches[0].Body); n > telemetry.MaxBodyBytes {
		t.Fatalf("the batch is %d bytes, over the cap of %d", n, telemetry.MaxBodyBytes)
	}
	sent, queued := len(batches[0].Items), len(telemetrytest.Queued(t))
	if sent == 0 || queued == 0 || sent+queued != len(lines) {
		t.Fatalf("sent %d and queued %d of %d", sent, queued, len(lines))
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[sent]), &first); err != nil {
		t.Fatal(err)
	}
	if q := telemetrytest.Queued(t); q[0]["ms"] != first["ms"] {
		t.Fatalf("the queue starts at %v, want the first line not sent, %v", q[0]["ms"], first["ms"])
	}
}

func TestStartDoesNothingWhenOff(t *testing.T) {
	c := telemetrytest.On(t)
	writeQueue(t, []string{commandLine(1, time.Now())})
	t.Setenv(telemetry.EnvTelemetry, "off")
	telemetry.Start()
	telemetry.Flush()
	telemetry.WaitForTest()
	if c.Conns() != 0 || len(queueLines(t)) != 1 {
		t.Fatalf("telemetry off sent the queue")
	}
}
