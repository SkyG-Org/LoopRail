package events

import (
	"encoding/json"
	"time"
)

// Question is the question event: a human step, a failover or a step's agent asks a
// person.
type Question struct {
	Event   string   `json:"event"`
	ID      string   `json:"id"`
	Step    string   `json:"step"`
	Item    *int     `json:"item,omitempty"`
	Ask     string   `json:"ask"`
	Choices []string `json:"choices,omitempty"`
	// Failure is set when the question is about a failed step.
	Failure *Failure `json:"failure,omitempty"`
	// About is set on a question about no step: operator_queue for the
	// question of the turns the operator has queued when the run ended,
	// operator_command for a command it asks a person to run, which
	// Command holds.
	About   string      `json:"about,omitempty"`
	Command *CommandAsk `json:"command,omitempty"`

	Source      string          `json:"source,omitempty"`
	Kind        string          `json:"kind,omitempty"`
	Options     []Option        `json:"options,omitempty"`
	Schema      json.RawMessage `json:"schema,omitempty"`
	Default     any             `json:"default,omitempty"`
	Attachments []Attachment    `json:"attachments,omitempty"`
	Proposal    *Proposal       `json:"proposal,omitempty"`

	// WaitingOn says what the run waits on: WaitingOnHuman for a question
	// for a person, WaitingOnWait for a wait step waiting on its condition.
	// Kind is already the kind of an agent's question, so this field has
	// its own name.
	WaitingOn string `json:"waiting_on,omitempty"`
	// Description, Until and Since are set on a WaitingOnWait entry, which
	// carries the wait step and its for_each item, the step's description,
	// the condition it waits on, as file or signal, and when it began to wait, and no
	// ask or choices (LRP-0041). Nobody answers it: a closed event ends it.
	Description string     `json:"description,omitempty"`
	Until       string     `json:"until,omitempty"`
	Since       *time.Time `json:"since,omitempty"`
	// Attempt, Attempts, Timeout, TimeoutAt, RetryAt, TakesSignal, Runs
	// and API are what a WaitingOnWait entry met so far, as engine.Wait
	// has it. The entry is sent again under its id as they change: a change
	// of counts and times alone at most as often as the run record takes it.
	Attempt     int        `json:"attempt,omitempty"`
	Attempts    int        `json:"attempts,omitempty"`
	Timeout     string     `json:"timeout,omitempty"`
	TimeoutAt   *time.Time `json:"timeout_at,omitempty"`
	RetryAt     *time.Time `json:"retry_at,omitempty"`
	TakesSignal bool       `json:"takes_signal,omitempty"`
	Runs        string     `json:"runs,omitempty"`
	API         *WaitAPI   `json:"api,omitempty"`
}

// WaitAPI is what the requests of a wait on until.api met in the attempt
// under way.
type WaitAPI struct {
	Requests      int        `json:"requests"`
	Status        int        `json:"status,omitempty"`
	Unanswered    int        `json:"unanswered"`
	MaxUnanswered int        `json:"max_unanswered"`
	NextAt        *time.Time `json:"next_at,omitempty"`
}

// What a run waits on, as a question's WaitingOn says it. WaitingOnHuman
// is a person's answer. WaitingOnWait is a step of kind wait waiting on
// its condition (LRP-0041), shown as waiting and not as a question for a
// person.
const (
	WaitingOnHuman = "human"
	WaitingOnWait  = "wait"
)

// SourceAgent is the Source of a question a step's agent asks.
const SourceAgent = "agent"

// Option is one option of a choice or multi_choice question.
type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
}

// Attachment is a file a question shows.
type Attachment struct {
	Path  string `json:"path"`
	Label string `json:"label,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Type  string `json:"type,omitempty"`
}

// Proposal is the answer the run's operator proposes to an agent's
// question.
type Proposal struct {
	Value    any    `json:"value,omitempty"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// AboutOperatorQueue is the About of the question the run's operator asks
// once the run ended while it still had turns queued.
const AboutOperatorQueue = "operator_queue"

// AboutOperatorCommand is the About of the question the run's operator asks
// when it asks a person to run a command, answered run, run_edited with the
// command to run as its text, or decline.
const AboutOperatorCommand = "operator_command"

// The actions of a reply to a question that its choices need not list:
// ActionDecline leaves an agent's question to the agent, and an
// AboutOperatorCommand question is answered CommandRun, CommandRunEdited
// with the command to run as its text, or CommandDecline.
const (
	ActionDecline    = "decline"
	CommandRun       = "run"
	CommandRunEdited = "run_edited"
	CommandDecline   = "decline"
)

// CommandAsk is the command an operator_command question asks a person to
// run: its text, the folder it runs in, and why the operator asks.
type CommandAsk struct {
	Run string `json:"run"`
	Cwd string `json:"cwd"`
	Why string `json:"why,omitempty"`
}

// Failure is what a failed step left, for the person who decides what
// happens next.
type Failure struct {
	// Error is the step's error, without the output tail.
	Error string `json:"error"`
	// Output is the end of the failed command's output.
	Output string `json:"output,omitempty"`
	// Log is the absolute path of the failed step run's log folder,
	// logs/<session>/<step>~<loop>[~<item>]/, whose output records hold the
	// failed command's whole output.
	Log string `json:"log,omitempty"`
	// Summary says in at most four sentences what failed and the likely
	// cause, as the live session of an agent that saw the work wrote it,
	// engine.LimitedSummary for a usage limit, or engine.NoSummary when the
	// session gave none in time. It is empty when no live session saw the
	// work.
	Summary string `json:"summary,omitempty"`
	// Reply is what the agent's live session answered the person's last
	// ask.
	Reply string `json:"reply,omitempty"`
	// SessionError says why the last ask or feedback to the agent's live
	// session, or the fix before a retry, failed or timed out.
	SessionError string `json:"session_error,omitempty"`
	// Operator is the operator's response once it investigated, nil before
	// and with no operator.
	Operator *OperatorResponse `json:"operator,omitempty"`
}

// The verdicts of an investigation: VerdictAnswer when the operator
// responded with its sections, VerdictGiveUp when it found no answer, and
// VerdictStopped when a person stopped it.
const (
	VerdictAnswer  = "answer"
	VerdictGiveUp  = "give_up"
	VerdictStopped = "stopped"
)

// OperatorResponse is the run's operator's response once it investigated
// the failure, in the fixed sections of LRP-0025.
type OperatorResponse struct {
	Verdict       string          `json:"verdict"`
	WhatHappened  string          `json:"what_happened"`
	LikelyCause   string          `json:"likely_cause,omitempty"`
	Confidence    string          `json:"confidence,omitempty"`
	Recommended   *Recommendation `json:"recommended,omitempty"`
	Fix           *FixProposal    `json:"fix,omitempty"`
	AccessMissing []AccessRequest `json:"access_missing,omitempty"`
	WouldHelp     []string        `json:"would_help,omitempty"`
	LookedAt      []string        `json:"looked_at,omitempty"`
	RuledOut      []string        `json:"ruled_out,omitempty"`
}

// MissingAccess is the "access I did not have" section, one line per
// request, which always appears: "none" when the operator asked for none.
func (o *OperatorResponse) MissingAccess() []string {
	if o == nil || len(o.AccessMissing) == 0 {
		return []string{"none"}
	}
	out := make([]string, len(o.AccessMissing))
	for i, a := range o.AccessMissing {
		out[i] = a.What
		if a.Why != "" {
			out[i] += ": " + a.Why
		}
	}
	return out
}

// Recommendation is the answer the operator recommends.
type Recommendation struct {
	Choice   string `json:"choice"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// FixProposal is a fix step the operator proposes, written to
// operator/proposals/<Number>.toml: a shell step with Commands or an agent
// step with Brief. Answering fix runs it as the step fix-<Number> of this
// run only. Script says Commands is one multi-line script, run as one
// command, as a person's edit of it is. A shell step runs Verify after
// Commands, in the same step. Reverts and Checked are only shown.
type FixProposal struct {
	Number      int      `json:"number"`
	Kind        string   `json:"kind"`
	Description string   `json:"description"`
	Commands    []string `json:"commands,omitempty"`
	Script      bool     `json:"script,omitempty"`
	Verify      []string `json:"verify,omitempty"`
	Brief       string   `json:"brief,omitempty"`
	Reverts     string   `json:"reverts,omitempty"`
	Checked     []string `json:"checked,omitempty"`
}

// AccessRequest is one thing the operator could not reach, and why it would
// have helped.
type AccessRequest struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
}

func init() {
	register(entry{
		order: 50, name: "question", direction: DirEvent,
		summary: "A human step, a failover or a step's agent asks a person, or a wait step begins to wait on its condition.",
		details: []string{
			"A failover's question carries failure and the choices retry, skip and stop, or skip and stop alone once the step spent its max_retries, and fix once the operator proposed a fix step.",
			"feedback, while retries are left, and ask follow them when the failed step is a gate and the named agent of its on_fail target, or its own, has a live session.",
			"An answer to a failover that names no offered action is refused and the question asked again.",
			"A question whose id already waits replaces it, and an answer is checked against the choices of the latest one; a client that keeps only the first still gets an answer accepted, but not fix.",
			"The run's operator sends a failure's question again with its response in failure.operator and, when it proposes a fix step, the choice fix.",
			"about operator_queue comes once the run ended and its result was recorded, before the done event; unless answered finish in its wait, 30s by default, the operator closes as with no question.",
		},
		example: Question{Event: "question", ID: "q3", Step: "ci", Ask: "Step ci failed: run[0] (sh ci.sh) exited 1\nFAIL TestLogin. Continue, or stop?",
			Choices:   []string{"retry", "skip", "stop", "feedback", "ask"},
			Failure:   &Failure{Error: "run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin", Log: "/w/.tmp/agents/looprail/runs/x/logs/0001/ci~1", Summary: "TestLogin fails", Reply: "The login fixture is missing from testdata."},
			WaitingOn: WaitingOnHuman},
		fields: map[string]Doc{
			"event":       {Type: "string", What: "Always question."},
			"id":          {Type: "string", What: "The question's id, q1, q2, ... in the order the run asks, unique within the run."},
			"step":        {Type: "string", What: "The step that asks, named as in a step event. Empty when about is set."},
			"about":       {Type: "string", What: "What a question about no step is about: operator_queue, whether to finish the operator's queued turns as the run ended (finish or close); operator_command, a command it asks you to run. Else absent."},
			"command":     {Type: "object", What: "The command an operator_command question asks a person to run: run runs it, run_edited the answer's text in its place, decline nothing. The run never waits for it. Absent otherwise."},
			"command.run": {Type: "string", What: "The command, in full, as sh -c runs it."},
			"command.cwd": {Type: "string", What: "The absolute folder it runs in."},
			"command.why": {Type: "string", What: "Why the operator asks."},
			"item":        {Type: "integer", What: "The for_each item, when the step runs per item."},
			"ask":         {Type: "string", What: "The question as the step asked it, which a client that reads neither failure nor choices answers with text: a failover's ends in Continue, or stop? An agent's question fills ask and choices as well."},

			"choices":                               {Type: "array of string", What: "The answer's actions: a failure's skip, stop, retry with retries left, ask with a live agent, feedback with both, fix if proposed; a human step's; finish, close; run, run_edited, decline. Else absent."},
			"failure":                               {Type: "object", What: "Set when a step failed and asks whether to go on."},
			"failure.error":                         {Type: "string", What: "The step's error, without the output tail."},
			"failure.output":                        {Type: "string", What: "The end of the failed command's output: its last 80 lines, at most about 8 KB. Absent when the failure was not a command's."},
			"failure.log":                           {Type: "string", What: "The failed run's absolute log folder, `logs/<session>/<step>~<loop>[~<item>]/`: the failed command's whole output, a failed api or mcp call's records, or the agent's thoughts, messages and tool calls."},
			"failure.summary":                       {Type: "string", What: "Up to four sentences on what failed and its likely cause, by a live session of an agent that saw the work; a fixed one if limited; could not generate summary after 10s. Absent if none saw it."},
			"failure.reply":                         {Type: "string", What: "What the agent's live session answered the last ask. The question is asked again with it after each ask. Absent before any."},
			"failure.session_error":                 {Type: "string", What: "Why the last ask or feedback to the agent's live session, or the fix before a non-agent step's feedback retry, failed or timed out; asked again with it, the step not rerun. Absent if the last worked."},
			"failure.operator":                      {Type: "object", What: "The run's operator's response once it investigated the failure, in the fixed sections of LRP-0025. It recommends; a person decides. Absent with no operator and before its response."},
			"failure.operator.verdict":              {Type: "string", What: "answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page; neither of the last two counts as resolved."},
			"failure.operator.what_happened":        {Type: "string", What: "What happened, in the operator's words."},
			"failure.operator.likely_cause":         {Type: "string", What: "The likely cause. Absent when the operator gave up."},
			"failure.operator.confidence":           {Type: "string", What: "How sure the operator is of the likely cause: high, medium or low."},
			"failure.operator.recommended":          {Type: "object", What: "The answer the operator recommends. Absent when it recommends none."},
			"failure.operator.recommended.choice":   {Type: "string", What: "One of the question's choices."},
			"failure.operator.recommended.text":     {Type: "string", What: "The feedback text to answer with. Absent when none."},
			"failure.operator.recommended.evidence": {Type: "string", What: "What the recommendation rests on, such as log lines."},
			"failure.operator.fix":                  {Type: "object", What: "A fix step the operator proposes, which the choice fix runs as the step fix-<number> of this run only. Absent when it proposes none."},
			"failure.operator.fix.number":           {Type: "integer", What: "The proposal's number, as in operator/proposals/<number>.toml."},
			"failure.operator.fix.kind":             {Type: "string", What: "shell for a step that runs commands, agent for one that runs a brief."},
			"failure.operator.fix.description":      {Type: "string", What: "What the fix step does."},
			"failure.operator.fix.commands":         {Type: "array of string", What: "The commands a shell fix step runs, one after another, before verify; with script, one multi-line script. An answer fix with text replaces them. Absent for an agent fix step."},
			"failure.operator.fix.script":           {Type: "boolean", What: "true when commands holds one multi-line script, run as one command, as the text of an answer fix that replaces it is. Absent otherwise."},
			"failure.operator.fix.verify":           {Type: "array of string", What: "The commands that check a shell fix step worked, run after its commands in the same step, so a fix that did not work fails it. An answer fix with text keeps them. Absent when none."},
			"failure.operator.fix.brief":            {Type: "string", What: "The brief an agent fix step runs. Absent for a shell fix step."},
			"failure.operator.fix.reverts":          {Type: "string", What: "How to undo the fix step, in the operator's words. Absent when it gave none."},
			"failure.operator.fix.checked":          {Type: "array of string", What: "What the operator checked before proposing the fix step, such as that a path exists. Absent when it gave none."},
			"failure.operator.access_missing":       {Type: "array", What: "The access the operator did not have, one entry per request. Absent when it had all it needed, which shows as none."},
			"failure.operator.access_missing.what":  {Type: "string", What: "What the operator could not reach."},
			"failure.operator.access_missing.why":   {Type: "string", What: "Why it would have helped."},
			"failure.operator.would_help":           {Type: "array of string", What: "What else would help find the cause."},
			"failure.operator.looked_at":            {Type: "array of string", What: "What the operator looked at, when it gave up."},
			"failure.operator.ruled_out":            {Type: "array of string", What: "What the operator ruled out, when it gave up."},

			"source":              {Type: "string", What: "agent for a question a step's agent asks. Absent for a failover's, a human step's and the operator's: a human step's question with kind is typed too, but has no decline, files or proposal."},
			"kind":                {Type: "string", What: "The shape of the answer a typed question wants, an agent's or a human step's with input: text, confirm, choice, multi_choice or form. Absent for any other question, which takes no values."},
			"options":             {Type: "array", What: "The options of a choice or multi_choice question, in order. Absent for other kinds."},
			"options.id":          {Type: "string", What: "The option's id, which an answer's values names."},
			"options.label":       {Type: "string", What: "What the option says. Absent when the id says it."},
			"options.description": {Type: "string", What: "More about the option. Absent when none."},
			"options.group":       {Type: "string", What: "The heading the option shows under, with the others that name it, groups in the order each first appears and options with none first. Absent when none."},
			"options.selected":    {Type: "boolean", What: "true when the option starts picked: the default of a human step's choice or multi_choice is its selected options. Absent when false."},
			"schema":              {Type: "object", What: "The JSON Schema of a form question's answer: an object of flat fields. Absent for other kinds."},
			"default":             {Type: "any", What: "The answer an empty reply takes, in the shape of values: the agent's suggestion, or a human step's default or selected option ids. Absent when none."},
			"attachments":         {Type: "array", What: "The files the question shows, which looprail carries by path, not by content. Absent when none."},
			"attachments.path":    {Type: "string", What: "The file's absolute path."},
			"attachments.label":   {Type: "string", What: "What the file is. Absent when none."},
			"attachments.size":    {Type: "integer", What: "The file's size in bytes."},
			"attachments.type":    {Type: "string", What: "The file's media type, such as text/plain."},
			"proposal":            {Type: "object", What: "The answer the run's operator proposes to an agent's question, sent again under the same id once it has one. It proposes; a person decides. Absent with no operator and before its proposal."},
			"proposal.value":      {Type: "any", What: "The proposed answer, in the shape of values. Absent when the operator proposes only a text."},
			"proposal.text":       {Type: "string", What: "A note to answer with. Absent when none."},
			"proposal.evidence":   {Type: "string", What: "What the proposal rests on."},

			"waiting_on":  {Type: "string", What: "What the run waits on: human, a person's answer; or wait, a wait step waiting on its condition (LRP-0041), which no answer ends and a closed event ends. Absent from older producers: human."},
			"description": {Type: "string", What: "On a waiting_on wait entry, the wait step's description, which a front end shows as waiting for: <description>. Such an entry carries step and item, and no ask or choices. Else absent."},
			"until":       {Type: "string", What: "On a waiting_on wait entry, the condition the step waits on: file, command, signal or api. Else absent."},
			"since":       {Type: "string", What: "On a waiting_on wait entry, when the attempt under way began to wait, its retry_delay included, as RFC 3339. Else absent."},

			"attempt":            {Type: "integer", What: "On a waiting_on wait entry, the attempt under way, from 1. The entry is sent again under its id as it changes: a change of counts and times alone at most every 10s. Else absent."},
			"attempts":           {Type: "integer", What: "On a waiting_on wait entry, how many attempts the step may make: its retries and its first. Else absent."},
			"timeout":            {Type: "string", What: "On a waiting_on wait entry, the step's timeout as written, such as 90m, which caps each attempt. Absent with none."},
			"timeout_at":         {Type: "string", What: "On a waiting_on wait entry, when the attempt's timeout runs out, as RFC 3339; a resume carries the time it waited on. Absent with no timeout, and with retry_at."},
			"retry_at":           {Type: "string", What: "On a waiting_on wait entry, set while the step is in its retry_delay: when its next attempt starts to wait, as RFC 3339. It waits on nothing, and takes no signal, until then."},
			"takes_signal":       {Type: "boolean", What: "On a waiting_on wait entry on until.signal, true while the step takes a signal: a front end may offer release and fail, which send the signal reply. Absent when it takes none."},
			"runs":               {Type: "string", What: "On a waiting_on wait entry on until.command, the command that runs now, rendered, its {{ env.NAME }} values hidden. Its output is in the step event's output_log. Else absent."},
			"api":                {Type: "object", What: "On a waiting_on wait entry on until.api, what its requests met in the attempt under way. Else absent."},
			"api.requests":       {Type: "integer", What: "How many requests the attempt sent, the one under way included."},
			"api.status":         {Type: "integer", What: "The status code of the last answer, such as 503. Absent before the first answer."},
			"api.unanswered":     {Type: "integer", What: "How many requests in a row got no answer. Any answer sets it back to 0."},
			"api.max_unanswered": {Type: "integer", What: "The step's max_unanswered: how many requests in a row may get no answer before the attempt fails."},
			"api.next_at":        {Type: "string", What: "When the next request is sent, as RFC 3339. Absent while a request is under way."},
		},
	})
}
