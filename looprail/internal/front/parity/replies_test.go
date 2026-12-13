package parity

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// mcpReplyIgnores are the replies of the protocol no MCP tool sends, each
// with the reason. Every other reply is sent by a tool, as the Replies of
// its mcpserver.Answer say.
var mcpReplyIgnores = map[string]string{}

// mcpDir is front/mcpserver's folder.
const mcpDir = "../mcpserver"

// replyNames are the replies of the --std protocol.
func replyNames(t *testing.T) []string {
	t.Helper()
	msgs, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range msgs {
		if m.Direction == events.DirReply {
			out = append(out, m.Name)
		}
	}
	return out
}

// replyProblems is each reply of replies no answer sends and ignores does
// not name, each reply an answer sends or ignores names that is no reply,
// and each ignore with no reason.
func replyProblems(replies []string, answers []mcpserver.Answer, ignores map[string]string) []string {
	var out []string
	sent := map[string]bool{}
	for _, a := range answers {
		for _, r := range a.Replies {
			sent[r] = true
			if !slices.Contains(replies, r) {
				out = append(out, fmt.Sprintf("%s sends %s, which is no reply of --std", a.Name, r))
			}
		}
	}
	for r, why := range ignores {
		switch {
		case !slices.Contains(replies, r):
			out = append(out, fmt.Sprintf("MCP ignores %s, which is no reply of --std", r))
		case strings.TrimSpace(why) == "":
			out = append(out, fmt.Sprintf("MCP ignores the reply %s with no reason", r))
		case sent[r]:
			out = append(out, fmt.Sprintf("MCP ignores the reply %s, which %s sends", r, senderOf(answers, r)))
		}
	}
	for _, r := range replies {
		if _, ok := ignores[r]; !ok && !sent[r] {
			out = append(out, fmt.Sprintf("no MCP tool sends the reply %s: send it from the tool that does what it says, or ignore it with a reason in mcpReplyIgnores", r))
		}
	}
	slices.Sort(out)
	return out
}

func senderOf(answers []mcpserver.Answer, reply string) string {
	for _, a := range answers {
		if slices.Contains(a.Replies, reply) {
			return a.Name
		}
	}
	return ""
}

// Every reply of the protocol is sent by an MCP tool or ignored with a
// reason.
func TestEveryReplyIsSentByAToolOrIgnored(t *testing.T) {
	for _, p := range replyProblems(replyNames(t), mcpserver.Answers(), mcpReplyIgnores) {
		t.Error(p)
	}
}

// A reply no tool sends fails, and so does a tool that says it sends no
// reply of the protocol, and an ignore with no reason.
func TestAReplyNoToolSendsFails(t *testing.T) {
	answers := slices.DeleteFunc(mcpserver.Answers(), func(a mcpserver.Answer) bool { return slices.Contains(a.Replies, "title") })
	answers = append(answers, mcpserver.Answer{Name: "probe", Replies: []string{"colour"}})
	got := replyProblems(replyNames(t), answers, map[string]string{"answer": ""})
	want := []string{
		"MCP ignores the reply answer with no reason",
		"no MCP tool sends the reply title: send it from the tool that does what it says, or ignore it with a reason in mcpReplyIgnores",
		"probe sends colour, which is no reply of --std",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}

// runWriters are the calls that write a file, remove one, start a process
// or signal one. The MCP server writes to a run only by a reply, which it
// appends through the follow of the run, and by the process calls of the
// Runs interface, which cli/mcp.go wires in: any of these in its code is a
// way around both, but for those mcpWrites allows.
var runWriters = map[string][]string{
	"os": {"WriteFile", "Create", "CreateTemp", "OpenFile", "Remove", "RemoveAll", "Rename", "Mkdir", "MkdirAll", "MkdirTemp",
		"Chmod", "Chown", "Lchown", "Chtimes", "Truncate", "Symlink", "Link", "StartProcess", "FindProcess"},
	"os/exec":               {"Command", "CommandContext"},
	"syscall":               {"Kill", "Exec", "ForkExec", "StartProcess"},
	module + "askhuman":     {"StoreUpload"},
	module + "front/attach": {"Signal", "Reply", "Attach"},
	module + "spec/migrate": {"Write"},
}

// mcpWrites are the calls of runWriters front/mcpserver makes, as
// <file>: <package>.<function>, each with why it is no way around a reply.
var mcpWrites = map[string]string{
	"provide.go: askhuman.StoreUpload": "stores the files of an answer in the run folder, where the answer reply that follows names them, as every front end does",
	"provide.go: os.Remove":            "takes back the files stored for an answer the run did not take",
	"signal.go: attach.Signal":         "sends the signal reply, by the one call looprail runs signal makes, and reads what became of it",
	"migrate.go: migrate.Write":        "migrate_looprail writes looprail files a person asked to update, which no run holds",
}

// writes is each call of runWriters the Go files srcs make, by their names,
// as <file>: <package>.<function> at its line.
func writes(t *testing.T, srcs map[string]string) map[string][]int {
	t.Helper()
	out := map[string][]int{}
	fset := token.NewFileSet()
	for name, src := range srcs {
		f, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		pkgs := map[string]string{}
		for _, imp := range f.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			local := path[strings.LastIndex(path, "/")+1:]
			if imp.Name != nil {
				local = imp.Name.Name
			}
			pkgs[local] = path
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || pkgs[id.Name] == "" {
				return true
			}
			if slices.Contains(runWriters[pkgs[id.Name]], sel.Sel.Name) {
				key := name + ": " + id.Name + "." + sel.Sel.Name
				out[key] = append(out[key], fset.Position(sel.Pos()).Line)
			}
			return true
		})
	}
	return out
}

// writeProblems is each call of found that allowed does not name, and
// each allowed call found no longer makes.
func writeProblems(found map[string][]int, allowed map[string]string) []string {
	var out []string
	for key, lines := range found {
		if _, ok := allowed[key]; !ok {
			out = append(out, fmt.Sprintf("front/mcpserver/%s at line %v writes to a run, or starts or signals a process, by a way other than a reply or the Runs interface", key, lines))
		}
	}
	for key := range allowed {
		if found[key] == nil {
			out = append(out, fmt.Sprintf("front/mcpserver no longer calls %s: delete it from mcpWrites", key))
		}
	}
	slices.Sort(out)
	return out
}

// mcpSources are the non-test Go files of front/mcpserver.
func mcpSources(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(mcpDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(b)
	}
	return out
}

// No MCP tool writes to a run but by a reply, or by the process calls of
// the Runs interface.
func TestMCPWritesToARunOnlyByAReply(t *testing.T) {
	for _, p := range writeProblems(writes(t, mcpSources(t)), mcpWrites) {
		t.Error(p)
	}
}

// A tool that writes a run's events itself, or kills its process, fails
// and is named.
func TestAToolThatWritesToARunOtherwiseFails(t *testing.T) {
	srcs := mcpSources(t)
	srcs["probe.go"] = `package mcpserver

import (
	"os"
	"path/filepath"
	"syscall"
)

func probe(dir string, pid int) {
	os.WriteFile(filepath.Join(dir, "events.jsonl"), nil, 0o644)
	syscall.Kill(pid, syscall.SIGTERM)
}
`
	want := []string{
		"front/mcpserver/probe.go: os.WriteFile at line [10] writes to a run, or starts or signals a process, by a way other than a reply or the Runs interface",
		"front/mcpserver/probe.go: syscall.Kill at line [11] writes to a run, or starts or signals a process, by a way other than a reply or the Runs interface",
	}
	if got := writeProblems(writes(t, srcs), mcpWrites); !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}
