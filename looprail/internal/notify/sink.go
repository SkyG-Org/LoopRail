package notify

import (
	"encoding/json"
	"errors"
	"os"
	"sync"
)

// Caps is what a sink can do beyond showing a notification. The dispatcher
// asks before it replaces, closes or attaches a click, so a sink that can
// do none of these needs no special case.
type Caps struct {
	Replace bool
	Close   bool
	Actions bool
}

// Sink shows notifications.
type Sink interface {
	// Send shows n, in place of the sink's notification n.Replaces names
	// when that is not 0, and returns its id, or 0 for no handle.
	Send(n Notification) (id uint32, err error)
	// Close closes the sink's notification id.
	Close(id uint32)
	Caps() Caps
}

// Replaces is the id of the sink's notification n replaces, or 0.
func (n Notification) Replaces() uint32 { return n.replaces }

// Server is what a notification server says of itself.
type Server struct {
	Name         string   `json:"name"`
	Vendor       string   `json:"vendor,omitempty"`
	Version      string   `json:"version,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// ErrNoBus is the error of a machine with no session bus.
var ErrNoBus = errors.New("no session bus")

// ErrUnsupported is the error of a platform the notifier has no sink on.
var ErrUnsupported = errors.New("not supported on this platform")

// fileSink appends each notification to a file as a JSON line, with its
// formatted text and its click, for the tests of a whole run.
type fileSink struct {
	path string
	mu   sync.Mutex
	next uint32
}

// Record is one line a test's sink writes.
type Record struct {
	Notification
	Summary  string `json:"summary"`
	Body     string `json:"body"`
	Action   string `json:"action,omitempty"`
	ID       uint32 `json:"id"`
	Replaced uint32 `json:"replaced,omitempty"`
	Closed   uint32 `json:"closed,omitempty"`
}

func (f *fileSink) write(r Record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(f.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.Write(append(b, '\n'))
	return err
}

func (f *fileSink) Send(n Notification) (uint32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := n.replaces
	if id == 0 {
		f.next++
		id = f.next
	}
	return id, f.write(Record{Notification: n, Summary: n.Summary(), Body: n.Body(), Action: n.WebURL, ID: id, Replaced: n.replaces})
}

func (f *fileSink) Close(id uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.write(Record{Closed: id})
}

func (f *fileSink) Caps() Caps { return Caps{Replace: true, Close: true, Actions: true} }
