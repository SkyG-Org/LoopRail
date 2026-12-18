// Package acptest is a fake ACP agent for tests. A test binary serves it by
// running itself again: Command gives the argument vector, and an entry test
// calls Serve, which serves the fake and exits when the binary was started
// that way. ACP test helpers go here.
package acptest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
)

const marker = "looprail-fake-agent"

// PromptSeparator ends each prompt the fake records.
const PromptSeparator = "\n=====\n"

// ReplySeparator splits the replies of -replies.
const ReplySeparator = "\n-----\n"

// Command is the argument vector that starts the fake, with flags such as
// -models, -reply or -limit.
func Command(t testing.TB, entry string, flags ...string) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{self, "-test.run=^" + entry + "$", "--", marker}, flags...)
}

// Serve serves the fake on stdin and stdout and exits when Command started
// the binary. Otherwise it does nothing.
func Serve() {
	args := flag.Args()
	if len(args) == 0 || args[0] != marker {
		return
	}
	os.Exit(serve(args[1:]))
}

type options struct {
	models        string
	authRequired  bool
	noApply       bool
	reply         string
	failoverReply string
	edit          bool
	ask           string
	call          string
	askTimes      int
	runAnyway     bool
	context       int
	announceAs    string
	write         string
	limit         bool
	errMsg        string
	errKind       string
	errStatus     int
	errOn         string
	crash         bool
	prompts       string
	replies       string
	calls         string
	envFile       string
	argvFile      string
	think         string
	air           bool
	keepTasks     bool
	stopTurn      bool
	before        string
	between       string
	after         string
	log           string
	config        string
	hang          bool
	play          string
	sessions      string
	authFile      string
	authMethods   string
	authOnPrompt  bool
	terminalLogin bool
}

type agent struct {
	opt  options
	conn *acp.AgentSideConnection
	// ready is closed once conn is set: the connection reads stdin as it
	// is made, so a request can reach a handler before then.
	ready chan struct{}
	out   *output
	mu    sync.Mutex
	model string
	// config holds the values of the -config options.
	config map[string]string
	// air is set once the agent advertised the asyncTasks capability.
	air bool
	// mcpEnv is the environment session/new gave the stdio MCP servers.
	mcpEnv map[string]string
	// turns holds the autonomous turns a script started and did not end,
	// which session/cancel ends.
	turns map[string]bool
}

// ScriptSeparator splits the updates of -before and -after.
const ScriptSeparator = " || "

// Script joins updates for -before and -after. Each is one of:
//
//	say:<text>                  an agent_message_chunk
//	spawn:<id>:<type>:<desc>    an async_task_spawned, with the tool call tc-<id>
//	progress:<id>:<desc>        an async_task_progress
//	state:<id>:<state>          an async_task_state_update, with the tool call tc-<id>
//	turn:<id>                   an autonomous turn's async_task_spawned, its id autonomous-turn-<id>
//	turn-end:<id>               that turn's async_task_state_update, completed
//	compact:<shape>:<id>        a compaction call announced in_progress without asking:
//	                            the shape claude, with the tool name compact, or codex,
//	                            with none; both titled Compact conversation, kind think
//	compacted:<id>:<status>:<json>  that call's tool_call_update with this status, and
//	                            the JSON as its rawOutput when there is one, such as
//	                            {"trigger":"auto","preTokens":182000,"postTokens":41000,"durationMs":12300}
//	usage:<used>:<size>         a usage_update with this context size and window
//	raw:<json>                  any update object
//	notify:<method>:<json>      a notification of any method, with the JSON as its params
func Script(updates ...string) string { return strings.Join(updates, ScriptSeparator) }

// output serializes what the fake writes, so raw updates go out whole
// between the connection's own lines, and closes answered once the
// response of a prompt went out.
type output struct {
	mu       sync.Mutex
	answered chan struct{}
	once     sync.Once
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, err := os.Stdout.Write(p)
	if strings.Contains(string(p), `"stopReason"`) {
		o.once.Do(func() { close(o.answered) })
	}
	return n, err
}

// update sends a session/update notification with any update object.
func (a *agent) update(id acp.SessionId, update map[string]any) error {
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": id, "update": update}})
	if err != nil {
		return err
	}
	_, err = a.out.Write(append(b, '\n'))
	return err
}

func (a *agent) script(id acp.SessionId, script string) error {
	if script == "" {
		return nil
	}
	for _, line := range strings.Split(script, ScriptSeparator) {
		verb, rest, _ := strings.Cut(line, ":")
		args := strings.SplitN(rest, ":", 3)
		arg := func(i int) string {
			if i < len(args) {
				return args[i]
			}
			return ""
		}
		var u map[string]any
		switch verb {
		case "say":
			u = map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": rest}}
		case "spawn":
			u = map[string]any{"sessionUpdate": "async_task_spawned", "asyncTaskId": arg(0), "name": "Bash", "taskType": arg(1), "description": arg(2),
				"showInTranscript": true, "canStop": true, "toolCallId": "tc-" + arg(0)}
		case "progress":
			u = map[string]any{"sessionUpdate": "async_task_progress", "asyncTaskId": arg(0), "description": arg(1)}
		case "state":
			u = map[string]any{"sessionUpdate": "async_task_state_update", "asyncTaskId": arg(0), "state": arg(1), "toolCallId": "tc-" + arg(0)}
		case "turn":
			u = map[string]any{"sessionUpdate": "async_task_spawned", "asyncTaskId": "autonomous-turn-" + arg(0), "name": "Claude is working", "taskType": "turn",
				"showInTranscript": false, "canStop": true}
			a.setTurn("autonomous-turn-"+arg(0), true)
		case "turn-end":
			u = map[string]any{"sessionUpdate": "async_task_state_update", "asyncTaskId": "autonomous-turn-" + arg(0), "state": "completed"}
			a.setTurn("autonomous-turn-"+arg(0), false)
		case "compact":
			u = map[string]any{"sessionUpdate": "tool_call", "toolCallId": arg(1), "title": "Compact conversation", "kind": "think", "status": "in_progress"}
			switch arg(0) {
			case "claude":
				u["_meta"] = map[string]any{"claudeCode": map[string]any{"toolName": "compact"}}
			case "codex":
			default:
				return fmt.Errorf("unknown compaction shape %q", line)
			}
		case "compacted":
			u = map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": arg(0), "status": arg(1)}
			if arg(2) != "" {
				var out any
				if err := json.Unmarshal([]byte(arg(2)), &out); err != nil {
					return err
				}
				u["rawOutput"] = out
			}
		case "usage":
			used, err := strconv.Atoi(arg(0))
			if err != nil {
				return err
			}
			size, err := strconv.Atoi(cmp.Or(arg(1), "0"))
			if err != nil {
				return err
			}
			u = map[string]any{"sessionUpdate": "usage_update", "used": used, "size": size}
		case "raw":
			if err := json.Unmarshal([]byte(rest), &u); err != nil {
				return err
			}
		case "notify":
			method, params, _ := strings.Cut(rest, ":")
			b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": json.RawMessage(params)})
			if err != nil {
				return err
			}
			if _, err := a.out.Write(append(b, '\n')); err != nil {
				return err
			}
			continue
		default:
			return fmt.Errorf("unknown script update %q", line)
		}
		a.mu.Lock()
		air := a.air
		a.mu.Unlock()
		if kind, _ := u["sessionUpdate"].(string); bgtask.IsKind(kind) && !air {
			// The adapter tells only an AIR client of its tasks.
			continue
		}
		if err := a.update(id, u); err != nil {
			return err
		}
	}
	return nil
}

func serve(args []string) int {
	var opt options
	fs := flag.NewFlagSet(marker, flag.ContinueOnError)
	fs.StringVar(&opt.models, "models", "", "comma-separated models offered")
	fs.BoolVar(&opt.authRequired, "auth-required", false, "refuse session/new with ACP's auth_required error, as a harness that is not logged in does, unless -auth-file exists")
	fs.BoolVar(&opt.authOnPrompt, "auth-on-prompt", false, "refuse each prompt with ACP's auth_required error unless -auth-file exists, as a harness that only refuses at the prompt does")
	fs.StringVar(&opt.authFile, "auth-file", "", "the file a sign-in creates and logout removes, which stands for the harness's own credentials; it advertises logout")
	fs.StringVar(&opt.authMethods, "auth-methods", "", "comma-separated sign-in methods to advertise: browser, device, terminal or noop, as AuthBrowser says")
	fs.BoolVar(&opt.terminalLogin, "terminal-login", false, "run as the terminal sign-in: ask for a code and create -auth-file")
	fs.BoolVar(&opt.noApply, "no-apply", false, "accept set_config_option but keep the model")
	fs.StringVar(&opt.reply, "reply", "", "the final message")
	fs.StringVar(&opt.failoverReply, "failover-reply", "", "the final message when the prompt tells of a failure")
	fs.BoolVar(&opt.edit, "edit", false, "ask permission to edit a file before replying")
	fs.StringVar(&opt.ask, "ask", "", "ask permission for a tool call of this kind before replying, or with no kind for none; a rejected call fails and the turn goes on, as in Claude Code")
	fs.IntVar(&opt.askTimes, "ask-times", 1, "ask for the -ask call this many times")
	fs.StringVar(&opt.announceAs, "announce-as", "", "announce the -ask call with this kind, then ask for it with its own and run it in_progress before it completes")
	fs.IntVar(&opt.context, "context", 0, "report this context size in a usage update before replying")
	fs.BoolVar(&opt.runAnyway, "run-anyway", false, "run the -ask call even when it is rejected, and go on with it still running")
	fs.StringVar(&opt.call, "call", "", "start a tool call of this kind running without asking, and go on with it still running")
	fs.StringVar(&opt.write, "write", "", "write this file through the client before replying")
	fs.BoolVar(&opt.limit, "limit", false, "refuse the prompt with a usage limit")
	fs.StringVar(&opt.errMsg, "error", "", "fail the prompt with this error message")
	fs.StringVar(&opt.errKind, "error-kind", "", "the errorKind in the error's data, as claude-agent-acp sends")
	fs.IntVar(&opt.errStatus, "error-status", 0, "the API status in the error's data, as cmd acp sends")
	fs.StringVar(&opt.errOn, "error-on", "", "fail with -error only a prompt that holds this text, answering the others")
	fs.BoolVar(&opt.crash, "crash", false, "exit during the prompt")
	fs.StringVar(&opt.prompts, "prompts", "", "append each prompt to this file")
	fs.StringVar(&opt.replies, "replies", "", "the final message of each call in turn, split by ReplySeparator; the last one repeats")
	fs.StringVar(&opt.calls, "calls", "", "count the calls in this file, for -replies")
	fs.StringVar(&opt.envFile, "env-file", "", "write the environment it was started with to this file, one KEY=value per line, once initialize shows a session's start and not a check of its sign-in")
	fs.StringVar(&opt.argvFile, "argv-file", "", "write the arguments it was started with to this file, one a line, once initialize shows a session's start and not a check of its sign-in")
	fs.StringVar(&opt.think, "think", "", "stream this thought, a few characters a chunk, before replying")
	fs.BoolVar(&opt.air, "air", false, "advertise the AIR asyncTasks capability when the client declares it, as claude-agent-acp does")
	fs.BoolVar(&opt.keepTasks, "keep-tasks", false, "answer a stop of a background task with {stopped: false}, as claude-agent-acp does for one it cannot stop")
	fs.BoolVar(&opt.stopTurn, "stop-turn", false, "after a background task's stop, start an autonomous turn for it that never ends, as claude-agent-acp may when it tells the model of the stop")
	fs.StringVar(&opt.before, "before", "", "send these updates, a Script, just before the final message")
	fs.StringVar(&opt.between, "between", "", "send these updates, a Script, between the two chunks of the final message")
	fs.StringVar(&opt.after, "after", "", "send these updates, a Script, once the prompt's response went out")
	fs.StringVar(&opt.log, "log", "", "append a line to this file for each session/new, session/load, session/prompt and session/set_config_option, as Calls reads them")
	fs.StringVar(&opt.config, "config", "", "comma-separated config options offered besides the model: <id>=<value>|<value>... for a select, <id>=bool for a boolean")
	fs.BoolVar(&opt.hang, "hang", false, "hang in the prompt, ignoring session/cancel and the end of stdin, until killed")
	fs.StringVar(&opt.play, "play", "", "play the prompts as the Plays in this JSON file say, ignoring the other prompt flags")
	fs.StringVar(&opt.sessions, "sessions", "", "advertise loadSession, give each session/new an id of its own and append it to this file, and load only a session it holds, replaying -reply as its history")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if opt.terminalLogin {
		return terminalLogin(opt.authFile)
	}
	a := &agent{opt: opt, config: map[string]string{}, ready: make(chan struct{})}
	if models := a.models(); len(models) > 0 {
		a.model = models[0]
	}
	a.out = &output{answered: make(chan struct{})}
	a.conn = acp.NewAgentSideConnection(a, a.out, os.Stdin)
	close(a.ready)
	fmt.Fprintln(os.Stderr, "fake agent: started")
	<-a.conn.Done()
	if opt.hang {
		time.Sleep(time.Hour)
	}
	return 0
}

// client is the connection to the client, once it is made.
func (a *agent) client() *acp.AgentSideConnection {
	<-a.ready
	return a.conn
}

func (a *agent) models() []string {
	if a.opt.models == "" {
		return nil
	}
	return strings.Split(a.opt.models, ",")
}

// extra is the -config options, by id: their values, or nil for a boolean.
func (a *agent) extra() map[string][]string {
	out := map[string][]string{}
	if a.opt.config == "" {
		return out
	}
	for o := range strings.SplitSeq(a.opt.config, ",") {
		id, values, _ := strings.Cut(o, "=")
		out[id] = nil
		if values != "bool" {
			out[id] = strings.Split(values, "|")
		}
	}
	return out
}

func selectOption(id string, values []string, current string, cat *acp.SessionConfigOptionCategory) acp.SessionConfigOption {
	opts := make(acp.SessionConfigSelectOptionsUngrouped, len(values))
	for i, v := range values {
		opts[i] = acp.SessionConfigSelectOption{Name: v, Value: acp.SessionConfigValueId(v)}
	}
	return acp.SessionConfigOption{Select: &acp.SessionConfigOptionSelect{
		Id: acp.SessionConfigId(id), Name: id, Type: "select", Category: cat,
		CurrentValue: acp.SessionConfigValueId(current),
		Options:      acp.SessionConfigSelectOptions{Ungrouped: &opts},
	}}
}

func (a *agent) configOptions() []acp.SessionConfigOption {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []acp.SessionConfigOption
	if models := a.models(); len(models) > 0 {
		cat := acp.SessionConfigOptionCategoryModel
		out = append(out, selectOption("model", models, a.model, &cat))
	}
	extra := a.extra()
	for _, id := range slices.Sorted(maps.Keys(extra)) {
		if extra[id] == nil {
			out = append(out, acp.SessionConfigOption{Boolean: &acp.SessionConfigOptionBoolean{
				Id: acp.SessionConfigId(id), Name: id, Type: "boolean", CurrentValue: a.config[id] == "true",
			}})
			continue
		}
		out = append(out, selectOption(id, extra[id], cmp.Or(a.config[id], extra[id][0]), nil))
	}
	return out
}

// record appends line to the -log file.
func (a *agent) record(line string) error {
	if a.opt.log == "" {
		return nil
	}
	f, err := os.OpenFile(a.opt.log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, line)
	return err
}

// Calls reads the lines of a -log file: "session/new", "session/load <id>",
// "session/prompt", and "session/set_config_option <id>=<value>".
func Calls(t testing.TB, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

func (a *agent) Initialize(_ context.Context, p acp.InitializeRequest) (acp.InitializeResponse, error) {
	resp := acp.InitializeResponse{ProtocolVersion: acp.ProtocolVersionNumber, AgentInfo: &acp.Implementation{Name: "fake", Version: "1"}, AuthMethods: []acp.AuthMethod{}}
	resp.AgentCapabilities.LoadSession = a.opt.sessions != ""
	if a.opt.authMethods != "" {
		resp.AuthMethods = a.authMethods(p.ClientCapabilities.Auth.Terminal)
	}
	if a.opt.authFile != "" {
		resp.AgentCapabilities.Auth.Logout = &acp.LogoutCapabilities{}
	}
	if !p.ClientCapabilities.Auth.Terminal {
		if err := a.writeStart(); err != nil {
			return acp.InitializeResponse{}, err
		}
	}
	if a.opt.air && bgtask.Advertised(p.ClientCapabilities.Meta) {
		resp.Meta = bgtask.ClientMeta(nil)
		a.mu.Lock()
		a.air = true
		a.mu.Unlock()
	}
	return resp, nil
}

// writeStart writes the -env-file and the -argv-file. A client that runs
// terminal sign-ins is looprail checking the harness's sign-in, which is
// no start of a step's session, so it writes neither.
func (a *agent) writeStart() error {
	if a.opt.envFile != "" {
		if err := os.WriteFile(a.opt.envFile, []byte(strings.Join(os.Environ(), "\n")+"\n"), 0o644); err != nil {
			return err
		}
	}
	if a.opt.argvFile != "" {
		return os.WriteFile(a.opt.argvFile, []byte(strings.Join(os.Args, "\n")+"\n"), 0o644)
	}
	return nil
}

func (a *agent) NewSession(_ context.Context, p acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.mu.Lock()
	for _, m := range p.McpServers {
		if m.Stdio == nil {
			continue
		}
		for _, e := range m.Stdio.Env {
			if a.mcpEnv == nil {
				a.mcpEnv = map[string]string{}
			}
			a.mcpEnv[e.Name] = e.Value
		}
	}
	a.mu.Unlock()
	if err := a.record("session/new"); err != nil {
		return acp.NewSessionResponse{}, err
	}
	if a.refused(a.opt.authRequired) {
		return acp.NewSessionResponse{}, acp.NewAuthRequired(nil)
	}
	id := acp.SessionId("s-1")
	if a.opt.sessions != "" {
		id = acp.SessionId(fmt.Sprintf("s-%d", os.Getpid()))
		f, err := os.OpenFile(a.opt.sessions, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return acp.NewSessionResponse{}, err
		}
		_, err = fmt.Fprintln(f, id)
		if err := errors.Join(err, f.Close()); err != nil {
			return acp.NewSessionResponse{}, err
		}
	}
	return acp.NewSessionResponse{SessionId: id, ConfigOptions: a.configOptions()}, nil
}

// LoadSession continues a session of the -sessions file, replaying -reply
// as its history first, as a harness replays the earlier turns.
func (a *agent) LoadSession(ctx context.Context, p acp.LoadSessionRequest) (acp.LoadSessionResponse, error) {
	if err := a.record("session/load " + string(p.SessionId)); err != nil {
		return acp.LoadSessionResponse{}, err
	}
	b, err := os.ReadFile(a.opt.sessions)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return acp.LoadSessionResponse{}, err
	}
	if !slices.Contains(strings.Fields(string(b)), string(p.SessionId)) {
		return acp.LoadSessionResponse{}, &acp.RequestError{Code: -32002, Message: "Resource not found: " + string(p.SessionId)}
	}
	if err := a.say(ctx, p.SessionId, "replayed: "+a.opt.reply); err != nil {
		return acp.LoadSessionResponse{}, err
	}
	return acp.LoadSessionResponse{ConfigOptions: a.configOptions()}, nil
}

func (a *agent) SetSessionConfigOption(_ context.Context, p acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	if b := p.Boolean; b != nil {
		if values, ok := a.extra()[string(b.ConfigId)]; !ok || values != nil {
			return acp.SetSessionConfigOptionResponse{}, acp.NewInvalidParams("unknown option")
		}
		if err := a.record(fmt.Sprintf("session/set_config_option %s=%t", b.ConfigId, b.Value)); err != nil {
			return acp.SetSessionConfigOptionResponse{}, err
		}
		a.mu.Lock()
		a.config[string(b.ConfigId)] = fmt.Sprint(b.Value)
		a.mu.Unlock()
		return acp.SetSessionConfigOptionResponse{ConfigOptions: a.configOptions()}, nil
	}
	if p.ValueId == nil {
		return acp.SetSessionConfigOptionResponse{}, acp.NewInvalidParams("unknown option")
	}
	id, value := string(p.ValueId.ConfigId), string(p.ValueId.Value)
	if values := a.extra()[id]; id != "model" && !slices.Contains(values, value) {
		return acp.SetSessionConfigOptionResponse{}, acp.NewInvalidParams("unknown option")
	}
	if err := a.record(fmt.Sprintf("session/set_config_option %s=%s", id, value)); err != nil {
		return acp.SetSessionConfigOptionResponse{}, err
	}
	if id != "model" {
		a.mu.Lock()
		a.config[id] = value
		a.mu.Unlock()
		return acp.SetSessionConfigOptionResponse{ConfigOptions: a.configOptions()}, nil
	}
	if !a.opt.noApply {
		a.mu.Lock()
		a.model = string(p.ValueId.Value)
		a.mu.Unlock()
	}
	return acp.SetSessionConfigOptionResponse{ConfigOptions: a.configOptions()}, nil
}

func (a *agent) say(ctx context.Context, id acp.SessionId, text string) error {
	return a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: id, Update: acp.UpdateAgentMessageText(text)})
}

func (a *agent) Prompt(ctx context.Context, p acp.PromptRequest) (acp.PromptResponse, error) {
	var text string
	for _, b := range p.Prompt {
		if b.Text != nil {
			text += b.Text.Text
		}
	}
	if err := a.record("session/prompt"); err != nil {
		return acp.PromptResponse{}, err
	}
	if a.refused(a.opt.authOnPrompt) {
		return acp.PromptResponse{}, acp.NewAuthRequired(nil)
	}
	if a.opt.prompts != "" {
		f, err := os.OpenFile(a.opt.prompts, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return acp.PromptResponse{}, err
		}
		fmt.Fprint(f, text+PromptSeparator)
		f.Close()
	}
	if a.opt.play != "" {
		return a.playPrompt(ctx, p.SessionId, text)
	}
	switch {
	case a.opt.crash:
		os.Exit(3)
	case a.opt.limit:
		return acp.PromptResponse{}, &acp.RequestError{Code: -32603, Message: "Internal error: You've hit your limit · resets 5pm (UTC)"}
	case (a.opt.errMsg != "" || a.opt.errKind != "" || a.opt.errStatus != 0) && strings.Contains(text, a.opt.errOn):
		re := &acp.RequestError{Code: -32603, Message: "Internal error: " + a.opt.errMsg}
		data := map[string]any{}
		if a.opt.errKind != "" {
			data["errorKind"] = a.opt.errKind
		}
		if a.opt.errStatus != 0 {
			data["status"] = a.opt.errStatus
		}
		if len(data) > 0 {
			re.Data = data
		}
		return acp.PromptResponse{}, re
	}
	for rest := a.opt.think; rest != ""; {
		chunk := rest[:min(len(rest), 7)]
		rest = rest[len(chunk):]
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId, Update: acp.UpdateAgentThoughtText(chunk)}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if err := a.say(ctx, p.SessionId, "Working on it.\n"); err != nil {
		return acp.PromptResponse{}, err
	}
	if a.opt.edit {
		a.opt.ask = string(acp.ToolKindEdit)
	}
	for i := range max(a.opt.askTimes, 1) {
		if a.opt.ask == "" {
			break
		}
		kind := acp.ToolKind(a.opt.ask)
		kindp := &kind
		if a.opt.ask == "none" {
			kindp = nil
		}
		title := map[acp.ToolKind]string{acp.ToolKindEdit: "Edit main.go"}[kind]
		if title == "" {
			title = "Use " + a.opt.ask
		}
		// Claude Code announces a call, pending, before it asks for it.
		id := acp.ToolCallId(fmt.Sprintf("t-1-%d", i))
		announced := kind
		if a.opt.announceAs != "" {
			announced = acp.ToolKind(a.opt.announceAs)
		}
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId,
			Update: acp.StartToolCall(id, title, acp.WithStartKind(announced), acp.WithStartStatus(acp.ToolCallStatusPending))}); err != nil {
			return acp.PromptResponse{}, err
		}
		resp, err := a.client().RequestPermission(ctx, acp.RequestPermissionRequest{
			SessionId: p.SessionId,
			ToolCall:  acp.ToolCallUpdate{ToolCallId: id, Title: &title, Kind: kindp},
			Options: []acp.PermissionOption{
				{OptionId: "allow", Name: "Allow", Kind: acp.PermissionOptionKindAllowOnce},
				{OptionId: "reject", Name: "Reject", Kind: acp.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil || resp.Outcome.Selected == nil {
			<-ctx.Done()
			return acp.PromptResponse{StopReason: acp.StopReasonCancelled}, nil
		}
		status := acp.ToolCallStatusCompleted
		if resp.Outcome.Selected.OptionId == "allow" && a.opt.announceAs != "" {
			if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId,
				Update: acp.UpdateToolCall(id, acp.WithUpdateStatus(acp.ToolCallStatusInProgress))}); err != nil {
				return acp.PromptResponse{}, err
			}
		}
		if resp.Outcome.Selected.OptionId != "allow" {
			status = acp.ToolCallStatusFailed
			if a.opt.runAnyway {
				status = acp.ToolCallStatusInProgress
			}
		}
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId,
			Update: acp.UpdateToolCall(id, acp.WithUpdateStatus(status))}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if a.opt.hang {
		time.Sleep(time.Hour)
	}
	if a.opt.call != "" {
		update := acp.StartToolCall("t-3", "Use "+a.opt.call, acp.WithStartKind(acp.ToolKind(a.opt.call)), acp.WithStartStatus(acp.ToolCallStatusInProgress))
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId, Update: update}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if a.opt.write != "" {
		// A refused write is an error for the agent, which goes on.
		a.client().WriteTextFile(ctx, acp.WriteTextFileRequest{SessionId: p.SessionId, Path: a.opt.write, Content: "written\n"})
	}
	if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId, Update: acp.StartToolCall("t-2", "Read files", acp.WithStartKind(acp.ToolKindRead))}); err != nil {
		return acp.PromptResponse{}, err
	}
	reply := a.opt.reply
	if a.opt.replies != "" {
		n, err := countCall(a.opt.calls)
		if err != nil {
			return acp.PromptResponse{}, err
		}
		all := strings.Split(a.opt.replies, ReplySeparator)
		reply = all[min(n, len(all))-1]
	}
	if a.opt.failoverReply != "" && strings.Contains(text, "A previous attempt at this step failed") {
		reply = a.opt.failoverReply
	}
	if a.opt.context > 0 {
		if err := a.client().SessionUpdate(ctx, acp.SessionNotification{SessionId: p.SessionId,
			Update: acp.SessionUpdate{UsageUpdate: &acp.SessionUsageUpdate{SessionUpdate: "usage_update", Used: a.opt.context, Size: 200000}}}); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	if err := a.script(p.SessionId, a.opt.before); err != nil {
		return acp.PromptResponse{}, err
	}
	if a.opt.after != "" {
		go func() {
			<-a.out.answered
			if err := a.script(p.SessionId, a.opt.after); err != nil {
				fmt.Fprintln(os.Stderr, "fake agent:", err)
			}
		}()
	}
	if half := len(reply) / 2; half > 0 {
		if err := a.say(ctx, p.SessionId, "Done.\n"+reply[:half]); err != nil {
			return acp.PromptResponse{}, err
		}
		if err := a.script(p.SessionId, a.opt.between); err != nil {
			return acp.PromptResponse{}, err
		}
		if err := a.say(ctx, p.SessionId, reply[half:]); err != nil {
			return acp.PromptResponse{}, err
		}
	}
	return acp.PromptResponse{StopReason: acp.StopReasonEndTurn, Usage: &acp.Usage{InputTokens: 10, OutputTokens: 5, CachedReadTokens: new(100), TotalTokens: 115}}, nil
}

// Cancel ends the autonomous turns still live and reports each stopped, as
// claude-agent-acp does when it interrupts one. A prompt it cancels the SDK
// has already cancelled.
func (a *agent) Cancel(_ context.Context, n acp.CancelNotification) error {
	a.mu.Lock()
	ids := slices.Sorted(maps.Keys(a.turns))
	clear(a.turns)
	air := a.air
	a.mu.Unlock()
	if !air {
		return nil
	}
	for _, id := range ids {
		if err := a.update(n.SessionId, map[string]any{"sessionUpdate": bgtask.KindState, "asyncTaskId": id, "state": "stopped"}); err != nil {
			return err
		}
	}
	return nil
}

func (a *agent) setTurn(id string, live bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.turns == nil {
		a.turns = map[string]bool{}
	}
	if live {
		a.turns[id] = true
	} else {
		delete(a.turns, id)
	}
}

func (a *agent) CloseSession(context.Context, acp.CloseSessionRequest) (acp.CloseSessionResponse, error) {
	return acp.CloseSessionResponse{}, nil
}

func (a *agent) ListSessions(context.Context, acp.ListSessionsRequest) (acp.ListSessionsResponse, error) {
	return acp.ListSessionsResponse{}, nil
}

func (a *agent) ResumeSession(context.Context, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	return acp.ResumeSessionResponse{}, errors.New("not supported")
}

func (a *agent) SetSessionMode(context.Context, acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error) {
	return acp.SetSessionModeResponse{}, nil
}

// countCall records one more call in path and returns how many there were.
func countCall(path string) (int, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if _, err := f.WriteString("call\n"); err != nil {
		return 0, err
	}
	b, err := os.ReadFile(path)
	return strings.Count(string(b), "\n"), err
}

// HandleExtensionMethod answers bgtask.StopMethod as claude-agent-acp does:
// it reports the task stopped, to an AIR client, and answers {stopped}. It
// stops an autonomous turn's task too, as claude-agent-acp does from 0.99 by
// interrupting the turn. With
// -keep-tasks it stops none. With -stop-turn it then starts an autonomous
// turn for the stop of a task that is no turn, which never ends, before it
// answers.
func (a *agent) HandleExtensionMethod(_ context.Context, method string, params json.RawMessage) (any, error) {
	if method != bgtask.StopMethod {
		return nil, acp.NewMethodNotFound(method)
	}
	var p struct {
		SessionID   acp.SessionId `json:"sessionId"`
		AsyncTaskID string        `json:"asyncTaskId"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.SessionID == "" || p.AsyncTaskID == "" {
		return nil, acp.NewInvalidParams(map[string]any{"error": "async task stop params require a sessionId and an asyncTaskId"})
	}
	a.mu.Lock()
	air := a.air
	a.mu.Unlock()
	if !air || a.opt.keepTasks {
		return map[string]any{"stopped": false}, nil
	}
	if err := a.update(p.SessionID, map[string]any{"sessionUpdate": bgtask.KindState, "asyncTaskId": p.AsyncTaskID, "state": "stopped"}); err != nil {
		return nil, err
	}
	a.setTurn(p.AsyncTaskID, false)
	if a.opt.stopTurn && !strings.HasPrefix(p.AsyncTaskID, "autonomous-turn-") {
		if err := a.script(p.SessionID, Script("turn:"+p.AsyncTaskID, "say:The task "+p.AsyncTaskID+" was stopped.")); err != nil {
			return nil, err
		}
	}
	return map[string]any{"stopped": true}, nil
}
