//go:build linux

package notify

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/SkyG-Org/Looprail/looprail/internal/browser"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/icons"
)

// Supported says whether this platform has a desktop notifier.
const Supported = true

const (
	busName    = "org.freedesktop.Notifications"
	busPath    = dbus.ObjectPath("/org/freedesktop/Notifications")
	busIface   = "org.freedesktop.Notifications"
	actionOpen = "default"
)

// BusAvailable says why this machine has no session bus, or nil.
func BusAvailable() error {
	_, err := busAddress()
	return err
}

// busAddress is the session bus's address: DBUS_SESSION_BUS_ADDRESS, else
// the socket in $XDG_RUNTIME_DIR. It never starts a bus. disabled: and a
// sandbox, whose portal is not used, count as none.
func busAddress() (string, error) {
	if os.Getenv("FLATPAK_ID") != "" || os.Getenv("SNAP") != "" {
		return "", fmt.Errorf("%w (in a sandbox)", ErrNoBus)
	}
	if v := strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")); v != "" {
		if strings.HasPrefix(v, "disabled:") {
			return "", ErrNoBus
		}
		return v, nil
	}
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		path := filepath.Join(dir, "bus")
		if fi, err := os.Stat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
			return "unix:path=" + path, nil
		}
	}
	return "", ErrNoBus
}

// connect connects to the bus at addr, giving up after timeout.
func connect(addr string, timeout time.Duration) (*dbus.Conn, error) {
	type result struct {
		conn *dbus.Conn
		err  error
	}
	got := make(chan result, 1)
	go func() {
		conn, err := dbus.Connect(addr)
		got <- result{conn, err}
	}()
	select {
	case r := <-got:
		if r.err != nil {
			return nil, fmt.Errorf("connecting to the session bus: %w", r.err)
		}
		return r.conn, nil
	case <-time.After(timeout):
		go func() {
			if r := <-got; r.conn != nil {
				r.conn.Close()
			}
		}()
		return nil, fmt.Errorf("the session bus did not answer in %s", timeout)
	}
}

// dbusSink is the freedesktop notification server, over the session bus.
type dbusSink struct {
	conn    *dbus.Conn
	obj     dbus.BusObject
	caps    []string
	timeout time.Duration
	open    func(url string) error
	icons   map[string]string

	mu    sync.Mutex
	links map[uint32]string
}

func systemSink() (Sink, error) {
	addr, err := busAddress()
	if err != nil {
		return nil, err
	}
	return newDBusSink(addr, browser.Start, sinkTimeout)
}

// newDBusSink connects to the bus at addr and asks the notification server
// what it can do. A click on a notification with a page opens it with
// open.
func newDBusSink(addr string, open func(string) error, timeout time.Duration) (*dbusSink, error) {
	conn, err := connect(addr, timeout)
	if err != nil {
		return nil, err
	}
	s := &dbusSink{conn: conn, obj: conn.Object(busName, busPath), timeout: timeout, open: open,
		icons: iconFiles(), links: map[uint32]string{}}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := s.obj.CallWithContext(ctx, busIface+".GetCapabilities", 0).Store(&s.caps); err != nil {
		conn.Close()
		return nil, fmt.Errorf("no notification server: %w", err)
	}
	if s.has("actions") {
		if err := conn.AddMatchSignalContext(ctx, dbus.WithMatchInterface(busIface), dbus.WithMatchObjectPath(busPath)); err == nil {
			signals := make(chan *dbus.Signal, 16)
			conn.Signal(signals)
			go s.listen(signals)
		}
	}
	return s, nil
}

func (s *dbusSink) has(capability string) bool { return slices.Contains(s.caps, capability) }

func (s *dbusSink) Caps() Caps { return Caps{Replace: true, Close: true, Actions: s.has("actions")} }

// Shutdown closes the connection.
func (s *dbusSink) Shutdown() { s.conn.Close() }

func (s *dbusSink) Send(n Notification) (uint32, error) {
	body := n.Body()
	if s.has("body-markup") {
		body = escapeMarkup(body)
	}
	actions := []string{}
	if n.WebURL != "" && s.has("actions") {
		actions = []string{actionOpen, "Open the run's page"}
	}
	hints := map[string]dbus.Variant{}
	if c := category(n); c != "" {
		hints["category"] = dbus.MakeVariant(c)
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	var id uint32
	err := s.obj.CallWithContext(ctx, busIface+".Notify", 0,
		AppName, n.Replaces(), s.icon(n), n.Summary(), body, actions, hints, int32(-1)).Store(&id)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	delete(s.links, n.Replaces())
	if len(actions) > 0 {
		s.links[id] = n.WebURL
	}
	s.mu.Unlock()
	return id, nil
}

func (s *dbusSink) Close(id uint32) {
	s.mu.Lock()
	delete(s.links, id)
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	s.obj.CallWithContext(ctx, busIface+".CloseNotification", 0, id)
}

// listen opens a notification's page when a person clicks it.
func (s *dbusSink) listen(signals <-chan *dbus.Signal) {
	for sig := range signals {
		if len(sig.Body) < 2 {
			continue
		}
		id, ok := sig.Body[0].(uint32)
		if !ok {
			continue
		}
		switch sig.Name {
		case busIface + ".ActionInvoked":
			s.mu.Lock()
			url := s.links[id]
			s.mu.Unlock()
			if action, _ := sig.Body[1].(string); action == actionOpen && url != "" {
				s.open(url)
			}
		case busIface + ".NotificationClosed":
			s.mu.Lock()
			delete(s.links, id)
			s.mu.Unlock()
		}
	}
}

// category is the notification's one hint.
func category(n Notification) string {
	switch {
	case n.Group == GroupNeedsInput:
		return "im.received"
	case n.Key == "done.passed":
		return "transfer.complete"
	case strings.HasPrefix(n.Key, "done.") && n.Key != "done.invalid":
		return "transfer.error"
	}
	return ""
}

// iconOf is the run icon a notification shows.
func iconOf(n Notification) string {
	switch {
	case n.Group == GroupNeedsInput:
		return icons.Waiting
	case n.Key == "done.passed", n.Key == keyTest:
		return icons.Passed
	case n.Group == GroupError, strings.HasPrefix(n.Key, "done."), n.Group == GroupDone && n.Count > 0:
		return icons.Failed
	}
	return ""
}

// themed is the theme's icon in place of a run icon not on disk.
var themed = map[string]string{icons.Waiting: "dialog-question", icons.Failed: "dialog-error", icons.Passed: "emblem-ok"}

func (s *dbusSink) icon(n Notification) string {
	name := iconOf(n)
	if path := s.icons[name]; path != "" {
		return path
	}
	return themed[name]
}

// iconFiles writes the run icons to the user's cache folder, for a server
// that shows an image from a path, and returns their paths by name. An
// icon that cannot be written is left out.
func iconFiles() map[string]string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(cache, "looprail", "icons")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}
	out := map[string]string{}
	for _, name := range []string{icons.Waiting, icons.Failed, icons.Passed} {
		path := filepath.Join(dir, name+".svg")
		svg := icons.SVG(name)
		if have, err := os.ReadFile(path); err != nil || !bytes.Equal(have, svg) {
			if os.WriteFile(path, svg, 0o644) != nil {
				continue
			}
		}
		out[name] = path
	}
	return out
}

// serverInfo asks the server at s for its name, vendor and version.
func (s *dbusSink) serverInfo() (Server, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	var srv Server
	var spec string
	err := s.obj.CallWithContext(ctx, busIface+".GetServerInformation", 0).Store(&srv.Name, &srv.Vendor, &srv.Version, &spec)
	srv.Capabilities = s.caps
	return srv, err
}

func probe() (Server, error) {
	addr, err := busAddress()
	if err != nil {
		return Server{}, err
	}
	s, err := newDBusSink(addr, browser.Start, sinkTimeout)
	if err != nil {
		return Server{}, err
	}
	defer s.Shutdown()
	return s.serverInfo()
}

func sendTest() (Server, error) {
	addr, err := busAddress()
	if err != nil {
		return Server{}, err
	}
	s, err := newDBusSink(addr, browser.Start, sinkTimeout)
	if err != nil {
		return Server{}, err
	}
	defer s.Shutdown()
	srv, _ := s.serverInfo()
	_, err = s.Send(testNotification)
	return srv, err
}

// escapeMarkup escapes s for a server that reads the body as markup.
func escapeMarkup(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;").Replace(s)
}
