package events

import "encoding/json"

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
	// question of the turns the operator has queued when the run ended.
	About string `json:"about,omitempty"`

	Source      string          `json:"source,omitempty"`
	Kind        string          `json:"kind,omitempty"`
	Options     []Option        `json:"options,omitempty"`
	Schema      json.RawMessage `json:"schema,omitempty"`
	Default     any             `json:"default,omitempty"`
	Attachments []Attachment    `json:"attachments,omitempty"`
	Proposal    *Proposal       `json:"proposal,omitempty"`
}

// SourceAgent is the Source of a question a step's agent asks.
const SourceAgent = "agent"

// Option is one option of a choice or multi_choice question.
type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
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

// Failure is what a failed step left, for the person who decides what
// happens next.
type Failure struct {
	Error        string            `json:"error"`
	Output       string            `json:"output,omitempty"`
	Log          string            `json:"log,omitempty"`
	Summary      string            `json:"summary,omitempty"`
	Reply        string            `json:"reply,omitempty"`
	SessionError string            `json:"session_error,omitempty"`
	Operator     *OperatorResponse `json:"operator,omitempty"`
}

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

// Recommendation is the answer the operator recommends.
type Recommendation struct {
	Choice   string `json:"choice"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// FixProposal is a fix step the operator proposes: a shell step with
// Commands or an agent step with Brief.
type FixProposal struct {
	Number      int      `json:"number"`
	Kind        string   `json:"kind"`
	Description string   `json:"description"`
	Commands    []string `json:"commands,omitempty"`
	Brief       string   `json:"brief,omitempty"`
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
		when: "A human step, a failover or a step's agent asks a person. id is q1, q2, ... in the order the run asks, unique within the run. A failover's question carries failure and the choices retry, skip and stop, or skip and stop once the step spent its max_retries, with feedback (while retries are left) and ask after them when a failed gate's on_fail target, or the gate itself, names an agent whose session is live; a human step's carries the choices it declares. An answer to a failover that names no offered action is refused and the question asked again. A client that reads neither still gets an ask it can answer with text: a failover's ends in Continue, or stop? A question whose id already waits replaces it: the run's operator sends a failure's question again with its response in failure.operator and, when it proposes a fix step, the choice fix, and an answer is checked against the choices of the latest one. A client that keeps only the first still gets an answer accepted, but not fix. A question with about set is about no step, and its step is empty: about operator_queue is the run's operator asking, once the run ended and its result was recorded, whether to finish the turns it still has queued, the choices finish and close, before the done event. Answered close, or not answered in 30 seconds, the operator closes as a run with no question does. A question with source agent is one a step's agent asks: kind says the shape of the answer it wants, with options, schema, default and attachments, and proposal the answer the run's operator proposes, sent again under the same id once it has one. Its ask and choices stay as the agent's question fills them, so a client that reads only those can still answer it. Answered by its step name, with no reply id, it is followed by a closed event all the same.",
		example: Question{Event: "question", ID: "q3", Step: "ci", Ask: "Step ci failed: run[0] (sh ci.sh) exited 1\nFAIL TestLogin. Continue, or stop?",
			Choices: []string{"retry", "skip", "stop", "feedback", "ask"},
			Failure: &Failure{Error: "run[0] (sh ci.sh) exited 1", Output: "FAIL TestLogin", Log: "/w/.looprail/runs/x/logs/0001/ci~1", Summary: "TestLogin fails", Reply: "The login fixture is missing from testdata."}},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always question."},
			"id":    {Type: "string", What: "The question's id, q1, q2, ... in the order the run asks."},
			"step":  {Type: "string", What: "The step that asks, named as in a step event. Empty when about is set."},
			"about": {Type: "string", What: "What a question about no step is about: operator_queue when the run ended while its operator had turns queued, and it asks whether to finish them (finish) or close the run (close). Absent for a step's question."},
			"item":  {Type: "integer", What: "The for_each item, when the step runs per item."},
			"ask":   {Type: "string", What: "The question, as the step asked it."},

			"choices":                               {Type: "array of string", What: "The actions an answer may name: retry, skip and stop for a failure (skip and stop alone once the step spent its max_retries), followed by feedback (while retries are left) and ask when the failed step is a gate and the named agent of its on_fail target, or its own, has a live session, or a human step's declared choices, and fix once the run's operator proposed a fix step for the failure. Absent when the question offers none."},
			"failure":                               {Type: "object", What: "Set when a step failed and asks whether to go on."},
			"failure.error":                         {Type: "string", What: "The step's error, without the output tail."},
			"failure.output":                        {Type: "string", What: "The end of the failed command's output: its last 80 lines, at most about 8 KB. Absent when the failure was not a command's."},
			"failure.log":                           {Type: "string", What: "The absolute path of the failed step run's log folder, `logs/<session>/<step>~<loop>[~<item>]/`, whose records hold the failed command's whole output, the records of a failed api or mcp call, or the failed agent's thoughts, messages and tool calls."},
			"failure.summary":                       {Type: "string", What: "At most four sentences, written in the live session of an agent that saw the work, on what failed and the likely cause; a fixed sentence for a usage limit; or could not generate summary when that session did not answer in 10 seconds. Absent when no live agent session saw the work."},
			"failure.reply":                         {Type: "string", What: "What the agent's live session answered the last ask. The question is asked again with it after each ask. Absent before any."},
			"failure.session_error":                 {Type: "string", What: "Why the last ask or feedback to the agent's live session, or the fix that runs before a retry with feedback of a step that is not an agent step, failed or timed out. The question is asked again with it, and the step did not run again. Absent when the last session worked."},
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
			"failure.operator.fix.commands":         {Type: "array of string", What: "The commands a shell fix step runs. Absent for an agent fix step."},
			"failure.operator.fix.brief":            {Type: "string", What: "The brief an agent fix step runs. Absent for a shell fix step."},
			"failure.operator.access_missing":       {Type: "array", What: "The access the operator did not have, one entry per request. Absent when it had all it needed, which shows as none."},
			"failure.operator.access_missing.what":  {Type: "string", What: "What the operator could not reach."},
			"failure.operator.access_missing.why":   {Type: "string", What: "Why it would have helped."},
			"failure.operator.would_help":           {Type: "array of string", What: "What else would help find the cause."},
			"failure.operator.looked_at":            {Type: "array of string", What: "What the operator looked at, when it gave up."},
			"failure.operator.ruled_out":            {Type: "array of string", What: "What the operator ruled out, when it gave up."},

			"source":              {Type: "string", What: "agent for a question a step's agent asks. Absent for a failover's, a human step's and the operator's."},
			"kind":                {Type: "string", What: "The shape of the answer an agent's question wants: text, confirm, choice, multi_choice or form. Absent for any other question."},
			"options":             {Type: "array", What: "The options of a choice or multi_choice question, in order. Absent for other kinds."},
			"options.id":          {Type: "string", What: "The option's id, which an answer's values names."},
			"options.label":       {Type: "string", What: "What the option says. Absent when the id says it."},
			"options.description": {Type: "string", What: "More about the option. Absent when none."},
			"schema":              {Type: "object", What: "The JSON Schema of a form question's answer: an object of flat fields. Absent for other kinds."},
			"default":             {Type: "any", What: "The answer the agent suggests, in the shape of values. Absent when none."},
			"attachments":         {Type: "array", What: "The files the question shows, which looprail carries by path, not by content. Absent when none."},
			"attachments.path":    {Type: "string", What: "The file's absolute path."},
			"attachments.label":   {Type: "string", What: "What the file is. Absent when none."},
			"attachments.size":    {Type: "integer", What: "The file's size in bytes."},
			"attachments.type":    {Type: "string", What: "The file's media type, such as text/plain."},
			"proposal":            {Type: "object", What: "The answer the run's operator proposes to an agent's question. It proposes; a person decides. Absent with no operator and before its proposal."},
			"proposal.value":      {Type: "any", What: "The proposed answer, in the shape of values. Absent when the operator proposes only a text."},
			"proposal.text":       {Type: "string", What: "A note to answer with. Absent when none."},
			"proposal.evidence":   {Type: "string", What: "What the proposal rests on."},
		},
	})
}
