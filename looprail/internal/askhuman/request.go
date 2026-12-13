// Package askhuman holds the rules of the ask_human tool once, for its bridge,
// the front ends, the MCP server and the operator: the kinds of a question,
// the form schema subset, how an answer is checked, the legacy view, the
// tool's result and where attachments may come from and uploads go.
//
// It imports nothing under internal/run/ or internal/front/, so any front end
// may import it.
package askhuman

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Kind is the shape of a question, and so of its answer.
type Kind string

const (
	KindText        Kind = "text"
	KindConfirm     Kind = "confirm"
	KindChoice      Kind = "choice"
	KindMultiChoice Kind = "multi_choice"
	KindForm        Kind = "form"
)

// Kinds are the kinds a question may have, in the order a message lists them.
var Kinds = []Kind{KindText, KindConfirm, KindChoice, KindMultiChoice, KindForm}

// Option is one answer a choice or multi_choice question offers.
type Option struct {
	ID          string `json:"id"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
}

// Attachment is a file shown with a question. A tool call gives its path and
// label; ResolveAttachments fills in the rest.
type Attachment struct {
	Path  string `json:"path"`
	Label string `json:"label,omitempty"`
	Size  int64  `json:"size,omitempty"`
	Type  string `json:"type,omitempty"`
}

// Request is a question as a tool call gives it. An empty kind is text. The
// default is a whole answer of the kind, the value an empty answer takes.
type Request struct {
	Prompt      string          `json:"prompt"`
	Kind        Kind            `json:"kind,omitempty"`
	Options     []Option        `json:"options,omitempty"`
	Schema      json.RawMessage `json:"schema,omitempty"`
	Default     any             `json:"default,omitempty"`
	Attachments []Attachment    `json:"attachments,omitempty"`
}

// EffectiveKind is the request's kind, text when it names none.
func (r Request) EffectiveKind() Kind {
	if r.Kind == "" {
		return KindText
	}
	return r.Kind
}

// Check says what is wrong with the request, or nil when it can be asked. It
// parses a form's schema once, and checks the default against it.
func (r Request) Check() error {
	kind := r.EffectiveKind()
	if !validKind(kind) {
		return fmt.Errorf("kind %q is not one of %s", r.Kind, kindList())
	}
	if strings.TrimSpace(r.Prompt) == "" {
		return errors.New("the prompt is empty")
	}
	if err := r.checkOptions(kind); err != nil {
		return err
	}
	form, err := r.checkSchema(kind)
	if err != nil {
		return err
	}
	if err := r.checkAttachments(); err != nil {
		return err
	}
	if r.Default != nil {
		if err := r.checkDefault(form); err != nil {
			return fmt.Errorf("the default does not fit a %s question: %w", kind, err)
		}
	}
	return nil
}

func (r Request) checkOptions(kind Kind) error {
	if kind != KindChoice && kind != KindMultiChoice {
		if len(r.Options) > 0 {
			return fmt.Errorf("a %s question takes no options; only choice and multi_choice do", kind)
		}
		return nil
	}
	if len(r.Options) == 0 {
		return fmt.Errorf("a %s question needs options", kind)
	}
	seen := map[string]bool{}
	for i, o := range r.Options {
		id := strings.TrimSpace(o.ID)
		if id == "" {
			return fmt.Errorf("option %d has no id", i+1)
		}
		if id != o.ID {
			return fmt.Errorf("option id %q has spaces around it", o.ID)
		}
		if seen[id] {
			return fmt.Errorf("option id %q is repeated", id)
		}
		seen[id] = true
	}
	return nil
}

// checkSchema checks that only a form has a schema, and returns a form's
// schema parsed.
func (r Request) checkSchema(kind Kind) (*Form, error) {
	if kind != KindForm {
		if len(r.Schema) > 0 {
			return nil, fmt.Errorf("a %s question takes no schema; only form does", kind)
		}
		return nil, nil
	}
	if len(r.Schema) == 0 {
		return nil, errors.New("a form question needs a schema")
	}
	return ParseForm(r.Schema)
}

func (r Request) checkAttachments() error {
	if len(r.Attachments) > MaxAttachments {
		return fmt.Errorf("%d attachments is more than the %d allowed", len(r.Attachments), MaxAttachments)
	}
	for i, a := range r.Attachments {
		if strings.TrimSpace(a.Path) == "" {
			return fmt.Errorf("attachment %d has no path", i+1)
		}
	}
	return nil
}

func validKind(k Kind) bool {
	for _, known := range Kinds {
		if k == known {
			return true
		}
	}
	return false
}

func kindList() string {
	names := make([]string, len(Kinds))
	for i, k := range Kinds {
		names[i] = string(k)
	}
	return strings.Join(names, ", ")
}

func (r Request) optionIDs() []string {
	ids := make([]string, len(r.Options))
	for i, o := range r.Options {
		ids[i] = o.ID
	}
	return ids
}

func (r Request) hasOption(id string) bool {
	for _, o := range r.Options {
		if o.ID == id {
			return true
		}
	}
	return false
}
