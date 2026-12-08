package engine

import (
	"context"
	"time"
)

// The operator of LRP-0025 is one more agent in a run: it watches the run,
// investigates each failure question and proposes an answer, but never
// answers, cancels or resumes on its own. These are the seams through which
// it reaches a run. An Engine with no Operator runs as it always has.

// ActionFix runs the fix step the operator proposed for a failure. A failure
// question offers it only once the operator's response holds a Fix.
const ActionFix = "fix"

// MaxFixSteps is how many fix steps one failure may run: the one the
// operator's investigation proposed and, once that failed, the one its
// second investigation, of the failure with that fix step's result,
// proposed.
const MaxFixSteps = 2

// FailedFix is a fix step that failed, or could not start, for a failure:
// its number and step, its error and log folder, and Tried, how many fix
// steps the failure ran.
type FailedFix struct {
	Number int
	Step   string
	Error  string
	Log    string
	Tried  int
}

// The verdicts of an investigation: VerdictAnswer when the operator responded
// with its sections, VerdictGiveUp when it found no answer, and
// VerdictStopped when a person stopped it, neither of which counts as
// resolved.
const (
	VerdictAnswer  = "answer"
	VerdictGiveUp  = "give_up"
	VerdictStopped = "stopped"
)

// Operator is what the engine calls when a failure question is posted. It
// investigates while the question stays open, and returns its response, or
// an error when the investigation itself failed.
type Operator interface {
	Investigate(context.Context, Question) (*OperatorResponse, error)
}

// Proposer is an Operator that proposes an answer to the question a step's
// agent asks, once it is posted. It returns the proposal, or nil when it
// has none, and stops when ctx ends, which is when the question is answered
// or no longer asked.
type Proposer interface {
	Propose(context.Context, Question) (*Proposal, error)
}

// Waiter is an Operator that takes a unit as waiting for a person, and so
// not stuck, while a question it asks waits for its answer, whatever asks
// it: Waits marks the unit of q's step and item until ctx ends, which is
// when the question is answered or no longer asked. It must not block.
type Waiter interface {
	Waits(ctx context.Context, q Question)
}

// Reviser is an Attention that can replace the open question of q's step
// and item with q, keeping its id, so the operator's response and the fix
// choice reach a question already asked. A question no longer open is left
// alone.
type Reviser interface {
	Revise(Question)
}

// OperatorRecorder is an Operator that records what the run did with its
// proposals among its own events, such as the OperatorFix of a fix step a
// person ran. Record is called on the engine's loop and must not block.
type OperatorRecorder interface {
	Record(OperatorEvent)
}

// OperatorResponse is what the operator attaches to a failure question, in
// the fixed sections of LRP-0025: what happened, the likely cause and how
// sure it is, the recommended answer, a fix step when one helps, the access
// it did not have and what else would help. A give_up response holds what it
// looked at and ruled out in place of a cause.
type OperatorResponse struct {
	Verdict      string `json:"verdict"`
	WhatHappened string `json:"what_happened"`
	LikelyCause  string `json:"likely_cause,omitempty"`
	// Confidence is how sure the operator is of the likely cause: high,
	// medium or low.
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

// Recommendation is the answer the operator recommends: one of the
// question's choices, the feedback text to give with it, and the evidence it
// rests on.
type Recommendation struct {
	Choice   string `json:"choice"`
	Text     string `json:"text,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// FixProposal is a fix step the operator proposes, written to
// operator/proposals/<Number>.toml: a shell step with Commands or an agent
// step with Brief. Answering fix runs it as the step fix-<Number> of this run
// only. Script says Commands is one multi-line script, run as one command,
// as a person's edit of it is. A shell step runs Verify after Commands, in
// the same step. Reverts and Checked are only shown.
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

// AccessRequest is one thing the operator could not reach, and why it
// would have helped.
type AccessRequest struct {
	What string `json:"what"`
	Why  string `json:"why,omitempty"`
}

// The kinds of OperatorEvent, the kinds of the operator events the operator
// event's card in the Stdio protocol section of the site's /guide/ page lists.
// OperatorFix is a fix step a person ran, with whether they edited it, and
// OperatorTitle the run's title the operator set, in Text. OperatorReplaced
// is a session of the operator it closed to start a new one, with why in
// Text. OperatorQueued is the question the operator asks once its run
// ended with turns queued, in Text, and OperatorQueueAnswer its answer,
// finish or close, and who or what gave it, in Text. OperatorCommand is a
// command the operator asked a person to run, and then what came of it.
// OperatorStatus is a status update the operator posted, in Status.
const (
	OperatorStatus        = "status"
	OperatorCommand       = "command"
	OperatorQueued        = "queued"
	OperatorQueueAnswer   = "queue_answer"
	OperatorStarted       = "started"
	OperatorReplaced      = "replaced"
	OperatorNote          = "note"
	OperatorTitle         = "title"
	OperatorInvestigation = "investigation"
	OperatorScript        = "script"
	OperatorProposal      = "proposal"
	OperatorGaveUp        = "gave_up"
	OperatorReflect       = "reflect"
	OperatorFailed        = "failed"
	OperatorFix           = "fix"
)

// OperatorEvent is one thing the operator did. Step is the step it is about,
// named as the run's front end shows it, and empty for the run itself.
// Tokens and Seconds are what a turn spent, and Verdict how an investigation
// ended.
type OperatorEvent struct {
	Kind    string
	Step    string
	Item    *int
	Text    string
	Tokens  *Tokens
	Seconds float64
	Verdict string
	// Edited marks a fix step whose command or brief a person replaced.
	Edited bool
	// Status is the update of an OperatorStatus event.
	Status *StatusUpdate
}

// StatusUpdate is what the operator tells a person, unprompted, about the
// run: when it posted it, a one-line headline, a detail paragraph, what
// worries it, one short line each, its estimate of when the work ends, nil
// when that is unknown, and how confident it is: high, medium or low.
type StatusUpdate struct {
	Posted     time.Time `json:"posted"`
	Headline   string    `json:"headline"`
	Detail     string    `json:"detail,omitempty"`
	Worries    []string  `json:"worries,omitempty"`
	ETA        *ETA      `json:"eta,omitempty"`
	Confidence string    `json:"confidence"`
}

// ETA is the earliest and the latest time a status update says the work
// ends, and what it bases them on. Source is operator for the operator's
// own range and computed for looprail's, and Check, on the operator's, is a
// sentence that gives looprail's range when the two differ by more than
// about 3 times.
type ETA struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Basis  string    `json:"basis,omitempty"`
	Source string    `json:"source,omitempty"`
	Check  string    `json:"check,omitempty"`
}

// Resolution is how a failure question was resolved, the two times site/mds/operator.md
// measures: from the question first being posted to the answer that moved
// the run, and from the failure to the run moving again, with the answer
// given and the one the operator recommended, empty when it recommended
// none. Verdict is how the operator's investigation ended, empty without
// one, and Fixed says a fix step ran for the failure.
type Resolution struct {
	Step        string
	Item        *int
	Failed      time.Time
	Asked       time.Time
	Answered    time.Time
	Moving      time.Time
	Answer      string
	Recommended string
	Verdict     string
	Fixed       bool
}

// ToAnswer is the time from the question being posted to the answer.
func (r Resolution) ToAnswer() time.Duration { return r.Answered.Sub(r.Asked) }

// ToMoving is the time from the failure to the run moving again.
func (r Resolution) ToMoving() time.Duration { return r.Moving.Sub(r.Failed) }

// Matched says the answer given was the one the operator recommended.
func (r Resolution) Matched() bool { return r.Recommended != "" && r.Recommended == r.Answer }
