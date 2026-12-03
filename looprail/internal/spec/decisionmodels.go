package spec

import (
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
)

func (v *validator) decisionModels() {
	v.decisionProviders()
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
	v.unusedDecisionProviders()
}

func (v *validator) decisionLLM(field string, l *DecisionLLM) {
	switch {
	case slices.Contains(Providers, l.Provider):
	case l.Provider != "" && v.f.DecisionProviders[l.Provider] != nil:
		l.Custom = v.f.DecisionProviders[l.Provider]
		v.f.namedProviders[l.Provider] = true
	default:
		v.add(field+".provider", ruleDecisionModelsProvider, providerProblem(l.Provider))
	}
	if strings.TrimSpace(l.Model) == "" {
		v.add(field+".model", ruleDecisionModelsModel)
	}
	if l.Endpoint != "" {
		v.decisionEndpoint(field+".endpoint", l.Endpoint)
	}
}

// providerProblem says what is wrong with the provider of a decision model's
// llm row, or of a decision-model limit, that is not one.
func providerProblem(provider string) string {
	known := strings.Join(Providers, ", ") + ", or a [decision-providers.<name>] of the file"
	switch provider {
	case "":
		return "is required; use one of " + known
	case renamedProvider:
		return fmt.Sprintf("%q is %q since spec 1.1.0 (LRP-0036), as the migration guide to 1.1.0 says; or use one of %s", provider, Providers[0], known)
	}
	return fmt.Sprintf("%q is not a provider; use one of %s", provider, known)
}

// renamedProvider is what the typesafe preset was called before spec 1.1.0.
const renamedProvider = "jev"

func (v *validator) decisionEndpoint(field, endpoint string) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		v.add(field, ruleDecisionEndpoint, endpoint)
	}
}

func (v *validator) decisionProviders() {
	for _, name := range sortedKeys(v.f.DecisionProviders) {
		p := v.f.DecisionProviders[name]
		field := "decision-providers." + tmpl.QuoteName(name)
		switch {
		case badName(name):
			v.add(field, ruleDecisionProvidersName, "a decision provider's name must not be empty or hold \", { or }")
		case slices.Contains(Providers, name):
			v.add(field, ruleDecisionProvidersName, fmt.Sprintf("%q is a preset; give the decision provider another name", name))
		}
		switch {
		case p.Format == "":
			v.add(field+".format", ruleDecisionProvidersFormat, "is required; use one of "+strings.Join(DecisionFormats, ", "))
		case !slices.Contains(DecisionFormats, p.Format):
			v.add(field+".format", ruleDecisionProvidersFormat, fmt.Sprintf("%q is not a format; use one of %s", p.Format, strings.Join(DecisionFormats, ", ")))
		}
		if p.Endpoint == "" {
			v.add(field+".endpoint", ruleDecisionProvidersEndpoint)
		} else {
			v.decisionEndpoint(field+".endpoint", p.Endpoint)
		}
		if p.AuthEnv != "" && !envName.MatchString(p.AuthEnv) {
			v.add(field+".auth_env", ruleDecisionProvidersAuthEnv, p.AuthEnv)
		}
	}
}

func (v *validator) unusedDecisionProviders() {
	for _, name := range sortedKeys(v.f.DecisionProviders) {
		if !v.f.namedProviders[name] && !slices.Contains(Providers, name) {
			v.add("decision-providers."+tmpl.QuoteName(name), ruleDecisionProvidersUnused, name)
		}
	}
}

// questionCaps checks a decision-model step's questions against the caps of
// the provider of every llm row it may fall over to.
func (v *validator) questionCaps(s *Step) {
	if s.DecisionModel == nil || s.DecisionModel.Model == nil {
		return
	}
	seen := map[string]bool{}
	for _, l := range s.DecisionModel.Model.LLM {
		b, ok := l.Backend()
		if !ok || seen[l.Provider] {
			continue
		}
		seen[l.Provider] = true
		if b.MaxQuestions > 0 && len(s.Questions) > b.MaxQuestions {
			v.add(s.Field+".questions", ruleQuestionsCap, l.Provider, b.MaxQuestions, "questions", len(s.Questions))
		}
		if b.MaxChoices == 0 {
			continue
		}
		for _, name := range sortedKeys(s.Questions) {
			if n := len(s.Questions[name].Criteria); n > b.MaxChoices {
				v.add(s.Field+".questions."+tmpl.QuoteName(name)+".criteria", ruleQuestionsCap, l.Provider, b.MaxChoices, "criteria", n)
			}
		}
	}
}

// Backend is where the row's requests go and how: its preset, or its
// [decision-providers.<name>], with the row's endpoint in place of the URL.
// It is false for a row whose provider is neither.
func (l *DecisionLLM) Backend() (systemone.Backend, bool) {
	b, ok := systemone.Lookup(l.Provider)
	if l.Custom != nil {
		b = systemone.Backend{Endpoint: l.Custom.Endpoint, AuthEnv: l.Custom.AuthEnv, Format: systemone.Format(l.Custom.Format), Verified: true}
		ok = true
	}
	if !ok {
		return systemone.Backend{}, false
	}
	if l.Endpoint != "" {
		b.Endpoint = l.Endpoint
	}
	return b, true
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
