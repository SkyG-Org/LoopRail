package cli

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/operator"
)

func TestOperatorToolsServesNoTools(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	stderr := &lockedBuffer{}
	code := make(chan int, 1)
	go func() {
		c := Run(context.Background(), []string{operator.ToolsCommand, t.TempDir()}, inR, outW, stderr)
		outW.Close()
		code <- c
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	sess, err := client.Connect(context.Background(), &mcp.IOTransport{Reader: outR, Writer: inW}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.InitializeResult().ServerInfo.Name; got != operator.ToolsServerName {
		t.Errorf("server %q, want %q", got, operator.ToolsServerName)
	}
	tools, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("tools/list: %v\nstderr: %s", err, stderr)
	}
	if len(tools.Tools) != 0 {
		t.Errorf("tools %v, want none", tools.Tools)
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

func TestOperatorToolsNeedsARunFolder(t *testing.T) {
	for _, args := range [][]string{nil, {"a", "b"}, {"--help"}, {t.TempDir() + "/missing"}} {
		code, out, errOut := runCLI(t, append([]string{operator.ToolsCommand}, args...)...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestOperatorToolsIsHidden(t *testing.T) {
	if !quiet(operator.ToolsCommand) {
		t.Error("operator-tools is not quiet")
	}
	_, out, _ := runCLI(t, "help")
	if strings.Contains(out, operator.ToolsCommand) {
		t.Errorf("help lists %s:\n%s", operator.ToolsCommand, out)
	}
	var names []string
	for _, c := range helpJSONDoc(t, "--json").Commands {
		names = append(names, c.Name)
	}
	if slices.Contains(names, operator.ToolsCommand) {
		t.Errorf("help --json lists %s", operator.ToolsCommand)
	}
	if code, _, _ := runCLI(t, "help", operator.ToolsCommand); code != 2 {
		t.Errorf("help %s: exit %d, want 2", operator.ToolsCommand, code)
	}
}
