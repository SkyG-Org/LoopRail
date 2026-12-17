package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/mcpauth/mcpauthtest"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// signInLooprail is a looprail whose one step calls search on the MCP
// server at url, which demands an OAuth sign-in (LRP-0046).
func signInLooprail(url string) string {
	return fmt.Sprintf(`[metadata]
spec_version = %q
name = "signin"

[mcp-servers.tracker]
url = %q
auth = { type = "oauth" }

[[step.find]]
kind = "mcp"
description = "Finds the open issues."
server = "tracker"
tool = "search"
arguments = { query = "open" }
`, spec.Version, url)
}

// stdLine is what these tests read of a line of run --std.
type stdLine struct {
	Event, ID, Reply, Error, Field string
	Servers                        []events.AuthorizeServer
}

func stdLines(out *lockedBuffer) []stdLine {
	var lines []stdLine
	for line := range strings.Lines(out.String()) {
		var l stdLine
		if json.Unmarshal([]byte(line), &l) == nil {
			lines = append(lines, l)
		}
	}
	return lines
}

// A paste with no address on the stdin of run --std is refused on
// authorize.url, and the whole address signs in with no error.
func TestStdPasteSignsIn(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	dir := filepath.Join(t.TempDir(), "run")
	cmd := exec.Command(os.Args[0], "run", "--std", "--dir", dir, writeLooprail(t, signInLooprail(srv.URL)))
	cmd.Env = append(os.Environ(), asCLIEnv+"=1", rundir.RunDirEnv+"="+filepath.Join(t.TempDir(), "runs"))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, wait := startAnotherWith(t, cmd, stdin)
	var form stdLine
	waitfor.WaitFor(t, "the sign-in form's link", func() bool {
		for _, l := range stdLines(stdout) {
			if l.Event == "authorize" && len(l.Servers) == 1 && l.Servers[0].Link != "" {
				form = l
				return true
			}
		}
		return false
	})
	send := func(id, url string) {
		b, _ := json.Marshal(map[string]any{"id": id, "authorize": events.AuthorizeChoice{Form: form.ID, Action: events.AuthorizePaste, URL: url}})
		if _, err := stdin.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(id string) string {
		for _, l := range stdLines(stdout) {
			if l.Event == "error" && l.Reply == id {
				return l.Error + " " + l.Field
			}
		}
		return ""
	}
	send("bare", "")
	waitfor.WaitFor(t, "the paste with no address to be refused", func() bool { return refused("bare") != "" })
	if got := refused("bare"); got != events.BadInput+" authorize.url" {
		t.Errorf("the paste with no address: %s", got)
	}
	pasted, err := mcpauthtest.Browse(form.Servers[0].Link)
	if err != nil {
		t.Fatal(err)
	}
	send("pasted", pasted)
	if err := wait(); err != nil {
		t.Fatalf("the run: %v\nstdout %s", err, stdout)
	}
	if got := refused("pasted"); got != "" {
		t.Errorf("the paste: %s", got)
	}
	if s := stepOf(t, dir, "find"); s.Status != engine.Passed || srv.Calls.Load() != 1 {
		t.Errorf("find %+v, calls %d", s, srv.Calls.Load())
	}
}

// The page of run --web refuses a paste with no address with 400, and
// answers the whole address with ok.
func TestWebPasteSignsIn(t *testing.T) {
	t.Setenv(rundir.RunDirEnv, filepath.Join(t.TempDir(), "runs"))
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	dir := filepath.Join(t.TempDir(), "run")
	r := startWeb(t, context.Background(), "--dir", dir, writeLooprail(t, signInLooprail(srv.URL)))
	page := follow(t, r.url)
	var form map[string]any
	var link string
	page.find(t, "the sign-in form's link", func(m map[string]any) bool {
		form = requestOf(m, "authorize")
		a, _ := form["authorize"].(map[string]any)
		servers, _ := a["servers"].([]any)
		if len(servers) == 1 {
			link, _ = servers[0].(map[string]any)["link"].(string)
		}
		return link != ""
	})
	if code, body := r.post(map[string]any{"id": form["id"], "authorize": map[string]any{"action": "paste"}}); code != http.StatusBadRequest {
		t.Errorf("a paste with no address: %d %v", code, body)
	}
	pasted, err := mcpauthtest.Browse(link)
	if err != nil {
		t.Fatal(err)
	}
	if code, body := r.post(map[string]any{"id": form["id"], "authorize": map[string]any{"action": "paste", "url": pasted}}); code != http.StatusOK || body["ok"] != true {
		t.Errorf("the paste: %d %v", code, body)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d\nstderr: %s", res.code, res.stderr)
	}
	if s := stepOf(t, dir, "find"); s.Status != engine.Passed || srv.Calls.Load() != 1 {
		t.Errorf("find %+v, calls %d", s, srv.Calls.Load())
	}
}

// provide_looprail_input refuses a paste with no address before it sends
// it, and passes the whole address on with no error.
func TestMCPPasteSignsIn(t *testing.T) {
	srv := mcpauthtest.Start(t, mcpauthtest.Options{})
	project := t.TempDir()
	writeProjectLooprail(t, project, "signin.toml", signInLooprail(srv.URL))
	h := startMCPIn(t, homeEnviron(t, rundir.RunDirEnv+"="+filepath.Join(t.TempDir(), "runs")), project)
	st := h.start(map[string]any{"file": ".agents/looprails/signin.toml"})
	var form mcpserver.RequestOutput
	waitfor.WaitFor(t, "the sign-in form's link", func() bool {
		h.ok("get_looprail_status", map[string]any{"run_id": st.ID, "wait_seconds": 1}, &st)
		for _, p := range st.Pending {
			if p.Authorize != nil && len(p.Authorize.Servers) == 1 && p.Authorize.Servers[0].Link != "" {
				form = p
				return true
			}
		}
		return false
	})
	if msg := h.fails("provide_looprail_input", map[string]any{"run_id": st.ID, "id": form.ID, "authorize": map[string]any{"action": "paste"}}); !strings.Contains(msg, "authorize.url") {
		t.Errorf("a paste with no address: %s", msg)
	}
	pasted, err := mcpauthtest.Browse(form.Authorize.Servers[0].Link)
	if err != nil {
		t.Fatal(err)
	}
	h.provide(map[string]any{"run_id": st.ID, "id": form.ID, "authorize": map[string]any{"action": "paste", "url": pasted}})
	h.waitState(st.ID, "passed")
	if srv.Calls.Load() != 1 {
		t.Errorf("calls %d", srv.Calls.Load())
	}
}
