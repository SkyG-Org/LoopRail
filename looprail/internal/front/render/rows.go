package render

import (
	"fmt"
	"html/template"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const (
	styleText  = "text"
	styleCode  = "code"
	styleItems = "items"
	styleLinks = "links"
	styleJSON  = "json"
)

type row struct {
	Label string
	Style string
	Text  string
	Items []string
	Links []link
	// JSON is a value of the file as render.JSON draws it, for styleJSON.
	JSON template.HTML
	Note string
}

type link struct{ ID, Name string }

type rowList struct {
	rows []*row
	ids  map[string]string
}

func (l *rowList) add(r *row) {
	l.rows = append(l.rows, r)
}

func (l *rowList) text(label, text string) {
	if text != "" {
		l.add(&row{Label: label, Style: styleText, Text: text})
	}
}

func (l *rowList) code(label, text string) {
	if text != "" {
		l.add(&row{Label: label, Style: styleCode, Text: text})
	}
}

// json adds the value v of the file, text as code and anything else as
// Value draws it.
func (l *rowList) json(label string, v any) {
	switch v := v.(type) {
	case nil:
		return
	case string:
		l.code(label, v)
		return
	case map[string]any:
		if len(v) == 0 {
			return
		}
	}
	l.add(&row{Label: label, Style: styleJSON, JSON: Value(v, ValueOpts{Name: label})})
}

func (l *rowList) items(label string, items []string) {
	if len(items) > 0 {
		l.add(&row{Label: label, Style: styleItems, Items: items})
	}
}

func (l *rowList) links(label string, steps []string) {
	if len(steps) == 0 {
		return
	}
	links := make([]link, len(steps))
	for i, name := range steps {
		links[i] = link{ID: l.ids[name], Name: name}
	}
	l.add(&row{Label: label, Style: styleLinks, Links: links})
}

func flowRows(s *spec.Step, then []string, ids map[string]string) []*row {
	l := &rowList{ids: ids}
	l.links("needs", s.Needs)
	l.links("then", then)
	l.text("when", s.When)
	l.text("for_each", s.ForEach)
	l.onFail(s)
	return l.rows
}

func configRows(s *spec.Step) []*row {
	l := &rowList{}
	l.text("cwd", s.Cwd)
	l.agent(s)
	l.env(s)
	l.items("accept_exit", exits(s.AcceptExit))
	l.text("failover", s.Failover)
	if s.DecisionModel != nil {
		l.text("decision-model", s.DecisionModel.Name)
	}
	l.items("questions", questions(s))
	l.code("state", s.State)
	l.code("run", strings.Join(s.Run, "\n"))
	l.text("runtime", s.Runtime)
	l.code("script", s.Script)
	l.text("file", s.ScriptFile)
	l.code("ask", s.Ask)
	l.items("choices", s.Choices)
	l.input(s.Input)
	l.code("accept", s.Accept)
	l.text("method", s.Method)
	l.code("url", s.URL)
	l.items("headers", headers(s))
	l.json("body", s.Body)
	l.code("command", strings.Join(s.Command, " "))
	l.text("tool", s.Tool)
	l.json("arguments", s.Arguments)
	l.items("override", overrides(s))
	return l.rows
}

// input adds the fields of a human step's input (LRP-0040) as the file
// writes them: its kind, its options, a list or the reference to one, a
// form's schema, its default and the files it shows.
func (l *rowList) input(in *spec.HumanInput) {
	if in == nil {
		return
	}
	l.text("input.kind", in.Kind)
	l.json("input.options", in.Options)
	l.json("input.schema", in.Schema)
	l.json("input.default", in.Default)
	var files []string
	for _, a := range in.Attachments {
		f := a.Path
		if a.Label != "" {
			f += " (" + a.Label + ")"
		}
		files = append(files, f)
	}
	l.items("input.attachments", files)
}

func (l *rowList) onFail(s *spec.Step) {
	if s.OnFail == "" {
		return
	}
	l.links("on_fail", []string{s.OnFail})
	r := l.rows[len(l.rows)-1]
	r.Note = "a failure sends the run back to this step"
	if s.Ahead {
		r.Note = "a rejection goes on to this step, and the run then returns to the gate"
	}
	loops := &row{Label: "max_loops", Style: styleText, Text: "unset", Note: "the loop has no cap"}
	if s.MaxLoops != nil {
		loops = &row{Label: "max_loops", Style: styleText, Text: strconv.Itoa(int(*s.MaxLoops))}
	}
	l.add(loops)
}

func (l *rowList) agent(s *spec.Step) {
	if s.Agent == nil {
		return
	}
	l.add(&row{Label: "agent", Style: styleText, Text: s.Agent.Name, Note: "a named agent"})
}

// env shows the names only, because a value may hold a secret.
func (l *rowList) env(s *spec.Step) {
	if len(s.Env) == 0 {
		return
	}
	l.add(&row{Label: "env", Style: styleItems, Items: slices.Sorted(maps.Keys(s.Env)),
		Note: "the values are left out, because one may hold a secret"})
}

func exits(list []spec.Int) []string {
	out := make([]string, len(list))
	for i, n := range list {
		out[i] = strconv.Itoa(int(n))
	}
	return out
}

func questions(s *spec.Step) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(s.Questions)) {
		out = append(out, name+": "+s.Questions[name].Type)
	}
	return out
}

func overrides(s *spec.Step) []string {
	var out []string
	for _, o := range s.Override {
		match := "every item"
		if len(o.Match) > 0 {
			var parts []string
			for _, k := range slices.Sorted(maps.Keys(o.Match)) {
				parts = append(parts, fmt.Sprintf("%s = %v", k, o.Match[k]))
			}
			match = strings.Join(parts, ", ")
		}
		out = append(out, match+" -> "+agentText(o.Agent))
	}
	return out
}

func agentText(a *spec.Agent) string {
	if a == nil {
		return ""
	}
	return "the named agent " + a.Name
}

func headers(s *spec.Step) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(s.Headers)) {
		out = append(out, name+": "+s.Headers[name])
	}
	return out
}
