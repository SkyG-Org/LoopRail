package kinds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/bgtask"
	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/httpagent"
	"github.com/SkyG-Org/LoopRail/looprail/internal/agent/localagent"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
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
	prompt := Prompt(t.Step, brief, failure) + RetryPrompt(t.Retry)
	if err := os.WriteFile(filepath.Join(t.Dir, "prompt.md"), []byte(prompt), 0o644); err != nil {
		return engine.Result{Err: err}
	}
	log, err := os.Create(filepath.Join(t.Dir, "harness.log"))
	if err != nil {
		return engine.Result{Err: err}
	}
	defer log.Close()
	tasks := &taskLog{path: filepath.Join(t.Dir, TasksFile)}
	defer tasks.close()
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return engine.Result{Err: err}
	}
	servers, err := MCPServersFromEnv()
	if err != nil {
		return engine.Result{Err: err}
	}
	u := unit{t: t, log: log, tasks: tasks, runDir: runDir, servers: servers}
	s, own, err := a.session(ctx, u, failure)
	if err != nil {
		return engine.Result{Err: err}
	}
	if own {
		defer s.Close()
	} else {
		defer s.b.bind(nil)
	}
	s.SetIdleLimit(t.Step.IdleWait())
	res := turns(ctx, t, s.conversation, prompt)
	if summarisable(ctx, t, res) {
		res.Summary = summariseOwn(ctx, t, s.conversation, res.Err)
	}
	return res
}

// unit is what one unit's session writes to and starts with.
type unit struct {
	t       *engine.Task
	log     io.Writer
	tasks   *taskLog
	runDir  string
	servers []harness.MCPServer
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
// the engine keeps the session for a later unit.
type live struct {
	conversation
	b *binding
}

// Talk prompts the session between units, for a person deciding about a
// failure.
func (l *live) Talk(ctx context.Context, text string) (string, error) {
	turn, err := l.Prompt(ctx, text)
	return turn.Text, err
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
	lease := t.Session
	if lease == nil {
		s, err := a.startNamed(ctx, u, named)
		return s, true, err
	}
	if failure != nil {
		lease.Drop()
	}
	sessSpec := sessionSpec(u)
	if held, ok := lease.Session(sessSpec).(*live); ok {
		held.b.bind(&u)
		return held, false, nil
	}
	s, err := a.startNamed(ctx, u, named)
	if err != nil {
		return nil, false, err
	}
	lease.Keep(sessSpec, s)
	return s, false, nil
}

func sessionSpec(u unit) engine.SessionSpec {
	names := make([]string, len(u.servers))
	for i, s := range u.servers {
		names[i] = s.Name
	}
	return engine.SessionSpec{Cwd: u.t.Cwd, Env: u.t.Step.Env, MCP: names}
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
	s, err := a.startHarness(ctx, u, command, model, nil)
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
		s, err = a.startHarness(ctx, u, command, next, nil)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command[0], err)
	}
	return s, nil
}

// startNamed starts the named agent on the first of its llm rows that
// starts, or on the row --set @<agent> llm=<index> pins.
func (a Agent) startNamed(ctx context.Context, u unit, named *spec.NamedAgent) (*live, error) {
	pin := spec.AgentSet{}
	if named.Set != nil {
		pin = *named.Set
	}
	rows := make([]int, len(named.LLM))
	for i := range rows {
		rows[i] = i
	}
	if pin.LLM != nil {
		rows = []int{*pin.LLM}
	}
	var errs []string
	for _, i := range rows {
		if i < 0 || i >= len(named.LLM) {
			errs = append(errs, fmt.Sprintf("llm[%d]: the agent has no such row", i))
			continue
		}
		s, err := a.startRow(ctx, u, pinned(*named.LLM[i], pin))
		if err == nil {
			return s, nil
		}
		errs = append(errs, fmt.Sprintf("llm[%d]: %v", i, err))
		if ctx.Err() != nil {
			break
		}
	}
	return nil, fmt.Errorf("agent %s: no llm row started: %s", named.Name, strings.Join(errs, "; "))
}

func (a Agent) startRow(ctx context.Context, u unit, row spec.LLM) (*live, error) {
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
	config := map[string]string{}
	for k, v := range row.Config {
		config[k] = fmt.Sprint(v)
	}
	s, err := a.startHarness(ctx, u, command, model, config)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", command[0], err)
	}
	return s, nil
}

// pinned is row with what --set @<agent> pins in place of its own.
func pinned(row spec.LLM, pin spec.AgentSet) spec.LLM {
	if pin.Provider != nil {
		row.Provider, row.Command = *pin.Provider, nil
	}
	if pin.Command != nil {
		row.Command = pin.Command
	}
	if pin.Model != nil {
		row.Model = *pin.Model
	}
	if pin.Config != nil {
		config := maps.Clone(row.Config)
		if config == nil {
			config = map[string]any{}
		}
		for k, v := range pin.Config {
			config[k] = v
		}
		row.Config = config
	}
	return row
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

// startHarness starts a harness that reports to u's unit. A gate's session
// is not read-only for now: the brief and the prompt ask it to change
// nothing, and nothing enforces it.
func (a Agent) startHarness(ctx context.Context, u unit, command []string, model string, config map[string]string) (*live, error) {
	t, b := u.t, &binding{}
	b.bind(&u)
	tool := b.hear(func(t *engine.Task) func(string) { return t.Tool })
	file := b.hear(func(t *engine.Task) func(string) { return t.FileText })
	s, err := harness.Start(ctx, harness.Spec{
		Command: command, Model: model, Config: config, Cwd: t.Cwd, MCPServers: u.servers,
		Env:       append(harness.MergeEnv(os.Environ(), t.Step.Env), CurrentRunDirEnv+"="+u.runDir),
		Stderr:    b,
		IdleLimit: t.Step.IdleWait(),
		Final:     func(text string) bool { _, err := LastJSON(text); return err == nil },
		Grace:     a.grace,
		OnTask: func(up bgtask.Update) {
			if u := b.unit(); u != nil {
				u.tasks.add(up)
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
		OnContext: func(used int) {
			if u := b.unit(); u != nil {
				spend(u.t, engine.Spend{Context: used})
			}
		},
		OnChange: func(c harness.Change) {
			if u := b.unit(); u != nil && u.t.Changed != nil {
				u.t.Changed(engine.Change{Added: c.Added, Removed: c.Removed, Edited: c.Edited, Read: c.Read, Commands: c.Commands})
			}
		},
		OnThought: b.hear(func(t *engine.Task) func(string) { return t.Thought }),
		OnMessage: b.hear(func(t *engine.Task) func(string) { return t.Message }),
		OnTool: func(e harness.ToolEvent) {
			tool(e.Line())
		},
		OnFile: func(e harness.FileEvent) {
			file(e.Text())
		},
	})
	if err != nil {
		return nil, err
	}
	return &live{conversation: s, b: b}, nil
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

func (b *binding) hear(pick func(*engine.Task) func(string)) func(string) {
	return func(text string) {
		if u := b.unit(); u != nil {
			if f := pick(u.t); f != nil {
				f(text)
			}
		}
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

// TasksFile is the file in a step's folder that records each background
// task update its harness sent, one JSON object per line.
const TasksFile = "tasks.jsonl"

// taskLog writes the task updates to TasksFile, which is made with the
// first one.
type taskLog struct {
	path string

	mu     sync.Mutex
	f      *os.File
	closed bool
}

type taskLine struct {
	At time.Time `json:"at"`
	bgtask.Update
}

func (l *taskLog) add(u bgtask.Update) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			l.closed = true
			return
		}
		l.f = f
	}
	if b, err := json.Marshal(taskLine{At: time.Now().UTC(), Update: u}); err == nil {
		l.f.Write(append(b, '\n'))
	}
}

func (l *taskLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f != nil {
		l.f.Close()
	}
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
