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
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
)

// fakeAskSocket answers each ask on a connection of its own, as the run a
// session's ask bridge belongs to would: an error for the prompt "bad", and
// the prompt and kind it was asked as the answer's value otherwise. It
// returns the socket's path.
func fakeAskSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "lra-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		ln.Close()
		<-done
	})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			sc := bufio.NewScanner(conn)
			var req struct {
				Prompt string `json:"prompt"`
				Kind   string `json:"kind"`
			}
			reply := map[string]any{}
			if !sc.Scan() || json.Unmarshal(sc.Bytes(), &req) != nil {
				reply["error"] = "not a question"
			} else if req.Prompt == "bad" {
				reply["error"] = "the prompt is bad"
			} else {
				reply["result"] = map[string]any{"status": "answered", "value": req.Prompt + "/" + req.Kind}
			}
			b, _ := json.Marshal(reply)
			conn.Write(append(b, '\n'))
			conn.Close()
		}
	}()
	return ln.Addr().String()
}

func TestAskToolsPassesEachQuestionToTheRun(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	stderr := &lockedBuffer{}
	code := make(chan int, 1)
	socket := fakeAskSocket(t)
	go func() {
		c := Run(context.Background(), []string{kinds.AskToolsCommand, socket}, inR, outW, stderr)
		outW.Close()
		code <- c
	}()
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.InitializeResult().ServerInfo.Name; got != kinds.AskToolsServerName {
		t.Errorf("server %q, want %q", got, kinds.AskToolsServerName)
	}
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v\nstderr: %s", err, stderr)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != kinds.AskHumanTool {
		t.Fatalf("tools %+v, want %s alone", tools.Tools, kinds.AskHumanTool)
	}
	for _, tt := range []struct {
		args  map[string]any
		isErr bool
		has   string
	}{
		{map[string]any{"prompt": "Which?", "kind": "choice", "options": []any{map[string]any{"id": "a"}}}, false, `"value":"Which?/choice"`},
		{map[string]any{"prompt": "bad"}, true, "the prompt is bad"},
	} {
		res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: kinds.AskHumanTool, Arguments: tt.args})
		if err != nil {
			t.Fatalf("%v: %v", tt.args, err)
		}
		var text strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text.WriteString(tc.Text)
			}
		}
		if res.IsError != tt.isErr || !strings.Contains(text.String(), tt.has) {
			t.Errorf("%v: error %v, %s; want error %v holding %q", tt.args, res.IsError, text.String(), tt.isErr, tt.has)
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

func TestAskToolsNeedsASocketAndIsHidden(t *testing.T) {
	for _, args := range [][]string{nil, {"a", "b"}, {"--help"}, {filepath.Join(t.TempDir(), "missing")}} {
		code, out, errOut := runCLI(t, append([]string{kinds.AskToolsCommand}, args...)...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	if !quiet(kinds.AskToolsCommand) {
		t.Error("ask-tools is not quiet")
	}
	_, out, _ := runCLI(t, "help")
	if strings.Contains(out, kinds.AskToolsCommand) {
		t.Errorf("help lists %s:\n%s", kinds.AskToolsCommand, out)
	}
	var names []string
	for _, c := range helpJSONDoc(t, "--json").Commands {
		names = append(names, c.Name)
	}
	if slices.Contains(names, kinds.AskToolsCommand) {
		t.Errorf("help --json lists %s", kinds.AskToolsCommand)
	}
}
