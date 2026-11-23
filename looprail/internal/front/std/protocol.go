package std

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Message is one line of the --std protocol, an event looprail writes or a
// reply it reads. Protocol builds it from the types this package emits and
// from engine.Event's JSON, so a field added there without a description
// here fails the build of the guide.
type Message struct {
	Name      string  `json:"name"`
	Direction string  `json:"direction"` // "event" or "reply"
	When      string  `json:"when"`
	Example   string  `json:"example"`
	Fields    []Field `json:"fields"`
}

// wireField is one JSON field of a line, named as it appears on the wire.
// A dotted name is a field of a nested object (inputs.fields.name).
type wireField struct {
	Name string
	Type string
	What string
}

// Protocol is the --std protocol as the code speaks it.
func Protocol() ([]Message, error) {
	saved := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	later := saved.Add(3*time.Minute + 7*time.Second)
	minL := spec.Int(1)
	def := spec.Int(2)
	one := 1.0
	item := 2
	waiting := 1
	accepted := true
	step, err := json.Marshal(engine.Event{
		Step: "check", Kind: spec.KindAgentGate, Status: "passed", Loops: 1, Accepted: true,
		Item: &item, Started: &saved, Finished: &later, Model: "claude-agent-acp opus",
		Brief: "/w/briefs/check.md", Input: "brief check.md", Output: "verdict=pass",
		Tokens:  &engine.Tokens{In: 120400, Out: 6100},
		Changes: &engine.Changes{Added: 231, Removed: 23, FilesEdited: 3, FilesRead: 12},
		Run:     &engine.Changes{Added: 1231, Removed: 123, FilesEdited: 17, FilesRead: 42},
		Files: &engine.Files{Read: []string{"go.mod", "internal/check/check.go"}, Edited: []string{"internal/check/check.go"},
			Commands: []string{"go test ./internal/check"}},
	})
	if err != nil {
		return nil, err
	}
	full, err := json.Marshal(engine.Event{
		Step: "check", Kind: spec.KindAgentGate, Status: "failed", Loops: 2, Accepted: true,
		Error: "boom", Outcome: "limited", Item: &item, Started: &saved, Finished: &later,
		Model: "m", Brief: "b", Input: "i", Output: "o", Tokens: &engine.Tokens{In: 1, Out: 2, Context: 3}, Waiting: "w", Retry: 1, Feedback: "Run the tests with -count=1.", Session: "a new coder session: the step's cwd differs from the live session's",
		Changes: &engine.Changes{Added: 1, Removed: 2, FilesRead: 3}, Run: &engine.Changes{Added: 4, Removed: 5, FilesRead: 6},
		Files: &engine.Files{Read: []string{"a"}, ReadDropped: 1, Edited: []string{"b"}, EditedDropped: 2, Commands: []string{"c"}, CommandsDropped: 3},
	})
	if err != nil {
		return nil, err
	}
	msgs := []Message{
		line("inputs", "event", "Before anything runs, only when a static input is missing or wrong. An input with no default is required.",
			inputsEvent{Event: "inputs", Fields: []Field{
				{Name: "slug", Type: "string", Description: "A short name for the branch.", MinLength: &minL},
				{Name: "count", Type: "int", Description: "How many to make.", Min: &one, Default: &def},
			}}, inputsEvent{}),
		line("error", "event", "A reply, or an input the command line gave, is wrong, or a reply arrived that nothing is waiting for. error is bad input (with message, and field when it is about one input or continue) or not waiting (with id or step for an answer, or message for inputs or continue).",
			errorEvent{Event: "error", Error: "bad input", Field: "slug", Message: `"" is 0 characters, below min_length 1`}, errorEvent{}),
		line("checkpoint", "event", "Before any step, when the run folder holds a checkpoint and neither --continue nor --fresh was passed. Nothing runs until the reply comes.",
			checkpointEvent{Event: "checkpoint", Dir: "/work/.looprail/runs/change-ab12cd34", Saved: saved, Finished: []string{"branch"}}, checkpointEvent{}),
		{
			Name: "step", Direction: "event", Example: pretty(step),
			When:   "A step, or one item of a for_each step, changed state. finished_at is set only once it ended. tokens.in and tokens.out count the turns that ended; tokens.context is the size of a turn still running, and a step event goes out, status unchanged, each time a harness reports one, and each time what an agent step waits for (waiting) changes, and each time an agent's tool call that changed or read files or ran a command finished, and each time a shell step starts a command. A continued run starts the token count and the changes again. The first step event of a run comes with one for every other step of the file, in the file's order, the pending ones included, so a reader knows all the steps before any runs. A step a checkpoint marks finished is sent once, as passed or skipped, when a continued run starts. A looprail step's steps are named <looprail step>[<item>]/<step>.",
			Fields: fieldsOf("step", nil, stepKeys(full)),
		},
		line("question", "event", "A human step, or a failover, asks a person. id is q1, q2, ... in the order the run asks, unique within the run. A failover's question carries failure and the choices retry, skip and stop, or skip and stop once the step spent its max_retries, with feedback (while retries are left) and ask after them when a failed gate's on_fail target, or the gate itself, names an agent whose session is live; a human step's carries the choices it declares. An answer to a failover that names no offered action is refused and the question asked again. A client that reads neither still gets an ask it can answer with text: a failover's ends in Continue, or stop? A question whose id already waits replaces it: the run's operator sends a failure's question again with its response in failure.operator and, when it proposes a fix step, the choice fix, and an answer is checked against the choices of the latest one. A client that keeps only the first still gets an answer accepted, but not fix.",
			question{Event: "question", ID: "q3", Step: "ci", Ask: "Step ci failed: run[0] (sh ci.sh) exited 1\nFAIL TestLogin\nlog: /w/.looprail/runs/x/logs/0001/ci~1. Continue, or stop?",
				Choices: append(slices.Clone(engine.FailureChoices), engine.ActionFeedback, engine.ActionAsk), Failure: &engine.Failure{Error: "run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin", Log: "/w/.looprail/runs/x/logs/0001/ci~1", Summary: "TestLogin fails", Reply: "The login fixture is missing from testdata."}}, question{}),
		line("operator", "event", "The run's operator did something: it started, wrote a note on a step or on the run, ended an investigation, ran a script, proposed a fix step, gave up, reflected or failed, or a person ran its fix step. Only a run with an operator sends it, and the run never waits for it. When it failed, its failure question stands and is answered as before. text is at most 300 characters; the whole note is in the run folder's operator/notes.md.",
			operatorEvent{Event: "operator", Kind: engine.OperatorInvestigation, Step: "test", Text: "The fixture testdata/login.json was never copied to .tmp/.", Tokens: &engine.Tokens{In: 18200, Out: 900}, Seconds: 41.5, Verdict: engine.VerdictAnswer}, operatorEvent{}),
		line("limits", "event", "How many units hold a slot of each limit key, and how many wait for one. At most once every 250 ms, and only when the numbers changed; the last numbers always go out before done.",
			limitsEvent{Event: "limits", Limits: map[string]limit{
				"agent.claude-agent-acp": {Max: 2, InUse: 2, Waiting: &waiting},
				"shell":                  {InUse: 1},
			}}, limitsEvent{}),
		line("live", "event", "A line of an agent's thinking, or a tool call of an agent, while its step runs. Not part of any step event, and not kept: a reader that wants a trail shows the last few. A thought goes out once its line is complete, at most 300 characters.",
			liveEvent{Event: "live", Step: "code", Kind: "tool", Text: "Read main.go"}, liveEvent{}),
		line("done", "event", "Always the last line. exit is the run's exit code: 0 passed, 1 a step failed, 2 the invocation or the file was wrong. end says how the run ended, which the exit code alone does not: a run stopped by a signal and a run whose step failed both exit non-zero.",
			doneEvent{Event: "done", Exit: 0, End: "passed", Changes: &engine.Changes{Added: 1231, Removed: 123, FilesEdited: 17, FilesRead: 42}}, doneEvent{}),
		line("inputs", "reply", "Answers an inputs event. Merged over the inputs the command line gave. Each input still wrong gets a bad input error, and the run waits again.",
			inputsReply{Inputs: map[string]any{"slug": "fix-login"}}, inputsReply{}),
		line("continue", "reply", "Answers a checkpoint event. Anything other than true or false gets bad input with field continue.",
			continueReply{Continue: &accepted}, continueReply{}),
		line("answer", "reply", "Answers a question, with action, text or both. Answer by the question's id: answer is a question id first, and a step name only when no waiting question has that id, so a step named like an id, such as q2, is answered by name only while no question q2 waits. The step name is kept for older producers. For a for_each step, answer each question by its id. An action the question does not offer gets bad input with field action, and the question still waits. An answer with text alone means what it always has: stop stops, and anything else continues past a failure.",
			answerReply{Answer: "q3", Action: "feedback", Text: "The login fixture is in testdata; use it."}, answerReply{}),
	}
	for i := range msgs {
		if err := documented(msgs[i]); err != nil {
			return nil, err
		}
	}
	return msgs, nil
}

// Replies, the lines a caller writes. Their JSON tags are the reply format.
type inputsReply struct {
	Inputs map[string]any `json:"inputs"`
}

type continueReply struct {
	Continue *bool `json:"continue"`
}

type answerReply struct {
	Answer string `json:"answer"`
	Action string `json:"action,omitempty"`
	Text   string `json:"text,omitempty"`
}

func line(name, dir, when string, example, shape any) Message {
	b, err := json.Marshal(example)
	if err != nil {
		panic(err)
	}
	return Message{Name: name, Direction: dir, When: when, Example: pretty(b), Fields: fieldsOf(name, shape, nil)}
}

func pretty(b []byte) string {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return string(b)
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(b)
	}
	return string(out)
}

func stepKeys(b []byte) map[string]bool {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		panic(err)
	}
	keys := map[string]bool{}
	for k, v := range m {
		keys["step."+k] = true
		if k == "tokens" || k == "changes" || k == "run_changes" || k == "files" {
			for tk := range v.(map[string]any) {
				keys["step."+k+"."+tk] = true
			}
		}
	}
	return keys
}

func fieldsOf(name string, shape any, extra map[string]bool) []Field {
	keys := extra
	if shape != nil {
		keys = map[string]bool{}
		walk(name, reflect.TypeOf(shape), keys)
	}
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	out := make([]Field, len(names))
	for i, k := range names {
		doc, ok := protocolFields[k]
		if !ok {
			out[i] = Field{Name: k}
			continue
		}
		out[i] = Field{Name: strings.TrimPrefix(k, name+"."), Type: doc.Type, Description: doc.What}
	}
	return out
}

func walk(prefix string, t reflect.Type, keys map[string]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for i := range t.NumField() {
		sf := t.Field(i)
		tag := sf.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		path := prefix + "." + name
		keys[path] = true
		ft := sf.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch ft.Kind() {
		case reflect.Struct:
			if ft != reflect.TypeOf(time.Time{}) {
				walk(path, ft, keys)
			}
		case reflect.Slice, reflect.Map:
			et := ft.Elem()
			for et.Kind() == reflect.Pointer {
				et = et.Elem()
			}
			if et.Kind() == reflect.Struct && et != reflect.TypeOf(time.Time{}) {
				walk(path, et, keys)
			}
		}
	}
}

func documented(m Message) error {
	var missing []string
	for _, f := range m.Fields {
		if f.Description == "" {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("--std %s %s has no description for %s", m.Direction, m.Name, strings.Join(missing, ", "))
	}
	return nil
}

// protocolFields names every JSON field the --std types can emit. A key is
// <line>.<json path>. Protocol fails when a type grows a field that is not here.
var protocolFields = map[string]wireField{
	"inputs.event":  {Type: "string", What: "Always inputs."},
	"inputs.fields": {Type: "array", What: "One entry per static input still to ask for, in the file's order."},

	"inputs.fields.name":        {Type: "string", What: "The input's name."},
	"inputs.fields.type":        {Type: "string", What: "The input's type: string, int, float, bool, enum or list."},
	"inputs.fields.description": {Type: "string", What: "What the input is for."},
	"inputs.fields.values":      {Type: "array of string", What: "An enum's allowed values."},
	"inputs.fields.min":         {Type: "number", What: "A number input's lower bound."},
	"inputs.fields.max":         {Type: "number", What: "A number input's upper bound."},
	"inputs.fields.min_length":  {Type: "integer", What: "A string input's shortest length."},
	"inputs.fields.max_length":  {Type: "integer", What: "A string input's longest length."},
	"inputs.fields.default":     {Type: "any", What: "The value an empty answer takes. Absent means the input is required."},

	"error.event":   {Type: "string", What: "Always error."},
	"error.error":   {Type: "string", What: "bad input or not waiting."},
	"error.field":   {Type: "string", What: "The input the bad input is about, or continue."},
	"error.id":      {Type: "string", What: "The question id a not waiting answer named."},
	"error.step":    {Type: "string", What: "The step a not waiting answer named."},
	"error.message": {Type: "string", What: "Why a bad input was refused, or which reply was not waited for."},

	"checkpoint.event":    {Type: "string", What: "Always checkpoint."},
	"checkpoint.dir":      {Type: "string", What: "The run folder."},
	"checkpoint.saved":    {Type: "string", What: "When the checkpoint was saved, RFC 3339."},
	"checkpoint.finished": {Type: "array of string", What: "The steps the checkpoint marks finished."},

	"step.event":                    {Type: "string", What: "Always step."},
	"step.step":                     {Type: "string", What: "The step's name, or <looprail step>[<item>]/<step> for a step of a looprail step."},
	"step.item":                     {Type: "integer", What: "The for_each item, from 0. Absent for a step that does not run per item."},
	"step.status":                   {Type: "string", What: "The step's status: pending, running, passed, failed or skipped."},
	"step.loops":                    {Type: "integer", What: "How many times the step has run, counting the one in flight."},
	"step.accepted":                 {Type: "boolean", What: "Set on a gate: whether it accepted."},
	"step.error":                    {Type: "string", What: "Why a failed step failed."},
	"step.outcome":                  {Type: "string", What: "limited for a usage limit, rejected for a gate whose verdict or exit was not accepted, as against a crash. Absent otherwise."},
	"step.started_at":               {Type: "string", What: "When the step started, RFC 3339."},
	"step.finished_at":              {Type: "string", What: "When the step ended, RFC 3339. Absent while it runs."},
	"step.model":                    {Type: "string", What: "The harness and model of an agent step. A named agent shows its live llm row, a Claude row with its pinned version, such as `claude-agent-acp claude-opus-5-5`."},
	"step.brief":                    {Type: "string", What: "The absolute path of an agent step's brief."},
	"step.input":                    {Type: "string", What: "One line on what the step is given."},
	"step.output":                   {Type: "string", What: "One line on what the step produced."},
	"step.tokens":                   {Type: "object", What: "What the step's agents spent over every loop so far."},
	"step.tokens.in":                {Type: "integer", What: "Input tokens of the turns that ended, cached tokens included."},
	"step.tokens.out":               {Type: "integer", What: "Output tokens of the turns that ended."},
	"step.tokens.context":           {Type: "integer", What: "The context size of a turn still running."},
	"step.changes":                  {Type: "object", What: "What the step's agents changed and read over every loop so far, counted from their finished tool calls, not from git. Absent before they changed or read anything."},
	"step.changes.added":            {Type: "integer", What: "Lines the step's edits added: the lines of a diff's newText outside its common lines with oldText, every line of a new file."},
	"step.changes.removed":          {Type: "integer", What: "Lines the step's edits removed: the lines of a diff's oldText outside its common lines with newText."},
	"step.changes.files_edited":     {Type: "integer", What: "Distinct files the step's edit tool calls changed. Left out when none."},
	"step.changes.files_read":       {Type: "integer", What: "Distinct files the step's read tool calls named."},
	"step.run_changes":              {Type: "object", What: "The whole run's changes so far, those of its looprail steps included, on every step event once the run's agents changed or read anything. Each count only grows."},
	"step.run_changes.added":        {Type: "integer", What: "Lines the run's edits added so far."},
	"step.run_changes.removed":      {Type: "integer", What: "Lines the run's edits removed so far."},
	"step.run_changes.files_edited": {Type: "integer", What: "Distinct files the run's agents edited so far, each counted once whichever step edited it. Left out when none."},
	"step.run_changes.files_read":   {Type: "integer", What: "Distinct files the run's agents read so far, each counted once whichever step read it."},
	"step.files":                    {Type: "object", What: "Which files the step's agents read and edited and which commands the step ran, over every loop so far: an agent's execute tool calls, failed ones included, and each command of a shell step's run. Sent when a list changed and when the step's status did, absent otherwise: keep the last one sent. Each list keeps its first 200 entries and counts the rest in its _dropped field."},
	"step.files.read":               {Type: "array of string", What: "Distinct files the step's read tool calls named, in the order first read, relative to the step's working directory when inside it."},
	"step.files.read_dropped":       {Type: "integer", What: "Files read past the first 200, not listed. Left out when none."},
	"step.files.edited":             {Type: "array of string", What: "Distinct files the step's edit tool calls changed, in the order first edited, relative to the step's working directory when inside it."},
	"step.files.edited_dropped":     {Type: "integer", What: "Files edited past the first 200, not listed. Left out when none."},
	"step.files.commands":           {Type: "array of string", What: "The commands the step ran, in order, repeats included."},
	"step.files.commands_dropped":   {Type: "integer", What: "Commands run past the first 200, not listed. Left out when none."},
	"step.waiting":                  {Type: "string", What: "What a running agent step waits for once its agent's turn ended, such as 2 background tasks: looprail-dev test affected, sleep 60. Absent when it waits for nothing, and on a step that ended."},
	"step.retry":                    {Type: "integer", What: "Which retry of its loop the step runs, after a person answered its failure with the action retry or feedback: 1 for the first. Absent before any retry. Retries do not count in loops."},
	"step.feedback":                 {Type: "string", What: "What the person who asked for the retry said, in a retry or a feedback answer, absent when they said nothing. The step event of each retry carries its own."},
	"step.session":                  {Type: "string", What: "Why the step's named agent got a new session in place of the live one its lifetime shares: the harness exited, the live row hit a usage limit, or the step's cwd, env or MCP servers differ from the live session's. Absent when the step reuses the live session or starts the first."},

	"question.event": {Type: "string", What: "Always question."},
	"question.id":    {Type: "string", What: "The question's id, q1, q2, ... in the order the run asks."},
	"question.step":  {Type: "string", What: "The step that asks, named as in a step event."},
	"question.item":  {Type: "integer", What: "The for_each item, when the step runs per item."},
	"question.ask":   {Type: "string", What: "The question, as the step asked it."},

	"question.choices":                               {Type: "array of string", What: "The actions an answer may name: retry, skip and stop for a failure (skip and stop alone once the step spent its max_retries), followed by feedback (while retries are left) and ask when the failed step is a gate and the named agent of its on_fail target, or its own, has a live session, or a human step's declared choices, and fix once the run's operator proposed a fix step for the failure. Absent when the question offers none."},
	"question.failure":                               {Type: "object", What: "Set when a step failed and asks whether to go on."},
	"question.failure.error":                         {Type: "string", What: "The step's error, without the output tail."},
	"question.failure.output":                        {Type: "string", What: "The end of the failed command's output: its last 80 lines, at most about 8 KB. Absent when the failure was not a command's."},
	"question.failure.log":                           {Type: "string", What: "The absolute path of the failed step run's log folder, `logs/<session>/<step>~<loop>[~<item>]/`, whose records hold the failed command's whole output, the records of a failed api or mcp call, or the failed agent's thoughts, messages and tool calls."},
	"question.failure.summary":                       {Type: "string", What: "At most four sentences, written in the live session of an agent that saw the work, on what failed and the likely cause; a fixed sentence for a usage limit; or could not generate summary when that session did not answer in 10 seconds. Absent when no live agent session saw the work."},
	"question.failure.reply":                         {Type: "string", What: "What the agent's live session answered the last ask. The question is asked again with it after each ask. Absent before any."},
	"question.failure.session_error":                 {Type: "string", What: "Why the last ask or feedback to the agent's live session, or the fix that runs before a retry with feedback of a step that is not an agent step, failed or timed out. The question is asked again with it, and the step did not run again. Absent when the last session worked."},
	"question.failure.operator":                      {Type: "object", What: "The run's operator's response once it investigated the failure, in the fixed sections of LRP-0025. It recommends; a person decides. Absent with no operator and before its response."},
	"question.failure.operator.verdict":              {Type: "string", What: "answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page; neither of the last two counts as resolved."},
	"question.failure.operator.what_happened":        {Type: "string", What: "What happened, in the operator's words."},
	"question.failure.operator.likely_cause":         {Type: "string", What: "The likely cause. Absent when the operator gave up."},
	"question.failure.operator.confidence":           {Type: "string", What: "How sure the operator is of the likely cause: high, medium or low."},
	"question.failure.operator.recommended":          {Type: "object", What: "The answer the operator recommends. Absent when it recommends none."},
	"question.failure.operator.recommended.choice":   {Type: "string", What: "One of the question's choices."},
	"question.failure.operator.recommended.text":     {Type: "string", What: "The feedback text to answer with. Absent when none."},
	"question.failure.operator.recommended.evidence": {Type: "string", What: "What the recommendation rests on, such as log lines."},
	"question.failure.operator.fix":                  {Type: "object", What: "A fix step the operator proposes, which the choice fix runs as the step fix-<number> of this run only. Absent when it proposes none."},
	"question.failure.operator.fix.number":           {Type: "integer", What: "The proposal's number, as in operator/proposals/<number>.toml."},
	"question.failure.operator.fix.kind":             {Type: "string", What: "shell for a step that runs commands, agent for one that runs a brief."},
	"question.failure.operator.fix.description":      {Type: "string", What: "What the fix step does."},
	"question.failure.operator.fix.commands":         {Type: "array of string", What: "The commands a shell fix step runs. Absent for an agent fix step."},
	"question.failure.operator.fix.brief":            {Type: "string", What: "The brief an agent fix step runs. Absent for a shell fix step."},
	"question.failure.operator.access_missing":       {Type: "array", What: "The access the operator did not have, one entry per request. Absent when it had all it needed, which shows as none."},
	"question.failure.operator.access_missing.what":  {Type: "string", What: "What the operator could not reach."},
	"question.failure.operator.access_missing.why":   {Type: "string", What: "Why it would have helped."},
	"question.failure.operator.would_help":           {Type: "array of string", What: "What else would help find the cause."},
	"question.failure.operator.looked_at":            {Type: "array of string", What: "What the operator looked at, when it gave up."},
	"question.failure.operator.ruled_out":            {Type: "array of string", What: "What the operator ruled out, when it gave up."},

	"operator.event":          {Type: "string", What: "Always operator."},
	"operator.kind":           {Type: "string", What: "What the operator did: started, note, title for the run's title it set, investigation, script, proposal, gave_up, reflect, failed, or fix for a fix step a person ran."},
	"operator.step":           {Type: "string", What: "The step it is about, named as in step events. Absent when it is about the run itself."},
	"operator.item":           {Type: "integer", What: "The for_each item it is about. Absent for any other step."},
	"operator.text":           {Type: "string", What: "The note for note, the title for title, why it failed for failed, and a line on what it did for the others, at most 300 characters. Absent when it has none."},
	"operator.tokens":         {Type: "object", What: "What the operator's turn spent. Absent for an event that is not a turn's."},
	"operator.tokens.in":      {Type: "integer", What: "Input tokens of the turn, cached tokens included."},
	"operator.tokens.out":     {Type: "integer", What: "Output tokens of the turn."},
	"operator.tokens.context": {Type: "integer", What: "The context size of the turn."},
	"operator.seconds":        {Type: "number", What: "How long the turn took. Absent for an event that is not a turn's."},
	"operator.verdict":        {Type: "string", What: "How an investigation ended: answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page."},
	"operator.edited":         {Type: "boolean", What: "Set on a fix event when a person replaced the proposed command or brief with an answer's text."},

	"limits.event":  {Type: "string", What: "Always limits."},
	"limits.limits": {Type: "object", What: "One entry per limit key in use or capped. The key is the limit's name, such as shell or agent.claude-agent-acp."},

	"limits.limits.max":     {Type: "integer", What: "The cap, from the file or --limit. Absent when the key has no cap."},
	"limits.limits.in_use":  {Type: "integer", What: "How many units hold a slot of the key."},
	"limits.limits.waiting": {Type: "integer", What: "How many units wait for a slot. Present only when the key has a cap."},

	"live.event": {Type: "string", What: "Always live."},
	"live.step":  {Type: "string", What: "The step the line comes from, named as in step events."},
	"live.item":  {Type: "integer", What: "The item of a for_each step the line comes from. Absent for any other step."},
	"live.kind":  {Type: "string", What: "thought for a line of thinking, tool for a tool call."},
	"live.text":  {Type: "string", What: "The line."},

	"done.event": {Type: "string", What: "Always done."},
	"done.exit":  {Type: "integer", What: "The run's exit code."},
	"done.end":   {Type: "string", What: "How the run ended: passed, failed (a person's stop after a failure included), cancelled when a signal or the client stopped it, or interrupted when its server went away. Absent from older producers."},

	"done.changes":              {Type: "object", What: "What the whole run's agents changed and read, those of its looprail steps included, as the last step event's run_changes. Absent when they changed and read nothing."},
	"done.changes.added":        {Type: "integer", What: "Lines the run's edits added."},
	"done.changes.removed":      {Type: "integer", What: "Lines the run's edits removed."},
	"done.changes.files_edited": {Type: "integer", What: "Distinct files the run's agents edited. Left out when none."},
	"done.changes.files_read":   {Type: "integer", What: "Distinct files the run's agents read."},

	"inputs.inputs":     {Type: "object", What: "Values for the inputs the inputs event asked for, by name."},
	"continue.continue": {Type: "boolean", What: "True continues from the checkpoint. False starts from the first step."},
	"answer.answer":     {Type: "string", What: "The question's id, or, for older producers, a step name when no question with that id is waiting."},
	"answer.action":     {Type: "string", What: "One of the question's choices. For a failure, retry runs the step again with text as the person's feedback (a step that is not an agent step first has the agent it needs fix it in its live session, when text is set), skip continues past it, stop ends the run, feedback tells the agent's live session text as what a person who reviewed the failure says and runs the gate again, spending a retry, and ask puts text, or why it failed when text is empty, to that session and asks again with its reply, spending none, and fix runs the fix step the operator proposed, as the step fix-<number> of this run only. For a human step it becomes the step's answer output."},
	"answer.text":       {Type: "string", What: "The answer as text, required when action is left out. Alone, it becomes a human step's answer output, and stop ends the run; with action, it is a note beside the choice, with retry the feedback the step runs again with, with feedback what the agent is told, with ask the question the agent answers, and with fix the command or brief that replaces the proposed one, recorded as edited by a person. A failover answer with text alone is refused and asked again, unless the text is stop."},
}
