// Package telemetry records anonymous usage events and sends them in the
// background. Nothing in it can change how a command behaves: it never
// blocks the process, never writes to stdout, writes to stderr only through
// Notice, and drops every failure silently. It holds the switches, the
// events, the queue and the background sender.
//
// Tests never send telemetry: the TestMain of a package whose code records
// events sets LOOPRAIL_TELEMETRY=off. The helpers that turn it on in a test,
// with the fake collector, are in telemetrytest. The tests of telemetry's
// hard rules across every collector reply are in
// internal/cli/telemetry_e2e_test.go.
package telemetry

import (
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
)

// The environment variables telemetry reads. EnvVia is set by the
// supervisor on the run it starts, so the run reports how it was driven.
const (
	EnvTelemetry  = "LOOPRAIL_TELEMETRY"
	EnvURL        = "LOOPRAIL_TELEMETRY_URL"
	EnvDoNotTrack = "DO_NOT_TRACK"
	EnvVia        = "LOOPRAIL_VIA"
)

// The collector. The key and the website ID are public by design: they ship
// in every binary and only keep scanners off the endpoint.
const (
	Endpoint  = "https://looprails.skyg.ca/t/v1"
	KeyHeader = "X-Looprail-Telemetry"
	Key       = "70c685d238cc9ec7229e557a8de7b0d25527b1a402805251"
	Website   = "2029b811-1b84-40f0-8bb9-dd904f2407a9"
	Hostname  = "looprail"
	DocsURL   = "https://looprails.skyg.ca/guide/#telemetry"
)

const (
	devVersion    = "dev"
	maxQueueBytes = 256 << 10
	maxQueueLines = 2000
	maxBodyBytes  = 256 << 10
	sendTimeout   = 2 * time.Second
	staleClaim    = 5 * time.Minute
	lockWait      = 250 * time.Millisecond
	maxAge        = 30 * 24 * time.Hour
)

type client struct {
	http     *http.Client
	pid      int
	terminal func(io.Writer) bool

	mu      sync.Mutex
	version string
	started bool
	sending bool
	again   bool
	wg      sync.WaitGroup

	queueMu sync.Mutex
}

func newClient(pid int, rt http.RoundTripper) *client {
	return &client{
		http: &http.Client{
			Transport: rt,
			Timeout:   sendTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		pid:      pid,
		terminal: feature.Terminal,
		version:  devVersion,
	}
}

func defaultTransport() http.RoundTripper {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return &http.Transport{Proxy: http.ProxyFromEnvironment}
}

var std = newClient(os.Getpid(), defaultTransport())

// SetVersion sets the binary's version. Telemetry stays off for dev,
// empty, -dev and -dirty versions.
func SetVersion(v string) {
	std.mu.Lock()
	std.version = v
	std.mu.Unlock()
}

// Version is the version SetVersion set.
func Version() string { return std.getVersion() }

// Record queues one event. It never touches the network, waits at most
// lockWait for another process's queue lock, and does nothing when
// telemetry is off.
func Record(e Event) { std.record(e) }

// Start begins this process's one background send. It does nothing when
// telemetry is off or when it already ran.
func Start() { std.start() }

// Flush asks for one more background send and returns at once.
func Flush() { std.flush() }

// Status says whether telemetry is on, which switch decided that, and the
// install's ID when there is one.
func Status() State { return std.status() }

// SetEnabled writes the switch `looprail telemetry on|off` sets.
func SetEnabled(on bool) error { return std.setEnabled(on) }

// Batch returns the queued events exactly as they would be sent.
func Batch() []byte { return std.batch() }

// Notice prints the first-run notice to w, once per install, when
// telemetry is on and w is a terminal.
func Notice(w io.Writer) { std.notice(w) }

func (c *client) getVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.version
}

func (c *client) record(e Event) {
	defer func() { _ = recover() }()
	st := c.state()
	if !st.On {
		return
	}
	id, err := ensureID(st.dir)
	if err != nil {
		return
	}
	line, err := encodeEvent(e, id, st.version, time.Now())
	if err != nil {
		return
	}
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	unlock, ok := lockQueue(st.dir)
	if !ok {
		return
	}
	defer unlock()
	_ = appendQueue(st.dir, line)
}

func (c *client) start() {
	if !c.state().On {
		return
	}
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()
	c.kick()
}

func (c *client) flush() {
	if c.state().On {
		c.kick()
	}
}

// kick runs at most one sender goroutine: a request while one runs makes it
// send once more before it ends.
func (c *client) kick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sending {
		c.again = true
		return
	}
	c.sending = true
	c.wg.Add(1)
	go c.loop()
}

func (c *client) loop() {
	defer c.wg.Done()
	for {
		c.sendOnce()
		c.mu.Lock()
		if !c.again {
			c.sending = false
			c.mu.Unlock()
			return
		}
		c.again = false
		c.mu.Unlock()
	}
}

func (c *client) batch() (out []byte) {
	out = []byte("[]")
	defer func() {
		if recover() != nil {
			out = []byte("[]")
		}
	}()
	dir, err := Dir()
	if err != nil {
		return out
	}
	lines, err := readLines(queuePath(dir))
	if err != nil {
		return out
	}
	body, _, _ := buildBody(lines, time.Now(), -1)
	return body
}

func (c *client) wait() { c.wg.Wait() }

func (c *client) reset() {
	c.wait()
	c.mu.Lock()
	c.version = devVersion
	c.started = false
	c.again = false
	c.mu.Unlock()
}
