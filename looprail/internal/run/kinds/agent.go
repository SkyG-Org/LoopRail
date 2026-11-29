package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/httpagent"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/localagent"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const failedMarker = "A previous attempt at this step failed"

// Agent runs agent and agent-gate steps: one ACP session, one turn, which
// must end with a JSON object holding the step's outputs. The turn goes on
// while the harness reports a background task or an autonomous turn live.
type Agent struct {
	// grace is how long a turn waits for a background task's autonomous
	// turn. Zero is bgtask.DefaultGrace.
	grace time.Duration
	// load loads a goinfer model. Nil is localagent.Load.
	load func(path string, config map[string]string) (localagent.Model, error)
	// self is the command that starts looprail, for the state tools'
	// server. Nil is the running binary.
	self []string
	// spawn starts a harness's session. Nil is harness.Start.
	spawn func(context.Context, harness.Spec) (conversation, error)
}

func (a Agent) Run(ctx context.Context, t *engine.Task) engine.Result {
	return a.run(ctx, t, nil)
}

// Failover hands the same brief and the failure to a new session.
func (a Agent) Failover(ctx context.Context, t *engine.Task, failure error) engine.Result {
	return a.run(ctx, t, failure)
}

func (a Agent) run(ctx context.Context, t *engine.Task, failure error) engine.Result {
	brief, err := t.Step.BriefT.Plain(t.Scope)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("brief: %w", err)}
	}
	prompt := Prompt(t.Step, brief, failure) + StatePrompt(t) + RetryPrompt(t.Retry)
	if err := os.WriteFile(filepath.Join(t.Dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return engine.Result{Err: err}
	}
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return engine.Result{Err: err}
	}
	servers, err := MCPServersFromEnv()
	if err != nil {
		return engine.Result{Err: err}
	}
	hideSecrets(t.Log, t.Step, servers)
	u := unit{t: t, log: newAgentLog(t.Log), runDir: runDir, servers: servers, stateTools: hasStateTools(t), exhausted: exhaustionOf(t)}
	defer u.log.close()
	s, own, err := a.session(ctx, u, failure)
	if err != nil {
		var limited *harness.LimitedError
		return engine.Result{Err: err, Limited: errors.As(err, &limited)}
	}
	defer func() {
		switch {
		case s == nil:
		case own:
			s.end(ctx)
		default:
			s.b.bind(nil)
		}
	}()
	s.SetIdleLimit(t.Step.IdleWait())
	res := turns(ctx, t, s.conversation, prompt)
	for switches := 1; res.Limited && s.agent != nil && ctx.Err() == nil; switches++ {
		u.exhausted.Exhaust(engine.AgentScope(s.agent.Name, t.Within), s.row, s.agent.Row(s.row))
		if s.agent.Pinned() {
			break
		}
		var next *live
		next, own, err = a.switchRow(ctx, u, s, own)
		s = next
		if err != nil {
			res.Err = fmt.Errorf("%w; and no other llm row ran: %v", res.Err, err)
			break
		}
		switched := prompt + limitPrompt(res.Err)
		keepTurn(u, switches, switched)
		before := res.Usage
		s.SetIdleLimit(t.Step.IdleWait())
		res = turns(ctx, t, s.conversation, switched)
		res.Usage = addUsage(before, res.Usage)
	}
	if s != nil && summarisable(ctx, t, res) {
		res.Summary = summariseOwn(ctx, t, s.conversation, res.Err)
	}
	return res
}

// switchRow closes s, whose llm row hit a usage limit, and starts the next
// of its agent's rows that is not exhausted, in its place under the lease
// when the engine keeps one. The step's session and model say so.
func (a Agent) switchRow(ctx context.Context, u unit, s *live, own bool) (*live, bool, error) {
	t, named, from := u.t, s.agent, s.row
	if own {
		s.end(ctx)
	} else {
		s.b.bind(nil)
		t.Session.Drop()
	}
	next, err := a.startNamed(ctx, u, named, -1)
	if err != nil {
		return nil, own, err
	}
	why := switchWhy(t, named, from, next.row, "hit a usage limit")
	u.log.Write([]byte("looprail: " + why + "\n"))
	if own {
		fmt.Fprintf(t.Output, "looprail: step %s: %s\n", t.Step.Name, why)
		return next, true, nil
	}
	t.Session.Keep(sessionSpec(u), next)
	t.Session.Renewed(why)
	return next, false, nil
}

// switchWhy says why the step's session of named moved from llm row from to
// row to.
func switchWhy(t *engine.Task, named *spec.NamedAgent, from, to int, what string) string {
	return fmt.Sprintf("a new %s session: llm[%d] (%s) %s, so it runs on llm[%d] (%s)",
		named.Name, from, t.File.RowModelAt(named.Name, from, t.Step.Env), what, to, t.File.RowModelAt(named.Name, to, t.Step.Env))
}

// limitPrompt tells the row a step switched to why it takes over.
func limitPrompt(limit error) string {
	return fmt.Sprintf("\nThis step ran on another model first, which stopped at a usage limit (%v), so you take it over. It may have left some of the work done: check, then carry on from the brief above.\n", limit)
}

// keepTurn keeps the prompt and reply of turn n, which hit a usage limit,
// beside the ones the next row gets, then writes prompt, the next row's.
// A failure to keep them is logged: the step goes on.
func keepTurn(u unit, n int, prompt string) {
	t := u.t
	for _, name := range []string{"prompt", "reply"} {
		err := os.Rename(filepath.Join(t.Dir, name+".md"), filepath.Join(t.Dir, fmt.Sprintf("%s-limited-%d.md", name, n)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			warn(u, fmt.Errorf("keeping the limited turn's %s.md: %w", name, err))
		}
	}
	if err := os.WriteFile(filepath.Join(t.Dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		warn(u, fmt.Errorf("writing the next row's prompt.md: %w", err))
	}
}

// warn reports a problem that does not fail the step to its log and output.
func warn(u unit, err error) {
	line := fmt.Sprintf("looprail: step %s: %v\n", u.t.Step.Name, err)
	u.log.Write([]byte(line))
	if u.t.Output != nil {
		io.WriteString(u.t.Output, line)
	}
}

func addUsage(a, b any) any {
	x, ok := a.(harness.Usage)
	y, ok2 := b.(harness.Usage)
	if !ok || !ok2 {
		return b
	}
	return x.Add(y)
}

// exhaustionOf is the run's exhausted llm rows, or the unit's own when it
// runs outside a run's pool.
func exhaustionOf(t *engine.Task) *engine.Exhaustion {
	if t.Pool != nil && t.Pool.Exhausted != nil {
		return t.Pool.Exhausted
	}
	return engine.NewExhaustion()
}

// unit is what one unit's session writes to and starts with. A session
// outside the steps, as StartOutside starts, is read-only but for the tools
// of serverTools, needs a harness that takes MCP servers, hears each tool
// call in onTool and each compaction of its context in onCompaction.
type unit struct {
	t       *engine.Task
	log     *agentLog
	runDir  string
	servers []harness.MCPServer

	readOnly    bool
	serverTools []string
	needMCP     bool
	onTool      func(harness.ToolEvent)
	// onCompaction hears each compaction, whose line the harness writes to
	// the unit's log on its own. A step's unit sets none.
	onCompaction func(harness.Compaction)
	// stateTools gives the session the state tools of LRP-0029, which an
	// agent step of a file with [state] gets.
	stateTools bool
	// exhausted holds the llm rows a usage limit exhausted, which a named
	// agent's session skips.
	exhausted *engine.Exhaustion
}

// conversation is a session a step prompts: an ACP harness's, one over
// HTTP, or one looprail runs itself.
type conversation interface {
	Prompt(ctx context.Context, text string) (harness.Turn, error)
	BackgroundTasks() bool
	SetIdleLimit(time.Duration)
	Exited() bool
	Close() error
}

// outputsPrompter is a conversation that can hold its reply to the JSON
// schema of a step's outputs.
type outputsPrompter interface {
	PromptOutputs(ctx context.Context, text string, schema []byte) (harness.Turn, error)
}

// live is a started session and the unit it reports to, which changes when
// the engine keeps the session for a later unit, and the bridge its state
// tools reach the run through, nil for a session with none. A named agent's
// session knows its agent and the llm row it runs on.
type live struct {
	conversation
	b     *binding
	state *stateBridge
	agent *spec.NamedAgent
	row   int
}

// Close ends the session, then its state tools' bridge.
func (l *live) Close() error {
	err := l.conversation.Close()
	l.closeState()
	return err
}

// Kill ends the session at once, when its conversation can, else closes it.
// It makes live an engine.Killer.
func (l *live) Kill() error {
	if k, ok := l.conversation.(engine.Killer); ok {
		err := k.Kill()
		l.closeState()
		return err
	}
	return l.Close()
}

func (l *live) closeState() {
	if l.state != nil {
		l.state.close()
	}
}

// end closes the session a unit owns, or kills it when a person killed the
// run.
func (l *live) end(ctx context.Context) error {
	if engine.Killed(ctx) {
		return l.Kill()
	}
	return l.Close()
}

// Talk prompts the session between units, for a person deciding about a
// failure, bound to t as a unit is.
func (l *live) Talk(ctx context.Context, t *engine.Task, text string) (string, error) {
	return l.ask(ctx, t, text)
}

// session gives the unit its session. own says the unit closes it: an
// inline agent's, or a named agent's the engine keeps no lease for. A
// failover closes the lease's session and starts a new one, which the
// lease then keeps.
func (a Agent) session(ctx context.Context, u unit, failure error) (*live, bool, error) {
	t := u.t
	if t.Step.Agent.Name == "" {
		s, err := a.startInline(ctx, u)
		return s, true, err
	}
	named := t.File.NamedAgent(t.Step.Agent.Name)
	if named == nil {
		return nil, false, fmt.Errorf("agent.name: no named agent is called %s", t.Step.Agent.Name)
	}
	again := -1
	if r := t.Retry; r != nil && r.Limited && failure == nil {
		if i, ok := u.exhausted.Last(engine.AgentScope(named.Name, t.Within)); ok {
			again = i
		}
	}
	lease := t.Session
	if lease == nil {
		s, err := a.startNamed(ctx, u, named, again)
		return s, true, err
	}
	if failure != nil {
		lease.Drop()
	}
	sessSpec := sessionSpec(u)
	held, ok := lease.Session(sessSpec).(*live)
	if ok && (held.agent == nil || held.row == again || !u.exhausted.Has(held.agent.Row(held.row))) {
		held.b.bind(&u)
		liveModel(t, held)
		return held, false, nil
	}
	if ok {
		// Another step hit a usage limit on the row the held session runs on.
		lease.Drop()
	}
	s, err := a.startNamed(ctx, u, named, again)
	if err != nil {
		return nil, false, err
	}
	lease.Keep(sessSpec, s)
	if ok {
		why := switchWhy(t, named, held.row, s.row, "hit a usage limit earlier in this run")
		u.log.Write([]byte("looprail: " + why + "\n"))
		lease.Renewed(why)
	}
	return s, false, nil
}

func sessionSpec(u unit) engine.SessionSpec {
	names := make([]string, len(u.servers))
	for i, s := range u.servers {
		names[i] = s.Name
	}
	if u.stateTools {
		names = append(names, StateToolsServerName)
	}
	env := maps.Clone(u.t.Tmpdirs.Env())
	if env == nil {
		env = map[string]string{}
	}
	maps.Copy(env, u.t.Step.Env)
	return engine.SessionSpec{Cwd: u.t.Cwd, Env: env, MCP: names}
}

// startInline starts the step's inline harness, asking a person for
// another model while the harness does not offer the one asked for.
func (a Agent) startInline(ctx context.Context, u unit) (*live, error) {
	t := u.t
	model, err := AllowedModel(t.Step.Agent.Model)
	if err != nil {
		return nil, err
	}
	command := t.Step.Agent.Command
	s, err := a.startHarness(ctx, u, command, model, nil, nil)
	for {
		var bad *harness.ModelNotOfferedError
		if !errors.As(err, &bad) || t.Attention == nil {
			break
		}
		next, askErr := askModel(ctx, t, bad)
		if askErr == nil {
			next, askErr = AllowedModel(next)
		}
		if askErr != nil {
			err = fmt.Errorf("%w (and no other model was given: %v)", err, askErr)
			break
		}
		s, err = a.startHarness(ctx, u, command, next, nil, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command[0], err)
	}
	return s, nil
}

// startNamed starts the named agent on the first of its llm rows that
// starts, or on the row --set @<agent> llm=<index> pins. It skips a row a
// usage limit exhausted, but for row again, which a person's retry runs
// once more; -1 is none. When every row it would try is exhausted, it
// starts none and its error is a harness.LimitedError.
func (a Agent) startNamed(ctx context.Context, u unit, named *spec.NamedAgent, again int) (*live, error) {
	var errs []string
	tried := false
	for _, i := range named.Rows() {
		if i < 0 || i >= len(named.LLM) {
			errs = append(errs, fmt.Sprintf("llm[%d]: the agent has no such row", i))
			tried = true
			continue
		}
		row := named.Row(i)
		if i != again && u.exhausted.Has(row) {
			errs = append(errs, fmt.Sprintf("llm[%d]: hit a usage limit earlier in this run", i))
			continue
		}
		tried = true
		s, err := a.startRow(ctx, u, row)
		if err == nil {
			s.agent, s.row = named, i
			liveModel(u.t, s)
			return s, nil
		}
		errs = append(errs, fmt.Sprintf("llm[%d]: %v", i, err))
		if ctx.Err() != nil {
			break
		}
	}
	if !tried {
		return nil, &harness.LimitedError{Msg: fmt.Sprintf("agent %s has no llm row left: %s", named.Name, strings.Join(errs, "; "))}
	}
	return nil, fmt.Errorf("agent %s: no llm row started: %s", named.Name, strings.Join(errs, "; "))
}

// liveModel tells the engine which row a named agent's session runs on.
func liveModel(t *engine.Task, s *live) {
	if t.LiveModel != nil && s.agent != nil && t.File != nil {
		t.LiveModel(t.File.RowModelAt(s.agent.Name, s.row, t.Step.Env))
	}
}

func (a Agent) startRow(ctx context.Context, u unit, row spec.LLM) (*live, error) {
	if len(row.Command) == 0 && u.needMCP && (row.Provider == spec.ProviderGoinfer || slices.Contains(spec.HTTPProviders, row.Provider)) {
		return nil, fmt.Errorf("provider %s runs without a harness, which cannot take the MCP servers this session needs", row.Provider)
	}
	if len(row.Command) == 0 && row.Provider == spec.ProviderGoinfer {
		return a.startLocal(u, row)
	}
	if len(row.Command) == 0 && httpagent.Serves(row.Provider) {
		return startHTTP(u, row)
	}
	if len(row.Command) == 0 && slices.Contains(spec.HTTPProviders, row.Provider) {
		return nil, fmt.Errorf("provider %s is reached over HTTP, which looprail cannot start a session of yet", row.Provider)
	}
	command, err := harness.ResolveCommand(row.Provider, row.Command, harnessCommands(u.t.File))
	if err != nil {
		return nil, err
	}
	model, err := AllowedModel(row.Model)
	if err != nil {
		return nil, err
	}
	var env map[string]string
	if harness.IsClaude(row.Provider, row.Command) {
		m, err := harness.ParseClaudeModel(model)
		if err != nil {
			return nil, err
		}
		model, env = m.Alias, m.Env()
	}
	config := map[string]string{}
	for k, v := range row.Config {
		config[k] = fmt.Sprint(v)
	}
	s, err := a.startHarness(ctx, u, command, model, config, env)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command[0], err)
	}
	return s, nil
}

func harnessCommands(f *spec.File) map[string][]string {
	if f == nil {
		return nil
	}
	out := make(map[string][]string, len(f.Harnesses))
	for name, h := range f.Harnesses {
		out[name] = h.Command
	}
	return out
}

// turns sends the prompt and reads the step's outputs from the reply,
// asking again for JSON it cannot use.
func turns(ctx context.Context, t *engine.Task, s conversation, prompt string) engine.Result {
	gate := t.Step.Kind == spec.KindAgentGate
	res := engine.Result{}
	text := prompt
	var outputs map[string]any
	var used harness.Usage
	send := s.Prompt
	if p, ok := s.(outputsPrompter); ok {
		schema, err := OutputSchema(t.Step)
		if err != nil {
			return engine.Result{Err: err}
		}
		send = func(ctx context.Context, text string) (harness.Turn, error) {
			return p.PromptOutputs(ctx, text, schema)
		}
	}
	for fix := 0; ; fix++ {
		turn, err := send(ctx, text)
		usage := turn.Usage
		spend(t, engine.Spend{In: usage.InputTokens + usage.CachedRead + usage.CachedWrite, Out: usage.OutputTokens, Ended: true})
		used = used.Add(usage)
		res.Usage = used
		os.WriteFile(filepath.Join(t.Dir, "reply.md"), []byte(turn.Text), 0o644)
		if b, err := json.MarshalIndent(used, "", "  "); err == nil {
			os.WriteFile(filepath.Join(t.Dir, "usage.json"), append(b, '\n'), 0o644)
		}
		if err != nil {
			var limited *harness.LimitedError
			res.Err, res.Limited = err, errors.As(err, &limited)
			return res
		}
		if outputs, err = answer(t.Step, turn.Text); err == nil {
			break
		}
		if fix == jsonFixes {
			if errors.Is(err, errNoJSON) && !s.BackgroundTasks() {
				err = fmt.Errorf("%w; the harness reported no background tasks, so looprail could not wait for any", err)
			}
			res.Err = fmt.Errorf("%w (and still after asking %d times for it again)", err, fix)
			return res
		}
		os.Rename(filepath.Join(t.Dir, "reply.md"), filepath.Join(t.Dir, fmt.Sprintf("reply-%d.md", fix+1)))
		text = fixPrompt(err)
	}
	res.Outputs = outputs
	if gate {
		verdict := outputs["verdict"].(string)
		res.Accepted = verdict == t.Step.Accept
		if !res.Accepted {
			res.Err = fmt.Errorf("the verdict is %q, not %q", verdict, t.Step.Accept)
			res.Rejected = true
		}
	}
	return res
}

// jsonFixes is how many times a step asks its agent, in the same session,
// for its final JSON again when the answer has none or the wrong one.
const jsonFixes = 2

var errNoJSON = errors.New("the agent's last message does not end with a JSON object")

// answer reads the step's outputs from the JSON its agent's reply ends with.
func answer(s *spec.Step, text string) (map[string]any, error) {
	values, err := LastJSON(text)
	if err != nil {
		return nil, err
	}
	outputs, err := spec.CheckOutputs(s.Out, values)
	if err != nil {
		return nil, fmt.Errorf("the agent's JSON does not match the outputs: %w", err)
	}
	for k, v := range outputs {
		outputs[k] = spec.Normalize(v)
	}
	return outputs, nil
}

// fixPrompt asks the agent for its final message again, after a reply whose
// JSON looprail could not use.
func fixPrompt(err error) string {
	return fmt.Sprintf("looprail could not use your last message: %v.\n\nDo not redo the work. Send your final message for this step again, ending with one valid JSON object and nothing after it, holding exactly the fields this step's prompt asked for.\n", err)
}

// Prompt is what the session is sent: the brief, what the final JSON must
// hold, and the failure when an agent takes over a failed step.
func Prompt(s *spec.Step, brief string, failure error) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(brief, "\n"))
	b.WriteString("\n\n---\n\n")
	if s.Kind == spec.KindAgentGate {
		b.WriteString("You are judging, not changing anything: edit, write and delete no file, and run no command that changes one.\n\n")
	}
	b.WriteString("End your final message for this step with one JSON object and nothing after it.")
	if len(s.Out) == 0 {
		b.WriteString(" It must be empty: {}\n")
	} else {
		b.WriteString(" It must hold exactly these fields:\n\n")
		for _, name := range slices.Sorted(maps.Keys(s.Out)) {
			fmt.Fprintf(&b, "- %s: %s\n", name, describe(s, name, s.Out[name]))
		}
	}
	if failure != nil {
		fmt.Fprintf(&b, "\n%s: %v\nStart again from the brief above and make sure this does not happen again.\n", failedMarker, failure)
	}
	return b.String()
}

func describe(s *spec.Step, name string, d *spec.Decl) string {
	if s.Kind == spec.KindAgentGate && name == "verdict" {
		return fmt.Sprintf("a string; write exactly %q when the work passes, and anything else when it does not", s.Accept)
	}
	if d.Description == "" {
		return describeDecl(d)
	}
	return describeDecl(d) + ". " + d.Description
}

func describeDecl(d *spec.Decl) string {
	var parts []string
	switch d.Type {
	case "string":
		parts = append(parts, "a string")
		if d.MinLength != nil {
			parts = append(parts, fmt.Sprintf("at least %d characters", *d.MinLength))
		}
		if d.MaxLength != nil {
			parts = append(parts, fmt.Sprintf("at most %d characters", *d.MaxLength))
		}
	case "enum":
		parts = append(parts, "one of the strings "+strings.Join(quoted(d.Values), ", "))
	case "bool":
		parts = append(parts, "true or false")
	case "int", "float":
		parts = append(parts, map[string]string{"int": "a whole number", "float": "a number"}[d.Type])
		if d.Min != nil {
			parts = append(parts, fmt.Sprintf("at least %v", *d.Min))
		}
		if d.Max != nil {
			parts = append(parts, fmt.Sprintf("at most %v", *d.Max))
		}
	case "list":
		if d.Items == nil {
			parts = append(parts, "a JSON array")
			break
		}
		var fields []string
		for _, f := range slices.Sorted(maps.Keys(d.Items)) {
			fields = append(fields, fmt.Sprintf("%q (%s)", f, describeDecl(d.Items[f])))
		}
		parts = append(parts, "a JSON array of objects, each with "+strings.Join(fields, "; "))
	}
	return strings.Join(parts, ", ")
}

func quoted(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = fmt.Sprintf("%q", v)
	}
	return out
}

// LastJSON returns the JSON object the text ends with. A closing code
// fence after it is allowed.
func LastJSON(text string) (map[string]any, error) {
	text = strings.TrimSpace(text)
	text = strings.TrimSpace(strings.TrimSuffix(text, "```"))
	if !strings.HasSuffix(text, "}") {
		return nil, errNoJSON
	}
	// bad is the syntax error that got furthest, most likely the one in
	// the object the agent meant as its answer.
	var bad *json.SyntaxError
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(text[i:]))
		dec.UseNumber()
		var m map[string]any
		if err := dec.Decode(&m); err != nil || m == nil {
			var syn *json.SyntaxError
			if errors.As(err, &syn) && (bad == nil || syn.Offset > bad.Offset) {
				bad = syn
			}
			continue
		}
		if len(bytes.TrimSpace([]byte(text[i+int(dec.InputOffset()):]))) == 0 {
			return m, nil
		}
	}
	if bad != nil {
		return nil, fmt.Errorf("%w: its JSON does not parse: %v", errNoJSON, bad)
	}
	return nil, errNoJSON
}

// startHarness starts a harness that reports to u's unit, with env, the
// row's own variables, under the step's env. A gate's session is not
// read-only for now: the brief and the prompt ask it to change nothing, and
// nothing enforces it.
func (a Agent) startHarness(ctx context.Context, u unit, command []string, model string, config, env map[string]string) (*live, error) {
	t, b := u.t, &binding{}
	b.bind(&u)
	servers, bridge, err := a.withStateTools(u, b)
	if err != nil {
		return nil, err
	}
	spawn := a.spawn
	if spawn == nil {
		spawn = startSession
	}
	s, err := spawn(ctx, harness.Spec{
		Command: command, Model: model, Config: config, Cwd: t.Cwd, MCPServers: servers, ReadOnly: u.readOnly, ServerTools: u.serverTools,
		Env:       append(harness.MergeEnv(harness.MergeEnv(harness.MergeEnv(os.Environ(), t.Tmpdirs.Env()), env), t.Step.Env), CurrentRunDirEnv+"="+u.runDir),
		Stderr:    b,
		IdleLimit: t.Step.IdleWait(),
		Final:     func(text string) bool { _, err := LastJSON(text); return err == nil },
		Grace:     a.grace,
		OnTask: func(up bgtask.Update) {
			if u := b.unit(); u != nil {
				u.log.task(up)
			}
		},
		OnWaiting: func(what string) {
			u := b.unit()
			if u == nil {
				return
			}
			if what != "" {
				fmt.Fprintf(b, "looprail: waiting for %s\n", what)
			}
			if u.t.Waiting != nil {
				u.t.Waiting(what)
			}
		},
		OnContext: func(used, size int) {
			if u := b.unit(); u != nil {
				spend(u.t, engine.Spend{Context: used, Window: size})
			}
		},
		OnCompaction: func(c harness.Compaction) {
			if u := b.unit(); u != nil && u.onCompaction != nil {
				u.onCompaction(c)
			}
		},
		OnChange: func(c harness.Change) {
			if u := b.unit(); u != nil && u.t.Changed != nil {
				u.t.Changed(engine.Change{Added: c.Added, Removed: c.Removed, Edited: c.Edited, Read: c.Read, Commands: c.Commands})
			}
		},
		OnThought: b.thought,
		OnMessage: b.message,
		OnTool: func(e harness.ToolEvent) {
			if u := b.unit(); u != nil {
				u.t.Hear(u.log.tool(e))
				if u.onTool != nil {
					u.onTool(e)
				}
			}
		},
		OnFile: func(e harness.FileEvent) {
			if u := b.unit(); u != nil {
				u.log.file(e)
				hear(u.t.FileText, e.Text())
			}
		},
	})
	if err != nil {
		if bridge != nil {
			bridge.close()
		}
		return nil, err
	}
	return &live{conversation: s, b: b, state: bridge}, nil
}

func startSession(ctx context.Context, sp harness.Spec) (conversation, error) {
	s, err := harness.Start(ctx, sp)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// withStateTools is the MCP servers a session of u starts with: u's, and
// the state tools' when u has them, with the bridge they reach the run
// through.
func (a Agent) withStateTools(u unit, b *binding) ([]harness.MCPServer, *stateBridge, error) {
	if !u.stateTools {
		return u.servers, nil, nil
	}
	self := a.self
	if len(self) == 0 {
		exe, err := os.Executable()
		if err != nil {
			return nil, nil, fmt.Errorf("the state tools: %w", err)
		}
		self = []string{exe}
	}
	bridge, err := startStateBridge(b)
	if err != nil {
		return nil, nil, fmt.Errorf("the state tools: %w", err)
	}
	return append(slices.Clone(u.servers), bridge.server(self)), bridge, nil
}

// hasStateTools says whether the unit's session gets the state tools: an
// agent step's, in a file that declares state. A gate reads the state only
// through its references.
func hasStateTools(t *engine.Task) bool {
	return t.Step.Kind == spec.KindAgent && t.File != nil && len(t.File.State) > 0 && t.State.Writable()
}

// StatePrompt tells an agent step of a file with [state] what the state
// holds and how to change it. It is empty for any other unit.
func StatePrompt(t *engine.Task) string {
	if !hasStateTools(t) {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nThe run keeps a state, which lives across its steps. Read it with the tool %s, set one entry with %s and add entries to a list with %s. A change that breaks an entry's declaration changes nothing, and the tool's error names the rule it broke. The state holds:\n\n", StateGetTool, StateSetTool, StateAppendTool)
	for _, sv := range t.File.State {
		fmt.Fprintf(&b, "- %s: %s. %s\n", sv.Name, describeDecl(&sv.Decl), sv.Description)
	}
	return b.String()
}

// binding is the unit a session reports to. Nil, between the units of a
// kept session, drops what the harness says.
type binding struct {
	mu sync.Mutex
	u  *unit
}

func (b *binding) bind(u *unit) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.u = u
}

func (b *binding) unit() *unit {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.u
}

// Write sends the harness's own output to the unit's log and output.
func (b *binding) Write(p []byte) (int, error) {
	if u := b.unit(); u != nil {
		u.log.Write(p)
		if u.t.Output != nil {
			u.t.Output.Write(p)
		}
	}
	return len(p), nil
}

// thought sends a chunk of the agent's thinking to the unit's log and
// live view.
func (b *binding) thought(text string) {
	if u := b.unit(); u != nil {
		u.log.thought(text)
		u.t.Hear(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindThought, Text: text})
	}
}

// message sends a chunk of what the agent says to the unit's log and live
// view.
func (b *binding) message(text string) {
	if u := b.unit(); u != nil {
		u.log.message(text)
		u.t.Hear(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindMessage, Text: text})
	}
}

// hear calls a live hook of the task, when it has one.
func hear(f func(string), text string) {
	if f != nil {
		f(text)
	}
}

func spend(t *engine.Task, s engine.Spend) {
	if t.Spent != nil {
		t.Spent(s)
	}
}

// askModel asks a person which model to use instead of one the harness does
// not offer. Answering stop ends the step with the original error.
func askModel(ctx context.Context, t *engine.Task, bad *harness.ModelNotOfferedError) (string, error) {
	q := engine.Question{Step: t.Step.Name, Ask: fmt.Sprintf(
		"Step %s: the model %q is not offered by %s. It offers: %s. Which model should it use? (or stop)",
		t.Step.Name, bad.Model, t.Step.Agent.Command[0], strings.Join(bad.Offered, ", "))}
	if t.HasItem {
		q.Item = &t.Index
	}
	a, err := t.Attention.Ask(ctx, q)
	if err != nil {
		return "", err
	}
	answer := strings.TrimSpace(a.Value())
	if answer == "" || a.Stops() {
		return "", errors.New("the person stopped the step")
	}
	return answer, nil
}

// RetryPrompt is what a step a person answered with retry is told besides
// its prompt: the failure, its summary when there is one, and the person's
// feedback. It is empty when the step is not a retry.
func RetryPrompt(r *engine.Retry) string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n%s: %s\n", failedMarker, strings.TrimRight(r.Error, "\n"))
	if r.Summary != "" {
		fmt.Fprintf(&b, "\nSummary of what went wrong: %s\n", r.Summary)
	}
	feedback := r.Feedback
	if feedback == "" {
		feedback = "nothing more; try again."
	}
	fmt.Fprintf(&b, "\nA person reviewed the failure and says: %s\n\nStart again from the brief above, taking this into account.\n", feedback)
	return b.String()
}
