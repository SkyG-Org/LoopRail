//go:build linux

package notify

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// busConfig is a private session bus with no service folders, so nothing
// on the machine is ever started on it: no test reaches a real desktop.
const busConfig = `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>unix:path=%s</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`

// privateBus starts a dbus-daemon of its own and returns its address. The
// test skips when dbus-daemon is not on PATH.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is not on PATH")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "bus.conf")
	if err := os.WriteFile(cfg, []byte(strings.Replace(busConfig, "%s", filepath.Join(dir, "bus"), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(daemon, "--config-file="+cfg, "--nofork", "--nopidfile", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
	})
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon printed no address: %v", err)
	}
	return strings.TrimSpace(addr)
}

// notifyCall is one Notify call the fake server took.
type notifyCall struct {
	app, icon, summary, body string
	replaces                 uint32
	actions                  []string
	hints                    map[string]dbus.Variant
	timeout                  int32
}

// fakeServer is an org.freedesktop.Notifications on a private bus.
type fakeServer struct {
	conn *dbus.Conn
	caps []string

	mu     sync.Mutex
	calls  []notifyCall
	closed []uint32
	next   uint32
}

func (f *fakeServer) GetCapabilities() ([]string, *dbus.Error) { return f.caps, nil }

func (f *fakeServer) GetServerInformation() (string, string, string, string, *dbus.Error) {
	return "fake", "looprail", "1.0", "1.2", nil
}

func (f *fakeServer) Notify(app string, replaces uint32, icon, summary, body string, actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, notifyCall{app, icon, summary, body, replaces, actions, hints, timeout})
	if replaces != 0 {
		return replaces, nil
	}
	f.next++
	return f.next, nil
}

func (f *fakeServer) CloseNotification(id uint32) *dbus.Error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
	return nil
}

func (f *fakeServer) state() ([]notifyCall, []uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls), slices.Clone(f.closed)
}

func serve(t *testing.T, addr string, caps ...string) *fakeServer {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fakeServer{conn: conn, caps: caps}
	if err := conn.Export(f, busPath, busIface); err != nil {
		t.Fatal(err)
	}
	if reply, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("owning %s: %v %v", busName, reply, err)
	}
	return f
}

// generous bounds the sink's calls: the tests run under load.
const generous = 10 * time.Second

func TestDBusSink(t *testing.T) {
	addr := privateBus(t)
	server := serve(t, addr, "body", "body-markup", "actions")
	opened := make(chan string, 1)
	sink, err := newDBusSink(addr, func(url string) error { opened <- url; return nil }, generous)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Shutdown()
	if c := sink.Caps(); !c.Replace || !c.Close || !c.Actions {
		t.Errorf("caps %+v", c)
	}
	const page = "http://127.0.0.1:4242/secret-token/"
	n := Notification{Key: "question.human", Group: GroupNeedsInput, Looprail: "fix", Step: "a<b", Started: StartedWeb, WebURL: page}
	id, err := sink.Send(n)
	if err != nil {
		t.Fatal(err)
	}
	n.replaces = id
	if _, err := sink.Send(n); err != nil {
		t.Fatal(err)
	}
	done := Notification{Key: "done.passed", Group: GroupDone, Looprail: "fix", Started: StartedWeb}
	doneID, err := sink.Send(done)
	if err != nil {
		t.Fatal(err)
	}
	click(t, server, doneID, id)
	var got string
	waitfor.WaitFor(t, "the click to open the page", func() bool {
		select {
		case got = <-opened:
			return true
		default:
			return false
		}
	})
	if got != page {
		t.Errorf("opened %q, want %q", got, page)
	}
	sink.Close(id)

	calls, closed := server.state()
	if len(calls) != 3 {
		t.Fatalf("%d Notify calls, want 3", len(calls))
	}
	first := calls[0]
	if first.app != AppName || first.replaces != 0 || first.timeout != -1 {
		t.Errorf("Notify(%q, %d, …, %d), want Looprail, 0 and no expiry", first.app, first.replaces, first.timeout)
	}
	if !slices.Equal(first.actions, []string{actionOpen, "Open the run's page"}) {
		t.Errorf("actions %v, want the default action alone", first.actions)
	}
	if len(first.hints) != 1 || first.hints["category"].Value() != "im.received" {
		t.Errorf("hints %v, want the category alone", first.hints)
	}
	if !strings.Contains(first.body, "step a&lt;b") || strings.Contains(first.summary+first.body, "secret-token") {
		t.Errorf("body %q: not escaped, or it shows the token", first.body)
	}
	if first.icon == "" {
		t.Error("no icon")
	}
	if calls[1].replaces != id {
		t.Errorf("the revision replaces %d, want %d", calls[1].replaces, id)
	}
	if len(calls[2].actions) != 0 || calls[2].hints["category"].Value() != "transfer.complete" {
		t.Errorf("done: actions %v, hints %v", calls[2].actions, calls[2].hints)
	}
	if !slices.Equal(closed, []uint32{id}) {
		t.Errorf("closed %v, want [%d]", closed, id)
	}
}

func TestDBusSinkWithoutActions(t *testing.T) {
	addr := privateBus(t)
	server := serve(t, addr, "body")
	sink, err := newDBusSink(addr, func(string) error { return nil }, generous)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Shutdown()
	if sink.Caps().Actions {
		t.Error("a server with no actions capability takes actions")
	}
	if _, err := sink.Send(Notification{Key: "step.failed", Group: GroupError, Step: "a<b", WebURL: "http://127.0.0.1:1/t/"}); err != nil {
		t.Fatal(err)
	}
	calls, _ := server.state()
	if len(calls[0].actions) != 0 || !strings.Contains(calls[0].body, "step a<b") || len(calls[0].hints) != 0 {
		t.Errorf("got actions %v, body %q, hints %v", calls[0].actions, calls[0].body, calls[0].hints)
	}
}

func TestDBusSinkWithNoServer(t *testing.T) {
	addr := privateBus(t)
	if _, err := newDBusSink(addr, func(string) error { return nil }, generous); err == nil || !strings.Contains(err.Error(), "no notification server") {
		t.Errorf("a bus with no server: %v", err)
	}
}

func TestBusAddress(t *testing.T) {
	t.Setenv("FLATPAK_ID", "")
	t.Setenv("SNAP", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	for _, c := range []struct {
		env  string
		want string
	}{
		{"", ""},
		{"disabled:", ""},
		{"unix:path=/run/user/1/bus", "unix:path=/run/user/1/bus"},
	} {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", c.env)
		got, err := busAddress()
		if got != c.want || (c.want == "") != errors.Is(err, ErrNoBus) {
			t.Errorf("DBUS_SESSION_BUS_ADDRESS=%q: got %q, %v", c.env, got, err)
		}
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/run/user/1/bus")
	t.Setenv("FLATPAK_ID", "org.example.App")
	if _, err := busAddress(); !errors.Is(err, ErrNoBus) {
		t.Errorf("in a sandbox: %v", err)
	}
}

// click has the server say a person clicked each notification of ids.
func click(t *testing.T, server *fakeServer, ids ...uint32) {
	t.Helper()
	for _, clicked := range ids {
		if err := server.conn.Emit(busPath, busIface+".ActionInvoked", clicked, actionOpen); err != nil {
			t.Fatal(err)
		}
	}
}
