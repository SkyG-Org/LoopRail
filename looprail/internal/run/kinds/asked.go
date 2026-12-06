package kinds

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
)

// pastAsk is a question a step's agent asked with ask_human, as the run's log
// holds it: the question's text and data, and its answer, nil while it has
// none.
type pastAsk struct {
	text   string
	data   logs.QuestionData
	answer *logs.AnswerData
	// answerText is the answer record's text: what the person wrote, or the
	// choice they took when they wrote nothing.
	answerText string
}

// AnsweredPrompt tells a unit that has ask_human the questions its agent
// asked in an earlier run of the same step and item, in this run folder, that
// a person answered, with their answers, so that nobody is asked twice: a
// blocked tool call does not survive a restart, so a continued run starts the
// step again from its brief. It is empty for a unit with none, and for one
// without the tool.
func AnsweredPrompt(t *engine.Task) (string, error) {
	if !hasAskTools(t) || t.RunDir == "" {
		return "", nil
	}
	runDir, err := filepath.Abs(t.RunDir)
	if err != nil {
		return "", err
	}
	qs, err := answeredQuestions(t, runDir)
	if err != nil || len(qs) == 0 {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nAn earlier run of this step asked a person these questions with %s, and they were answered. Do not ask them again: use these answers.\n", AskHumanTool)
	for _, q := range qs {
		kind := q.data.Kind
		if kind == "" {
			kind = string(askhuman.KindText)
		}
		fmt.Fprintf(&b, "\n- Question (%s): %s\n", kind, indent(q.prompt()))
		r := q.result(runDir)
		if r.Status == askhuman.StatusDeclined {
			b.WriteString("  The person declined to answer, leaving it to you: go on with your best judgment and state the assumption you made.\n")
			continue
		}
		v, err := json.Marshal(r.Value)
		if err != nil {
			v = []byte("null")
		}
		fmt.Fprintf(&b, "  Answer: %s\n", v)
		if r.Text != "" {
			fmt.Fprintf(&b, "  The person's note: %s\n", indent(r.Text))
		}
		if len(r.Files) > 0 {
			fmt.Fprintf(&b, "  Files: %s\n", strings.Join(r.Files, ", "))
		}
	}
	return b.String(), nil
}

// answeredQuestions reads, from the run's own records over every session,
// the questions the agent of t's step and item asked that have an answer, in
// the order they were asked. A revised question keeps its place and takes
// its new text.
func answeredQuestions(t *engine.Task, runDir string) ([]*pastAsk, error) {
	recs, err := logs.All(runDir, logs.OnlyProducer(logs.RunProducer), logs.NoNested())
	if err != nil {
		return nil, err
	}
	var order []*pastAsk
	byID := map[string]*pastAsk{}
	for _, r := range recs {
		if r.Step != t.Step.Name || !sameItem(r.Item, t) {
			continue
		}
		switch r.Kind {
		case logs.KindQuestion:
			var d logs.QuestionData
			if json.Unmarshal(r.Data, &d) != nil || d.Source != engine.SourceAgent || d.ID == "" {
				continue
			}
			if q := byID[d.ID]; q != nil {
				q.text, q.data = r.Text, d
				continue
			}
			q := &pastAsk{text: r.Text, data: d}
			byID[d.ID] = q
			order = append(order, q)
		case logs.KindAnswer:
			var d logs.AnswerData
			if json.Unmarshal(r.Data, &d) != nil {
				continue
			}
			if q := byID[d.ID]; q != nil {
				q.answer, q.answerText = &d, r.Text
			}
		}
	}
	var out []*pastAsk
	for _, q := range order {
		if q.answer != nil {
			out = append(out, q)
		}
	}
	return out, nil
}

// prompt is the agent's own prompt for q, or, for a record written before
// the run's log kept it, the record's text.
func (q *pastAsk) prompt() string {
	if q.data.Prompt != "" {
		return q.data.Prompt
	}
	return q.text
}

// sameItem says whether a record's item is t's: its for_each item, or none.
func sameItem(item *int, t *engine.Task) bool {
	if t.HasItem {
		return item != nil && *item == t.Index
	}
	return item == nil
}

// result is what ask_human returned for q: declined, or the answer's value,
// the person's note and the files stored for it.
func (q *pastAsk) result(runDir string) askhuman.Result {
	a := q.answer
	if a.Declined {
		return askhuman.Declined()
	}
	req := askhuman.Request{Prompt: q.prompt(), Kind: askhuman.Kind(q.data.Kind), Schema: q.data.Schema, Default: q.data.Default}
	for _, o := range q.data.Options {
		req.Options = append(req.Options, askhuman.Option{ID: o.ID, Label: o.Label, Description: o.Description})
	}
	text := q.answerText
	if a.Choice != "" && text == a.Choice {
		// The record writes the choice as its text when the person wrote none.
		text = ""
	}
	ans := engine.Answer{Action: a.Choice, Text: text, Values: a.Values}
	value, err := req.Value(legacyAnswer(ans))
	if err != nil {
		value = nil
		if q.answerText != "" {
			value = q.answerText
		}
	}
	return askhuman.Answered(value, answerText(req, ans), storedFiles(runDir, q.data.ID, a.Files))
}

// storedFiles is the files stored for question id's answer, under
// questions/<id>/ in the run folder, as ask_human returned them. With none
// stored there it is the files the answer gave.
func storedFiles(runDir, id string, given []string) []string {
	if len(given) == 0 {
		return nil
	}
	dir := filepath.Join(runDir, "questions", id)
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	if len(out) == 0 {
		return given
	}
	return out
}

// indent indents every line of text after the first by two spaces, under
// the list item it starts, and leaves a blank line blank.
func indent(text string) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = "  " + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}
