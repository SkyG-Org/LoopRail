package looprail

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/bgtask"
	"github.com/SkyG-Org/LoopRail/looprail/internal/harness"
	"github.com/SkyG-Org/LoopRail/looprail/internal/rules"
	"github.com/SkyG-Org/LoopRail/looprail/internal/tmpl"
)

type validator struct {
	f      *File
	errs   Errors
	byName map[string]*Step
	// upstream[s] holds every step s needs, directly or through others.
	upstream map[string]map[string]bool
}

func validate(f *File) Errors {
	v := &validator{f: f, byName: map[string]*Step{}}
	if strings.TrimSpace(f.Name) == "" {
		v.add("name", ruleNameRequired)
	}
	if len(f.Steps) == 0 {
		v.add("step", ruleNoSteps)
	}
	v.inputs()
	v.harnesses()
	v.names()
	for _, s := range f.Steps {
		v.step(s)
	}
	if !v.graph() {
		return v.errs
	}
	for _, s := range f.Steps {
		v.onFail(s)
		s.Out = outputs(s)
	}
	for _, s := range f.Steps {
		v.refs(s)
	}
	return v.errs
}

func (v *validator) add(field string, r *rules.Rule, args ...any) {
	v.errs = append(v.errs, at(field, r, args...))
}

func (v *validator) inputs() {
	static := map[string]bool{}
	for i := range v.f.Static {
		in := &v.f.Static[i]
		static[in.Name] = true
		field := "inputs.static." + tmpl.QuoteName(in.Name)
		v.description(field, in.Description)
		for _, e := range in.check(InputTypes) {
			v.errs = append(v.errs, e.under(field+"."))
		}
	}
	for i := range v.f.Derived {
		d := &v.f.Derived[i]
		field := "inputs.derived." + tmpl.QuoteName(d.Name)
		if static[d.Name] {
			v.add(field, ruleDerivedShared, d.Name)
		}
		t, err := tmpl.Parse(d.Value)
		if err != nil {
			v.errs = append(v.errs, atErr(field, "", err))
			continue
		}
		d.T = t
		for _, r := range t.Refs() {
			if len(r.Parts) != 2 || r.Parts[0] != "inputs" || !static[r.Parts[1]] {
				v.add(field, ruleDerivedRef, r)
			}
		}
	}
}

func (v *validator) names() {
	for _, s := range v.f.Steps {
		if s.Name == "" || strings.ContainsAny(s.Name, `"{}`) {
			v.add(s.Field, ruleStepName)
		}
		v.byName[s.Name] = s
	}
}

// KindFields lists the fields each kind needs. A step may set no other
// kind's fields, and outputs only when HasOutputs holds for its kind.
var KindFields = map[string][]string{
	KindShell:         {"run"},
	KindShellGate:     {"run", "accept_exit"},
	KindAgent:         {"agent", "brief"},
	KindAgentGate:     {"agent", "brief", "accept"},
	KindDecisionModel: {"provider", "state", "questions"},
	KindHuman:         {"ask"},
	KindAPI:           {"url"},
	KindMCP:           {"tool"},
	KindLooprail:      {"looprail"},
}

// KindOptional lists the fields a kind may set but does not need, besides
// outputs and the fields every kind may set.
var KindOptional = map[string][]string{
	KindAgent:     {"env", "idle_limit"},
	KindAgentGate: {"env", "allow_commands", "idle_limit"},
	KindAPI:       {"method", "headers", "body"},
	KindMCP:       {"url", "headers", "command", "env", "arguments"},
	KindLooprail:  {"override"},
	KindHuman:     {"choices"},
}

// CommonFields are the fields every kind may set, besides kind,
// description, needs and for_each, unless KindDenies names them.
var CommonFields = []string{"when", "cwd", "failover", "on_fail", "max_loops", "max_retries"}

// KindDenies lists the common fields a kind may not set.
var KindDenies = map[string][]string{
	KindLooprail: CommonFields,
}

// KindOutputs are the outputs an api or mcp step sets itself, besides the
// ones it declares.
var KindOutputs = map[string]map[string]string{
	KindAPI: {"status_code": "int", "body": "string"},
	KindMCP: {"text": "string"},
}

func setFields(s *Step) []string {
	var set []string
	for _, f := range []struct {
		name string
		set  bool
	}{
		{"when", s.When != ""},
		{"cwd", s.Cwd != ""},
		{"failover", s.Failover != ""},
		{"on_fail", s.OnFail != ""},
		{"max_loops", s.MaxLoops != nil},
		{"max_retries", s.MaxRetries != nil},
		{"run", s.Run != nil},
		{"accept_exit", s.AcceptExit != nil},
		{"agent", s.Agent != nil},
		{"env", s.Env != nil},
		{"brief", s.Brief != ""},
		{"accept", s.Accept != ""},
		{"allow_commands", s.AllowCommands != nil},
		{"idle_limit", s.IdleLimit != ""},
		{"provider", s.Provider != ""},
		{"state", s.State != ""},
		{"questions", s.Questions != nil},
		{"ask", s.Ask != ""},
		{"choices", s.Choices != nil},
		{"method", s.Method != ""},
		{"url", s.URL != ""},
		{"headers", s.Headers != nil},
		{"body", s.Body != nil},
		{"command", s.Command != nil},
		{"tool", s.Tool != ""},
		{"arguments", s.Arguments != nil},
		{"outputs", s.Outputs != nil},
		{"looprail", s.Looprail != ""},
		{"override", s.Override != nil},
	} {
		if f.set {
			set = append(set, f.name)
		}
	}
	return set
}

func (v *validator) choices(s *Step) {
	if s.Choices != nil && len(s.Choices) == 0 {
		v.add(s.Field+".choices", ruleChoices, "is empty")
	}
	for i, c := range s.Choices {
		field := fmt.Sprintf("%s.choices[%d]", s.Field, i)
		switch {
		case strings.TrimSpace(c) == "":
			v.add(field, ruleChoices, "is blank")
		case slices.Index(s.Choices, c) < i:
			v.add(field, ruleChoices, fmt.Sprintf("%q is listed twice", c))
		}
	}
}

// HasOutputs tells whether a step of the kind may declare outputs. A human
// or decision-model step's outputs are set by its kind, and a looprail step
// has none.
func HasOutputs(kind string) bool {
	return kind != KindDecisionModel && kind != KindHuman && kind != KindLooprail
}

func (v *validator) description(field, desc string) {
	if strings.TrimSpace(desc) == "" {
		v.add(field+".description", ruleDescription)
	}
}

func (v *validator) step(s *Step) {
	v.description(s.Field, s.Description)
	fields, ok := KindFields[s.Kind]
	if !ok {
		v.add(s.Field+".kind", ruleKind, s.Kind, strings.Join(Kinds, ", "))
		return
	}
	set := setFields(s)
	for _, f := range fields {
		if !slices.Contains(set, f) {
			v.add(s.Field+"."+f, ruleKindNeeds, article(s.Kind), f)
		}
	}
	if slices.Contains(fields, "run") && s.Run != nil && len(s.Run) == 0 {
		v.add(s.Field+".run", ruleRunEmpty, article(s.Kind))
	}
	if slices.Contains(fields, "accept_exit") && s.AcceptExit != nil && len(s.AcceptExit) == 0 {
		v.add(s.Field+".accept_exit", ruleAcceptEmpty)
	}
	if s.Kind == KindHuman {
		v.choices(s)
	}
	for _, f := range set {
		common := slices.Contains(CommonFields, f) && !slices.Contains(KindDenies[s.Kind], f)
		if !common && !slices.Contains(fields, f) && !slices.Contains(KindOptional[s.Kind], f) && (f != "outputs" || !HasOutputs(s.Kind)) {
			v.add(s.Field+"."+f, ruleKindHasNo, article(s.Kind), f)
		}
	}
	if s.Kind == KindLooprail {
		v.overrides(s)
		return
	}
	switch s.Failover {
	case "", FailoverHuman:
	case FailoverAgent:
		if !isAgent(s) {
			v.add(s.Field+".failover", ruleFailoverAgent)
		}
	default:
		v.add(s.Field+".failover", ruleFailover, s.Failover, strings.Join(Failovers, " or "))
	}
	if s.MaxLoops != nil {
		if s.OnFail == "" {
			v.add(s.Field+".max_loops", ruleMaxLoopsAlone)
		} else if *s.MaxLoops < 1 {
			v.add(s.Field+".max_loops", ruleMaxLoopsLow, *s.MaxLoops)
		}
	}
	if s.MaxRetries != nil && *s.MaxRetries < 0 {
		v.add(s.Field+".max_retries", ruleMaxRetriesLow, *s.MaxRetries)
	}
	if s.Agent != nil {
		v.agent(s.Field+".agent", s.Agent)
	}
	v.idleLimit(s)
	v.env(s)
	v.request(s)
	if s.Provider != "" && !slices.Contains(Providers, s.Provider) {
		v.add(s.Field+".provider", ruleProvider, s.Provider, strings.Join(Providers, ", "))
	}
	v.questions(s)
	for _, name := range sortedKeys(s.Outputs) {
		v.output(s, name)
	}
}

func (v *validator) harnesses() {
	for _, name := range sortedKeys(v.f.Harnesses) {
		cmd := v.f.Harnesses[name]
		if len(cmd) == 0 || slices.Contains(cmd, "") {
			v.add("harnesses."+tmpl.QuoteName(name)+".command", ruleHarnessNone)
		}
	}
}

// agent checks an agent and, for one named by provider alone, fills in the
// argv its provider resolves to, so every step reaches the engine with the
// command it starts.
func (v *validator) agent(field string, a *Agent) {
	if len(a.Command) == 0 && a.Provider != "" {
		argv, err := harness.ResolveCommand(a.Provider, nil, v.f.Harnesses)
		if err != nil {
			v.add(field+".provider", ruleAgentProvider, err)
			return
		}
		a.Command = argv
	}
	if len(a.Command) == 0 {
		v.add(field+".command", ruleCommandNone)
	}
	for i, arg := range a.Command {
		if arg == "" {
			v.add(fmt.Sprintf("%s.command[%d]", field, i), ruleCommandEmpty)
		}
	}
}

func (v *validator) questions(s *Step) {
	if s.Questions != nil && len(s.Questions) == 0 {
		v.add(s.Field+".questions", ruleQuestionsNone)
	}
	for _, name := range sortedKeys(s.Questions) {
		q := s.Questions[name]
		field := s.Field + ".questions." + tmpl.QuoteName(name)
		switch q.Type {
		case QuestionChoice:
			if len(q.Criteria) == 0 {
				v.add(field+".criteria", ruleCriteriaNone)
			}
		case QuestionYesNo, QuestionScore:
			if q.Criteria != nil {
				v.add(field+".criteria", ruleCriteriaNot)
			}
		default:
			v.add(field+".type", ruleQuestionType, q.Type, strings.Join(QuestionTypes, ", "))
		}
	}
}

func (v *validator) output(s *Step, name string) {
	d := s.Outputs[name]
	field := s.Field + ".outputs." + tmpl.QuoteName(name)
	if s.Kind == KindAgentGate && name == "verdict" {
		v.add(field, ruleVerdict)
	} else if _, own := KindOutputs[s.Kind][name]; own {
		v.add(field, ruleKindOutput, name, article(s.Kind))
	} else {
		v.description(field, d.Description)
	}
	if d.Default != nil {
		v.add(field+".default", ruleOutputDefault)
		d.Default = nil
	}
	for _, e := range d.check(OutputTypes) {
		v.errs = append(v.errs, e.under(field+"."))
	}
}

func (v *validator) overrides(s *Step) {
	for i, o := range s.Override {
		field := fmt.Sprintf("%s.override[%d]", s.Field, i)
		if len(o.Match) == 0 {
			v.add(field+".match", ruleMatchNone)
		}
		for _, k := range sortedKeys(o.Match) {
			switch o.Match[k].(type) {
			case string, int64, float64, bool:
			default:
				v.add(field+".match."+tmpl.QuoteName(k), ruleMatchValue)
			}
		}
		if o.Agent == nil {
			v.add(field+".agent", ruleOverrideAgent)
			continue
		}
		v.agent(field+".agent", o.Agent)
	}
}

// graph checks needs and works out what each step is downstream of. It
// reports false when the needs are too broken to check references.
func (v *validator) graph() bool {
	ok := true
	for _, s := range v.f.Steps {
		for i, n := range s.Needs {
			field := fmt.Sprintf("%s.needs[%d]", s.Field, i)
			switch {
			case v.byName[n] == nil:
				v.add(field, ruleNoSuchStep, n)
				ok = false
			case n == s.Name:
				v.add(field, ruleNeedsSelf)
				ok = false
			case slices.Index(s.Needs, n) != i:
				v.add(field, ruleNeedsTwice, n)
			}
		}
	}
	if !ok {
		return false
	}
	v.upstream = map[string]map[string]bool{}
	state := map[string]int{}
	var visit func(s *Step, path []string) bool
	visit = func(s *Step, path []string) bool {
		switch state[s.Name] {
		case 1:
			v.add(s.Field+".needs", ruleNeedsCycle, strings.Join(append(path, s.Name), " -> "))
			return false
		case 2:
			return true
		}
		state[s.Name] = 1
		up := map[string]bool{}
		for _, n := range s.Needs {
			if !visit(v.byName[n], append(path, s.Name)) {
				return false
			}
			up[n] = true
			for u := range v.upstream[n] {
				up[u] = true
			}
		}
		v.upstream[s.Name] = up
		state[s.Name] = 2
		return true
	}
	for _, s := range v.f.Steps {
		if !visit(s, nil) {
			return false
		}
	}
	return true
}

func (v *validator) onFail(s *Step) {
	if s.OnFail == "" || s.Kind == KindLooprail {
		return
	}
	field := s.Field + ".on_fail"
	switch {
	case v.byName[s.OnFail] == nil:
		v.add(field, ruleNoSuchStep, s.OnFail)
	case s.OnFail == s.Name || v.upstream[s.Name][s.OnFail]:
	case !v.upstream[s.OnFail][s.Name]:
		v.add(field, ruleOnFailAside, s.OnFail)
	case s.Kind != KindAgentGate && s.Kind != KindShellGate || s.ForEach != "":
		v.add(field, ruleOnFailAhead, s.OnFail)
	default:
		s.Ahead = true
		if s.MaxLoops == nil {
			v.add(s.Field+".max_loops", ruleAheadLoops, s.OnFail)
		}
	}
}

// outputs lists every output a step has: the declared ones, plus what its
// kind sets.
func outputs(s *Step) map[string]*Decl {
	out := map[string]*Decl{}
	for k, d := range s.Outputs {
		out[k] = d
	}
	switch s.Kind {
	case KindHuman:
		out["answer"] = &Decl{Type: "string"}
	case KindAgentGate:
		out["verdict"] = &Decl{Type: "string"}
	case KindDecisionModel:
		for name, q := range s.Questions {
			out[name] = q.decl()
		}
	}
	for name, typ := range KindOutputs[s.Kind] {
		out[name] = &Decl{Type: typ}
	}
	return out
}

func (q *Question) decl() *Decl {
	zero, one := 0.0, 1.0
	switch q.Type {
	case QuestionChoice:
		return &Decl{Type: "enum", Values: sortedKeys(q.Criteria)}
	case QuestionYesNo:
		return &Decl{Type: "float", Min: &zero, Max: &one}
	}
	return &Decl{Type: "float"}
}

func (v *validator) readBrief(s *Step) (string, bool) {
	path := s.Brief
	if !filepath.IsAbs(path) {
		path = filepath.Join(v.f.Dir, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		v.add(s.Field+".brief", ruleBrief, err)
		return "", false
	}
	key, err := filepath.Abs(path)
	if err != nil {
		key = filepath.Clean(path)
	}
	sum := sha256.Sum256(b)
	v.f.briefs[key] = hex.EncodeToString(sum[:])
	return string(b), true
}

// parseIdleLimit is bgtask.ParseLimit under a name of its own: the rules
// test follows calls by name, and ParseLimit here reads a --limit.
var parseIdleLimit = bgtask.ParseLimit

func (v *validator) idleLimit(s *Step) {
	if s.IdleLimit == "" {
		return
	}
	if _, err := parseIdleLimit(s.IdleLimit); err != nil {
		v.add(s.Field+".idle_limit", ruleIdleLimit, s.IdleLimit)
	}
}

// IdleWait is how long the step's agent may wait for its background tasks
// with no update: its idle_limit, or bgtask.DefaultIdleLimit when it has
// none. Zero waits without limit.
func (s *Step) IdleWait() time.Duration {
	if s.IdleLimit == "" {
		return bgtask.DefaultIdleLimit
	}
	d, err := parseIdleLimit(s.IdleLimit)
	if err != nil {
		return bgtask.DefaultIdleLimit
	}
	return d
}
