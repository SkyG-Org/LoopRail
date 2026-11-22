package spec

import "time"

// Operator is the [operator] table: one more agent of a run, which watches
// it, writes notes, investigates failures and proposes answers, as LRP-0025
// specifies. A file without the table has no operator, and only the top
// run's operator ever runs.
type Operator struct {
	Enabled    *bool           `toml:"enabled"`
	Agent      *Agent          `toml:"agent"`
	Brief      string          `toml:"brief"`
	StuckAfter string          `toml:"stuck_after"`
	Budget     *OperatorBudget `toml:"budget"`

	// BriefText is the brief file's text as written, which is added to the
	// default brief.
	BriefText string `toml:"-"`
	// Set is what --set '[operator]' changed on the operator's agent.
	Set *AgentSet `toml:"-"`
}

// OperatorBudget is the [operator.budget] table: caps on one turn of the
// operator.
type OperatorBudget struct {
	MaxTurnSeconds            *Int `toml:"max_turn_seconds"`
	MaxTokensPerInvestigation *Int `toml:"max_tokens_per_investigation"`
}

// The operator's defaults, for the fields a file leaves out.
const (
	DefaultStuckAfter             = 30 * time.Minute
	DefaultMaxTurnSeconds         = 300
	DefaultMaxTokensInvestigation = 200000
)

// OperatorSet is the --set key of the operator's inline agent. Its brackets
// keep it from being mistaken for a step of the file.
const OperatorSet = "[operator]"

// OperatorEnabled tells whether the file's operator runs: it has an
// [operator] table that does not set enabled = false.
func (f *File) OperatorEnabled() bool {
	return f.Operator != nil && (f.Operator.Enabled == nil || *f.Operator.Enabled)
}

// StuckWait is how long a running step may go without an event before the
// operator checks on it: stuck_after, or DefaultStuckAfter when unset.
func (o *Operator) StuckWait() time.Duration {
	if d, ok := parseStuckAfter(o.StuckAfter); ok {
		return d
	}
	return DefaultStuckAfter
}

// TurnSeconds is the wall time, in seconds, one turn of the operator may
// take.
func (o *Operator) TurnSeconds() int {
	if o.Budget == nil || o.Budget.MaxTurnSeconds == nil {
		return DefaultMaxTurnSeconds
	}
	return int(*o.Budget.MaxTurnSeconds)
}

// TokensPerInvestigation is how many tokens one investigation may spend.
func (o *Operator) TokensPerInvestigation() int {
	if o.Budget == nil || o.Budget.MaxTokensPerInvestigation == nil {
		return DefaultMaxTokensInvestigation
	}
	return int(*o.Budget.MaxTokensPerInvestigation)
}

// parseStuckAfter reads stuck_after: a duration above zero, as idle_limit
// takes one, but never unlimited.
func parseStuckAfter(s string) (time.Duration, bool) {
	if s == "" || s == "unlimited" {
		return 0, false
	}
	d, err := parseIdleLimit(s)
	return d, err == nil && d > 0
}

// operator checks the [operator] table. Its agent follows the rules of a
// step's, so a named agent it names counts as used.
func (v *validator) operator() {
	o := v.f.Operator
	if o == nil {
		return
	}
	if o.Agent == nil {
		v.add("operator.agent", ruleOperatorAgent)
	} else {
		v.agent("operator.agent", o.Agent)
	}
	if o.Brief != "" {
		if text, ok := v.readBrief("operator.brief", o.Brief); ok {
			o.BriefText = text
		}
	}
	if o.StuckAfter != "" {
		if _, ok := parseStuckAfter(o.StuckAfter); !ok {
			v.add("operator.stuck_after", ruleOperatorStuckAfter, o.StuckAfter)
		}
	}
	if b := o.Budget; b != nil {
		for _, f := range []struct {
			key string
			n   *Int
		}{{"max_turn_seconds", b.MaxTurnSeconds}, {"max_tokens_per_investigation", b.MaxTokensPerInvestigation}} {
			if f.n != nil && *f.n < 1 {
				v.add("operator.budget."+f.key, ruleOperatorBudgetLow, *f.n)
			}
		}
	}
}
