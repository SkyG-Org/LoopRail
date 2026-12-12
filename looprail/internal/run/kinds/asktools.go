package kinds

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// AskToolsCommand is the hidden looprail command that serves an agent
// step's ask_human tool over MCP on stdio, for its harness. It knows the run
// only through the socket it is given. looprail runs ask is a person asking the
// operator, so this one is ask-tools.
const AskToolsCommand = "ask-tools"

// AskToolsServerName is the name the ask tool's server goes by in the
// agent's session.
const AskToolsServerName = "looprail-ask"

// AskHumanTool is the tool that puts a question to a person and waits for
// the answer.
const AskHumanTool = "ask_human"

// StatusPending is the status of a call the bridge answered before the
// person did, for a harness that caps a tool call: the answer comes as the
// session's next prompt.
const StatusPending askhuman.Status = "pending"

// askFailed begins the tool error of a question whose asking failed before
// an answer, a decline or a cancel. site/mds/agent-questions.md names it.
const askFailed = "asking a person failed"

// pendingGuidance is what a pending result tells the agent.
const pendingGuidance = "No answer yet, and this harness cannot wait longer inside one tool call. End your turn now, with no final message: the answer comes as your next prompt in this session, and you carry on from there."

// pendingMargin is how long before a harness's cap on a tool call the
// bridge answers a call that still waits with pending.
const pendingMargin = 10 * time.Minute

// askReply is the run's answer to one call: the tool's result, or why it
// has none. A call the run gives no result to, as when nobody can be asked,
// gets its connection closed with no reply.
type askReply struct {
	Result *askhuman.Result `json:"result,omitempty"`
	Error  string           `json:"error,omitempty"`
}

// askBridge listens, for one session, for the calls its ask tool server
// passes on, each on a connection of its own, and puts each to a person
// through the unit the session is bound to. Closing a connection withdraws
// its question.
type askBridge struct {
	*socketBridge
	b *binding
	// pendingAfter is how long a call waits before the bridge answers it
	// with pending, 0 for as long as the person takes.
	pendingAfter time.Duration
}

// startAskBridge listens on a socket of its own, as listenBridge says, for
// a session whose harness caps one tool call at limit, 0 for none.
func startAskBridge(b *binding, limit time.Duration) (*askBridge, error) {
	ab := &askBridge{b: b}
	if limit > 0 {
		ab.pendingAfter = max(limit-pendingMargin, limit/2)
	}
	var err error
	if ab.socketBridge, err = listenBridge("lra-", ab.serve); err != nil {
		return nil, err
	}
	return ab, nil
}

// server is the MCP server the harness starts for the session: looprail
// itself, by self, serving AskToolsCommand on the bridge's socket.
func (ab *askBridge) server(self []string) harness.MCPServer {
	return harness.SelfServer(AskToolsServerName, self, AskToolsCommand, ab.socket())
}

// serve reads the one call of conn, asks it, and writes the reply. The
// connection closing first withdraws the question.
func (ab *askBridge) serve(conn net.Conn) {
	defer conn.Close()
	sc := bufio.NewScanner(conn)
	sc.Buffer(nil, 16<<20)
	if !sc.Scan() {
		return
	}
	enc := json.NewEncoder(conn)
	var req askhuman.Request
	if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
		enc.Encode(askReply{Error: fmt.Sprintf("the call is not JSON: %v", err)})
		return
	}
	ctx, gone := context.WithCancel(context.Background())
	defer gone()
	go func() {
		for sc.Scan() {
		}
		gone()
	}()
	if reply, ok := ab.answer(ctx, req); ok {
		enc.Encode(reply)
	}
}

func (ab *askBridge) answer(ctx context.Context, req askhuman.Request) (askReply, bool) {
	u := ab.b.unit()
	if u == nil || u.asker == nil || u.t.Attention == nil {
		return askReply{Error: "nobody can be asked during this turn: only a step's own turn may ask a person"}, true
	}
	return u.asker.ask(ctx, u, req, ab.pendingAfter)
}

// asker is a step unit's side of ask_human: the question its agent has open,
// at most one at a time, and what the unit needs to ask it.
type asker struct {
	// ctx ends with the unit's own turn, and with the run.
	ctx    context.Context
	cancel context.CancelFunc
	// stop ends the unit's turn when nobody can be asked.
	stop   context.CancelCauseFunc
	sec    *secrets
	cwd    string
	runDir string

	mu     sync.Mutex
	open   bool
	nobody error
	asked  int
	// later is where the answer to a question answered pending comes.
	later chan askReply
}

// newAsker is the asker of a step unit of t, whose turn stop ends. Its
// questions hide the values of the step's secrets.
func newAsker(ctx context.Context, stop context.CancelCauseFunc, t *engine.Task, servers []harness.MCPServer, runDir string) *asker {
	cwd, err := filepath.Abs(t.Cwd)
	if err != nil {
		cwd = t.Cwd
	}
	a := &asker{stop: stop, sec: stepSecrets(t.Step, servers), cwd: cwd, runDir: runDir}
	a.ctx, a.cancel = context.WithCancel(ctx)
	return a
}

// end withdraws the open question and refuses any later one: the unit's own
// turn is over, as before a summary of its failure.
func (a *asker) end() {
	if a != nil {
		a.cancel()
	}
}

// nobodyErr is the engine.NobodyError an ask got, nil when none did.
func (a *asker) nobodyErr() error {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.nobody
}

// awaitLater waits for the answer to the question answered pending, and
// returns the prompt that hands it to the agent. It is false when no
// question waits so, or when ctx ends or nobody answers first.
func (a *asker) awaitLater(ctx context.Context) (string, bool) {
	if a == nil {
		return "", false
	}
	a.mu.Lock()
	later := a.later
	a.later = nil
	a.mu.Unlock()
	if later == nil {
		return "", false
	}
	select {
	case reply, ok := <-later:
		if !ok {
			return "", false
		}
		return laterPrompt(reply), true
	case <-ctx.Done():
		return "", false
	}
}

// laterPrompt hands the agent the answer to its question that ask_human
// answered pending.
func laterPrompt(reply askReply) string {
	if reply.Error != "" {
		return fmt.Sprintf("Your %s question got no usable answer: %s\n\nCarry on with the step from where you were.\n", AskHumanTool, reply.Error)
	}
	b, _ := json.Marshal(reply.Result)
	return fmt.Sprintf("This is the result of your %s question, which came after its call ended:\n\n%s\n\nCarry on with the step from where you were.\n", AskHumanTool, b)
}

// openAsk is one question the agent asked: the request, the question it
// became, and the id the front end sent it under.
type openAsk struct {
	u   *unit
	req askhuman.Request
	q   engine.Question

	mu     sync.Mutex
	id     string
	logged bool
}

type askEnd struct {
	answer engine.Answer
	err    error
	// ended is whether the ask's context was done when it returned: the run
	// or the unit's turn was cancelled, or the call withdrawn.
	ended bool
}

// ask puts req to a person and waits for the answer, until conn ends, as
// when the agent's call is withdrawn. A request askhuman refuses opens no
// question. With pendingAfter set, a call still waiting then is answered
// pending, and the answer comes through awaitLater.
func (a *asker) ask(conn context.Context, u *unit, req askhuman.Request, pendingAfter time.Duration) (askReply, bool) {
	if a.ctx.Err() != nil {
		return askReply{Error: "the step's turn is over, so nobody is asked now"}, true
	}
	if err := req.Check(); err != nil {
		return askReply{Error: err.Error()}, true
	}
	for _, o := range req.Options {
		if o.Group != "" || o.Selected {
			return askReply{Error: fmt.Sprintf("option %q sets group or selected, which %s does not take; give its id, label and description", o.ID, AskHumanTool)}, true
		}
	}
	atts, err := askhuman.ResolveAttachments(req.Attachments, a.cwd, a.runDir)
	if err != nil {
		return askReply{Error: err.Error()}, true
	}
	req.Attachments = atts
	req = a.hide(req)
	if !a.take() {
		return askReply{Error: "this step already has a question open; wait for its answer before you ask another"}, true
	}
	o := &openAsk{u: u, req: req}
	o.q = a.question(o)
	if u.t.Waiting != nil {
		u.t.Waiting("a person's answer")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	done := make(chan askEnd, 1)
	go func() {
		ans, err := u.t.Attention.Ask(ctx, o.q)
		done <- askEnd{ans, err, ctx.Err() != nil}
	}()
	var pending <-chan time.Time
	if pendingAfter > 0 {
		timer := time.NewTimer(pendingAfter)
		defer timer.Stop()
		pending = timer.C
	}
	select {
	case d := <-done:
		cancel()
		return a.finish(o, d)
	case <-conn.Done():
		cancel()
		a.finish(o, <-done)
		return askReply{}, false
	case <-pending:
		later := make(chan askReply, 1)
		a.mu.Lock()
		a.later = later
		a.mu.Unlock()
		go func() {
			defer cancel()
			if reply, ok := a.finish(o, <-done); ok {
				later <- reply
			}
			close(later)
		}()
		return askReply{Result: &askhuman.Result{Status: StatusPending, Guidance: pendingGuidance}}, true
	}
}

// take opens the unit's one question, false when one is open already.
func (a *asker) take() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.open {
		return false
	}
	a.open = true
	a.asked++
	return true
}

func (a *asker) release() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.open = false
}

// hide is req with the step's secrets hidden in every text it holds, so
// neither the question's event nor the run's log holds them.
func (a *asker) hide(req askhuman.Request) askhuman.Request {
	s := a.sec
	if s == nil {
		return req
	}
	req.Prompt = s.Hide(req.Prompt)
	opts := make([]askhuman.Option, len(req.Options))
	for i, o := range req.Options {
		opts[i] = askhuman.Option{ID: s.Hide(o.ID), Label: s.Hide(o.Label), Description: s.Hide(o.Description)}
	}
	req.Options = opts
	if len(req.Schema) > 0 {
		if hidden := s.Hide(string(req.Schema)); json.Valid([]byte(hidden)) {
			req.Schema = json.RawMessage(hidden)
		}
	}
	req.Default = s.hideValue(req.Default)
	atts := make([]askhuman.Attachment, len(req.Attachments))
	for i, at := range req.Attachments {
		at.Label = s.Hide(at.Label)
		atts[i] = at
	}
	req.Attachments = atts
	return req
}

// question is the engine's question for o: its kind and its legacy view,
// the check of an answer and the hide of the step's secrets.
func (a *asker) question(o *openAsk) engine.Question {
	t, req := o.u.t, o.req
	ask, choices := req.Legacy()
	q := engine.Question{Step: t.Step.Name, Ask: ask, Prompt: req.Prompt, Choices: choices, Source: engine.SourceAgent,
		Kind: string(req.EffectiveKind()), Schema: req.Schema, Default: req.Default}
	if t.HasItem {
		i := t.Index
		q.Item = &i
	}
	for _, opt := range req.Options {
		q.Options = append(q.Options, engine.Option{ID: opt.ID, Label: opt.Label, Description: opt.Description})
	}
	for _, at := range req.Attachments {
		q.Attachments = append(q.Attachments, engine.Attachment{Path: at.Path, Label: at.Label, Size: at.Size, Type: at.Type})
	}
	q.Check = func(ans engine.Answer) error { return a.check(req, ans) }
	q.Sent = o.sent
	if a.sec != nil {
		q.Hide = a.sec.Hide
	}
	return q
}

// check refuses an answer whose value does not fit the question, or whose
// file cannot be stored, so the question still waits.
func (a *asker) check(req askhuman.Request, ans engine.Answer) error {
	if _, err := req.Value(legacyAnswer(ans)); err != nil {
		var fe *askhuman.FieldError
		if errors.As(err, &fe) {
			return &engine.BadAnswer{Field: "values." + fe.Field, Msg: err.Error()}
		}
		return &engine.BadAnswer{Field: "values", Msg: err.Error()}
	}
	for _, f := range ans.Files {
		if err := a.checkFile(f); err != nil {
			return &engine.BadAnswer{Field: "files", Msg: err.Error()}
		}
	}
	return nil
}

func legacyAnswer(ans engine.Answer) askhuman.Answer {
	return askhuman.Answer{Action: ans.Action, Text: ans.Text, Values: ans.Values}
}

// checkFile says what is wrong with a file an answer gives: one that is not
// a regular file, or is too large to store.
func (a *asker) checkFile(path string) error {
	info, err := os.Stat(a.abs(path))
	if err != nil {
		return fmt.Errorf("file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("file %s is not a regular file", path)
	}
	if info.Size() > askhuman.MaxUploadSize {
		return fmt.Errorf("file %s is %d bytes, more than the %d allowed", path, info.Size(), askhuman.MaxUploadSize)
	}
	return nil
}

func (a *asker) abs(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(a.cwd, path)
}

// finish turns how the question ended into the tool's reply, logs it and
// frees the unit's question. When nobody can be asked it gives no reply and
// ends the unit's turn.
func (a *asker) finish(o *openAsk, d askEnd) (askReply, bool) {
	defer a.release()
	u := o.u
	if u.t.Waiting != nil {
		u.t.Waiting("")
	}
	id := o.questionID(a)
	o.logQuestion()
	var nobody *engine.NobodyError
	switch {
	case errors.As(d.err, &nobody):
		a.mu.Lock()
		a.nobody = d.err
		a.mu.Unlock()
		o.note(fmt.Sprintf("question %s: %v", id, d.err))
		a.stop(d.err)
		return askReply{}, false
	case d.err != nil && d.ended:
		o.note(fmt.Sprintf("question %s got no answer: %v", id, d.err))
		r := askhuman.Cancelled()
		return askReply{Result: &r}, true
	case d.err != nil:
		// A failure that is no cancel is not the person's choice: the agent
		// sees it as an error and decides, rather than guess on.
		o.note(fmt.Sprintf("question %s failed: %v", id, d.err))
		return askReply{Error: fmt.Sprintf("%s: %v", askFailed, d.err)}, true
	case d.answer.Declined:
		o.logAnswer(d.answer, nil)
		r := askhuman.Declined()
		return askReply{Result: &r}, true
	}
	value, err := o.req.Value(legacyAnswer(d.answer))
	if err != nil {
		o.logAnswer(d.answer, nil)
		return askReply{Error: fmt.Sprintf("the answer does not fit the question: %v", err)}, true
	}
	files, err := a.store(id, d.answer.Files)
	o.logAnswer(d.answer, files)
	if err != nil {
		return askReply{Error: err.Error()}, true
	}
	r := askhuman.Answered(value, answerText(o.req, d.answer), files)
	return askReply{Result: &r}, true
}

// answerText is what the person wrote beside the answer's value, empty when
// the text is the value itself.
func answerText(req askhuman.Request, ans engine.Answer) string {
	switch {
	case req.EffectiveKind() == askhuman.KindText:
		return ""
	case ans.Values != nil:
		return ans.Text
	case req.EffectiveKind() == askhuman.KindConfirm || req.EffectiveKind() == askhuman.KindChoice:
		if strings.TrimSpace(ans.Action) != "" {
			return ans.Text
		}
	}
	return ""
}

// store copies each file an answer gives into the run folder, under
// questions/<id>/, and returns the stored paths. A file stored there already
// stays where it is.
func (a *asker) store(id string, files []string) ([]string, error) {
	var out []string
	dir := filepath.Join(a.runDir, "questions", id)
	for _, f := range files {
		path := a.abs(f)
		if rel, err := filepath.Rel(dir, path); err == nil && filepath.IsLocal(rel) {
			out = append(out, path)
			continue
		}
		in, err := os.Open(path)
		if err != nil {
			return out, fmt.Errorf("the answer's file %s: %w", f, err)
		}
		stored, err := askhuman.StoreUpload(a.runDir, id, filepath.Base(path), in)
		in.Close()
		if err != nil {
			return out, err
		}
		out = append(out, stored)
	}
	return out, nil
}

// sent hears the id the front end sent the question under: the step waits
// for its answer, and its log records it.
func (o *openAsk) sent(id string) {
	o.mu.Lock()
	o.id = id
	o.mu.Unlock()
	o.logQuestion()
	if o.u.t.Waiting != nil {
		o.u.t.Waiting("a person's answer to question " + id)
	}
}

// questionID is the id the front end sent the question under, or, when it
// named none, one of the step's own.
func (o *openAsk) questionID(a *asker) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.id == "" {
		t := o.u.t
		name := strings.NewReplacer("/", "-", `\`, "-").Replace(t.Step.Name)
		o.id = fmt.Sprintf("%s~%d", name, t.Loop)
		if t.HasItem {
			o.id += fmt.Sprintf("~%d", t.Index)
		}
		a.mu.Lock()
		o.id += fmt.Sprintf("-%d", a.asked)
		a.mu.Unlock()
	}
	return o.id
}

// logQuestion writes the question to the step's log, once.
func (o *openAsk) logQuestion() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.logged || o.u.log == nil {
		return
	}
	o.logged = true
	q := o.q
	data := logs.QuestionData{ID: o.id, Choices: q.Choices, Source: q.Source, Prompt: q.Prompt, Kind: q.Kind, Schema: q.Schema, Default: q.Default}
	for _, opt := range q.Options {
		data.Options = append(data.Options, logs.QuestionOption{ID: opt.ID, Label: opt.Label, Description: opt.Description})
	}
	for _, at := range q.Attachments {
		data.Attachments = append(data.Attachments, logs.QuestionAttachment{Path: at.Path, Label: at.Label, Size: at.Size, Type: at.Type})
	}
	o.u.log.w.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindQuestion, Text: q.Ask, Data: data})
}

// logAnswer writes the person's answer to the step's log, with the files it
// stored.
func (o *openAsk) logAnswer(ans engine.Answer, files []string) {
	if o.u.log == nil {
		return
	}
	text := ans.Text
	if text == "" {
		text = ans.Action
	}
	if files == nil {
		files = ans.Files
	}
	o.mu.Lock()
	id := o.id
	o.mu.Unlock()
	o.u.log.w.Write(logs.Entry{Source: logs.SourceHuman, Kind: logs.KindAnswer, Text: text,
		Data: logs.AnswerData{ID: id, Choice: ans.Action, Values: ans.Values, Files: files, Declined: ans.Declined}})
}

// note writes a line of looprail's own about the question to the step's
// log.
func (o *openAsk) note(line string) {
	if o.u.log != nil {
		o.u.log.Write([]byte("looprail: " + line + "\n"))
	}
}

// hasAskTools says whether a unit's session gets ask_human: an agent or
// agent-gate step's, in a run that has someone to ask.
func hasAskTools(t *engine.Task) bool {
	return (t.Step.Kind == spec.KindAgent || t.Step.Kind == spec.KindAgentGate) && t.Attention != nil
}

// AskPrompt tells a session that has ask_human when to use it. It is empty
// for any other.
func AskPrompt(t *engine.Task) string {
	if !hasAskTools(t) {
		return ""
	}
	return fmt.Sprintf("\nYou can ask a person with the tool %s, which waits for the answer. Use it only for an ambiguity that neither the repository nor this brief can settle, and ask one precise question, with the options when there are some.\n", AskHumanTool)
}

// AskTools is the client side of the bridge: the ask_human tool an
// AskToolsCommand serves, each call passed on to the run on a connection of
// its own.
type AskTools struct {
	socket string
}

// NewAskTools is the ask tool of the run whose session listens on socket.
func NewAskTools(socket string) (*AskTools, error) {
	info, err := os.Stat(socket)
	if err != nil {
		return nil, err
	}
	if info.Mode().Type() != os.ModeSocket {
		return nil, fmt.Errorf("%s is not a socket", socket)
	}
	return &AskTools{socket: socket}, nil
}

// call passes one question on to the run and waits for its reply. ctx
// ending, as when the agent's call is cancelled, closes the connection,
// which withdraws the question.
func (a *AskTools) call(ctx context.Context, req askhuman.Request) (askhuman.Result, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", a.socket)
	if err != nil {
		return askhuman.Result{}, fmt.Errorf("the run is gone: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	b, err := json.Marshal(req)
	if err != nil {
		return askhuman.Result{}, err
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return askhuman.Result{}, fmt.Errorf("the run is gone: %w", err)
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(nil, 16<<20)
	if !sc.Scan() {
		if ctx.Err() != nil {
			return askhuman.Result{}, ctx.Err()
		}
		return askhuman.Result{}, errors.New("no answer came: the run ended the step's turn")
	}
	var reply askReply
	if err := json.Unmarshal(sc.Bytes(), &reply); err != nil {
		return askhuman.Result{}, err
	}
	if reply.Error != "" {
		return askhuman.Result{}, errors.New(reply.Error)
	}
	if reply.Result == nil {
		return askhuman.Result{}, errors.New("the run sent no result")
	}
	return *reply.Result, nil
}

// askOption, askAttachment and askInput describe ask_human's arguments for
// its input schema. The call itself is read as an askhuman.Request, whose
// schema stays raw, so a form keeps the order of its fields.
type askOption struct {
	ID          string `json:"id" jsonschema:"The option's id, which the answer names."`
	Label       string `json:"label,omitempty" jsonschema:"What the person reads for the option."`
	Description string `json:"description,omitempty" jsonschema:"More about the option."`
}

type askAttachment struct {
	Path  string `json:"path" jsonschema:"The file's path, relative to your working directory or absolute. It must be inside your working directory or the run folder."`
	Label string `json:"label,omitempty" jsonschema:"What the file is."`
}

type askInput struct {
	Prompt      string          `json:"prompt" jsonschema:"The one precise question, with what the person needs to answer it."`
	Kind        string          `json:"kind,omitempty" jsonschema:"The shape of the answer: text, the default, confirm for yes or no, choice for one option's id, multi_choice for a list of option ids, or form for an object of the fields schema describes."`
	Options     []askOption     `json:"options,omitempty" jsonschema:"The options of a choice or multi_choice question."`
	Schema      map[string]any  `json:"schema,omitempty" jsonschema:"A form question's JSON Schema: an object whose properties are of type string, number, integer, boolean or array, with required, title, description, default, enum, minimum, maximum, minLength, maxLength, pattern, items, minItems, maxItems and uniqueItems. An array's items are of type string, number, integer or boolean, or an object whose properties are each of those types, and whose additionalProperties, true when left out, is true, false or the schema of one of those types."`
	Default     any             `json:"default,omitempty" jsonschema:"The answer an empty reply takes: a whole answer of the kind."`
	Attachments []askAttachment `json:"attachments,omitempty" jsonschema:"Up to 10 files to show with the question, each at most 20 MB."`
}

type askOutput struct {
	Status   string   `json:"status" jsonschema:"answered, declined when the person left it to you, cancelled when the question was withdrawn, or pending when the answer comes as your next prompt."`
	Value    any      `json:"value,omitempty" jsonschema:"The answer, of the question's kind: a string, a boolean, an option id, a list of option ids or the form's object."`
	Text     string   `json:"text,omitempty" jsonschema:"What the person wrote beside the answer."`
	Files    []string `json:"files,omitempty" jsonschema:"The paths of the files the person gave, stored in the run folder."`
	Guidance string   `json:"guidance,omitempty" jsonschema:"What to do when no answer came."`
}

const askDescription = "Ask a person one question and wait for the answer, for as long as they take. " +
	"Use it only for an ambiguity that neither the repository nor your brief can settle. " +
	"The answer's value has the question's kind. A person may decline, leaving it to you: then follow the guidance. " +
	"A tool error that begins '" + askFailed + "' is no answer: do what your brief says for it, or, when it says nothing, stop and say what you needed rather than guess. " +
	"One question may be open at a time."

// Register adds ask_human to m.
func (a *AskTools) Register(m *mcp.Server) {
	in, err := jsonschema.For[askInput](nil)
	if err != nil {
		panic(err)
	}
	out, err := jsonschema.For[askOutput](nil)
	if err != nil {
		panic(err)
	}
	m.AddTool(&mcp.Tool{Name: AskHumanTool, Description: askDescription, InputSchema: in, OutputSchema: out},
		func(ctx context.Context, call *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var req askhuman.Request
			if raw := call.Params.Arguments; len(raw) > 0 {
				if err := json.Unmarshal(raw, &req); err != nil {
					return toolError(fmt.Errorf("the arguments: %w", err)), nil
				}
			}
			res, err := a.call(ctx, req)
			if err != nil {
				return toolError(err), nil
			}
			b, err := json.Marshal(res)
			if err != nil {
				return nil, err
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}, StructuredContent: json.RawMessage(b)}, nil
		})
}

func toolError(err error) *mcp.CallToolResult {
	var res mcp.CallToolResult
	res.SetError(err)
	return &res
}
