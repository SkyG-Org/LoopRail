// Package optools is the operator's tools, as docs/guide/operator.md lists them, which the hidden
// command looprail operator-tools serves over MCP for one run folder. The
// server runs in a process of its own and knows the run only through its
// folder: read tools read the run folder and the run's working folder, own
// tools write only inside the operator folder, and propose tools record
// something for a person to see. Every effect of an own or propose tool is
// a journal entry of the turn in progress, which the run's process reads.
//
// No tool runs a shell, changes the working folder or writes outside the
// operator folder. The git tools run git with fixed arguments, and only
// those that change nothing.
package optools

import (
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

	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/scripting"
)

// Server is the operator's tools for one run folder.
type Server struct {
	runDir string
	// project is the run's working folder, as its record names it, "" when
	// it names none.
	project string
	folder  *operator.Folder
	// session is the operator session the server serves, as SessionEnv
	// names it, whose turn marker its tools read.
	session string
	// git says the working folder is a git repository, so the git tools are
	// served.
	git bool
	// mu keeps the own and propose tools one at a time, so a check on what
	// the turn did and the write after it are not split by another call.
	mu sync.Mutex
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
	folder.HideWith(kinds.HideEnv(operator.SecretNames(os.Getenv(operator.SecretsEnv))))
	st, err := rundir.Read(abs)
	if err != nil {
		return nil, fmt.Errorf("run record: %w", err)
	}
	s := &Server{runDir: abs, folder: folder, session: os.Getenv(operator.SessionEnv)}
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

// The names of the tools, as docs/guide/operator.md gives them, with notes.title, which
// sets the run's title the fronts show. A harness refuses a dot in a tool
// name, so the server writes each with an underscore in its place: see
// Name.
var (
	readTools = []string{
		"run.status", "run.events", "run.question", "run.capacity", "run.inputs", "run.outputs", "run.file", "run.brief",
		"log.read", "log.search", "log.summary", "log.fix",
		"repo.list", "repo.read",
	}
	gitTools   = []string{"repo.git_status", "repo.git_log", "repo.git_diff"}
	afterTools = []string{
		"session.transcript",
		"notes.read", "notes.write", "notes.title",
		"script.write", "script.run", "script.list",
		"propose.answer", "propose.value", "propose.fix_step", "propose.loop_change",
		"request_access", "give_up", "respond",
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

// describe ends a tool's description with the name docs/guide/operator.md gives it, when
// the server writes it differently.
func describe(lrpName, desc string) string {
	if Name(lrpName) == lrpName {
		return desc
	}
	return fmt.Sprintf("%s This is the tool %s; a harness refuses a dot in a tool name, so every dot in an operator tool's name is written _.", desc, lrpName)
}

// tool is one tool: its name in docs/guide/operator.md and how it is added to a server.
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
// token budget: those that end it, propose or note. Every other tool
// answers wrapUpText.
var wrapUpTools = []string{"respond", "give_up", "propose.value", "propose.answer", "propose.fix_step", "request_access", "notes.write"}

// wrapUpText is the error of a closed tool once the turn passed 3/4 of its
// token budget.
const wrapUpText = "the turn is nearly out of its token budget, so this tool is closed for the rest of the turn: call respond now with what you found (propose_value in a proposal turn), or give_up"

// finish runs one call of the tool name, served so: it refuses a tool that
// reads once the session's turn is marked wrap_up, cuts a result whose JSON
// passes maxResultBytes, and records the call's size in the turn's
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
	out, err := run()
	if err != nil {
		record(len(err.Error()), len(err.Error()), true)
		return nil, nil, err
	}
	b, err := json.Marshal(out)
	if err != nil {
		record(0, 0, true)
		return nil, nil, err
	}
	if len(b) <= maxResultBytes {
		record(len(b), len(b), false)
		return nil, json.RawMessage(b), nil
	}
	text := cut(string(b), maxResultBytes-256) + cutResult
	record(len(text), len(b), false)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

// Register adds the server's tools to m.
func (s *Server) Register(m *mcp.Server) {
	all := slices.Concat(s.runTools(), s.logTools(), s.repoTools())
	if s.git {
		all = append(all, s.gitTools()...)
	}
	all = append(all, s.sessionTools()...)
	all = append(all, s.ownTools()...)
	all = append(all, s.proposeTools()...)
	for _, t := range all {
		t.add(s, m, Name(t.name), describe(t.name, t.desc))
	}
}
