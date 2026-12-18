// Package harness drives an agent harness over the Agent Client Protocol:
// it spawns the harness, opens a session, applies the model through the
// session's config options and runs one prompt turn. It also starts a
// harness to sign it in, with the methods it advertises, and tells a
// refusal for want of a sign-in apart from other errors.
package harness

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/procgroup"
)

const (
	closeWait = 5 * time.Second
	killWait  = 5 * time.Second
)

// Spec says which harness to start and how.
type Spec struct {
	// Command is the argument vector to spawn.
	Command []string
	Model   string
	// Config holds session config options to set after the model, by
	// option id: a value of a select option, or true or false for a boolean
	// one.
	Config map[string]string
	// Cwd is where the harness runs and the session's directory. Empty means
	// the current directory.
	Cwd string
	Env []string
	// Stderr receives the harness's own output.
	Stderr io.Writer
	// ReadOnly allows only tool calls of kind read, search, fetch and think,
	// the harness's own read tools and the tools that change nothing outside
	// the session, as callShape.may says, and refuses file writes through the
	// client. Without Commands, claude-agent-acp is not offered the tools
	// that run commands or edit files at all.
	ReadOnly bool
	// Commands lets a ReadOnly session run commands too.
	Commands bool
	// ServerTools lets a ReadOnly session call the tools of these MCP
	// servers, by their names in MCPServers.
	ServerTools []string
	// Override asks a person whether a ReadOnly session may make a call it
	// would refuse. Nil refuses it.
	Override func(context.Context, RefusedCall) (Allowance, error)
	// Instead says what a ReadOnly session may use instead of a call it is
	// refused, added to the refusal's Why. "" or nil adds nothing.
	Instead func(RefusedCall) string
	// Redact rewrites the text of each file the harness reads through the
	// client. Nil returns it as it is.
	Redact func(string) string
	// OnContext hears each size of the running turn's context the harness
	// reports, in tokens: used, and size, the whole window, 0 when the
	// harness does not say.
	OnContext func(used, size int)
	// OnCompaction hears each compaction of the context, as it starts and as
	// it ends, also one the harness makes between turns. A sharp fall of the
	// context that no compaction the harness reported covers is taken to be
	// a compaction of its own.
	// One that sends a compaction's figures after its end, as claude-agent-acp
	// does, has its end heard with no figures, then a report with Update set
	// and the same ID, which replaces that end.
	OnCompaction func(Compaction)
	// OnChange hears what each tool call that changed or read files did,
	// once it completed.
	OnChange func(Change)
	// OnThought hears each chunk of the agent's thinking, as it streams.
	OnThought func(string)
	// OnMessage hears each chunk of what the agent says, as it streams.
	OnMessage func(string)
	// OnTool hears each tool call as it starts and as it ends, and OnFile
	// each file a finished call wrote or read. Their Line and Text are what
	// a live view shows.
	OnTool func(ToolEvent)
	OnFile func(FileEvent)
	// MCPServers are the stdio MCP servers the session gets.
	MCPServers []MCPServer
	// Reports names the servers of MCPServers that report each end of a
	// call of theirs through Session.Answered. The count of the same failing
	// call made again counts their calls from there alone, and not as the
	// harness shows them: a harness can show a failed call as completed, or
	// send no arguments for it.
	Reports []string
	// Load is the id of an earlier session to continue with session/load,
	// "" for a new one. When the harness does not offer session/load, or
	// the load fails, the session opens with session/new, and
	// Session.NotLoaded says why.
	Load string
	// IdleLimit is how long the turn may wait for its background tasks with
	// no update before it fails. Zero waits without limit.
	IdleLimit time.Duration
	// Final reports whether a last message ends the turn once nothing is
	// live. When it does not, the turn waits a moment for a background task
	// the harness has yet to report. Nil takes every message as final.
	Final func(text string) bool
	// Grace is how long the turn waits for an autonomous turn after a
	// background task ends, or for a task to be reported once nothing is
	// live: from the prompt's end, or from the last time something was.
	// Zero is bgtask.DefaultGrace.
	Grace time.Duration
	// Quiet is how long an autonomous turn the harness does not announce may
	// go silent before it is taken to have ended. Zero is bgtask.DefaultQuiet.
	Quiet time.Duration
	// OnWaiting hears what the turn waits for, as bgtask.Tracker.Waiting
	// says it, each time it changes after session/prompt returned, and ""
	// once the wait ends.
	OnWaiting func(string)
	// OnTask hears each background task update.
	OnTask func(bgtask.Update)
	// AuthOnly starts the harness to sign it in: initialize tells it the
	// client runs terminal sign-ins, and no session is opened. Its
	// AuthMethods then hold every method it offers.
	AuthOnly bool
	// wire hears every byte the harness writes to stdout, as it comes, for
	// the contract tests to name what a harness sent.
	wire io.Writer
}

// MCPServer is a stdio MCP server the harness starts for the session, with
// Env on top of what the harness gives it.
type MCPServer struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// SelfServer is the MCP server name that looprail itself serves, started by
// self, the command that starts looprail, with args after any arguments
// self holds.
func SelfServer(name string, self []string, args ...string) MCPServer {
	return MCPServer{Name: name, Command: self[0], Args: append(slices.Clone(self[1:]), args...)}
}

// Self is self, the command that starts looprail, or the path of the
// running binary when self is empty.
func Self(self []string) ([]string, error) {
	if len(self) > 0 {
		return self, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return []string{exe}, nil
}

// harnessEnv is the environment Start gives the harness: spec.Env, or the
// process's own when it is nil, with what claudeEnv adds, and for codex-acp
// the MCP servers, as codexEnv says.
func harnessEnv(spec Spec) ([]string, error) {
	env := claudeEnv(spec.Command, spec.Env)
	if !isCodex(spec.Command) || len(spec.MCPServers) == 0 {
		return env, nil
	}
	if env == nil {
		env = os.Environ()
	}
	return codexEnv(env, spec.MCPServers)
}

// mcpServers are the MCP servers session/new gives the harness: none for
// codex-acp, which gets them in its environment, as codexEnv says.
func (s *Session) mcpServers() []acp.McpServer {
	out := []acp.McpServer{}
	if isCodex(s.spec.Command) {
		return out
	}
	for _, m := range s.spec.MCPServers {
		env := []acp.EnvVariable{}
		for _, k := range slices.Sorted(maps.Keys(m.Env)) {
			env = append(env, acp.EnvVariable{Name: k, Value: m.Env[k]})
		}
		out = append(out, acp.McpServer{Stdio: &acp.McpServerStdio{Name: m.Name, Command: m.Command, Args: append([]string{}, m.Args...), Env: env}})
	}
	return out
}

// RefusedCall is a tool call a gate may not make: its title, its kind,
// "none" when the harness gave none, the tool's own name when the harness
// sent one, and the command a call of kind execute runs.
type RefusedCall struct {
	Tool    string
	Kind    string
	Name    string
	Command string
}

// Allowance is what a person decided about a refused call.
type Allowance int

const (
	Refuse Allowance = iota
	// AllowOnce allows this one call.
	AllowOnce
	// AllowKind allows this call and every later one of its kind in the session.
	AllowKind
)

// LimitedError is a usage or rate limit refusal, or a 4xx or 5xx API error,
// which is its own outcome.
type LimitedError struct {
	Msg string
}

func (e *LimitedError) Error() string {
	return "the harness hit a usage limit or an API error: " + e.Msg
}

// PermissionError is a permission the session asked for and did not get, once
// it asked for more calls it may not make than a turn lets it go on after.
// Calls holds every call it was refused until then.
type PermissionError struct {
	Tool  string
	Why   string
	Calls []Refusal
}

func (e *PermissionError) Error() string {
	return fmt.Sprintf("permission refused for %s: %s", e.Tool, e.Why)
}

// Usage is what the harness reported a turn used. The figures are a lower
// bound: a harness may leave work out of them. Unknown is set for a turn that
// was cut off, whose spend the harness did not report: the figures leave that
// turn out.
type Usage struct {
	InputTokens  int  `json:"input_tokens"`
	OutputTokens int  `json:"output_tokens"`
	TotalTokens  int  `json:"total_tokens"`
	CachedRead   int  `json:"cached_read_tokens,omitempty"`
	CachedWrite  int  `json:"cached_write_tokens,omitempty"`
	Thought      int  `json:"thought_tokens,omitempty"`
	ContextUsed  int  `json:"context_used,omitempty"`
	LowerBound   bool `json:"lower_bound"`
	Unknown      bool `json:"unknown,omitempty"`
}

// Add is the usage of two turns of one session together.
func (u Usage) Add(v Usage) Usage {
	return Usage{
		InputTokens: u.InputTokens + v.InputTokens, OutputTokens: u.OutputTokens + v.OutputTokens, TotalTokens: u.TotalTokens + v.TotalTokens,
		CachedRead: u.CachedRead + v.CachedRead, CachedWrite: u.CachedWrite + v.CachedWrite, Thought: u.Thought + v.Thought,
		ContextUsed: v.ContextUsed, LowerBound: u.LowerBound || v.LowerBound, Unknown: u.Unknown || v.Unknown,
	}
}

// Turn is the end of one prompt turn.
type Turn struct {
	// Text is the last assistant message.
	Text  string
	Stop  acp.StopReason
	Usage Usage
	// Refused is the calls the session was refused in the turn, in the order
	// it asked for them. The agent saw each as a failed call and went on.
	Refused []Refusal
	// Abandoned is the background tasks still live when the turn, its last
	// message Final, went IdleLimit with no update, the agent's own
	// autonomous turn among them: looprail stopped them, or tried to, and no
	// later turn waits for them. Text is then that Final
	// message, not what the agent said of the stop.
	Abandoned []bgtask.Task
}

// Refusal is a call the session asked for and may not make.
type Refusal struct {
	// Tool names the call, as the harness announced it.
	Tool string
	// Why says what the session may do instead.
	Why string
	// Ran is set when the call ran although it was rejected.
	Ran bool
}

// Session is a started harness with one open session.
type Session struct {
	spec   Spec
	cmd    *exec.Cmd
	group  *procgroup.Group
	stdin  io.WriteCloser
	conn   *acp.ClientSideConnection
	id     acp.SessionId
	client *client
	stderr *lockedWriter
	exited chan struct{}
	// async is set when the harness advertised the AIR asyncTasks
	// capability.
	async bool
	// dropStops holds a channel for each stop of a dropped turn still
	// going, closed when it is done. dropMu also orders a stop's choice to
	// cancel the turn against the next prompt's start, as stopDropped says.
	dropMu    sync.Mutex
	dropStops []chan struct{}
	// Agent and Version are the name and version the harness gave in
	// initialize.
	Agent   string
	Version string
	// Protocol is the ACP version the harness agreed to in initialize.
	Protocol int
	// AuthMethods are the ways to sign in the harness advertised in
	// initialize; its terminal ones only on a session Spec.AuthOnly
	// started. CanLogout says it advertised logout.
	AuthMethods []AuthMethod
	CanLogout   bool
	// Models are what the session's model option offers, and DefaultModel
	// the one it held before any was applied. Both are empty when the
	// harness has no model option.
	Models       []Model
	DefaultModel string
	// notLoaded is why the session Spec.Load named was not continued.
	notLoaded string
}

// ID is the session's ACP id.
func (s *Session) ID() string { return string(s.id) }

// NotLoaded says why the session Spec.Load named was not continued, and is
// empty when it was, or when the spec named none.
func (s *Session) NotLoaded() string { return s.notLoaded }

// Model is one value of a session's model option.
type Model struct {
	ID   string
	Name string
}

// Start spawns the harness, initializes it, opens a session in the spec's
// directory and applies the model. A model that is not offered, or not
// applied, is an error naming the model. A harness that refuses the
// session for want of a sign-in fails with an AuthRequiredError. With
// Spec.AuthOnly it opens no session.
func Start(ctx context.Context, spec Spec) (*Session, error) {
	if len(spec.Command) == 0 {
		return nil, errors.New("the agent has no command")
	}
	cwd, err := filepath.Abs(cmp.Or(spec.Cwd, "."))
	if err != nil {
		return nil, err
	}
	stderr := &lockedWriter{w: cmp.Or[io.Writer](spec.Stderr, io.Discard)}
	env, err := harnessEnv(spec)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(spec.Command[0], spec.Command[1:]...)
	cmd.Dir, cmd.Env, cmd.Stderr = cwd, env, stderr
	cmd.WaitDelay = killWait
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	group, err := procgroup.New()
	if err != nil {
		return nil, err
	}
	group.Join(cmd)
	if err := cmd.Start(); err != nil {
		group.Release()
		return nil, fmt.Errorf("starting %s: %w", spec.Command[0], err)
	}
	c := &client{readOnly: spec.ReadOnly, commands: spec.Commands, serverTools: spec.ServerTools, servers: serverNames(spec.MCPServers), reports: spec.Reports, override: spec.Override, instead: spec.Instead, redact: spec.Redact,
		explains: IsClaude("", spec.Command), heard: make(chan struct{}), onContext: spec.OnContext, onCompaction: spec.OnCompaction, onThought: spec.OnThought, onMessage: spec.OnMessage, onTool: spec.OnTool, onFile: spec.OnFile, onChange: spec.OnChange, calls: map[acp.ToolCallId]*toolCall{},
		onWaiting: spec.OnWaiting, onTask: spec.OnTask, allowed: map[string]bool{}, permitted: map[acp.ToolCallId]bool{}, log: stderr, banned: map[acp.ToolCallId]bool{},
		applied: make(chan struct{}, 1)}
	s := &Session{spec: spec, cmd: cmd, group: group, stdin: stdin, stderr: stderr, client: c, exited: make(chan struct{})}
	c.tasks = bgtask.New(bgtask.WithGrace(s.grace()), bgtask.WithQuiet(cmp.Or(spec.Quiet, bgtask.DefaultQuiet)))
	c.onDropped = s.stopDropped
	go func() {
		cmd.Wait()
		close(s.exited)
	}()
	var out io.Reader = stdout
	if spec.wire != nil {
		out = io.TeeReader(stdout, spec.wire)
	}
	gate := &gatedReader{r: newUpdateFilter(out), open: make(chan struct{})}
	s.conn = acp.NewClientSideConnection(s.client, stdin, gate)
	s.conn.SetLogger(slog.New(slog.NewTextHandler(stderr, nil)))
	close(gate.open)
	if stage, err := s.open(ctx, cwd); err != nil {
		s.Close()
		return nil, &StartError{Stage: stage, Agent: s.Agent, Version: s.Version, Protocol: s.Protocol, Err: err}
	}
	return s, nil
}

// StartError is why Start failed: the stage that failed, "initialize",
// "session/new", "model" or "config", and what initialize had agreed by
// then, which is empty when initialize failed.
type StartError struct {
	Stage    string
	Agent    string
	Version  string
	Protocol int
	Err      error
}

func (e *StartError) Error() string { return e.Err.Error() }

func (e *StartError) Unwrap() error { return e.Err }

// call runs one request, and fails it when the harness exits first.
func call[T any](ctx context.Context, s *Session, what string, f func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-s.exited:
			cancel()
		case <-ctx.Done():
		}
	}()
	v, err := f(ctx)
	if err == nil {
		return v, nil
	}
	select {
	case <-s.conn.Done():
		select {
		case <-s.exited:
			return v, fmt.Errorf("%s: the harness exited (%v)", what, s.cmd.ProcessState)
		case <-time.After(closeWait):
			return v, fmt.Errorf("%s: the harness closed its connection", what)
		}
	case <-s.exited:
		return v, fmt.Errorf("%s: the harness exited (%v)", what, s.cmd.ProcessState)
	default:
	}
	return v, fmt.Errorf("%s: %w", what, err)
}

func (s *Session) open(ctx context.Context, cwd string) (string, error) {
	caps := acp.ClientCapabilities{
		Fs:   acp.FileSystemCapabilities{ReadTextFile: true, WriteTextFile: !s.spec.ReadOnly},
		Meta: bgtask.ClientMeta(nil),
	}
	if s.spec.AuthOnly {
		caps.Auth.Terminal = true
	}
	init, err := call(ctx, s, "initialize", func(ctx context.Context) (acp.InitializeResponse, error) {
		return s.conn.Initialize(ctx, acp.InitializeRequest{
			ProtocolVersion:    acp.ProtocolVersionNumber,
			ClientCapabilities: caps,
			ClientInfo:         &acp.Implementation{Name: "looprail", Version: "1"},
		})
	})
	if err != nil {
		return "initialize", err
	}
	if init.AgentInfo != nil {
		s.Agent, s.Version = init.AgentInfo.Name, init.AgentInfo.Version
	}
	s.Protocol = int(init.ProtocolVersion)
	s.async = bgtask.Advertised(init.Meta)
	s.AuthMethods = authMethods(init.AuthMethods)
	s.CanLogout = init.AgentCapabilities.Auth.Logout != nil
	if s.spec.AuthOnly {
		return "", nil
	}
	options, loaded := s.load(ctx, cwd, init.AgentCapabilities.LoadSession)
	if !loaded {
		sess, err := call(ctx, s, "session/new", func(ctx context.Context) (acp.NewSessionResponse, error) {
			return s.conn.NewSession(ctx, acp.NewSessionRequest{Cwd: cwd, McpServers: s.mcpServers(), Meta: claudeSessionMeta(s.spec)})
		})
		if err != nil {
			return "session/new", authRequired(err)
		}
		s.id, options = sess.SessionId, sess.ConfigOptions
	}
	if opt := modelOption(options); opt != nil {
		s.Models, s.DefaultModel = models(opt), string(opt.CurrentValue)
	}
	if s.spec.Model != "" {
		if options, err = s.setModel(ctx, options); err != nil {
			return "model", err
		}
	}
	return "config", s.setConfig(ctx, claudeConfig(s.spec, options), options)
}

// load continues the session Spec.Load names, when the harness offers
// session/load, and reports whether it did, else why in notLoaded. The
// history the harness replays reaches none of the spec's hooks.
func (s *Session) load(ctx context.Context, cwd string, offered bool) ([]acp.SessionConfigOption, bool) {
	if s.spec.Load == "" {
		return nil, false
	}
	if !offered {
		s.notLoaded = "the harness does not offer session/load"
		return nil, false
	}
	s.client.replaying.Store(true)
	defer s.client.replaying.Store(false)
	resp, err := call(ctx, s, "session/load", func(ctx context.Context) (acp.LoadSessionResponse, error) {
		return s.conn.LoadSession(ctx, acp.LoadSessionRequest{SessionId: acp.SessionId(s.spec.Load), Cwd: cwd, McpServers: s.mcpServers(), Meta: claudeSessionMeta(s.spec)})
	})
	var re *acp.RequestError
	switch {
	case errors.As(err, &re):
		s.notLoaded = "session/load: " + re.Message
		return nil, false
	case err != nil:
		s.notLoaded = err.Error()
		return nil, false
	}
	s.id = acp.SessionId(s.spec.Load)
	return resp.ConfigOptions, true
}

// ConfigNotOfferedError is the error of a config option, or a value of one,
// the session does not offer.
type ConfigNotOfferedError struct {
	Option  string
	Value   string
	Offered []string
}

func (e *ConfigNotOfferedError) Error() string {
	if e.Value == "" {
		return fmt.Sprintf("config option %s is not offered; the session offers %s", e.Option, orNone(e.Offered))
	}
	return fmt.Sprintf("config %s=%s is not offered; the option takes %s", e.Option, e.Value, orNone(e.Offered))
}

func orNone(values []string) string {
	if len(values) == 0 {
		return "none"
	}
	return strings.Join(values, ", ")
}

func (s *Session) setConfig(ctx context.Context, config map[string]string, options []acp.SessionConfigOption) error {
	for _, id := range slices.Sorted(maps.Keys(config)) {
		value := config[id]
		req, err := configRequest(s.id, options, id, value)
		if err != nil {
			return err
		}
		resp, err := call(ctx, s, "session/set_config_option", func(ctx context.Context) (acp.SetSessionConfigOptionResponse, error) {
			return s.conn.SetSessionConfigOption(ctx, req)
		})
		if err != nil {
			return fmt.Errorf("config %s=%s: %w", id, value, err)
		}
		if resp.ConfigOptions != nil {
			options = resp.ConfigOptions
		}
	}
	return nil
}

func configRequest(session acp.SessionId, options []acp.SessionConfigOption, id, value string) (acp.SetSessionConfigOptionRequest, error) {
	var ids []string
	for _, o := range options {
		switch {
		case o.Select != nil && string(o.Select.Id) == id:
			values := optionValues(o.Select)
			if !slices.Contains(values, value) {
				return acp.SetSessionConfigOptionRequest{}, &ConfigNotOfferedError{Option: id, Value: value, Offered: values}
			}
			return acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
				SessionId: session, ConfigId: o.Select.Id, Value: acp.SessionConfigValueId(value),
			}}, nil
		case o.Boolean != nil && string(o.Boolean.Id) == id:
			if value != "true" && value != "false" {
				return acp.SetSessionConfigOptionRequest{}, &ConfigNotOfferedError{Option: id, Value: value, Offered: []string{"true", "false"}}
			}
			return acp.SetSessionConfigOptionRequest{Boolean: &acp.SetSessionConfigOptionBoolean{
				SessionId: session, ConfigId: o.Boolean.Id, Type: "boolean", Value: value == "true",
			}}, nil
		case o.Select != nil:
			ids = append(ids, string(o.Select.Id))
		case o.Boolean != nil:
			ids = append(ids, string(o.Boolean.Id))
		}
	}
	return acp.SetSessionConfigOptionRequest{}, &ConfigNotOfferedError{Option: id, Offered: ids}
}

// ModelNotOfferedError is the error of a model the harness does not offer.
type ModelNotOfferedError struct {
	Model   string
	Offered []string
}

func (e *ModelNotOfferedError) Error() string {
	return fmt.Sprintf("model %s is not offered; the harness offers %s", e.Model, strings.Join(e.Offered, ", "))
}

func (s *Session) setModel(ctx context.Context, options []acp.SessionConfigOption) ([]acp.SessionConfigOption, error) {
	model := s.spec.Model
	opt := modelOption(options)
	if opt == nil {
		return nil, fmt.Errorf("model %s: the harness offers no model option in its session configOptions", model)
	}
	values := optionValues(opt)
	if !slices.Contains(values, model) {
		return nil, &ModelNotOfferedError{Model: model, Offered: values}
	}
	resp, err := call(ctx, s, "session/set_config_option", func(ctx context.Context) (acp.SetSessionConfigOptionResponse, error) {
		return s.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: s.id, ConfigId: opt.Id, Value: acp.SessionConfigValueId(model),
		}})
	})
	if err != nil {
		return nil, fmt.Errorf("model %s: %w", model, err)
	}
	after := modelOption(resp.ConfigOptions)
	if after == nil || string(after.CurrentValue) != model {
		current := "nothing"
		if after != nil {
			current = string(after.CurrentValue)
		}
		return nil, fmt.Errorf("model %s was not applied; the session's model is %s", model, current)
	}
	return resp.ConfigOptions, nil
}

func modelOption(options []acp.SessionConfigOption) *acp.SessionConfigOptionSelect {
	for _, o := range options {
		if o.Select != nil && o.Select.Category != nil && *o.Select.Category == acp.SessionConfigOptionCategoryModel {
			return o.Select
		}
	}
	for _, o := range options {
		if o.Select != nil && o.Select.Id == "model" {
			return o.Select
		}
	}
	return nil
}

func models(o *acp.SessionConfigOptionSelect) []Model {
	var out []Model
	add := func(v acp.SessionConfigSelectOption) {
		out = append(out, Model{ID: string(v.Value), Name: v.Name})
	}
	if u := o.Options.Ungrouped; u != nil {
		for _, v := range *u {
			add(v)
		}
	}
	if g := o.Options.Grouped; g != nil {
		for _, group := range *g {
			for _, v := range group.Options {
				add(v)
			}
		}
	}
	return out
}

func optionValues(o *acp.SessionConfigOptionSelect) []string {
	var out []string
	for _, m := range models(o) {
		out = append(out, m.ID)
	}
	return out
}

// limitKinds are the errorKind values claude-agent-acp puts in an error's
// data for a rate limit, an overloaded API or an account with no quota left.
var limitKinds = []string{"rate_limit", "overloaded", "billing_error", "account_on_hold"}

// limitText matches the start of a usage limit message: the phrasings
// claude-agent-acp's SDK uses (USAGE_LIMIT_ERROR_PREFIXES), Claude Code's
// own message for an API error it gave up retrying with a 429 or a 529, and a
// few plain ones. It is anchored, so an error that merely mentions a 429 or a
// quota is still a crash.
var limitText = regexp.MustCompile(`(?i)^(internal error: )?(you've hit your|you've reached your|you're out of usage|your org is out of usage|(claude ai )?usage limit (reached|exceeded)|rate limit(ed| reached| exceeded)|too many requests|api error: (429|529) )`)

// isLimitText reports whether text, a reply or the message of an error,
// starts its last line as a usage or rate limit refusal does.
func isLimitText(text string) bool {
	return limitText.MatchString(strings.TrimSpace(lastLine(text)))
}

// apiStatusText matches the API status at the start of Claude Code's message
// for an API error, as in API Error: 500.
var apiStatusText = regexp.MustCompile(`(?i)^(internal error: )?api error: (\d{3})\b`)

// apiStatus returns the provider's HTTP status that a harness error carries:
// the status in its data, as cmd acp sends it, or else the one at the start
// of its message, as Claude Code writes it. It is 0 when there is none.
func apiStatus(re *acp.RequestError) int {
	if data, ok := re.Data.(map[string]any); ok {
		if s, ok := data["status"].(float64); ok && s == float64(int(s)) {
			return int(s)
		}
	}
	if m := apiStatusText.FindStringSubmatch(strings.TrimSpace(re.Message)); m != nil {
		n, _ := strconv.Atoi(m[2])
		return n
	}
	return 0
}

// isLimitError reports whether a prompt's error means the row's provider
// refused it: a 4xx or 5xx API status, whatever the message says, or a usage
// limit refusal. Only an error the harness sent counts. With no status, its
// errorKind decides when it has one, and otherwise its message.
func isLimitError(err error) bool {
	var re *acp.RequestError
	if !errors.As(err, &re) {
		return false
	}
	if s := apiStatus(re); s >= 400 && s <= 599 {
		return true
	}
	if data, ok := re.Data.(map[string]any); ok {
		if kind, ok := data["errorKind"].(string); ok {
			return slices.Contains(limitKinds, kind)
		}
	}
	return isLimitText(re.Message)
}

// Prompt runs one turn and returns its last assistant message. When
// session/prompt ends with end_turn while a background task or an
// autonomous turn is live, the turn goes on until nothing is, and the last
// autonomous turn's message is the last message; a wait that goes
// IdleLimit with no update is a bgtask.IdleError, unless the last message is
// Final: then the tasks still live are stopped, forgotten and in Abandoned.
// A permission the session is refused fails that call and lets the agent go
// on, and the turn's Refused lists them. An agent that asks for more than
// gateRefusals refused calls ends the turn with a PermissionError, and one
// that makes the same failing call RepeatLimit times in a row ends it with a
// RepeatError. A usage
// limit is a LimitedError, also when the turn ends with end_turn and its last
// line is a limit notice.
func (s *Session) Prompt(ctx context.Context, text string) (Turn, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	s.client.begin(s.id, func(err error) { cancel(err) })
	s.promptStarted(ctx)
	resp, err := call(ctx, s, "session/prompt", func(ctx context.Context) (acp.PromptResponse, error) {
		return s.conn.Prompt(ctx, acp.PromptRequest{SessionId: s.id, Prompt: []acp.ContentBlock{acp.TextBlock(text)}})
	})
	s.client.tasks.PromptEnded()
	var abandoned *abandonment
	if err == nil && resp.StopReason == acp.StopReasonEndTurn && context.Cause(ctx) == nil && !isLimitText(s.client.lastText()) {
		abandoned, err = s.waitTasks(ctx)
	}
	turn := s.client.end()
	if abandoned != nil {
		turn.Abandoned, turn.Text = abandoned.tasks, abandoned.text
	}
	if resp.Usage != nil {
		turn.Usage = Usage{
			InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens, TotalTokens: resp.Usage.TotalTokens,
			CachedRead: deref(resp.Usage.CachedReadTokens), CachedWrite: deref(resp.Usage.CachedWriteTokens), Thought: deref(resp.Usage.ThoughtTokens),
			ContextUsed: turn.Usage.ContextUsed,
		}
	}
	turn.Usage.LowerBound = true
	turn.Stop = resp.StopReason
	// A cancelled turn's usage is never reported: the SDK drops the response
	// once the context ends, and the harnesses answer session/cancel with no
	// usage or with zeros.
	cutOff := context.Cause(ctx) != nil || resp.StopReason == acp.StopReasonCancelled
	if cutOff && turn.Usage.InputTokens == 0 && turn.Usage.OutputTokens == 0 {
		turn.Usage.Unknown = true
	}
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return turn, cause
	}
	if err != nil {
		if isLimitError(err) {
			return turn, &LimitedError{Msg: err.Error()}
		}
		return turn, authRequired(err)
	}
	if turn.Stop == acp.StopReasonRefusal {
		return turn, errors.New("the harness refused the prompt")
	}
	if isLimitText(turn.Text) {
		return turn, &LimitedError{Msg: string(turn.Stop) + ": " + lastLine(turn.Text)}
	}
	if turn.Stop == acp.StopReasonEndTurn {
		return turn, nil
	}
	return turn, fmt.Errorf("the turn ended with %s, not end_turn", turn.Stop)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// Exited reports whether the harness process has exited.
func (s *Session) Exited() bool {
	select {
	case <-s.exited:
		return true
	default:
		return false
	}
}

// SetIdleLimit changes Spec.IdleLimit for the turns to come, for a session
// that serves more than one step.
func (s *Session) SetIdleLimit(d time.Duration) {
	s.spec.IdleLimit = d
}

// Close ends the session and stops the harness: it closes stdin, waits a
// moment for the harness to exit, then kills its process group.
func (s *Session) Close() error {
	s.stdin.Close()
	select {
	case <-s.exited:
	case <-time.After(closeWait):
		s.group.Kill()
		<-s.exited
	}
	s.group.Release()
	s.waitDropped(context.Background())
	return s.stderr.Close()
}

// Kill ends the session at once: it kills the harness's process group with
// no wait for the harness to exit by itself, for a run a person killed.
func (s *Session) Kill() error {
	s.stdin.Close()
	s.group.Kill()
	<-s.exited
	s.group.Release()
	s.waitDropped(context.Background())
	return s.stderr.Close()
}

// client answers what the harness asks of looprail during a turn.
type client struct {
	readOnly    bool
	commands    bool
	serverTools []string
	override    func(context.Context, RefusedCall) (Allowance, error)
	instead     func(RefusedCall) string
	redact      func(string) string
	// explains is set for a harness that gives its model the message of an
	// error answering a permission request, as claude-agent-acp does: a
	// refusal is answered so, and the agent reads why. Any other harness
	// gets the reject option, as an error can end its turn.
	explains  bool
	onContext func(used, size int)
	// onCompaction hears each compaction, which log hears too.
	onCompaction func(Compaction)
	onChange     func(Change)
	onThought    func(string)
	onTool       func(ToolEvent)
	onFile       func(FileEvent)
	onMessage    func(string)
	onWaiting    func(string)
	onTask       func(bgtask.Update)
	// onDropped hears the autonomous turns the agent starts after a turn
	// abandoned its tasks, which it still runs.
	onDropped func([]bgtask.Task)
	// ends holds, by task id, a channel closed when the harness reports
	// that task ended.
	ends map[string]chan struct{}
	// log hears each call a gate was refused.
	log   io.Writer
	tasks *bgtask.Tracker
	// applied hears that a task update was applied.
	applied chan struct{}
	// handling is held while a task update is handled. Applying it can end
	// a wait before onTask and onWaiting hear it, so the wait takes the
	// lock before it returns.
	handling sync.Mutex
	// replaying is set while session/load replays an earlier session's
	// history, which the hooks do not hear.
	replaying atomic.Bool

	mu     sync.Mutex
	id     acp.SessionId
	refuse func(error)
	text   message
	// fresh is set after a tool call, so the next text starts a new message.
	fresh bool
	usage Usage
	// refused holds the calls a session was refused in this turn, and counted
	// the index in it of each one that has an id. banned holds the calls it
	// may not make.
	refused []Refusal
	counted map[acp.ToolCallId]int
	banned  map[acp.ToolCallId]bool
	// failing counts the same failing call made again in a row, as repeated
	// and Answered record it. servers names the session's MCP servers, and
	// reports those of Spec.Reports.
	failing Repeats
	servers []string
	reports []string
	// allowed holds the kinds a person allowed for the rest of the session,
	// and permitted the calls they allowed. A call's announcement can arrive
	// after its permission was answered, so a permitted call is never banned.
	allowed   map[string]bool
	permitted map[acp.ToolCallId]bool
	// shapes holds what the turn's calls were announced and updated with,
	// for a gate to decide a permission request that says less. heard is
	// closed, and replaced, at each new call.
	shapes map[acp.ToolCallId]*callShape
	heard  chan struct{}
	// waiting is set while the turn waits for its background tasks, and
	// waitingFor is what onWaiting last heard.
	waiting    bool
	waitingFor string
	// calls holds the tool calls still running, to count what each did.
	calls map[acp.ToolCallId]*toolCall
	// compacting holds the compaction calls still running, for the whole
	// session, and grokCompacting is set while grok reports one running.
	// unfigured holds the calls that ended with no figures, with the status
	// they ended with, until an update gives them. lastUsed is the context
	// size the harness last reported. covered is set while a compaction the
	// harness reported runs, and from its end to the next context size, so
	// the fall that compaction makes is not counted again; a fall no reported
	// compaction covers is one of its own.
	compacting     map[acp.ToolCallId]bool
	unfigured      map[acp.ToolCallId]acp.ToolCallStatus
	grokCompacting bool
	covered        bool
	lastUsed       int
}

// gateRefusals is how many calls a session may be refused in one turn and go
// on. An agent that keeps asking for what it may not do ends the turn with a
// PermissionError that lists them.
const gateRefusals = 5

func (c *client) begin(id acp.SessionId, refuse func(error)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.id, c.refuse = id, refuse
	c.text.reset()
	c.fresh = false
	c.refused, c.counted, c.banned = nil, map[acp.ToolCallId]int{}, map[acp.ToolCallId]bool{}
	c.shapes = map[acp.ToolCallId]*callShape{}
	c.failing.Reset()
}

func (c *client) end() Turn {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.refuse = nil
	return Turn{Text: c.text.String(), Usage: c.usage, Refused: slices.Clone(c.refused)}
}

// refusal records a call the session was refused, once per id (a call with
// no id is always new), and logs it. It returns the PermissionError that ends
// the turn when the call is the one past gateRefusals, else nil. ran marks a
// call that ran although it was rejected. c.mu must be held.
func (c *client) refusal(id acp.ToolCallId, tool, why string, ran bool) error {
	if i, ok := c.counted[id]; ok && id != "" {
		if r := &c.refused[i]; ran && !r.Ran {
			r.Ran = true
			r.Why += ", and it ran without being allowed"
			c.logf("looprail: %s ran although it was refused\n", r.Tool)
		}
		return nil
	}
	if c.counted == nil {
		c.counted = map[acp.ToolCallId]int{}
	}
	if id != "" {
		c.counted[id] = len(c.refused)
	}
	c.refused = append(c.refused, Refusal{Tool: tool, Why: why, Ran: ran})
	n := len(c.refused)
	if n <= gateRefusals {
		c.logf("looprail: refused %s: %s; the agent goes on without it\n", tool, why)
		return nil
	}
	c.logf("looprail: refused %s: %s; that is %d refused calls, so the turn ends\n", tool, why, n)
	if n > gateRefusals+1 {
		return nil
	}
	return &PermissionError{Tool: tool, Why: fmt.Sprintf("%s, and the agent asked for %d calls it may not make", why, n), Calls: slices.Clone(c.refused)}
}

func (c *client) logf(format string, args ...any) {
	if c.log != nil {
		fmt.Fprintf(c.log, format, args...)
	}
}

func (c *client) fail(err error) {
	c.mu.Lock()
	refuse := c.refuse
	c.mu.Unlock()
	if refuse != nil {
		refuse(err)
	}
}

// readOnlyKind reports whether a gate may make a tool call of this kind. Only
// reading, searching and fetching are allowed; any other kind, a missing one
// included, might change something, so a gate may not make it.
func readOnlyKind(kind *acp.ToolKind) bool {
	if kind == nil {
		return false
	}
	switch *kind {
	case acp.ToolKindRead, acp.ToolKindSearch, acp.ToolKindFetch:
		return true
	}
	return false
}

// toolSearch is Claude Code's tool that loads the definitions of tools it has
// not loaded yet. claude-agent-acp reports it as kind other, but it changes
// nothing, and a tool it loads is checked when it is called.
const toolSearch = "ToolSearch"

func kindName(kind *acp.ToolKind) string {
	if kind == nil || *kind == "" {
		return "none"
	}
	return string(*kind)
}

// gateMay reports whether a gate may make a tool call announced with these
// fields alone. c.mu must be held.
func (c *client) gateMay(kind *acp.ToolKind, title string, meta map[string]any) bool {
	var s callShape
	s.merge(kind, &title, meta, nil)
	return c.may(s)
}

func title(tc acp.ToolCallUpdate) string {
	if tc.Title != nil && *tc.Title != "" {
		return fmt.Sprintf("%q", *tc.Title)
	}
	return "tool call " + string(tc.ToolCallId)
}

func (c *client) RequestPermission(ctx context.Context, p acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	refused, call := false, RefusedCall{}
	if c.readOnly {
		s := c.permissionShape(ctx, p.ToolCall)
		c.mu.Lock()
		refused = !c.may(s)
		c.mu.Unlock()
		call = refusedCall(s, title(p.ToolCall))
	}
	if refused && c.personAllows(ctx, call) {
		refused = false
	}
	why := "the harness offered no option that allows it"
	if refused {
		why = c.refusedWhy(call, "")
	} else {
		for _, kind := range []acp.PermissionOptionKind{acp.PermissionOptionKindAllowOnce, acp.PermissionOptionKindAllowAlways} {
			for _, o := range p.Options {
				if o.Kind == kind {
					c.permit(p.ToolCall.ToolCallId)
					return selected(o), nil
				}
			}
		}
	}
	// A call that is refused fails for the agent only: it gets the rejection
	// and goes on, until it has been refused more calls than a turn allows.
	c.mu.Lock()
	if refused {
		c.banned[p.ToolCall.ToolCallId] = true
	}
	err := c.refusal(p.ToolCall.ToolCallId, title(p.ToolCall), why, false)
	c.mu.Unlock()
	reject, ok := rejectOption(p.Options)
	if !ok {
		// With no way to reject it, the call can only cancel the turn.
		if err == nil {
			err = &PermissionError{Tool: title(p.ToolCall), Why: why}
		}
		c.fail(err)
		return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}, nil
	}
	if err != nil {
		c.fail(err)
	}
	if refused && c.explains {
		// Claude Code gives its model "Tool permission request failed: Error:
		// <message>" and goes on, where the reject option gives it no reason.
		return acp.RequestPermissionResponse{}, &acp.RequestError{Code: -32603, Message: why}
	}
	return selected(reject), nil
}

// permit records that a call was allowed. Its announcement may have come
// with a kind a gate may not make, or come late, so it is never banned.
func (c *client) permit(id acp.ToolCallId) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.banned, id)
	c.permitted[id] = true
}

// personAllows asks the person, when there is one, whether the gate may make
// a call it would refuse.
func (c *client) personAllows(ctx context.Context, call RefusedCall) bool {
	if c.override == nil {
		return false
	}
	a, err := c.override(ctx, call)
	if err != nil || a == Refuse {
		return false
	}
	if a == AllowKind {
		c.mu.Lock()
		c.allowed[call.Kind] = true
		c.mu.Unlock()
	}
	fmt.Fprintf(c.log, "looprail: a person allowed %s (kind %s)\n", call.Tool, call.Kind)
	return true
}

func (c *client) gateOnly() string {
	switch {
	case c.commands:
		return "a gate may only read, search, fetch and run commands"
	case len(c.serverTools) > 0:
		return "this session may only read, search, fetch and call the tools of " + strings.Join(c.serverTools, ", ")
	}
	return "a gate may only read, search and fetch"
}

func rejectOption(options []acp.PermissionOption) (acp.PermissionOption, bool) {
	for _, o := range options {
		if o.Kind == acp.PermissionOptionKindRejectOnce || o.Kind == acp.PermissionOptionKindRejectAlways {
			return o, true
		}
	}
	return acp.PermissionOption{}, false
}

func selected(o acp.PermissionOption) acp.RequestPermissionResponse {
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Selected: &acp.RequestPermissionOutcomeSelected{OptionId: o.OptionId}}}
}

// running reports whether a tool call's status says it runs or ran.
func running(s acp.ToolCallStatus) bool {
	return s == acp.ToolCallStatusInProgress || s == acp.ToolCallStatusCompleted
}

func (c *client) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	if c.replaying.Load() {
		return nil
	}
	if u := n.Update; u.AgentMessageChunk != nil || u.AgentThoughtChunk != nil || u.ToolCall != nil || u.ToolCallUpdate != nil {
		c.tasks.Working()
	} else {
		c.tasks.Touch()
	}
	h := c.update(n)
	if h.context && c.onContext != nil {
		c.onContext(h.used, h.size)
	}
	for _, cp := range h.compactions {
		c.compacted(cp)
	}
	te := c.toolEvent(n.Update)
	if te.counts() && c.onChange != nil {
		c.onChange(te.change)
	}
	if te.tool.State != "" && c.onTool != nil {
		c.onTool(te.tool)
	}
	for _, f := range te.files {
		if c.onFile != nil {
			c.onFile(f)
		}
	}
	if u := n.Update.AgentThoughtChunk; u != nil && u.Content.Text != nil && c.onThought != nil {
		c.onThought(u.Content.Text.Text)
	}
	if u := n.Update.AgentMessageChunk; u != nil && u.Content.Text != nil && c.onMessage != nil {
		c.onMessage(u.Content.Text.Text)
	}
	return nil
}

// compacted passes on a compaction the harness reported: to the log and to
// onCompaction. The log is append-only, so an update is a figures line of
// its own after the end it updates.
func (c *client) compacted(cp Compaction) {
	line := cp.Line()
	if cp.Update {
		line = cp.FiguresLine()
	}
	fmt.Fprintf(c.log, "looprail: %s\n", line)
	if c.onCompaction != nil {
		c.onCompaction(cp)
	}
}

// heard is what one session update said that SessionUpdate passes on: the
// context size and the window's when it reported them, and the compactions.
type heard struct {
	context     bool
	used, size  int
	compactions []Compaction
}

func terminal(s acp.ToolCallStatus) bool {
	return s == acp.ToolCallStatusCompleted || s == acp.ToolCallStatusFailed
}

// update records a session update, and returns what SessionUpdate passes on.
func (c *client) update(n acp.SessionNotification) heard {
	u := n.Update
	c.mu.Lock()
	defer c.mu.Unlock()
	var h heard
	switch {
	case u.AgentMessageChunk != nil && u.AgentMessageChunk.Content.Text != nil:
		if c.fresh {
			c.text.reset()
			c.fresh = false
		}
		c.text.write(u.AgentMessageChunk.Content.Text.Text)
	case u.ToolCall != nil:
		c.fresh = true
		tc := u.ToolCall
		if isCompaction(&tc.Kind, tc.Title, tc.Meta) {
			h.compactions = c.compactionCall(tc.ToolCallId, tc.Status, compactionFigures(tc.RawOutput, tc.Meta), true)
		}
		// A call is announced before its permission is asked. It counts as
		// refused once it runs: a refused one is rejected and never does.
		if !c.readOnly {
			break
		}
		s := c.announced(tc.ToolCallId, &tc.Kind, &tc.Title, tc.Meta, tc.RawInput)
		if !c.permitted[tc.ToolCallId] && !c.may(*s) {
			c.banned[tc.ToolCallId] = true
			if running(tc.Status) {
				c.refusedRan(tc.ToolCallId, *s)
			}
		}
	case u.ToolCallUpdate != nil:
		c.fresh = true
		up := u.ToolCallUpdate
		figures := compactionFigures(up.RawOutput, up.Meta)
		if c.compacting[up.ToolCallId] && up.Status != nil {
			h.compactions = c.compactionCall(up.ToolCallId, *up.Status, figures, false)
		} else if ended, ok := c.unfigured[up.ToolCallId]; ok {
			h.compactions = c.lateFigures(up.ToolCallId, cmp.Or(derefStatus(up.Status), ended), figures)
		}
		if !c.readOnly {
			break
		}
		// An update can name what the announcement did not: grok gives a
		// call's kind only in its first update.
		s := c.announced(up.ToolCallId, up.Kind, up.Title, up.Meta, up.RawInput)
		if c.banned[up.ToolCallId] && c.may(*s) {
			delete(c.banned, up.ToolCallId)
		}
		if c.banned[up.ToolCallId] && up.Status != nil && running(*up.Status) {
			c.refusedRan(up.ToolCallId, *s)
		}
	case u.UsageUpdate != nil:
		used := u.UsageUpdate.Used
		if !c.covered && compactedTo(c.lastUsed, used) {
			h.compactions = []Compaction{{Status: CompactionCompleted, Before: c.lastUsed, After: used, Inferred: true}}
		}
		c.lastUsed = used
		c.covered = len(c.compacting) > 0 || c.grokCompacting
		c.usage.ContextUsed = used
		h.context, h.used, h.size = true, used, u.UsageUpdate.Size
	}
	return h
}

// refusedRan records a call a gate may not make that ran, which cannot be
// taken back, as refused: the turn goes on until it has too many. c.mu must be
// held.
func (c *client) refusedRan(id acp.ToolCallId, s callShape) {
	tool := "tool call " + string(id)
	if s.title != "" {
		tool = fmt.Sprintf("%q", s.title)
	}
	if err := c.refusal(id, tool, c.refusedWhy(refusedCall(s, tool), ", and it ran without being allowed"), true); err != nil && c.refuse != nil {
		c.refuse(err)
	}
}

// compactionCall records an update of a compaction call: its announcement,
// when announced is set, or a later update, and returns the compactions it
// started or ended. c.mu must be held.
func (c *client) compactionCall(id acp.ToolCallId, status acp.ToolCallStatus, raw any, announced bool) []Compaction {
	c.covered = true
	if c.compacting == nil {
		c.compacting, c.unfigured = map[acp.ToolCallId]bool{}, map[acp.ToolCallId]acp.ToolCallStatus{}
	}
	if terminal(status) {
		delete(c.compacting, id)
		end := compactionEnd(id, status, raw)
		if !end.figured() {
			c.unfigured[id] = status
		}
		return []Compaction{end}
	}
	if !announced || c.compacting[id] {
		return nil
	}
	c.compacting[id] = true
	return []Compaction{{ID: string(id), Status: CompactionStarted}}
}

// lateFigures records an update of a compaction call that ended with no
// figures: claude-agent-acp ends it, then sends its figures in an update of
// their own, with no status. When the update gives figures, it returns an
// Update of that end, with them, and with its status, or the one it ended
// with when the update gives none that ends it. c.mu must be held.
func (c *client) lateFigures(id acp.ToolCallId, status acp.ToolCallStatus, raw any) []Compaction {
	if !terminal(status) {
		status = c.unfigured[id]
	}
	end := compactionEnd(id, status, raw)
	if !end.figured() {
		return nil
	}
	delete(c.unfigured, id)
	end.Update = true
	return []Compaction{end}
}

func derefStatus(s *acp.ToolCallStatus) acp.ToolCallStatus {
	if s == nil {
		return ""
	}
	return *s
}

func (c *client) ReadTextFile(_ context.Context, p acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	if !filepath.IsAbs(p.Path) {
		return acp.ReadTextFileResponse{}, fmt.Errorf("path must be absolute: %s", p.Path)
	}
	b, err := os.ReadFile(p.Path)
	if err != nil {
		return acp.ReadTextFileResponse{}, err
	}
	content := string(b)
	if c.redact != nil {
		// The whole file, before its lines are cut: a secret that spans
		// lines, such as a private key, is found whole.
		content = c.redact(content)
	}
	if p.Line != nil || p.Limit != nil {
		lines := strings.SplitAfter(content, "\n")
		start := 0
		if p.Line != nil && *p.Line > 1 {
			start = min(*p.Line-1, len(lines))
		}
		end := len(lines)
		if p.Limit != nil && *p.Limit > 0 {
			end = min(start+*p.Limit, end)
		}
		content = strings.Join(lines[start:end], "")
	}
	return acp.ReadTextFileResponse{Content: content}, nil
}

func (c *client) WriteTextFile(_ context.Context, p acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	if c.readOnly {
		// The agent gets an error for the write and goes on, as it does
		// for a rejected call.
		why := c.refusedWhy(RefusedCall{Tool: "writing " + p.Path, Kind: string(acp.ToolKindEdit)}, "")
		c.mu.Lock()
		err := c.refusal("", "writing "+p.Path, why, false)
		c.mu.Unlock()
		if err != nil {
			c.fail(err)
		}
		return acp.WriteTextFileResponse{}, &PermissionError{Tool: "writing " + p.Path, Why: why}
	}
	if !filepath.IsAbs(p.Path) {
		return acp.WriteTextFileResponse{}, fmt.Errorf("path must be absolute: %s", p.Path)
	}
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil {
		return acp.WriteTextFileResponse{}, err
	}
	return acp.WriteTextFileResponse{}, os.WriteFile(p.Path, []byte(p.Content), 0o644)
}

var errNoTerminal = errors.New("looprail offers no terminal")

func (c *client) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, errNoTerminal
}

func (c *client) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, errNoTerminal
}

func (c *client) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, errNoTerminal
}

func (c *client) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, errNoTerminal
}

func (c *client) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, errNoTerminal
}

// lockedWriter serializes writes, and drops them once closed: the
// connection logs from its own goroutine after the session is closed.
type lockedWriter struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return len(p), nil
	}
	return l.w.Write(p)
}

func (l *lockedWriter) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return nil
}

// MergeEnv returns the KEY=value entries of base that over does not set,
// then over's variables, sorted by name.
func MergeEnv(base []string, over map[string]string) []string {
	if len(over) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(over))
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if _, ok := over[name]; !ok {
			out = append(out, kv)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(over)) {
		out = append(out, name+"="+over[name])
	}
	return out
}

// gatedReader holds every read until open is closed. The connection
// starts its receive goroutine in its constructor, and that goroutine
// reads the logger, so the logger has to be set before the first read.
type gatedReader struct {
	r    io.Reader
	open chan struct{}
}

func (g *gatedReader) Read(p []byte) (int, error) {
	<-g.open
	return g.r.Read(p)
}
