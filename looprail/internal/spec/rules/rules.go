// Package rules is the registry of the checks that make a looprail file
// fail to load. Every load error is built by a rule, so the spec can list
// each one with an example that breaks it.
package rules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Group is the part of the format a rule checks. The spec lists the rules
// group by group, in the order of Groups.
type Group struct {
	ID    string
	Title string
}

var (
	File         = Group{"file", "the file"}
	Metadata     = Group{"metadata", "`[metadata]` and `[config]`"}
	Inputs       = Group{"inputs", "inputs"}
	Types        = Group{"types", "types"}
	Steps        = Group{"steps", "steps"}
	Questions    = Group{"questions", "questions"}
	HumanInput   = Group{"human-input", "a human step's `input`"}
	Wait         = Group{"wait-steps", "wait steps"}
	MCPServers   = Group{"mcp-servers", "`[mcp-servers]` and the mcp steps that name them"}
	Scripts      = Group{"script-steps", "script steps and `[runtimes]`"}
	Agents       = Group{"agents", "named agents"}
	LLMRows      = Group{"llm-rows", "llm rows and harnesses"}
	Decisions    = Group{"decision-models", "decision models"}
	DecisionLLMs = Group{"decision-llm-rows", "decision-model llm rows and providers"}
	Loops        = Group{"loops", "needs and loops"}
	Templates    = Group{"templates", "templates"}
	References   = Group{"references", "references"}
	When         = Group{"when", "`when`"}
	ForEach      = Group{"for-each", "`for_each`"}
	Shell        = Group{"shell", "shell quoting"}
	Looprails    = Group{"looprail-steps", "looprail steps"}
	Overrides    = Group{"overrides", "overrides"}
	Limits       = Group{"limits", "limits"}
	Briefs       = Group{"briefs", "briefs"}
	Operator     = Group{"operator", "the operator"}
	State        = Group{"state", "run state"}
	StateNames   = Group{"state-update", "what `state_update` names"}
	StateTypes   = Group{"state-types", "the types `state_update` puts"}
)

// Groups is the order of the rule pages. A group whose page would run past
// the spec's page budget is split in two, such as State, StateNames and
// StateTypes.
var Groups = []Group{File, Metadata, Inputs, Types, Steps, Questions, HumanInput, Wait, MCPServers, Scripts, Agents, LLMRows, Decisions, DecisionLLMs, Loops, Templates, References, When, ForEach, Shell, Looprails, Overrides, Limits, Briefs, Operator, State, StateNames, StateTypes}

type Rule struct {
	ID    string
	Group Group
	// Desc is the sentence the spec shows for the rule.
	Desc   string
	format string
}

var all = map[string]*Rule{}

// New registers a rule. Its errors are format filled in with the
// arguments, so the rule decides the text.
func New(g Group, id, desc, format string) *Rule {
	if id == "" || desc == "" || format == "" {
		panic("rules: a rule needs an id, a description and a format")
	}
	if !slices.Contains(Groups, g) {
		panic("rules: the rule " + id + " is in a group that is not in Groups")
	}
	if all[id] != nil {
		panic("rules: two rules have the id " + id)
	}
	r := &Rule{ID: id, Group: g, Desc: desc, format: format}
	all[id] = r
	return r
}

// All lists every rule, sorted by id.
func All() []*Rule {
	out := make([]*Rule, 0, len(all))
	for _, r := range all {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b *Rule) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (r *Rule) Msg(args ...any) string {
	return fmt.Sprintf(r.format, args...)
}

// Err stays findable with Of through any wrapping with %w.
func (r *Rule) Err(args ...any) error {
	return &Error{Rule: r, Msg: r.Msg(args...)}
}

type Error struct {
	Rule *Rule
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Of returns nil when no rule built err.
func Of(err error) *Rule {
	var e *Error
	if errors.As(err, &e) {
		return e.Rule
	}
	return nil
}
