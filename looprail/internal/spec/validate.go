package spec

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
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
	v.since()
	if strings.TrimSpace(f.Name) == "" {
		v.add("metadata.name", ruleNameRequired)
	}
	if len(f.Steps) == 0 {
		v.add("step", ruleNoSteps)
	}
	v.inputs()
	v.names()
	v.state()
	v.namedAgents()
	v.decisionModels()
	v.operator()
	v.tmpdirs()
	v.mcpServers()
	v.runtimes()
	for _, s := range f.Steps {
		v.step(s)
	}
	v.unused()
	v.unusedServers()
	v.unusedRuntimes()
	if !v.graph() {
		return v.errs
	}
	v.sessions()
	for _, s := range f.Steps {
		v.onFail(s)
		s.Out = outputs(s)
	}
	v.optionOutputs()
	for _, s := range f.Steps {
		v.refs(s)
		v.stateUpdate(s)
	}
	v.fileOutputs()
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
		v.errs = append(v.errs, in.check(field)...)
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
			if r.Parts[0] == OutputsNamespace {
				v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", ruleOutputsPlace.Err()))
				continue
			}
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
	KindDecisionModel: {"decision-model", "state", "questions"},
	KindHuman:         {"ask"},
	KindAPI:           {"url"},
	KindMCP:           {"tool"},
	KindLooprail:      {"looprail"},
	KindWait:          {"until"},
	KindScript:        {"runtime"},
}

// KindOptional lists the fields a kind may set but does not need, besides
// outputs and the fields every kind may set.
var KindOptional = map[string][]string{
	KindShell:     AttemptFields,
	KindShellGate: AttemptFields,
	KindAgent:     {"env", "idle_limit"},
	KindAgentGate: {"env", "idle_limit"},
	KindAPI:       append([]string{"method", "headers", "body"}, AttemptFields...),
	KindMCP:       {"url", "headers", "command", "server", "env", "arguments"},
	KindLooprail:  {"override"},
	KindHuman:     {"choices", "input"},
	KindWait:      AttemptFields,
	KindScript:    append([]string{"script", "file", "input"}, AttemptFields...),
}

// CommonFields are the fields every kind may set, besides kind,
// description, needs, for_each and state_update, unless KindDenies names
// them.
var CommonFields = []string{"when", "cwd", "failover", "on_fail", "max_loops", "max_retries"}

// KindDenies lists the common fields a kind may not set.
var KindDenies = map[string][]string{
	KindLooprail: CommonFields,
}

// KindOutputs are the outputs an api or mcp step sets itself, besides the
// ones it declares.
var KindOutputs = map[string]map[string]string{
	KindAPI: {"status_code": "integer", "body": "string"},
	KindMCP: {"text": "string"},
}

// OwnOutputs are the outputs the step sets itself, besides the ones it
// declares, by name to type: those of its kind, and on a wait step those of
// its condition. A wait on until.api sets those of an api step (LRP-0045).
func (s *Step) OwnOutputs() map[string]string {
	if s.Kind == KindWait && s.Until.Condition() == UntilAPI {
		return KindOutputs[KindAPI]
	}
	return KindOutputs[s.Kind]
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
		{"timeout", s.Timeout != ""},
		{"retries", s.AutoRetries != nil},
		{"retry_delay", s.RetryDelay != ""},
		{"agent", s.Agent != nil},
		{"env", s.Env != nil},
		{"brief", s.Brief != ""},
		{"accept", s.Accept != ""},
		{"idle_limit", s.IdleLimit != ""},
		{"decision-model", s.DecisionModel != nil},
		{"provider", s.OldProvider != nil},
		{"state", s.State != ""},
		{"questions", s.Questions != nil},
		{"ask", s.Ask != ""},
		{"choices", s.Choices != nil},
		{"input", s.hasInput},
		{"method", s.Method != ""},
		{"url", s.URL != ""},
		{"headers", s.Headers != nil},
		{"body", s.Body != nil},
		{"command", s.Command != nil},
		{"server", s.Server != ""},
		{"tool", s.Tool != ""},
		{"arguments", s.Arguments != nil},
		{"outputs", s.Outputs != nil},
		{"looprail", s.Looprail != ""},
		{"override", s.Override != nil},
		{"until", s.Until != nil},
		{"runtime", s.Runtime != ""},
		{"script", s.Script != ""},
		{"file", s.ScriptFile != ""},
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
// or decision-model step's outputs are set by its kind, and a looprail
// step's are the [outputs] of the looprail it runs.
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
		// A wait step with no until breaks wait-until, which says what
		// until holds.
		if !slices.Contains(set, f) && f != "until" {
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
		v.humanInput(s)
	}
	if s.Kind == KindWait {
		v.waitUntil(s)
	}
	if s.Kind == KindScript {
		v.script(s)
	}
	for _, f := range set {
		if f == "provider" && s.Kind == KindDecisionModel {
			v.add(s.Field+".provider", ruleStepProvider)
			continue
		}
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
	v.attempts(s)
	v.env(s)
	v.request(s)
	v.stepDecisionModel(s)
	v.questions(s)
	v.questionCaps(s)
	for _, name := range sortedKeys(s.Outputs) {
		v.output(s, name)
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
			continue
		}
		v.levels(field, q)
		if q.Type == QuestionYesNo && q.Probabilities != nil {
			v.add(field+".probabilities", ruleProbsYesNo)
		}
		for _, out := range sortedKeys(q.outputs(name)) {
			if out != name && s.Questions[out] != nil {
				v.add(s.Field+".questions."+tmpl.QuoteName(out), ruleQuestionOutput, out, name)
			}
		}
	}
}

func (v *validator) levels(field string, q *Question) {
	switch {
	case q.Type != QuestionScore:
		if q.Levels != nil {
			v.add(field+".levels", ruleLevelsNotScore)
		}
	case len(q.Levels) < MinLevels || len(q.Levels) > MaxLevels:
		v.add(field+".levels", ruleScoreLevels, MinLevels, MaxLevels, len(q.Levels))
	}
}

func (v *validator) output(s *Step, name string) {
	d := s.Outputs[name]
	field := s.Field + ".outputs." + tmpl.QuoteName(name)
	if s.Kind == KindAgentGate && name == "verdict" {
		v.add(field, ruleVerdict)
	} else if _, own := s.OwnOutputs()[name]; own {
		v.add(field, ruleKindOutput, name, article(s.Kind))
	} else {
		v.description(field, d.Description)
	}
	if d.Default != nil {
		v.add(field+".default", ruleOutputDefault)
		d.Default = nil
	}
	v.errs = append(v.errs, d.check(field)...)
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
func outputs(s *Step) map[string]*Declaration {
	out := map[string]*Declaration{}
	for k, d := range s.Outputs {
		out[k] = d
	}
	switch s.Kind {
	case KindHuman:
		maps.Copy(out, humanOutputs(s, nil))
	case KindAgentGate:
		out["verdict"] = typeDecl("string")
	case KindDecisionModel:
		for name, q := range s.Questions {
			maps.Copy(out, q.outputs(name))
		}
	}
	for name, typ := range s.OwnOutputs() {
		out[name] = typeDecl(typ)
	}
	return out
}

// readBrief reads the brief at path, relative to the looprail file, and
// records its hash for the checkpoint.
func (v *validator) readBrief(field, path string) (string, bool) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(v.f.Dir, path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		v.add(field, ruleBrief, err)
		return "", false
	}
	sum := sha256.Sum256(b)
	v.f.briefs[Resolved(path)] = hex.EncodeToString(sum[:])
	return string(b), true
}

// Resolved is p made absolute with its symlinks resolved, so a folder
// reached through a symlink and through its real path give the same path.
// When p is gone, its nearest folder that is not is resolved and the rest
// of p joined to it, so a file keeps its path once it is removed. It is p
// cleaned when p cannot be made absolute. Compare paths and key by them
// with it, but show and record the path as it was typed.
func Resolved(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	for dir, rest := abs, ""; ; {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return abs
		}
		rest, dir = filepath.Join(filepath.Base(dir), rest), parent
	}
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
