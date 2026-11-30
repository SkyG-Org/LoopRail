package spec

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

func (v *validator) decisionModels() {
	for _, name := range sortedKeys(v.f.DecisionModels) {
		m := v.f.DecisionModels[name]
		field := "decision-models." + tmpl.QuoteName(name)
		if badName(name) {
			v.add(field, ruleDecisionModelsName)
		}
		if v.f.NamedAgent(name) != nil {
			v.add(field, ruleDecisionModelsAgent, name)
		}
		if len(m.LLM) == 0 {
			v.add(field+".llm", ruleDecisionModelsLLMEmpty)
		}
		for i, l := range m.LLM {
			v.decisionLLM(fmt.Sprintf("%s.llm[%d]", field, i), l)
		}
	}
	for _, name := range sortedKeys(v.f.NamedAgents) {
		if v.f.DecisionModels[name] == nil && v.f.inherited.models[name] != nil {
			v.add("agents."+tmpl.QuoteName(name), ruleDecisionModelsAgent, name)
		}
	}
}

func (v *validator) decisionLLM(field string, l *DecisionLLM) {
	known := strings.Join(Providers, ", ")
	switch {
	case l.Provider == "":
		v.add(field+".provider", ruleDecisionModelsProvider, "is required; use one of "+known)
	case !slices.Contains(Providers, l.Provider):
		v.add(field+".provider", ruleDecisionModelsProvider, fmt.Sprintf("%q is not a provider; use one of %s", l.Provider, known))
	}
	if l.Model == "" {
		l.Model = DefaultDecisionLLM
	}
}

// stepDecisionModel finds the decision model a decision-model step names, and
// records that the step uses it.
func (v *validator) stepDecisionModel(s *Step) {
	if s.Kind != KindDecisionModel || s.DecisionModel == nil {
		return
	}
	field := s.Field + ".decision-model.name"
	name := s.DecisionModel.Name
	if name == "" {
		v.add(field, ruleDecisionModelName)
		return
	}
	v.f.namedModels[name] = true
	s.DecisionModel.Model = v.f.DecisionModel(name)
	if s.DecisionModel.Model == nil {
		v.add(field, ruleDecisionModelMissing, name)
	}
}

// stepDecisionModelField says what is wrong with a key of a step's
// decision-model other than name.
func stepDecisionModelField(key string) string {
	if key == "provider" || key == "model" {
		return key + " belongs on [[decision-models.<name>.llm]], not on a step's decision-model"
	}
	return "a step's decision-model has only name"
}

// passedDecisionModels are the decision models a looprail this one runs may
// name.
func (f *File) passedDecisionModels() map[string]*DecisionModel {
	out := maps.Clone(f.inherited.models)
	if out == nil {
		out = map[string]*DecisionModel{}
	}
	maps.Copy(out, f.DecisionModels)
	return out
}

// childDecisionModels checks the decision models of the looprail step s runs
// against this file's.
func (f *File) childDecisionModels(s *Step, child *File) Errors {
	var errs Errors
	for _, name := range sortedKeys(child.DecisionModels) {
		if m := f.DecisionModel(name); m != nil && !reflect.DeepEqual(m.LLM, child.DecisionModels[name].LLM) {
			errs = append(errs, at(s.Field+".looprail", ruleModelsRedefine, s.Looprail, name))
		}
	}
	return errs
}

// decisionModelNames lists every decision model the steps of the file, and of
// the looprails it runs, name.
func (f *File) decisionModelNames() map[string]bool {
	out := maps.Clone(f.namedModels)
	for _, s := range f.Steps {
		if s.Child != nil {
			maps.Copy(out, s.Child.decisionModelNames())
		}
	}
	return out
}

func (f *File) unusedDecisionModels(used map[string]bool) Errors {
	var errs Errors
	for _, name := range sortedKeys(f.DecisionModels) {
		if !used[name] {
			errs = append(errs, at("decision-models."+tmpl.QuoteName(name), ruleDecisionModelsUnused, name))
		}
	}
	return errs
}

// DecisionProvider is the provider of the first llm row of the step's decision
// model, or "" for a step that has none.
func (s *Step) DecisionProvider() string {
	if s.DecisionModel == nil || s.DecisionModel.Model == nil || len(s.DecisionModel.Model.LLM) == 0 {
		return ""
	}
	return s.DecisionModel.Model.LLM[0].Provider
}

// HasProbabilities tells whether the question sets <q>_probabilities.
func (q *Question) HasProbabilities() bool {
	return q.Probabilities != nil && *q.Probabilities
}

// outputs lists what the question named name sets.
func (q *Question) outputs(name string) map[string]*Declaration {
	out := map[string]*Declaration{name: q.decl()}
	if q.Type == QuestionYesNo {
		return out
	}
	out[name+ConfidenceSuffix] = unitDecl()
	if q.HasProbabilities() {
		out[name+ProbabilitiesSuffix] = schemaDecl(map[string]any{
			"type":  "array",
			"items": q.probabilityItems(),
		})
	}
	return out
}

func (q *Question) decl() *Declaration {
	switch q.Type {
	case QuestionChoice:
		return schemaDecl(q.choiceSchema())
	case QuestionScore:
		return schemaDecl(q.scoreSchema("number"))
	}
	return unitDecl()
}

// probabilityItems is the schema of an item of <q>_probabilities.
func (q *Question) probabilityItems() map[string]any {
	first, firstSchema := "value", q.choiceSchema()
	if q.Type == QuestionScore {
		first, firstSchema = "level", q.scoreSchema("integer")
	}
	return map[string]any{
		"type":     "object",
		"required": []any{first, "probability"},
		"properties": map[string]any{
			first:         firstSchema,
			"probability": unitSchema(),
		},
	}
}

func (q *Question) choiceSchema() map[string]any {
	names := sortedKeys(q.Criteria)
	if len(names) == 0 {
		// A choice with no criteria fails to load; it has no values to list.
		return map[string]any{"type": "string"}
	}
	values := make([]any, len(names))
	for i, n := range names {
		values[i] = n
	}
	return map[string]any{"type": "string", "enum": values}
}

func (q *Question) scoreSchema(typ string) map[string]any {
	return map[string]any{"type": typ, "minimum": int64(0), "maximum": int64(max(len(q.Levels)-1, 0))}
}

func unitSchema() map[string]any {
	return map[string]any{"type": "number", "minimum": int64(0), "maximum": int64(1)}
}

func unitDecl() *Declaration { return schemaDecl(unitSchema()) }
