package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/gittest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator/optools"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// operatorRunFolder is a run folder in a working folder of its own, made a
// git repository when git is set.
func operatorRunFolder(t *testing.T, git bool) string {
	t.Helper()
	project := t.TempDir()
	runDir := filepath.Join(project, ".looprail", "runs", "loop-1")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rundir.State{Looprail: "loop", Project: project, Started: time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, rundir.StateFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if git {
		gittest.Isolate(t)
		cmd := exec.Command("git", "init", "-q")
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	return runDir
}

func TestOperatorToolsServesTheOperatorsTools(t *testing.T) {
	for _, git := range []bool{false, true} {
		inR, inW := io.Pipe()
		outR, outW := io.Pipe()
		stderr := &lockedBuffer{}
		code := make(chan int, 1)
		runDir := operatorRunFolder(t, git)
		go func() {
			c := Run(context.Background(), []string{operator.ToolsCommand, runDir}, inR, outW, stderr)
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
		var got, want []string
		for _, tool := range tools.Tools {
			got = append(got, tool.Name)
		}
		for _, name := range optools.Names(git) {
			want = append(want, optools.Name(name))
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("git %v: tools %v\nwant %v", git, got, want)
		}
		if hasGit := slices.Contains(got, "git_status"); hasGit != git {
			t.Errorf("git %v: the git tools are served: %v", git, hasGit)
		}
		// No tool answers an authorize form, of servers or of harnesses,
		// nor hands a sign-in a paste or an input: only a person signs in.
		for _, tool := range tools.Tools {
			b, _ := json.Marshal(tool.InputSchema)
			var schema struct {
				Properties map[string]any `json:"properties"`
			}
			json.Unmarshal(b, &schema)
			for _, key := range []string{"authorize", "form", "intake"} {
				if _, ok := schema.Properties[key]; ok {
					t.Errorf("the operator's tool %s takes %s", tool.Name, key)
				}
			}
			for _, word := range []string{"authoriz", "login", "sign_in"} {
				if strings.Contains(tool.Name, word) {
					t.Errorf("the operator has the tool %s", tool.Name)
				}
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
}

func TestOperatorToolsNeedsARunFolder(t *testing.T) {
	for _, args := range [][]string{nil, {"a", "b"}, {"-x"}, {t.TempDir() + "/missing"}, {t.TempDir()}} {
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
	// Unlisted, it still has its help, as every command does.
	if code, out, _ := runCLI(t, "help", operator.ToolsCommand); code != 0 || !strings.HasPrefix(out, "looprail "+operator.ToolsCommand+" ") {
		t.Errorf("help %s: exit %d, %q", operator.ToolsCommand, code, out)
	}
}
