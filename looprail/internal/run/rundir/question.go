package rundir

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// AgentQuestion is what a typed question shows besides its ask: the kind
// of answer it wants, its options or its form's schema, its default, the
// files it shows and the answer the run's operator proposes. Agent marks a
// step's agent's question, which a person may decline; a human step's with
// input takes no decline.
type AgentQuestion struct {
	Agent       bool
	Kind        string
	Options     []engine.Option
	Schema      json.RawMessage
	Default     any
	Attachments []engine.Attachment
	Proposal    *engine.Proposal
}

// Typed is what q shows besides its ask, and whether q is typed: a step's
// agent asks it, or a human step with input.
func (q Question) Typed() (AgentQuestion, bool) {
	agent := q.Source == engine.SourceAgent
	if !agent && q.Kind == "" {
		return AgentQuestion{}, false
	}
	return AgentQuestion{Agent: agent, Kind: KindOf(q.Kind), Options: q.Options, Schema: q.Schema, Default: q.Default, Attachments: q.Attachments, Proposal: q.Proposal}, true
}

// Agent is q's agent question, and whether a step's agent asks q.
func (q Question) Agent() (AgentQuestion, bool) {
	aq, ok := q.Typed()
	return aq, ok && aq.Agent
}

// KindOf is the kind of a typed question, text when it names none.
func KindOf(kind string) string {
	if kind == "" {
		return engine.QuestionText
	}
	return kind
}

// kindHows say how each kind of typed question is answered.
var kindHows = map[string]string{
	engine.QuestionText:        "answer with text",
	engine.QuestionConfirm:     "answer yes or no",
	engine.QuestionChoice:      "answer with one option's id",
	engine.QuestionMultiChoice: "answer with a JSON list of option ids",
	engine.QuestionForm:        "answer with a JSON object of its fields",
}

// Lines are the question's kind and how it is answered, its options or its
// form's fields, its default, its attachments by path, size and type, and
// the operator's proposal, one per line, with what belongs to a line
// indented two spaces under it.
func (q AgentQuestion) Lines() []string {
	kind := KindOf(q.Kind)
	out := []string{"kind: " + kind}
	if how := kindHows[kind]; how != "" && q.Agent {
		out[0] += " (" + how + ", or decline)"
	} else if how != "" {
		out[0] += " (" + how + ", or stop to end the run)"
	}
	if len(q.Options) > 0 {
		out = append(out, "options:")
		for _, o := range q.Options {
			line := "  - " + o.ID
			if o.Label != "" {
				line += ": " + oneLine(o.Label)
			}
			if o.Description != "" {
				line += " (" + oneLine(o.Description) + ")"
			}
			if o.Group != "" {
				line += " [" + oneLine(o.Group) + "]"
			}
			if o.Selected {
				line += " (selected)"
			}
			out = append(out, line)
		}
	}
	if kind == engine.QuestionForm {
		out = append(out, formLines(q.Schema)...)
	}
	if q.Default != nil {
		out = append(out, "default: "+JSONText(q.Default))
	}
	if len(q.Attachments) > 0 {
		out = append(out, "attachments:")
		for _, a := range q.Attachments {
			line := fmt.Sprintf("  - %s (%d bytes", a.Path, a.Size)
			if a.Type != "" {
				line += ", " + a.Type
			}
			line += ")"
			if a.Label != "" {
				line += ": " + oneLine(a.Label)
			}
			out = append(out, line)
		}
	}
	if p := q.Proposal; p != nil {
		line := "the operator proposes"
		if p.Value != nil {
			line += ": " + JSONText(p.Value)
		}
		out = append(out, line+" (it proposes; a person decides)")
		if p.Text != "" {
			out = append(out, "  with text: "+oneLine(p.Text))
		}
		if p.Evidence != "" {
			out = append(out, "  evidence: "+oneLine(p.Evidence))
		}
	}
	return out
}

// formLines are the fields of a form's schema, or the schema as it is when
// it does not parse.
func formLines(schema json.RawMessage) []string {
	form, err := askhuman.ParseForm(schema)
	if err != nil {
		return []string{"schema: " + string(schema)}
	}
	out := []string{"fields:"}
	for _, f := range form.Fields {
		words := f.Type
		if len(f.Enum) > 0 {
			words += ", one of " + strings.Join(f.Enum, ", ")
		}
		if f.Required {
			words += ", required"
		}
		line := fmt.Sprintf("  - %s (%s)", f.Name, words)
		if title := strings.TrimSpace(f.Title + " " + f.Description); title != "" {
			line += ": " + oneLine(title)
		}
		out = append(out, line)
	}
	return out
}

// AnswerCommand is the looprail runs answer command that answers the question
// id of the run named run, which offers choices. kind is the kind of a typed
// question, an agent's or a human step's, and empty for any other question.
func AnswerCommand(run, id, kind string, choices []string) string {
	cmd := "looprail runs answer " + shellWord(run) + " --id " + id
	switch kind {
	case engine.QuestionMultiChoice:
		return cmd + ` --value '["<option id>", ...]'`
	case engine.QuestionForm:
		return cmd + ` --value '{"<field>": <value>, ...}'`
	}
	if len(choices) == 0 {
		return cmd + " --text <answer>"
	}
	return cmd + " <" + strings.Join(choices, " | ") + "> [text]"
}

// StepAnswerCommand is AnswerCommand for a human step's typed question of
// kind, which takes its value with no text beside it.
func StepAnswerCommand(run, id, kind string, choices []string) string {
	return strings.TrimSuffix(AnswerCommand(run, id, kind, choices), " [text]")
}

// CommandAnswers are the looprail runs answer commands that answer the
// operator_command question id of the run named run: run, run_edited with
// the command to run in its place as its text, which it needs, and decline.
func CommandAnswers(run, id string) (asked, edited, decline string) {
	cmd := "looprail runs answer " + shellWord(run) + " --id " + id
	return cmd + " " + engine.CommandRun, cmd + " " + engine.CommandRunEdited + " --text '<your command>'", cmd + " " + engine.CommandDecline
}

// DeclineCommand is the looprail runs answer command that declines the agent's
// question id, which leaves the answer to the agent.
func DeclineCommand(run, id string) string {
	return "looprail runs answer " + shellWord(run) + " --id " + id + " decline"
}

// ProposalCommand is the looprail runs answer command that gives the agent's
// question id, of kind kind, the answer the operator proposes, empty when
// the proposal holds no answer of the kind.
func ProposalCommand(run, id, kind string, p *engine.Proposal) string {
	if p == nil || p.Value == nil && (p.Text == "" || KindOf(kind) != engine.QuestionText) {
		return ""
	}
	cmd := "looprail runs answer " + shellWord(run) + " --id " + id
	if p.Value != nil {
		cmd += " --value " + shellWord(JSONText(p.Value))
	}
	if p.Text != "" {
		cmd += " --text " + shellWord(p.Text)
	}
	return cmd
}

// JSONText is v as compact JSON.
func JSONText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// oneLine is s with its lines joined by spaces.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
