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
	"github.com/SkyG-Org/LoopRail/looprail/internal/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

const failedMarker = "A previous attempt at this step failed"

// Agent runs agent and agent-gate steps: one ACP session, one turn, which
// must end with a JSON object holding the step's outputs. The turn goes on
// while the harness reports a background task or an autonomous turn live.
type Agent struct {
	// grace is how long a turn waits for a background task's autonomous
	// turn. Zero is bgtask.DefaultGrace.
	grace time.Duration
}

func (a Agent) Run(ctx context.Context, t *engine.Task) engine.Result {
	return a.run(ctx, t, nil)
}

// Failover hands the same brief and the failure to a new session.
func (a Agent) Failover(ctx context.Context, t *engine.Task, failure error) engine.Result {
	return a.run(ctx, t, failure)
}

func (a Agent) run(ctx context.Context, t *engine.Task, failure error) engine.Result {
	if err := startable(t.Step); err != nil {
		return engine.Result{Err: err}
	}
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
	model, err := AllowedModel(t.Step.Agent.Model)
	if err != nil {
		return engine.Result{Err: err}
	}
	s, err := a.startHarness(ctx, t, model, runDir, servers, log, tasks)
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
		model = next
		s, err = a.startHarness(ctx, t, model, runDir, servers, log, tasks)
	}
	if err != nil {
		return engine.Result{Err: fmt.Errorf("%s: %w", t.Step.Agent.Command[0], err)}
	}
	defer s.Close()
	res := turns(ctx, t, s, prompt)
	if summarisable(ctx, t, res) {
		res.Summary = summariseOwn(ctx, t, s, res.Err)
	}
	return res
}

// turns sends the prompt and reads the step's outputs from the reply,
// asking again for JSON it cannot use.
func turns(ctx context.Context, t *engine.Task, s *harness.Session, prompt string) engine.Result {
	gate := t.Step.Kind == looprail.KindAgentGate
	res := engine.Result{}
	text := prompt
	var outputs map[string]any
	var used harness.Usage
	for fix := 0; ; fix++ {
		turn, err := s.Prompt(ctx, text)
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
func answer(s *looprail.Step, text string) (map[string]any, error) {
	values, err := LastJSON(text)
	if err != nil {
		return nil, err
	}
	outputs, err := looprail.CheckOutputs(s.Out, values)
	if err != nil {
		return nil, fmt.Errorf("the agent's JSON does not match the outputs: %w", err)
	}
	for k, v := range outputs {
		outputs[k] = looprail.Normalize(v)
	}
	return outputs, nil
}

// fixPrompt asks the agent for its final message again, after a reply whose
// JSON looprail could not use.
func fixPrompt(err error) string {
	return fmt.Sprintf("looprail could not use your last message: %v.\n\nDo not redo the work. Send your final message again, ending with one valid JSON object and nothing after it, holding exactly the fields asked for at the start of this session.\n", err)
}

// Prompt is what the session is sent: the brief, what the final JSON must
// hold, and the failure when an agent takes over a failed step.
func Prompt(s *looprail.Step, brief string, failure error) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(brief, "\n"))
	b.WriteString("\n\n---\n\n")
	if s.Kind == looprail.KindAgentGate {
		b.WriteString("You are judging, not changing anything: edit, write and delete no file, and run no command that changes one.\n\n")
	}
	b.WriteString("End your final message with one JSON object and nothing after it.")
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

func describe(s *looprail.Step, name string, d *looprail.Decl) string {
	if s.Kind == looprail.KindAgentGate && name == "verdict" {
		return fmt.Sprintf("a string; write exactly %q when the work passes, and anything else when it does not", s.Accept)
	}
	if d.Description == "" {
		return describeDecl(d)
	}
	return describeDecl(d) + ". " + d.Description
}

func describeDecl(d *looprail.Decl) string {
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

// startHarness starts the step's harness. A gate's session is not read-only
// for now: the brief and the prompt ask it to change nothing, and nothing
// enforces it.
func (a Agent) startHarness(ctx context.Context, t *engine.Task, model, runDir string, servers []harness.MCPServer, log io.Writer, tasks *taskLog) (*harness.Session, error) {
	stderr := io.MultiWriter(log, t.Output)
	return harness.Start(ctx, harness.Spec{
		Command: t.Step.Agent.Command, Model: model, Cwd: t.Cwd, MCPServers: servers,
		Env:       append(harness.MergeEnv(os.Environ(), t.Step.Env), looprail.EnvPair(RunDirEnv, runDir)...),
		Stderr:    stderr,
		IdleLimit: t.Step.IdleWait(),
		Final:     func(text string) bool { _, err := LastJSON(text); return err == nil },
		Grace:     a.grace,
		OnTask:    tasks.add,
		OnWaiting: func(what string) {
			if what != "" {
				fmt.Fprintf(stderr, "looprail: waiting for %s\n", what)
			}
			if t.Waiting != nil {
				t.Waiting(what)
			}
		},
		OnContext: func(used int) { spend(t, engine.Spend{Context: used}) },
		OnChange: func(c harness.Change) {
			if t.Changed != nil {
				t.Changed(engine.Change{Added: c.Added, Removed: c.Removed, Edited: c.Edited, Read: c.Read, Commands: c.Commands})
			}
		},
		OnThought: t.Thought,
		OnMessage: t.Message,
		OnTool:    t.Tool,
		OnFile:    t.FileText,
	})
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

// startable fails a step whose agent is a named one: looprail loads named
// agents, but cannot start their sessions yet.
func startable(s *looprail.Step) error {
	if len(s.Agent.Command) == 0 {
		return fmt.Errorf("agent.name: the named agent %s cannot be started yet; give the step an inline agent.command", s.Agent.Name)
	}
	return nil
}
