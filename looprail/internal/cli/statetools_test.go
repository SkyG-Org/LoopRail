package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

// fakeRunSocket answers each state call with what it asked for, as the run
// a session's bridge belongs to would: an error for a set of "bad", and the
// call's name and op otherwise. It returns the socket's path.
func fakeRunSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "lrs-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	var mu sync.Mutex
	var held net.Conn
	closed := false
	t.Cleanup(func() {
		ln.Close()
		mu.Lock()
		closed = true
		if held != nil {
			held.Close()
		}
		mu.Unlock()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the fake run socket did not stop within 10s")
		}
	})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		mu.Lock()
		held = conn
		stop := closed
		mu.Unlock()
		if stop {
			return
		}
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			var req struct {
				Op    string          `json:"op"`
				Name  string          `json:"name"`
				Value json.RawMessage `json:"value"`
			}
			reply := map[string]any{}
			if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
				reply["error"] = err.Error()
			} else if string(req.Value) == `"bad"` {
				reply["error"] = "state " + req.Name + " is a list"
			} else {
				reply["value"] = req.Op + " " + req.Name + " " + string(req.Value)
			}
			b, _ := json.Marshal(reply)
			if _, err := conn.Write(append(b, '\n')); err != nil {
				return
			}
		}
	}()
	return ln.Addr().String()
}

func TestStateToolsPassesEachCallToTheRun(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	stderr := &lockedBuffer{}
	code := make(chan int, 1)
	socket := fakeRunSocket(t)
	go func() {
		c := Run(context.Background(), []string{kinds.StateToolsCommand, socket}, inR, outW, stderr)
		outW.Close()
		code <- c
	}()
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.InitializeResult().ServerInfo.Name; got != kinds.StateToolsServerName {
		t.Errorf("server %q, want %q", got, kinds.StateToolsServerName)
	}
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v\nstderr: %s", err, stderr)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if want := []string{kinds.StateAppendTool, kinds.StateGetTool, kinds.StateSetTool}; !slices.Equal(names, want) {
		t.Errorf("tools %v, want %v", names, want)
	}
	for _, tt := range []struct {
		tool  string
		args  map[string]any
		isErr bool
		has   string
	}{
		{kinds.StateGetTool, map[string]any{"name": "errors"}, false, "get errors"},
		{kinds.StateSetTool, map[string]any{"name": "passes", "value": 3}, false, "set passes 3"},
		{kinds.StateAppendTool, map[string]any{"name": "errors", "entries": []any{map[string]any{"file": "a.go"}}}, false, `append errors [{\"file\":\"a.go\"}]`},
		{kinds.StateSetTool, map[string]any{"name": "errors", "value": "bad"}, true, "state errors is a list"},
	} {
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: tt.tool, Arguments: tt.args})
		if err != nil {
			t.Fatalf("%s: %v", tt.tool, err)
		}
		var text strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text.WriteString(tc.Text)
			}
		}
		if res.IsError != tt.isErr || !strings.Contains(text.String(), tt.has) {
			t.Errorf("%s %v: error %v, %s; want error %v holding %q", tt.tool, tt.args, res.IsError, text.String(), tt.isErr, tt.has)
		}
	}
	sess.Close()
	select {
	case c := <-code:
		if c != 0 {
			t.Errorf("exit %d\nstderr: %s", c, stderr)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("the server did not stop after its stdin closed\nstderr: %s", stderr)
	}
}

func TestStateToolsNeedsASocket(t *testing.T) {
	for _, args := range [][]string{nil, {"a", "b"}, {"--help"}, {filepath.Join(t.TempDir(), "missing")}} {
		code, out, errOut := runCLI(t, append([]string{kinds.StateToolsCommand}, args...)...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestStateToolsIsHidden(t *testing.T) {
	if !quiet(kinds.StateToolsCommand) {
		t.Error("state-tools is not quiet")
	}
	_, out, _ := runCLI(t, "help")
	if strings.Contains(out, kinds.StateToolsCommand) {
		t.Errorf("help lists %s:\n%s", kinds.StateToolsCommand, out)
	}
	var names []string
	for _, c := range helpJSONDoc(t, "--json").Commands {
		names = append(names, c.Name)
	}
	if slices.Contains(names, kinds.StateToolsCommand) {
		t.Errorf("help --json lists %s", kinds.StateToolsCommand)
	}
}
