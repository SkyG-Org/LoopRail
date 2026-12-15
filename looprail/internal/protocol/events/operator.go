package events

import (
	"encoding/json"
	"time"
)

// Operator is the operator event: one thing the run's operator did. A
// status event also carries the update's parts: its headline, detail,
// worries, estimate and confidence; a report event the progress report the
// operator wrote, as report.post validated it.
type Operator struct {
	Event      string   `json:"event"`
	Kind       string   `json:"kind"`
	Step       string   `json:"step,omitempty"`
	Item       *int     `json:"item,omitempty"`
	Text       string   `json:"text,omitempty"`
	Tokens     *Tokens  `json:"tokens,omitempty"`
	Seconds    float64  `json:"seconds,omitempty"`
	Verdict    string   `json:"verdict,omitempty"`
	Edited     bool     `json:"edited,omitempty"`
	Plain      bool     `json:"plain,omitempty"`
	Headline   string   `json:"headline,omitempty"`
	Detail     string   `json:"detail,omitempty"`
	Worries    []string `json:"worries,omitempty"`
	ETA        *ETA     `json:"eta,omitempty"`
	Confidence string   `json:"confidence,omitempty"`
	// Report is a report event's report, as front/gen's Report holds it.
	Report json.RawMessage `json:"report,omitempty"`
}

// ETA is when a status update says the work ends: no earlier than From and
// no later than To, what that rests on, and who made the range. Source is
// ETAOperator for the operator's own range, and ETAComputed, or empty in
// an older update, for looprail's. Check, on the operator's own range, is
// a sentence that gives looprail's range when the two differ by more than
// about 3 times.
type ETA struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Basis  string    `json:"basis,omitempty"`
	Source string    `json:"source,omitempty"`
	Check  string    `json:"check,omitempty"`
}

// Own says e is the operator's own range, not looprail's.
func (e *ETA) Own() bool { return e != nil && e.Source == ETAOperator }

// The sources of a status update's estimate.
const (
	ETAOperator = "operator"
	ETAComputed = "computed"
)

// The bounds of a status event's texts: its detail is cut to DetailMax
// characters plus an ellipsis, it keeps the first WorriesMax worries, and
// each worry, as its headline and the estimate's basis, is cut as LineMax
// says.
const (
	DetailMax  = 1000
	WorriesMax = 5
)

func init() {
	register(entry{
		order: 60, name: "operator", direction: DirEvent,
		summary: "The run's operator did something, as kind says, or a person ran the fix step it proposed.",
		details: []string{
			"Only a run with an operator sends it, and the run never waits for it. When the operator failed, its failure question stands and is answered as before.",
			"A note is on a step or the run, the whole note in operator/notes.md. A title is the run's title the operator set, or with step and item that for_each item's run's title.",
			"replaced is for a session it closed and starts anew, with why in text: its turn count, its context size or an error.",
			"proposal is for a fix step or for an answer to a step agent's question, fix for a fix step a person ran, and command for a command it asked a person to run and then for what came of it.",
			"queued asks, once the run ended with turns queued, whether to finish them; queue_answer is finish or close: a person answered, no answer in <wait>, no front end can ask, the run was killed.",
			"status is an unprompted update, with headline, detail, worries, eta and confidence, in operator/status.jsonl; report is the Gen view's progress report, in report, in operator/reports.jsonl.",
		},
		example: Operator{Event: "operator", Kind: "investigation", Step: "test", Text: "The fixture testdata/login.json was never copied to .tmp/.", Tokens: &Tokens{In: 18200, Out: 900}, Seconds: 41.5, Verdict: "answer"},
		fields: map[string]Doc{
			"event":          {Type: "string", What: "Always operator."},
			"kind":           {Type: "string", What: "What the operator did: started, replaced, note, title, investigation once one ended, script it ran, proposal, gave_up, reflect, failed, fix, queued, queue_answer, command, status or report."},
			"step":           {Type: "string", What: "The step it is about, named as in step events. Absent when it is about the run itself."},
			"item":           {Type: "integer", What: "The for_each item it is about: on a title, the item whose looprail run it titles. Absent for any other step."},
			"text":           {Type: "string", What: "The note for note, the title for title, why for failed, the question for queued, for queue_answer the choice and who made it, else a line on what it did; at most 300 characters. Absent when none."},
			"tokens":         {Type: "object", What: "What the operator's turn spent. Absent for an event that is not a turn's."},
			"tokens.in":      {Type: "integer", What: "Input tokens of the turn, cached tokens included."},
			"tokens.out":     {Type: "integer", What: "Output tokens of the turn."},
			"tokens.context": {Type: "integer", What: "The context size of the turn."},
			"tokens.unknown": {Type: "boolean", What: "Present and true when the turn was cut off, by its time limit, its token budget or a stop, and its harness did not report what it spent: in and out then leave it out."},
			"seconds":        {Type: "number", What: "How long the turn took. Absent for an event that is not a turn's."},
			"verdict":        {Type: "string", What: "How an investigation ended: answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page."},
			"edited":         {Type: "boolean", What: "Set on a fix event when a person replaced the proposed command or brief with an answer's text."},
			"plain":          {Type: "boolean", What: "Set on a note the operator wrote by rule, with no turn: a step that passed on its first loop with no retry and no error, or one its when skipped."},
			"headline":       {Type: "string", What: "For status: the update in one line, at most 300 characters. Absent for any other kind."},
			"detail":         {Type: "string", What: "For status: a paragraph on where the run stands, at most 1000 characters. Absent when none."},
			"worries":        {Type: "array", What: "For status: what worries the operator, at most 5 lines of at most 300 characters each. Absent when nothing does."},
			"eta":            {Type: "object", What: "For status: when the operator estimates the work ends. Absent when that is unknown."},
			"eta.from":       {Type: "string", What: "The earliest the work ends, RFC 3339."},
			"eta.to":         {Type: "string", What: "The latest the work ends, RFC 3339."},
			"eta.basis":      {Type: "string", What: "What the estimate rests on, at most 300 characters. Absent when none."},
			"eta.source":     {Type: "string", What: "Who made the range: operator for the operator's own estimate, computed for the one looprail computes from the run's timings, which an update falls back on when the operator gives none."},
			"eta.check":      {Type: "string", What: "For the operator's own estimate: a sentence with looprail's range, when the two ranges' middles are over 3 times apart, at most 300 characters. Absent when they are not, or looprail has none."},
			"confidence":     {Type: "string", What: "For status: how sure the operator is of the update: high, medium or low."},
			"report":         {Type: "object", What: "For report: the report as report.post kept it: v, title, why, lens, focus, names, marks, body, posted, notes and drawn. The page draws every value of it from the run. Absent for any other kind."},
		},
	})
}
