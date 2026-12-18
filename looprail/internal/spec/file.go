// Package spec decodes and validates a looprail file. TOML and JSON
// decode into the same schema, and the whole file is checked before any step
// runs.
package spec

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
	"github.com/SkyG-Org/Looprail/looprail/internal/systemone"
)

const (
	KindAgent         = "agent"
	KindShell         = "shell"
	KindAgentGate     = "agent-gate"
	KindShellGate     = "shell-gate"
	KindDecisionModel = "decision-model"
	KindHuman         = "human"
	KindAPI           = "api"
	KindMCP           = "mcp"
	KindLooprail      = "looprail"
	KindWait          = "wait"
	KindScript        = "script"
)

var Kinds = []string{KindAgent, KindShell, KindAgentGate, KindShellGate, KindDecisionModel, KindHuman, KindAPI, KindMCP, KindLooprail, KindWait, KindScript}

// Methods are the HTTP methods an api step may use.
var Methods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}

// Providers are the decision-model provider presets an llm row of a
// decision model may name, besides a [decision-providers.<name>] of the file.
var Providers = systemone.Providers()

// DecisionFormats are the wire formats a [decision-providers.<name>] may
// speak.
var DecisionFormats = decisionFormats()

func decisionFormats() []string {
	out := make([]string, len(systemone.Formats))
	for i, f := range systemone.Formats {
		out[i] = string(f)
	}
	return out
}

// Status is the status of a step, which its status variable holds.
type Status string

const (
	Pending Status = "pending"
	Running Status = "running"
	Passed  Status = "passed"
	Failed  Status = "failed"
	Skipped Status = "skipped"
)

var Statuses = []string{string(Pending), string(Running), string(Passed), string(Failed), string(Skipped)}

// The outcomes of a failed step: it hit a usage or rate limit, its gate
// rejected it, or a wait step's last attempt failed as its timeout ran out
// (LRP-0041).
const (
	OutcomeLimited  = "limited"
	OutcomeRejected = "rejected"
	OutcomeTimedOut = "timed_out"
)

const (
	FailoverHuman = "human"
	FailoverAgent = "agent"
)

var Failovers = []string{FailoverHuman, FailoverAgent}

const (
	QuestionChoice = "choice"
	QuestionYesNo  = "yes-no"
	QuestionScore  = "score"
)

var QuestionTypes = []string{QuestionChoice, QuestionYesNo, QuestionScore}

// MinLevels and MaxLevels bound how many levels a score has.
const (
	MinLevels = 2
	MaxLevels = 10
)

// ConfidenceSuffix and ProbabilitiesSuffix end the names of the outputs a
// question sets besides the one named after it.
const (
	ConfidenceSuffix    = "_confidence"
	ProbabilitiesSuffix = "_probabilities"
)

// Schema is the type a looprail file decodes into, which the spec is
// generated from.
func Schema() reflect.Type {
	return reflect.TypeFor[rawFile]()
}

// Agent is a step's, an override's or the operator's agent: a named agent by
// Name. Provider, Command and Model, which an inline agent set, are decoded
// only so that loading can say they are gone; they are no field of the
// format.
type Agent struct {
	Name     string `toml:"name"`
	Lifetime string `toml:"lifetime"`

	Provider *string  `toml:"provider" removed:"true"`
	Command  []string `toml:"command" removed:"true"`
	Model    *string  `toml:"model" removed:"true"`
}

const (
	LifetimeStep = "step"
	LifetimeItem = "item"
	LifetimeRun  = "run"
)

var Lifetimes = []string{LifetimeStep, LifetimeItem, LifetimeRun}

// NamedAgent is an [agents.<name>] table.
type NamedAgent struct {
	Lifetime string `toml:"lifetime"`
	LLM      []*LLM `toml:"llm"`

	Name string `toml:"-"`
	// Set is what --set @<name> pins for the whole run.
	Set *AgentSet `toml:"-"`
}

// Reusable tells whether the agent's session outlives one step.
func (a *NamedAgent) Reusable() bool {
	return a.Lifetime == LifetimeItem || a.Lifetime == LifetimeRun
}

// Rows are the indexes of the llm rows a session tries, in order: every row,
// or the one --set @<name> llm=<index> pins.
func (a *NamedAgent) Rows() []int {
	if a.Pinned() {
		return []int{*a.Set.LLM}
	}
	out := make([]int, len(a.LLM))
	for i := range out {
		out[i] = i
	}
	return out
}

// Pinned reports whether --set @<name> llm=<index> pins one row, which a
// usage limit never switches from.
func (a *NamedAgent) Pinned() bool {
	return a.Set != nil && a.Set.LLM != nil
}

// Row is llm row i with what --set @<name> pins in place of its own.
func (a *NamedAgent) Row(i int) LLM {
	row := *a.LLM[i]
	if a.Set == nil {
		return row
	}
	pin := a.Set
	if pin.Provider != nil {
		row.Provider, row.Command = *pin.Provider, nil
	}
	if pin.Command != nil {
		row.Command = pin.Command
	}
	if pin.Model != nil {
		row.Model = *pin.Model
	}
	if pin.Config != nil {
		config := maps.Clone(row.Config)
		if config == nil {
			config = map[string]any{}
		}
		for k, v := range pin.Config {
			config[k] = v
		}
		row.Config = config
	}
	return row
}

// LLM is one row of a named agent's llm list.
type LLM struct {
	Provider string         `toml:"provider"`
	Model    string         `toml:"model"`
	Command  []string       `toml:"command"`
	Config   map[string]any `toml:"config"`

	// Endpoint and AuthEnv are decoded only so that loading can say they are
	// gone; they are no field of the format.
	Endpoint *string `toml:"endpoint" removed:"true"`
	AuthEnv  *string `toml:"auth_env" removed:"true"`
}

// ModelText is the row's model as a person reads it, under a step's env: a
// claude-agent-acp row's pinned version and its alias. It is "" when the
// row leaves the model to the harness.
func (l LLM) ModelText(env map[string]string) string {
	if !harness.IsClaude(l.Provider, l.Command) {
		return l.Model
	}
	m, err := harness.ParseClaudeModel(l.Model)
	if err != nil {
		return l.Model
	}
	return m.Text(env)
}

// RowModel says what a named agent's session starts on first, as a step
// event shows it: the harness and the model of its first row under the
// step's env. It is "" for a name the file has no agent for.
func (f *File) RowModel(name string, env map[string]string) string {
	a := f.NamedAgent(name)
	if a == nil || len(a.Rows()) == 0 {
		return ""
	}
	return f.RowModelAt(name, a.Rows()[0], env)
}

// RowModelAt says what llm row i of a named agent runs on, as RowModel
// does for its first row.
func (f *File) RowModelAt(name string, i int, env map[string]string) string {
	a := f.NamedAgent(name)
	if a == nil || i < 0 || i >= len(a.LLM) {
		return ""
	}
	l := a.Row(i)
	what := l.Provider
	commands := map[string][]string{}
	for name, h := range f.Harnesses {
		commands[name] = h.Command
	}
	if argv, err := harness.ResolveCommand(l.Provider, l.Command, commands); err == nil {
		what = argv[0]
	}
	return what + " " + cmp.Or(l.ModelText(env), "default model")
}

// Harness is a [harnesses.<name>] table: an ACP harness a provider names.
type Harness struct {
	Command []string `toml:"command"`
}

// ACPProviders run through an ACP harness, which is every provider an llm
// row may name, besides a harness of the file.
var ACPProviders = harness.Providers()

// OfferedProviders are the ACPProviders the docs and the load errors name.
// pi still loads, but they no longer offer it.
var OfferedProviders = slices.DeleteFunc(slices.Clone(ACPProviders), func(p string) bool { return p == "pi" })

// RemovedProviders are the backends looprail used to call itself, which
// spec 1.0.0 no longer runs: a row that names one fails unless the file has a
// harness of that name or the row sets command.
var RemovedProviders = []string{"ollama", "openai", "openrouter", "openai-compatible", "commandcode", "goinfer"}

// Runtime is a [runtimes.<name>] table: an external runtime a script step
// names, which runs the script with Command (LRP-0047).
type Runtime struct {
	// RawCommand is command as the file writes it, which loading checks is
	// a list of strings and keeps in Command.
	RawCommand any      `toml:"command"`
	Command    []string `toml:"-"`

	Name string `toml:"-"`
}

// DecisionModel is a [decision-models.<name>] table.
type DecisionModel struct {
	LLM []*DecisionLLM `toml:"llm"`

	Name string `toml:"-"`
	// Pin is the llm row --set @<name> llm=<index> pins for the whole run,
	// or nil to try the rows in order.
	Pin *int `toml:"-"`
}

// Rows are the indexes of the llm rows a call tries, in order: every row,
// or the one --set @<name> llm=<index> pins.
func (m *DecisionModel) Rows() []int {
	if m.Pin != nil {
		return []int{*m.Pin}
	}
	out := make([]int, len(m.LLM))
	for i := range out {
		out[i] = i
	}
	return out
}

// DecisionLLM is one row of a decision model's llm list.
type DecisionLLM struct {
	Provider string `toml:"provider"`
	Model    string `toml:"model"`
	Endpoint string `toml:"endpoint"`

	// Custom is the [decision-providers.<name>] Provider names, once the
	// file is validated, or nil for a preset.
	Custom *DecisionProvider `toml:"-"`
}

// DecisionProvider is a [decision-providers.<name>] table: a provider the
// file adds beside the presets.
type DecisionProvider struct {
	Format   string `toml:"format"`
	Endpoint string `toml:"endpoint"`
	AuthEnv  string `toml:"auth_env"`

	Name string `toml:"-"`
}

// StepDecisionModel is a step's decision-model.
type StepDecisionModel struct {
	Name string `toml:"name"`

	// Model is the decision model Name finds, the file's own or one of a
	// looprail that runs it, once the file is validated.
	Model *DecisionModel `toml:"-"`
}

type Question struct {
	Type         string            `toml:"type"`
	Instructions string            `toml:"instructions"`
	Criteria     map[string]string `toml:"criteria"`
	Levels       []string          `toml:"levels"`
	// Probabilities is a pointer because a yes-no question may not set it at
	// all, even to false.
	Probabilities *bool `toml:"probabilities"`
}

type Step struct {
	Kind          string               `toml:"kind"`
	Description   string               `toml:"description"`
	Needs         []string             `toml:"needs"`
	When          string               `toml:"when"`
	Cwd           string               `toml:"cwd"`
	Failover      string               `toml:"failover"`
	OnFail        string               `toml:"on_fail"`
	MaxLoops      *Int                 `toml:"max_loops"`
	MaxRetries    *Int                 `toml:"max_retries"`
	ForEach       string               `toml:"for_each"`
	Run           []string             `toml:"run"`
	AcceptExit    []Int                `toml:"accept_exit"`
	Timeout       string               `toml:"timeout"`
	AutoRetries   *Int                 `toml:"retries"`
	RetryDelay    string               `toml:"retry_delay"`
	Agent         *Agent               `toml:"agent"`
	Env           map[string]string    `toml:"env"`
	Brief         string               `toml:"brief"`
	Accept        string               `toml:"accept"`
	IdleLimit     string               `toml:"idle_limit"`
	DecisionModel *StepDecisionModel   `toml:"decision-model"`
	State         string               `toml:"state"`
	Questions     map[string]*Question `toml:"questions"`
	Ask           string               `toml:"ask"`
	Choices       []string             `toml:"choices"`
	// RawInput is input as the file writes it, which each kind decodes on
	// its own: a script step's into ScriptInput, any other's into Input.
	RawInput    toml.Primitive          `toml:"input"`
	Method      string                  `toml:"method"`
	URL         string                  `toml:"url"`
	Headers     map[string]string       `toml:"headers"`
	Body        any                     `toml:"body"`
	Command     []string                `toml:"command"`
	Server      string                  `toml:"server"`
	Tool        string                  `toml:"tool"`
	Arguments   map[string]any          `toml:"arguments"`
	Outputs     map[string]*Declaration `toml:"outputs"`
	StateUpdate *StateUpdates           `toml:"state_update"`
	Looprail    string                  `toml:"looprail"`
	Override    []*Override             `toml:"override"`
	Until       *WaitUntil              `toml:"until"`
	Runtime     string                  `toml:"runtime"`
	Script      string                  `toml:"script"`
	ScriptFile  string                  `toml:"file"`
	// OldProvider is decoded only so that loading can say where a step's
	// provider went.
	OldProvider *string `toml:"provider"`

	// Child is the looprail a looprail step runs, once LoadRuns has loaded
	// it.
	Child *File `toml:"-"`

	// Input is a human step's input, and that of any other kind but script,
	// which then fails to load. ScriptInput is a script step's: any value,
	// whose strings are templates (LRP-0047).
	Input       *HumanInput `toml:"-"`
	ScriptInput any         `toml:"-"`
	// ScriptText is the text a script step runs: its script, or the text of
	// its file as the file loaded. ScriptPath is that file's path, resolved,
	// or "" for an inline script. ExternalRuntime is the [runtimes.<name>]
	// its runtime names, or nil for a builtin runtime.
	ScriptText      string   `toml:"-"`
	ScriptPath      string   `toml:"-"`
	ExternalRuntime *Runtime `toml:"-"`
	hasInput        bool
	// unreadScript is why the file a script step names could not be read,
	// when the file loaded to continue a run, whose saved text stands for
	// it; "" otherwise.
	unreadScript string
	// continuedCheck is the check of the builtin runtime the step names,
	// when the step reads a script file and the file loaded to continue a
	// run: File.ContinuedScripts runs it on the text the run keeps.
	continuedCheck func(name, text string) []string

	Name string `toml:"-"`
	// Field is how errors name the step: step.code.
	Field string `toml:"-"`
	// Out holds every output the step has, declared or set by its kind. A
	// looprail step's are the [outputs] of its looprail, once LoadRuns has
	// loaded it.
	Out map[string]*Declaration `toml:"-"`
	// Ahead is set on a gate whose on_fail names a step downstream of it: a
	// rejection goes on to that step, and the run then returns to the gate.
	Ahead bool `toml:"-"`
	// Updates are the changes state_update makes to the state of this file
	// once the step ends, in the order they apply.
	Updates []StateUpdate `toml:"-"`

	Commands   []tmpl.Template `toml:"-"`
	WhenExpr   tmpl.Expr       `toml:"-"`
	ForEachRef *tmpl.Ref       `toml:"-"`
	CwdT       tmpl.Template   `toml:"-"`
	AskT       tmpl.Template   `toml:"-"`
	StateT     tmpl.Template   `toml:"-"`
	BriefT     tmpl.Template   `toml:"-"`
	// BriefText is the brief file's text as written, its references
	// unresolved.
	BriefText string                   `toml:"-"`
	URLT      tmpl.Template            `toml:"-"`
	HeadersT  map[string]tmpl.Template `toml:"-"`
	CommandT  []tmpl.Template          `toml:"-"`
	// MCPServer is the [mcp-servers.<name>] server names, once the file is
	// validated.
	MCPServer *MCPServer `toml:"-"`
	// EnvRefs names, sorted, the variables the step's templates take from
	// looprail's environment with {{ env.<NAME> }}.
	EnvRefs []string `toml:"-"`

	templates []tmpl.Template
}

type Override struct {
	Match map[string]any `toml:"match"`
	Agent *Agent         `toml:"agent"`
}

// Output is an entry of the file's [outputs] table: a value the looprail
// hands back to the looprail step that runs it, taken from one of its steps.
type Output struct {
	Name        string
	Description string
	From        string
	// Ref is the reference From holds, once the file is validated.
	Ref tmpl.Ref
	// Declaration declares what Ref names. It is nil while the looprail step Ref
	// names has not loaded the looprail it runs.
	Declaration *Declaration
}

// StateValue is an entry of the file's [state] table: one value of the
// run's state, declared as an output is, with the default the run starts
// from.
type StateValue struct {
	Name string
	Declaration
}

type rawOutput struct {
	Description string `toml:"description"`
	From        string `toml:"from"`
}

type Derived struct {
	Name  string
	Value string
	T     tmpl.Template
}

// File is a validated looprail.
type File struct {
	Name        string
	Description string
	// SpecVersion is the file's [metadata] spec_version.
	SpecVersion string
	Static      []Input
	Derived     []Derived
	// Steps holds the steps in file order.
	Steps []*Step
	// Outputs holds the entries of [outputs] in file order.
	Outputs []Output
	// State holds the entries of [state] in file order.
	State []StateValue
	// NamedAgents holds the named agents the file defines, and Harnesses its
	// extra harnesses.
	NamedAgents map[string]*NamedAgent
	Harnesses   map[string]*Harness
	// DecisionModels holds the decision models the file defines, and
	// DecisionProviders the decision-model providers it adds.
	DecisionModels    map[string]*DecisionModel
	DecisionProviders map[string]*DecisionProvider
	// MCPServers holds the MCP servers the file names, which its mcp steps
	// reach by name (LRP-0046).
	MCPServers map[string]*MCPServer
	// Runtimes holds the external runtimes the file's script steps name
	// (LRP-0047). They are the file's own: a looprail it runs sees none.
	Runtimes map[string]*Runtime
	// Limits maps a limit key (shell, script, agent.<command>,
	// decision-model.<provider>) to its max_parallel.
	Limits map[string]int
	Config Config
	// Operator is the [operator] table, or nil for a file without one.
	Operator *Operator
	Path     string
	Dir      string
	Hash     string
	briefs   map[string]string
	// scripts holds the text of each script file the steps read, by its
	// resolved path.
	scripts map[string]string
	// inherited holds what the looprails that run this one define, which its
	// steps may name too.
	inherited inheritedNames
	// named holds the named agents the file's steps and overrides name, and
	// namedModels the decision models its steps name.
	named       map[string]bool
	namedModels map[string]bool
	// namedProviders holds the [decision-providers] its llm rows name.
	namedProviders map[string]bool
	// fields holds each field the file sets.
	fields []placeUse
}

// inheritedNames are the named agents and decision models a looprail passes to
// the looprails it runs, and whether it loaded to continue a run.
type inheritedNames struct {
	agents map[string]*NamedAgent
	models map[string]*DecisionModel
	// continuing is the Source.Continuing of the looprail that runs this
	// one.
	continuing bool
}

// NamedAgent finds the named agent a step may use by name: the file's own, or
// one of a looprail that runs it.
func (f *File) NamedAgent(name string) *NamedAgent {
	if a := f.NamedAgents[name]; a != nil {
		return a
	}
	return f.inherited.agents[name]
}

// DecisionModel finds the decision model a step may use by name: the file's
// own, or one of a looprail that runs it.
func (f *File) DecisionModel(name string) *DecisionModel {
	if m := f.DecisionModels[name]; m != nil {
		return m
	}
	return f.inherited.models[name]
}

func (f *File) Step(name string) *Step {
	for _, s := range f.Steps {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// Config holds the [config] table: settings for the whole file that change
// how a run is set up rather than what it does, such as whether it runs
// inside the Nix dev shell.
type Config struct {
	EnableNix bool              `toml:"enable_nix"`
	Tmpdirs   map[string]Tmpdir `toml:"tmpdirs"`
}

type rawMetadata struct {
	SpecVersion string `toml:"spec_version"`
	Name        string `toml:"name"`
	Description string `toml:"description"`
}

var (
	configKeys   = tomlKeys(reflect.TypeFor[Config]())
	tmpdirKeys   = tomlKeys(reflect.TypeFor[Tmpdir]())
	metadataKeys = tomlKeys(reflect.TypeFor[rawMetadata]())
)

// tomlKeys lists the TOML keys of a struct's fields, in field order.
func tomlKeys(t reflect.Type) []string {
	var keys []string
	for i := range t.NumField() {
		if tag := tomlTag(t.Field(i)); tag != "" {
			keys = append(keys, tag)
		}
	}
	return keys
}

// joinOr lists names as "a, b or c".
func joinOr(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

type rawFile struct {
	Metadata rawMetadata `toml:"metadata"`
	Inputs   struct {
		Static  map[string]*Declaration `toml:"static"`
		Derived map[string]string       `toml:"derived"`
	} `toml:"inputs"`
	Agents            map[string]*NamedAgent       `toml:"agents"`
	Harnesses         map[string]*Harness          `toml:"harnesses"`
	DecisionModels    map[string]*DecisionModel    `toml:"decision-models"`
	DecisionProviders map[string]*DecisionProvider `toml:"decision-providers"`
	MCPServers        map[string]*MCPServer        `toml:"mcp-servers"`
	Runtimes          map[string]*Runtime          `toml:"runtimes"`
	Step              map[string][]*Step           `toml:"step"`
	Outputs           map[string]*rawOutput        `toml:"outputs"`
	State             map[string]*Declaration      `toml:"state"`
	Limits            rawLimits                    `toml:"limits"`
	Config            Config                       `toml:"config"`
	Operator          *Operator                    `toml:"operator"`
}

// FieldError names the field that is wrong.
type FieldError struct {
	Field string
	Msg   string
	// Rule is the id of the rule the field breaks.
	Rule string
	// Looprail and Nested are, for a looprail step whose looprail does not
	// load, the path it names and that looprail's own errors, which Msg
	// also holds as text.
	Looprail string
	Nested   Errors
}

func (e FieldError) Error() string {
	if e.Field == "" {
		return e.Msg
	}
	return e.Field + ": " + e.Msg
}

type Errors []FieldError

func (e Errors) Error() string {
	lines := make([]string, len(e))
	for i, fe := range e {
		lines[i] = fe.Error()
	}
	return strings.Join(lines, "\n")
}

// Source says where a file came from. Dir is where its briefs are found.
type Source struct {
	Path string
	Dir  string
	JSON bool
	// Continuing loads the file to continue a run, which runs each script
	// file as the run first loaded it (LRP-0047): a script file that cannot
	// be read now does not fail the load, and File.ContinuedScripts reports
	// it unless the run's saved text stands for it. A builtin runtime checks
	// a script file's text only then, so a changed file never fails it.
	Continuing bool
}

// Load reads and validates a looprail file. A .json file is JSON, anything
// else TOML.
func Load(path string) (*File, error) {
	return loadWith(path, inheritedNames{})
}

func loadWith(path string, inherited inheritedNames) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, Errors{at("", ruleFileRead, err)}
	}
	return parseWith(data, Source{Path: path, Dir: filepath.Dir(path), JSON: strings.EqualFold(filepath.Ext(path), ".json")}, inherited)
}

// LooksLikeJSON tells a JSON file from a TOML one when there is no file name.
func LooksLikeJSON(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(data), []byte("{"))
}

type order struct {
	steps   []string
	static  []string
	derived []string
	outputs []string
	state   []string
	// props are the properties of each human step's form, by step.
	props map[string][]string
}

func Parse(data []byte, src Source) (*File, error) {
	return parseWith(data, src, inheritedNames{continuing: src.Continuing})
}

func parseWith(data []byte, src Source, inherited inheritedNames) (*File, error) {
	sum := sha256.Sum256(data)
	text := string(data)
	var ord order
	if src.JSON {
		var err error
		if text, ord, err = fromJSON(data); err != nil {
			return nil, err
		}
	}
	var raw rawFile
	md, err := toml.Decode(text, &raw)
	if err != nil {
		if errs := unreadable(text); errs != nil {
			return nil, errs
		}
		return nil, decodeError(err, src.JSON)
	}
	if !src.JSON {
		ord = tomlOrder(md)
	}
	if err := decodeInputs(md, &raw); err != nil {
		if errs := unreadable(text); errs != nil {
			return nil, errs
		}
		return nil, decodeError(err, src.JSON)
	}
	f := &File{
		Path:           src.Path,
		Dir:            src.Dir,
		Hash:           hex.EncodeToString(sum[:]),
		briefs:         map[string]string{},
		scripts:        map[string]string{},
		Harnesses:      raw.Harnesses,
		Config:         raw.Config,
		Operator:       raw.Operator,
		inherited:      inherited,
		named:          map[string]bool{},
		namedModels:    map[string]bool{},
		namedProviders: map[string]bool{},
	}
	errs, ok := f.readMetadata(md, &raw)
	if !ok {
		return nil, errs
	}
	errs = append(errs, undecoded(md, scriptSteps(&raw))...)
	errs = append(errs, f.build(&raw, ord)...)
	f.fields = fieldUses(md.Keys())
	if len(errs) == 0 {
		errs = validate(f)
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return f, nil
}

// readMetadata takes the name, description and spec version from
// [metadata]. It returns false when the file has no [metadata] or is of a
// spec this looprail cannot read, so that nothing else about it is reported.
func (f *File) readMetadata(md toml.MetaData, raw *rawFile) (Errors, bool) {
	m := raw.Metadata
	f.Name, f.Description, f.SpecVersion = m.Name, m.Description, m.SpecVersion
	return checkMetadata(md.IsDefined("metadata"), m.SpecVersion)
}

func checkMetadata(defined bool, specVersion string) (Errors, bool) {
	if !defined {
		return Errors{at("metadata", ruleMetaRequired)}, false
	}
	fe, ok := checkVersion(specVersion)
	if fe == nil {
		return nil, true
	}
	return Errors{*fe}, ok
}

// unreadable decodes only the [metadata] of a file the decoder rejects, and
// returns its error when readMetadata would hide everything else, so that a
// file of a spec this looprail cannot read reports that over a wrong value.
// A syntax error, or a wrong value in [metadata] itself, fails this decode
// too, and then the decode error stands.
func unreadable(text string) Errors {
	var only struct {
		Metadata rawMetadata `toml:"metadata"`
	}
	md, err := toml.Decode(text, &only)
	if err != nil {
		return nil
	}
	errs, ok := checkMetadata(md.IsDefined("metadata"), only.Metadata.SpecVersion)
	if ok {
		return nil
	}
	return errs
}

const specVersionField = "metadata.spec_version"

// checkVersion returns the error of a spec version this looprail does not
// load, and false when the file is of a spec it cannot read at all.
func checkVersion(s string) (*FieldError, bool) {
	if strings.TrimSpace(s) == "" {
		fe := at(specVersionField, ruleSpecRequired, Version)
		return &fe, true
	}
	v, err := ParseVersion(s)
	if err != nil {
		fe := atErr(specVersionField, "", err)
		return &fe, true
	}
	switch {
	case v.Major > current.Major:
		fe := at(specVersionField, ruleSpecMajor, v, current.Major, ", so upgrade looprail")
		return &fe, false
	case v.Major < current.Major:
		fe := at(specVersionField, ruleSpecMajor, v, current.Major, fmt.Sprintf(". See migration %d.0.0 (get_looprail_migration)", current.Major))
		return &fe, false
	case !Supports(v):
		fe := at(specVersionField, ruleSpecTooNew, v, Version)
		return &fe, false
	}
	return nil, true
}

var typeErr = regexp.MustCompile(`^toml: (?:line (\d+) )?\(last key ("(?:[^"\\]|\\.)*")\): (.*)$`)

func decodeError(err error, fromJSON bool) error {
	var pe toml.ParseError
	if errors.As(err, &pe) {
		if pe.LastKey != "" && strings.HasSuffix(pe.Message, notWhole) {
			shown := strings.TrimSuffix(pe.Message, notWhole)
			prefix := ""
			if !fromJSON {
				prefix = fmt.Sprintf("line %d: ", pe.Position.Line)
			}
			return Errors{atErr(pe.LastKey, prefix, notWholeRule(shown).Err(shown))}
		}
		return Errors{at("", ruleTOMLSyntax, pe.Position.Line, pe.Message)}
	}
	m := typeErr.FindStringSubmatch(err.Error())
	if m == nil {
		return Errors{at("", ruleTOMLType, err)}
	}
	key, uerr := strconv.Unquote(m[2])
	if uerr != nil {
		return Errors{at("", ruleTOMLType, err)}
	}
	if fromJSON || m[1] == "" {
		return Errors{at(key, ruleTOMLType, plainTOML(m[3]))}
	}
	return Errors{at(key, ruleTOMLType, "line "+m[1]+": "+plainTOML(m[3]))}
}

// decodeInputs decodes each step's input by its kind: a script step's as
// any value, and any other's as a human step's input, so that one keeps the
// decoder's own errors and unknown keys.
func decodeInputs(md toml.MetaData, raw *rawFile) error {
	for _, name := range sortedKeys(raw.Step) {
		for _, s := range raw.Step[name] {
			if s == nil || reflect.ValueOf(s.RawInput).IsZero() {
				continue
			}
			s.hasInput = true
			if s.Kind == KindScript {
				if err := md.PrimitiveDecode(s.RawInput, &s.ScriptInput); err != nil {
					return err
				}
				continue
			}
			in := &HumanInput{}
			if err := md.PrimitiveDecode(s.RawInput, in); err != nil {
				return err
			}
			s.Input = in
		}
	}
	return nil
}

// scriptSteps names the script steps of the file, whose input holds any
// value.
func scriptSteps(raw *rawFile) map[string]bool {
	out := map[string]bool{}
	for name, elems := range raw.Step {
		for _, s := range elems {
			if s != nil && s.Kind == KindScript {
				out[name] = true
			}
		}
	}
	return out
}

func undecoded(md toml.MetaData, scripts map[string]bool) Errors {
	var errs Errors
	var reported []string
	for _, k := range md.Undecoded() {
		// body and arguments hold any value, whose keys the decoder does
		// not mark as decoded, and so do a script step's input and a
		// runtime's command.
		if len(k) > 3 && k[0] == "step" && (k[2] == "body" || k[2] == "arguments" || k[2] == "input" && scripts[k[1]]) {
			continue
		}
		if len(k) > 3 && k[0] == "runtimes" && k[2] == "command" {
			continue
		}
		if len(k) > 4 && k[0] == "agents" && k[2] == "llm" && k[3] == "config" {
			continue
		}
		rule := ruleUnknownField
		var args []any
		switch {
		case declField(k) > 0:
			i := declField(k)
			if k[i] == "schema" || k[i] == "default" {
				continue
			}
			if slices.Contains(removedFields, k[i]) {
				k = k[:i+1]
				rule = ruleDeclFieldRemoved
				args = []any{k[i]}
			}
		case len(k) >= 4 && k[0] == "step" && k[2] == "input":
			switch {
			case slices.Contains(inputValueKeys, k[3]):
				continue
			case k[3] == "attachments" && len(k) >= 5:
				k = k[:5]
				rule = ruleHumanAttachments
				args = []any{fmt.Sprintf("%q is not a field of an attachment; use path or label", k[4])}
			default:
				k = k[:4]
				rule = ruleHumanInput
				args = []any{fmt.Sprintf("%q is not a field of input; use %s", k[3], joinOr(inputKeys))}
			}
		case len(k) >= 4 && k[0] == "step" && k[2] == "override":
			k = k[:4]
			rule = ruleOverrideStep
		case len(k) >= 4 && k[0] == "step" && k[2] == "state_update":
			k = k[:4]
			rule = ruleStateUpdateKey
			args = []any{k[3]}
		case len(k) >= 4 && k[0] == "step" && k[2] == "decision-model":
			k = k[:4]
			rule = ruleDecisionModelOnlyName
			args = []any{stepDecisionModelField(k[3])}
		case len(k) >= 3 && k[0] == "runtimes":
			k = k[:3]
			rule = ruleRuntimesTable
			args = []any{fmt.Sprintf("%q is not a field of a runtime; use command", k[2])}
		case len(k) >= 2 && k[0] == "metadata":
			k = k[:2]
			rule = ruleMetadataKey
			args = []any{k[1], joinOr(metadataKeys)}
		case len(k) >= 4 && k[0] == "config" && k[1] == "tmpdirs":
			k = k[:4]
			rule = ruleTmpdirKey
			args = []any{k[3], joinOr(tmpdirKeys)}
		case len(k) >= 2 && k[0] == "config":
			k = k[:2]
			rule = ruleConfigKey
			args = []any{k[1], joinOr(configKeys)}
		}
		key := k.String()
		if slices.ContainsFunc(reported, func(r string) bool { return key == r || strings.HasPrefix(key, r+".") }) {
			continue
		}
		reported = append(reported, key)
		errs = append(errs, at(key, rule, args...))
	}
	return errs
}

func tomlOrder(md toml.MetaData) order {
	var ord order
	seen := map[string]bool{}
	for _, k := range md.Keys() {
		switch {
		case len(k) == 2 && k[0] == "step" && !seen[k[1]]:
			seen[k[1]] = true
			ord.steps = append(ord.steps, k[1])
		case len(k) == 3 && k[0] == "inputs" && k[1] == "static":
			ord.static = append(ord.static, k[2])
		case len(k) == 3 && k[0] == "inputs" && k[1] == "derived":
			ord.derived = append(ord.derived, k[2])
		case len(k) == 2 && k[0] == "outputs":
			ord.outputs = append(ord.outputs, k[1])
		case len(k) == 2 && k[0] == "state":
			ord.state = append(ord.state, k[1])
		case len(k) == 6 && k[0] == "step" && k[2] == "input" && k[3] == "schema" && k[4] == "properties":
			ord.addProp(k[1], k[5])
		}
	}
	return ord
}

func (f *File) build(raw *rawFile, ord order) Errors {
	var errs Errors
	for _, name := range ordered(ord.static, raw.Inputs.Static) {
		if d := raw.Inputs.Static[name]; d != nil {
			f.Static = append(f.Static, Input{Name: name, Declaration: *d})
		}
	}
	for _, name := range ordered(ord.derived, raw.Inputs.Derived) {
		f.Derived = append(f.Derived, Derived{Name: name, Value: raw.Inputs.Derived[name]})
	}
	for _, name := range ordered(ord.outputs, raw.Outputs) {
		if o := raw.Outputs[name]; o != nil {
			f.Outputs = append(f.Outputs, Output{Name: name, Description: o.Description, From: o.From})
		}
	}
	for _, name := range ordered(ord.state, raw.State) {
		if d := raw.State[name]; d != nil {
			f.State = append(f.State, StateValue{Name: name, Declaration: *d})
		}
	}
	f.NamedAgents = map[string]*NamedAgent{}
	for name, a := range raw.Agents {
		if a == nil {
			a = &NamedAgent{}
		}
		a.Name = name
		f.NamedAgents[name] = a
	}
	f.DecisionModels = map[string]*DecisionModel{}
	for name, m := range raw.DecisionModels {
		if m == nil {
			m = &DecisionModel{}
		}
		m.Name = name
		f.DecisionModels[name] = m
	}
	f.DecisionProviders = map[string]*DecisionProvider{}
	for name, p := range raw.DecisionProviders {
		if p == nil {
			p = &DecisionProvider{}
		}
		p.Name = name
		f.DecisionProviders[name] = p
	}
	f.MCPServers = map[string]*MCPServer{}
	for name, s := range raw.MCPServers {
		if s == nil {
			s = &MCPServer{}
		}
		s.Name = name
		f.MCPServers[name] = s
	}
	f.Runtimes = map[string]*Runtime{}
	for name, r := range raw.Runtimes {
		if r == nil {
			r = &Runtime{}
		}
		r.Name = name
		f.Runtimes[name] = r
	}
	for _, name := range ordered(ord.steps, raw.Step) {
		field := "step." + tmpl.QuoteName(name)
		if elems := raw.Step[name]; len(elems) != 1 {
			errs = append(errs, at(field, ruleStepTwice, name))
			continue
		}
		s := raw.Step[name][0]
		s.Name, s.Field = name, field
		if s.Input != nil {
			s.Input.propOrder = ord.props[name]
		}
		f.Steps = append(f.Steps, s)
	}
	f.Limits, errs = raw.Limits.resolve(errs, f.DecisionProviders)
	return errs
}

// ordered returns the keys of m in the order the file wrote them, then any
// the order missed, sorted.
func ordered[V any](order []string, m map[string]V) []string {
	var keys []string
	for _, k := range order {
		if _, ok := m[k]; ok && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	for _, k := range sortedKeys(m) {
		if !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// fromJSON turns a JSON file into TOML text, so both forms decode through
// the same code and name fields the same way. In JSON, step is an object of
// name to step.
func fromJSON(data []byte) (string, order, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var top map[string]any
	if err := dec.Decode(&top); err != nil {
		_, _, msg := plainJSON(err)
		return "", order{}, Errors{at("", ruleJSONObject, msg)}
	}
	norm, err := normalize(top, "")
	if err != nil {
		return "", order{}, err
	}
	top = norm.(map[string]any)
	ord, err := jsonOrder(data)
	if err != nil {
		return "", order{}, err
	}
	if steps, ok := top["step"]; ok {
		m, ok := steps.(map[string]any)
		if !ok {
			return "", order{}, Errors{at("step", ruleJSONStep)}
		}
		for name, s := range m {
			if l, ok := s.([]any); ok && len(l) == 1 {
				s = l[0]
			}
			if _, ok := s.(map[string]any); !ok {
				return "", order{}, Errors{at("step."+tmpl.QuoteName(name), ruleJSONStepEntry)}
			}
			m[name] = []any{s}
		}
	}
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(top); err != nil {
		return "", order{}, Errors{at("", ruleJSONEncode, err)}
	}
	return b.String(), ord, nil
}

func normalize(v any, path string) (any, error) {
	switch v := v.(type) {
	case nil:
		return nil, Errors{at(strings.TrimPrefix(path, "."), ruleJSONNull)}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, nil
		}
		f, err := v.Float64()
		if err != nil {
			return nil, Errors{at(strings.TrimPrefix(path, "."), ruleJSONNumber, v)}
		}
		return f, nil
	case map[string]any:
		for k, e := range v {
			n, err := normalize(e, path+"."+tmpl.QuoteName(k))
			if err != nil {
				return nil, err
			}
			v[k] = n
		}
	case []any:
		for i, e := range v {
			n, err := normalize(e, fmt.Sprintf("%s[%d]", path, i))
			if err != nil {
				return nil, err
			}
			v[i] = n
		}
	}
	return v, nil
}

func jsonOrder(data []byte) (order, error) {
	var top struct {
		Step    json.RawMessage `json:"step"`
		Outputs json.RawMessage `json:"outputs"`
		State   json.RawMessage `json:"state"`
		Inputs  struct {
			Static  json.RawMessage `json:"static"`
			Derived json.RawMessage `json:"derived"`
		} `json:"inputs"`
	}
	if err := json.Unmarshal(data, &top); err != nil {
		return order{}, Errors{at(plainJSON(err))}
	}
	var ord order
	ord.steps = jsonKeys(top.Step)
	ord.static = jsonKeys(top.Inputs.Static)
	ord.derived = jsonKeys(top.Inputs.Derived)
	ord.outputs = jsonKeys(top.Outputs)
	ord.state = jsonKeys(top.State)
	var steps map[string]json.RawMessage
	if json.Unmarshal(top.Step, &steps) == nil {
		for name, raw := range steps {
			var one []json.RawMessage
			if json.Unmarshal(raw, &one) == nil && len(one) == 1 {
				raw = one[0]
			}
			var s struct {
				Input struct {
					Schema struct {
						Properties json.RawMessage `json:"properties"`
					} `json:"schema"`
				} `json:"input"`
			}
			if json.Unmarshal(raw, &s) == nil {
				for _, p := range jsonKeys(s.Input.Schema.Properties) {
					ord.addProp(name, p)
				}
			}
		}
	}
	return ord, nil
}

func (o *order) addProp(step, prop string) {
	if o.props == nil {
		o.props = map[string][]string{}
	}
	o.props[step] = append(o.props[step], prop)
}

// jsonKeys lists an object's keys in the order they are written.
func jsonKeys(raw json.RawMessage) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return keys
		}
		keys = append(keys, t.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return keys
		}
	}
	return keys
}

// declField is the index of the field of a declaration that key names, as in
// inputs.static.<name>.<field>, state.<name>.<field> and
// step.<step>.outputs.<name>.<field>, and 0 when key is not inside a
// declaration.
func declField(key []string) int {
	switch {
	case len(key) > 3 && key[0] == "inputs" && key[1] == "static":
		return 3
	case len(key) > 2 && key[0] == "state":
		return 2
	case len(key) > 4 && key[0] == "step" && key[2] == "outputs":
		return 4
	}
	return 0
}
