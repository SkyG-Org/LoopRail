package telemetry

import (
	"io"
	"net/http"
	"time"
)

type Client = client

func NewTestClient(pid int, rt http.RoundTripper, terminal func(io.Writer) bool) *Client {
	c := newClient(pid, rt)
	if terminal != nil {
		c.terminal = terminal
	}
	return c
}

func (c *Client) SetVersion(v string) {
	c.mu.Lock()
	c.version = v
	c.mu.Unlock()
}

func (c *Client) Record(e Event)     { c.record(e) }
func (c *Client) Start()             { c.start() }
func (c *Client) Flush()             { c.flush() }
func (c *Client) Notice(w io.Writer) { c.notice(w) }
func (c *Client) Wait()              { c.wait() }

// SendTimeoutForTest is the bound on each send of the process's client.
func SendTimeoutForTest() time.Duration {
	std.mu.Lock()
	defer std.mu.Unlock()
	return std.http.Timeout
}

func EventName(e Event) string { return e.event() }

func IsTerminal(w io.Writer) bool { return isTerminal(w) }

const (
	MaxQueueBytes = maxQueueBytes
	MaxQueueLines = maxQueueLines
	MaxBodyBytes  = maxBodyBytes
)
