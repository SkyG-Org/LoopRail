// Package optools is the operator's tools, as site/mds/operator.md lists them, which the hidden
// command looprail operator-tools serves over MCP for one run folder. The
// server runs in a process of its own and knows the run only through its
// folder: read tools read everything the user running looprail can read,
// own tools write only inside the operator folder, but notes.title writes
// a looprail step's run's title into that run's operator folder, and
// propose tools record something for a person to see. Every effect of an
// own or propose tool is a journal entry of the turn in progress, which the
// run's process reads.
//
// No tool runs a shell, changes the working folder or writes outside the
// operator folders. The git tools run git with fixed arguments, and only
// commands that change nothing; os.which runs only a few well-known tools,
// for their version. A git tool that compares a work tree's files with the
// index runs the clean filters that repository's own config names, so it
// reads only the working folder's repository: see Server.checkedOut. Every
// result has the run's secrets hidden, and the result of a tool that reads
// files, git or the machine has text that looks like a secret hidden too:
// see lookTools.
package optools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/redact"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Server is the operator's tools for one run folder.
type Server struct {
	runDir string
	// project is the run's working folder, as its record names it, "" when
	// it names none.
	project string
	folder  *operator.Folder
	// hide hides the run's secrets, exactly, from every result.
	hide func(string) string
	// secrets are the names of the run's secrets, each the server's
	// environment variable that holds its value.
	secrets []string
	// session is the operator session the server serves, as SessionEnv
	// names it, whose turn marker its tools read.
	session string
	// git says the working folder is a git repository, so the git tools are
	// served.
	git bool
	// mu keeps the own and propose tools one at a time, so a check on what
	// the turn did and the write after it are not split by another call.
	mu sync.Mutex
	// reportTries counts report.post's tries in each report turn, by the
	// turn's number, refusals included; mu guards it.
	reportTries map[int]int
	// now is the clock the progress tools and status.post read the run
	// at, time.Now when nil; tests set it.
	now func() time.Time
	// scriptOpts change the engine's limits on script.run, for tests.
	scriptOpts []scripting.Option
}

// New opens the run folder runDir, which must hold a run's record.
func New(ctx context.Context, runDir string) (*Server, error) {
	abs, err := filepath.Abs(runDir)
	if err != nil {
		return nil, err
	}
	folder, err := operator.Open(abs)
	if err != nil {
		return nil, err
	}
	secrets := operator.SecretNames(os.Getenv(operator.SecretsEnv))
	hide := kinds.HideEnv(secrets)
	folder.HideWith(hide)
	st, err := rundir.Read(abs)
	if err != nil {
		return nil, fmt.Errorf("run record: %w", err)
	}
	s := &Server{runDir: abs, folder: folder, hide: hide, secrets: secrets, session: os.Getenv(operator.SessionEnv)}
	if st.Project != "" {
		if s.project, err = filepath.Abs(st.Project); err != nil {
			return nil, err
		}
		s.git = isGitRepo(ctx, s.project)
	}
	return s, nil
}

// Git says the git tools are served.
func (s *Server) Git() bool { return s.git }

// The names of the tools, as site/mds/operator.md gives them, with notes.title, which
// sets the run's title the fronts show. A harness refuses a dot in a tool
// name, so the server writes each with an underscore in its place: see
// Name.
var (
	readTools = []string{
		"run.status", "run.events", "run.question", "run.capacity", "run.inputs", "run.outputs", "run.file", "run.brief",
		"run.progress", "run.timing", "run.eta", "step.activity", "run.limits", "run.outline",
		"log.read", "log.search", "log.summary", "log.fix",
		"fs.glob", "fs.grep", "fs.tree", "fs.stat", "fs.read",
		"os.processes", "os.resources", "os.which", "os.env_names",
	}
	gitTools = []string{
		"git.status", "git.log", "git.diff", "git.show", "git.blame", "git.grep", "git.ls_files", "git.branches", "git.worktrees", "git.state",
	}
	afterTools = []string{
		"session.transcript",
		"notes.read", "notes.write", "notes.title", "status.post", "report.post",
		"script.write", "script.run", "script.list",
		"propose.answer", "propose.value", "propose.fix_step", "propose.loop_change",
		"request_access", "give_up", "respond",
		"operator.request_command", "operator.command_result",
	}
)

// Names are the operator tools the server serves, in its order, with
// the git tools only when git is set.
func Names(git bool) []string {
	out := append([]string{}, readTools...)
	if git {
		out = append(out, gitTools...)
	}
	return append(out, afterTools...)
}

// Name is the name an operator tool is served under: the dot, which
// harnesses refuse in a tool name, is written as an underscore.
func Name(lrpName string) string { return strings.ReplaceAll(lrpName, ".", "_") }

// describe ends a tool's description with the name site/mds/operator.md gives it, when
// the server writes it differently.
func describe(lrpName, desc string) string {
	if Name(lrpName) == lrpName {
		return desc
	}
	return fmt.Sprintf("%s This is the tool %s; a harness refuses a dot in a tool name, so every dot in an operator tool's name is written _.", desc, lrpName)
}

// tool is one tool: its name in site/mds/operator.md and how it is added to a server.
type tool struct {
	name string
	add  func(s *Server, m *mcp.Server, name, desc string)
	desc string
}

// handler is what each tool does with its input: a value the server sends
// back as JSON, or an error the operator reads as the tool's failure.
type handler[In any] func(ctx context.Context, in In) (any, error)

func typed[In any](h handler[In]) func(s *Server, m *mcp.Server, name, desc string) {
	return func(s *Server, m *mcp.Server, name, desc string) {
		mcp.AddTool(m, &mcp.Tool{Name: name, Description: desc}, adapt(s, name, h))
	}
}

// adapt serves h as the tool name, through finish.
func adapt[In any](s *Server, name string, h handler[In]) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		return s.finish(name, func() (any, error) { return h(ctx, in) })
	}
}

// maxResultBytes is the most JSON one tool result holds. A result past it
// is sent cut, as text.
const maxResultBytes = 64 << 10

// cutResult is the line that ends a result cut at maxResultBytes.
const cutResult = "\n(the result passed 64 KB and was cut: ask for a smaller page)"

// wrapUpTools are the tools that stay open once the turn passed 3/4 of its
// time or token budget: those that end it, propose, note or post a status update.
// Every other tool answers wrapUpText.
var wrapUpTools = []string{"respond", "give_up", "propose.value", "propose.answer", "propose.fix_step", "request_access", "notes.write", "status.post", "report.post"}

// wrapUpText is the error of a closed tool once the turn passed 3/4 of its
// time or token budget.
const wrapUpText = "the turn is nearly out of its time or token budget, so this tool is closed for the rest of the turn: call respond now with what you found (propose_value in a proposal turn), or give_up"

// lookTools are the prefixes of the tools whose results also hide text that
// looks like a secret: those that read files, git and the machine, which
// may hold any secret. The run, log, notes and session tools read what the
// run wrote, whose limits, names and errors the operator needs as they are,
// so they hide only the run's own secrets.
var lookTools = []string{"fs.", "git.", "os."}

// hider is what hides the secrets in a result of the tool name, served so:
// the run's own secrets always, and text that looks like a secret for the
// lookTools.
func (s *Server) hider(name string) func(string) string {
	exact := s.hide
	if exact == nil {
		exact = func(t string) string { return t }
	}
	if slices.ContainsFunc(lookTools, func(p string) bool { return strings.HasPrefix(name, Name(p)) }) {
		return func(t string) string { return redact.Text(t, exact) }
	}
	return exact
}

// finish runs one call of the tool name, served so: it refuses a tool that
// reads once the session's turn is marked wrap_up, hides the secrets in the
// result through hider, cuts a result whose JSON passes maxResultBytes, and records the call's size in the turn's
// tools.jsonl when a turn is marked.
func (s *Server) finish(name string, run func() (any, error)) (*mcp.CallToolResult, any, error) {
	turn, err := s.folder.Current(s.session)
	marked := err == nil
	record := func(sent, full int, failed bool) {
		if marked {
			s.folder.AppendToolCall(turn.N, operator.ToolCall{At: time.Now().UTC(), Tool: name, Bytes: sent, FullBytes: full, Error: failed})
		}
	}
	if marked && turn.WrapUp && !slices.ContainsFunc(wrapUpTools, func(t string) bool { return Name(t) == name }) {
		record(len(wrapUpText), len(wrapUpText), true)
		return nil, nil, errors.New(wrapUpText)
	}
	hide := s.hider(name)
	out, err := run()
	if err != nil {
		msg := hide(err.Error())
		record(len(msg), len(msg), true)
		return nil, nil, errors.New(msg)
	}
	b, err := json.Marshal(out)
	if err != nil {
		record(0, 0, true)
		return nil, nil, err
	}
	b = hideJSON(b, hide)
	if len(b) <= maxResultBytes {
		record(len(b), len(b), false)
		return nil, json.RawMessage(b), nil
	}
	short := text.ClipBytes(string(b), maxResultBytes-256, text.CutBytes) + cutResult
	record(len(short), len(b), false)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: short}}}, nil, nil
}

// hideJSON is the JSON text b with the secrets in each string value hidden
// by hide. Object keys are left as they are. Each
// string is hidden whole, before the result is cut, so no cut splits a
// secret.
func hideJSON(b []byte, hide func(string) string) []byte {
	var out bytes.Buffer
	last := 0
	for i := 0; i < len(b); i++ {
		if b[i] != '"' {
			continue
		}
		start, end := i, stringEnd(b, i)
		i = end - 1
		if isKey(b, end) {
			continue
		}
		var s string
		if json.Unmarshal(b[start:end], &s) != nil {
			continue
		}
		hidden := hide(s)
		if hidden == s {
			continue
		}
		enc, err := json.Marshal(hidden)
		if err != nil {
			continue
		}
		out.Write(b[last:start])
		out.Write(enc)
		last = end
	}
	if last == 0 {
		return b
	}
	out.Write(b[last:])
	return out.Bytes()
}

// stringEnd is the index just past the JSON string that starts at b[start].
func stringEnd(b []byte, start int) int {
	for j := start + 1; j < len(b); j++ {
		switch b[j] {
		case '\\':
			j++
		case '"':
			return j + 1
		}
	}
	return len(b)
}

// isKey says the JSON string that ends before b[end] is an object's key.
func isKey(b []byte, end int) bool {
	for ; end < len(b); end++ {
		switch b[end] {
		case ' ', '\t', '\n', '\r':
		case ':':
			return true
		default:
			return false
		}
	}
	return false
}

// Register adds the server's tools to m.
func (s *Server) Register(m *mcp.Server) {
	all := slices.Concat(s.runTools(), s.progressTools(), s.logTools(), s.fsTools(), s.osTools())
	if s.git {
		all = append(all, s.gitTools()...)
	}
	all = append(all, s.sessionTools()...)
	all = append(all, s.ownTools()...)
	all = append(all, s.statusTools()...)
	all = append(all, s.reportTools()...)
	all = append(all, s.proposeTools()...)
	all = append(all, s.commandTools()...)
	for _, t := range all {
		t.add(s, m, Name(t.name), describe(t.name, t.desc))
	}
}
