// Package telemetrytest is a fake telemetry collector, and the helpers a
// test uses to turn telemetry on against it. On turns it on, and bounds each
// send to half a second, in the test and in the binaries it starts. Terminal
// makes one writer count as a terminal, so the test sees the notice.
package telemetrytest

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// Version is the release-like version On gives the test.
const Version = "2026.1.1+0000000"

// VersionEnv carries Version to a test binary run again as the CLI, whose
// TestMain calls ApplyEnv.
const VersionEnv = "LR_TEST_TELEMETRY_VERSION"

// SendTimeout bounds each send of a test that turned telemetry on, so a
// hanging collector costs the test half a second instead of two.
const SendTimeout = 500 * time.Millisecond

// SendTimeoutEnv carries the send timeout to a test binary run again as the
// CLI, as a Go duration.
const SendTimeoutEnv = "LR_TEST_TELEMETRY_SEND_TIMEOUT"

// Reply is how the collector answers.
type Reply int

const (
	OK Reply = iota
	Hang
	Fail
	Garbage
	Reset
	Disable
)

// Item is one event of a batch, as the collector reads it.
type Item struct {
	Type    string `json:"type"`
	Payload struct {
		Website  string         `json:"website"`
		Hostname string         `json:"hostname"`
		URL      string         `json:"url"`
		Name     string         `json:"name"`
		Data     map[string]any `json:"data"`
	} `json:"payload"`
}

// Batch is one request the collector received.
type Batch struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
	Items  []Item
}

// Collector is a fake collector that records what it receives.
type Collector struct {
	URL string

	server *httptest.Server
	stop   chan struct{}

	mu      sync.Mutex
	reply   Reply
	held    chan struct{}
	batches []Batch
	conns   int
}

// NewCollector starts a collector that answers OK, and stops when the test
// ends.
func NewCollector(t testing.TB) *Collector {
	t.Helper()
	c := &Collector{stop: make(chan struct{})}
	c.server = httptest.NewUnstartedServer(http.HandlerFunc(c.serve))
	c.server.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			c.mu.Lock()
			c.conns++
			c.mu.Unlock()
		}
	}
	c.server.Start()
	c.URL = c.server.URL + "/t/v1"
	t.Cleanup(func() {
		close(c.stop)
		c.server.Close()
	})
	return c
}

// Reply sets how the collector answers from now on.
func (c *Collector) Reply(r Reply) {
	c.mu.Lock()
	c.reply = r
	c.mu.Unlock()
}

// Hold keeps the reply to each request from now on until release is called,
// or the client gives up: the collector records the request, then waits,
// and answers as Reply says once released. A test holds the reply to see
// what the process does while a send is still out.
func (c *Collector) Hold() (release func()) {
	held := make(chan struct{})
	c.mu.Lock()
	c.held = held
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			if c.held == held {
				c.held = nil
			}
			c.mu.Unlock()
			close(held)
		})
	}
}

// Release fails every send at once: the hung ones lose their connection,
// and the later ones are reset.
func (c *Collector) Release() {
	c.Reply(Reset)
	c.server.CloseClientConnections()
}

// Batches returns the requests received so far.
func (c *Collector) Batches() []Batch {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.batches)
}

// Items returns every event received so far, in order.
func (c *Collector) Items() []Item {
	var items []Item
	for _, b := range c.Batches() {
		items = append(items, b.Items...)
	}
	return items
}

// Conns counts the connections opened to the collector.
func (c *Collector) Conns() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conns
}

func (c *Collector) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b := Batch{Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body}
	_ = json.Unmarshal(body, &b.Items)
	c.mu.Lock()
	c.batches = append(c.batches, b)
	held := c.held
	c.mu.Unlock()
	if held != nil {
		select {
		case <-held:
		case <-r.Context().Done():
			return
		case <-c.stop:
			return
		}
	}
	c.mu.Lock()
	reply := c.reply
	c.mu.Unlock()
	switch reply {
	case OK:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"processed":1,"errors":0}`)
	case Hang:
		select {
		case <-r.Context().Done():
		case <-c.stop:
		}
	case Fail:
		http.Error(w, "fail", http.StatusInternalServerError)
	case Garbage:
		hijack(w, func(conn net.Conn) { _, _ = io.WriteString(conn, "\x00\x01not http at all\r\n\r\n") })
	case Reset:
		hijack(w, func(conn net.Conn) {
			if tcp, ok := conn.(*net.TCPConn); ok {
				_ = tcp.SetLinger(0)
			}
		})
	case Disable:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"disable":true}`)
	}
}

func hijack(w http.ResponseWriter, do func(net.Conn)) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		return
	}
	do(conn)
	conn.Close()
}

// On turns telemetry on for one test: a temporary home, Version, and a
// collector it returns. Everything is restored when the test ends, after
// the background sends are done.
func On(t testing.TB) *Collector {
	t.Helper()
	c := NewCollector(t)
	OnAt(t, c.URL)
	return c
}

// OnAt turns telemetry on for one test against the collector at url, with
// each send bounded by SendTimeout.
func OnAt(t testing.TB, url string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	unset(t, telemetry.EnvTelemetry)
	unset(t, telemetry.EnvDoNotTrack)
	t.Setenv(telemetry.EnvURL, url)
	t.Setenv(VersionEnv, Version)
	telemetry.SetVersion(Version)
	t.Cleanup(telemetry.ResetForTest)
	SetSendTimeout(t, SendTimeout)
}

// Terminal makes the notice take w, and only w, for a terminal until the
// test ends, so a test can see the notice a person would.
func Terminal(t testing.TB, w io.Writer) {
	t.Helper()
	telemetry.SetTerminalForTest(func(x io.Writer) bool { return x == w })
	t.Cleanup(telemetry.ResetForTest)
}

// SetSendTimeout bounds each send of the test, and of the test binaries it
// runs again as the CLI, to d.
func SetSendTimeout(t testing.TB, d time.Duration) {
	t.Helper()
	t.Setenv(SendTimeoutEnv, d.String())
	telemetry.SetSendTimeoutForTest(d)
}

func unset(t testing.TB, name string) {
	t.Setenv(name, "")
	os.Unsetenv(name)
}

// ApplyEnv gives a test binary run again as the CLI the version and the
// send timeout its parent test set with On.
func ApplyEnv() {
	if v := os.Getenv(VersionEnv); v != "" {
		telemetry.SetVersion(v)
	}
	if d, err := time.ParseDuration(os.Getenv(SendTimeoutEnv)); err == nil {
		telemetry.SetSendTimeoutForTest(d)
	}
}

// Queued returns the events in the queue, as recorded.
func Queued(t testing.TB) []map[string]any {
	t.Helper()
	dir, err := telemetry.Dir()
	if err != nil {
		t.Fatalf("find telemetry's folder: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "queue.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read the queue: %v", err)
	}
	var events []map[string]any
	for line := range strings.Lines(string(data)) {
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) == nil {
			events = append(events, ev)
		}
	}
	return events
}
