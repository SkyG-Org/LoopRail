package specdoc

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// field describes one field of the file at one place. fields is keyed by
// the table's name and the field's TOML key, as in step.kind: the
// generator walks the schema structs and fails on a field with no entry,
// and on an entry no field has. Keying by place rather than by struct tag
// lets one Go type mean different things in different places: a Declaration is a
// static input, an output or a state entry, and only an input and a state entry have a
// default.
type field struct {
	// Desc is the field's description, in the schema and in the spec's table
	// of fields, and Cell, when set, the shorter text the table shows
	// instead, for a Desc too long for one of its cells.
	Desc     string
	Cell     string
	Required bool
	// Not is set where the loader rejects the field at this place, and
	// says why. The schema leaves the field out.
	Not string
	// Key names the keys of a table of name to value, as in <name>.
	Key string
	// Def names the table the value is described in, for a shape found in
	// more than one place or inside itself.
	Def string
	// Single marks a table of name to an array that holds one element: how
	// TOML decodes [[step.<name>]].
	Single bool
	// Schema holds JSON Schema keywords the field adds, such as an enum or
	// a bound, and Elem those of each entry of a list or a table.
	Schema map[string]any
	Elem   map[string]any
	// Rules says in words what a Schema keyword like pattern says.
	Rules []string
	// Blank marks an optional string the loader reads as unset when empty,
	// so the schema lets "" through its enum or pattern.
	Blank bool
	// Type is how the spec names the type, where the Go type says too little.
	Type string
	// OrString marks a table that may also be written as a string, its one
	// required field, as until.file is a path or a table with path. The
	// schema takes a string that is not blank, or the table.
	OrString bool
}

// tableInfo names a table of fields. A table with a Base takes the
// descriptions of the base for the fields it does not describe itself.
type tableInfo struct {
	Title string
	Where string
	Desc  string
	Base  string
}

const namePattern = `^[^"{}]+$`

// durationPattern is a duration above zero as the schema checks it, which
// cannot tell zero apart, and durationRule says it in words.
const (
	durationPattern = `^([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$`
	durationRule    = "A duration is more than zero, as `30s` or `1h30m`, in `ns`, `us`, `ms`, `s`, `m` or `h`."
	// statusEveryPattern is durationPattern or "off", and statusEveryRule
	// says it in words.
	statusEveryPattern = `^(off|([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+)$`
	statusEveryRule    = "`\"off\"`, or a duration more than zero, as `30s` or `1h30m`, in `ns`, `us`, `ms`, `s`, `m` or `h`."
)

// urlPattern is an http or https URL as the schema checks it, and urlRule
// says it in words.
const (
	urlPattern = `^https?://[^/?#\s]+`
	urlRule    = "An `http` or `https` URL with a host."
)

// specVersionPattern matches the spec versions of the major this looprail
// reads; the loader also rejects a version above spec.Version.
var specVersionPattern = fmt.Sprintf(`^%d\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`, spec.Current().Major)

var tables = map[string]tableInfo{
	"": {Title: "Top level", Desc: "A looprail file, as TOML decodes it or as JSON writes it."},
	"metadata": {
		Title: "Metadata", Where: "`[metadata]`",
		Desc: "What the file is: the spec version it is written to, its name and its description.",
	},
	"inputs": {Title: "Inputs", Where: "`[inputs]`"},
	"limits": {Title: "Limits", Where: "`[limits]`"},
	"limit":  {Title: "Limit", Where: "`[limits.shell]`, `[limits.script]`, `[limits.agent.<command>]` and `[limits.decision-model.<provider>]`"},
	"runtime": {
		Title: "Runtime", Where: "`[runtimes.<name>]`",
		Desc: "An external runtime, which a script step of the file names in `runtime`. It runs the step's script with its `command`.",
	},
	"config": {Title: "Config", Where: "`[config]`"},
	"tmpdir": {
		Title: "Tmpdir", Where: "`[config.tmpdirs.<NAME>]`",
		Desc: "One temp folder of the run, named by an environment variable.",
	},
	"step": {Title: "Step", Where: "`[[step.<name>]]`", Desc: "One step. Which fields it needs and may set depends on its kind."},
	"agent": {
		Title: "Agent", Where: "`agent = { ... }`, on a step, an override or `[operator]`",
		Desc: "An agent sets `name`, the named agent it runs on, and nothing else.",
	},
	"named-agent":    {Title: "Named agent", Where: "`[agents.<name>]`"},
	"llm":            {Title: "LLM", Where: "`[[agents.<name>.llm]]`"},
	"harness":        {Title: "Harness", Where: "`[harnesses.<name>]`"},
	"decision-model": {Title: "Decision model", Where: "`[decision-models.<name>]`"},
	"decision-llm":   {Title: "Decision model LLM", Where: "`[[decision-models.<name>.llm]]`"},
	"decision-provider": {
		Title: "Decision provider", Where: "`[decision-providers.<name>]`",
		Desc: "A decision-model provider the file adds beside the presets, which an llm row of a decision model names by its name.",
	},
	"step-decision-model": {
		Title: "Step decision model", Where: "`decision-model = { ... }`, on a decision-model step",
		Desc: "The decision model the step asks, by name. Its provider and model are on the decision model's `llm` rows.",
	},
	"question": {Title: "Question", Where: "`[step.<name>.questions.<question>]`"},
	"human-input": {
		Title: "Human input", Where: "`input = { ... }`, on a human step",
		Desc: "The kind of answer the step asks for, under the rules of the `ask_human` tool.",
	},
	"human-attachment": {Title: "Human attachment", Where: "`input.attachments`, on a human step"},
	"wait-until": {
		Title: "Wait until", Where: "`until = { ... }`, on a wait step",
		Desc: "The condition a wait step waits on: exactly one of its keys.",
	},
	"wait-file": {
		Title: "Wait file", Where: "`until = { file = { ... } }`, on a wait step",
		Desc: "The file a wait step waits for, and when the step removes it.",
	},
	"wait-api": {
		Title: "Wait API", Where: "`until = { api = { ... } }`, on a wait step",
		Desc: "The request a wait step sends again and again, and the tests each answer is put to.",
	},
	"wait-api-test": {
		Title: "Wait API test", Where: "`done` and `fail`, in `until.api`",
		Desc: "A test on an answer. It holds when every part it sets holds.",
	},
	"mcp-server": {
		Title: "MCP server", Where: "`[mcp-servers.<name>]`",
		Desc: "An MCP server reached over streamable HTTP, which an mcp step of the file names in `server`.",
	},
	"mcp-auth": {
		Title: "MCP server auth", Where: "`auth = { ... }`, on an `[mcp-servers.<name>]`",
		Desc: "How looprail is authorized at the server. A person signs in before the steps of the file start, and looprail keeps the grant for later runs.",
	},
	"mcp-client": {
		Title: "MCP server client", Where: "`auth.client`, on an `[mcp-servers.<name>]`",
		Desc: "A client registered with the authorization server ahead of time.",
	},
	"input":    {Title: "Static input", Where: "`inputs.static.<name>`"},
	"output":   {Title: "Output", Where: "`[step.<name>.outputs]`, one key per output"},
	"override": {Title: "Override", Where: "`[[step.<name>.override]]`, after its `[[step.<name>]]`"},
	"operator": {
		Title: "Operator", Where: "`[operator]`",
		Desc: "The run's operator: the agent it runs on, a brief added to its default one, when it checks on a quiet step, and its budget. Only the top run's file's table runs; a looprail a looprail step runs keeps its table for when it is run on its own.",
	},
	"operator-budget": {
		Title: "Operator budget", Where: "`[operator.budget]`",
		Desc: "Caps on one turn of the operator.",
	},
	"state-value": {
		Title: "State value", Where: "`[state.<name>]`",
		Desc: "One value of the run's state, declared as an output is, which lives for the whole run.",
	},
	"state-update": {
		Title: "State update", Where: "`state_update = { ... }`, on a step of any kind",
		Desc: "Which of the step's outputs go into the run's state when it ends. It holds `set`, `append` or both.",
	},
	"looprail-output": {
		Title: "Looprail output", Where: "`[outputs.<name>]`",
		Desc: "A value the looprail hands back to the looprail step that runs it, taken from one of its steps.",
	},
}

var anyScalar = map[string]any{"type": []string{"string", "number", "boolean"}}

var fields = map[string]field{
	"metadata": {Required: true, Desc: "The file's spec version, name and description. See [Metadata](#metadata)."},

	"metadata.spec_version": {
		Required: true,
		Desc:     "The version of the spec the file is written to, as `MAJOR.MINOR.PATCH`. A looprail loads a file of its own major whose version is no higher than its own. See [Versions](#versions).",
		Schema:   map[string]any{"pattern": specVersionPattern},
		Rules:    []string{fmt.Sprintf("`MAJOR.MINOR.PATCH` with major %d, no higher than %s: no leading `v`, no pre-release and no part left out.", spec.Current().Major, spec.Version)},
	},
	"metadata.name": {
		Required: true,
		Desc:     "The looprail's name.",
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
	},
	"metadata.description": {Desc: "One sentence on what the looprail does."},
	"inputs":               {Desc: "The inputs the looprail takes."},
	"step": {
		Required: true, Key: "name", Def: "step", Single: true,
		Desc:   "The steps, by name. In TOML a step is `[[step.<name>]]`, an array of tables of exactly one element. In JSON, `step.<name>` is an object, or a list of one object. `needs`, not the file's order, gives the run order.",
		Schema: map[string]any{"minProperties": 1, "propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"agents": {
		Key: "name", Def: "named-agent",
		Desc:   "Named agents, by name. An agent or agent-gate step, here or in a looprail this one runs, names one with `agent = { name = \"<name>\" }`. Each must be named by such a step. See [Named agents](#named-agents).",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"harnesses": {
		Key: "name", Def: "harness",
		Desc:   "Extra ACP harnesses, by name, which an llm row's `provider` may name, besides the built-in ones. One named like a built-in provider replaces its command in this file.",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"decision-models": {
		Key: "name", Def: "decision-model",
		Desc:   "Decision models, by name. A decision-model step, here or in a looprail this one runs, names one with `decision-model = { name = \"<name>\" }`. Each must be named by such a step, and none may share a named agent's name.",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"decision-providers": {
		Key: "name", Def: "decision-provider",
		Desc:   "Decision-model providers the file adds, by name, beside the presets. An llm row of a decision model of the file names one in `provider`, and each must be named by such a row.",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern, "not": map[string]any{"enum": spec.Providers}}},
		Rules:  []string{"A name must not be empty, hold `\"`, `{` or `}`, or be the name of a preset."},
	},
	"mcp-servers": {
		Key: "name", Def: "mcp-server",
		Desc:   "MCP servers, by name, which mcp steps of the file reach with `server = \"<name>\"`. Each must be named by such a step. A looprail another one runs names its own. See [MCP servers](#mcp-servers).",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"runtimes": {
		Key: "name", Def: "runtime",
		Desc:   "External runtimes, by name, which script steps of the file name with `runtime = \"<name>\"`. Each must be named by such a step, and a looprail this one runs cannot name one. See [Runtimes](#runtimes).",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty, hold `\"`, `{` or `}`, or be the name of a builtin runtime."},
	},
	"runtime.command": {
		Required: true,
		Desc:     "The command and its arguments. `command[0]` is found on `PATH`. The script is saved as a file, and its path is added as the last argument.",
		Type:     "list of strings",
		Schema:   map[string]any{"type": "array", "minItems": 1, "items": map[string]any{"type": "string"}},
		Rules:    []string{"The first entry must not be blank."},
	},
	"limits": {Desc: "How many steps of each sort run at once. A key nobody sets has no cap. See [Limits](#limits)."},
	"outputs": {
		Key: "name", Def: "looprail-output",
		Desc: "What the looprail hands back to the looprail step that runs it, by name, which the caller reads as `{{ steps.<step>.outputs.<name> }}`. A file no looprail step runs may set them too, and they go unread. See [Looprail outputs](#looprail-outputs).",
	},
	"state": {
		Key: "name", Def: "state-value",
		Desc: "The run's state, by name: typed values that live for the whole run, which any step reads as `{{ state.<name> }}`, agent and shell steps change while they run, and any step's `state_update` sets from its outputs when it ends. A name may not be an input's or a step's. See [State](#state).",
	},
	"config":   {Desc: "Settings for the whole file. See [Config](#config)."},
	"operator": {Desc: "An agent that watches the run, writes a note after each step, investigates each failure and proposes an answer. A file without the table has no operator. See [Operator](#operator)."},

	"operator.enabled": {Desc: "`false` turns the operator off for this file, with the rest of the table still checked. On when the table is present and the field is left out."},
	"operator.agent": {
		Required: true, Def: "agent",
		Desc: "The harness and model the operator runs on, in the shape of a step's `agent`: `{ name = \"<name>\" }`, a named agent, which then counts as used. One agent runs every turn.",
	},
	"operator.brief": {
		Desc: "The path of a brief, relative to the looprail file. It is read at load, and its text, taken as written with no references, is added to the default brief that ships with looprail; it does not replace it. Its hash is part of the checkpoint, as a step's brief is.",
	},
	"operator.stuck_after": {
		Desc:   "How long a running step may go without an event before the operator checks on it: a duration such as `30m` or `2h`, more than zero. Unset, it is `30m`.",
		Schema: map[string]any{"pattern": durationPattern}, Blank: true,
		Rules: []string{durationRule},
	},
	"operator.status_every": {
		Desc:   "How often the operator posts a status update without being asked. `\"off\"` turns these updates off. Unset, it is `10m`. See [Status updates](#status-updates).",
		Schema: map[string]any{"pattern": statusEveryPattern}, Blank: true,
		Rules: []string{statusEveryRule},
	},
	"operator.budget": {Def: "operator-budget", Desc: "Caps on one turn of the operator. See [Operator budget fields](#operator-budget-fields)."},
	"operator-budget.max_turn_seconds": {
		Desc:   "The wall time, in seconds, of one investigation, answer, proposal or reflection. Unset, it is 300.",
		Schema: map[string]any{"minimum": 1},
	},
	"operator-budget.max_tokens_per_investigation": {
		Desc:   "The tokens one investigation or proposal may spend. Unset, it is 200000.",
		Schema: map[string]any{"minimum": 1},
	},

	"config.enable_nix": {Desc: "Runs the whole run inside the Nix dev shell of the directory it was started in, from its `flake.nix` or else its `shell.nix`. Off when unset. A run already inside a Nix shell carries on as it is. Outside one, the looprail must come from a file, not stdin."},
	"config.tmpdirs": {
		Key: "name", Def: "tmpdir",
		Desc: "The temp folders of the run, by the name of the environment variable that points at each, such as `TMPDIR`. See [Temp folders](#temp-folders).",
		Schema: map[string]any{"propertyNames": map[string]any{
			"pattern": spec.EnvNamePattern,
			"not":     map[string]any{"anyOf": []any{map[string]any{"enum": spec.ReservedEnv}, map[string]any{"pattern": "^" + spec.ReservedEnvPrefix}}},
		}},
		Rules: []string{"A name is letters, digits and `_`, not starting with a digit.", "Names looprail uses itself fail at load: " + reservedEnvText() + "."},
	},
	"tmpdir.max_size": {
		Desc:   "The most the folder may hold, such as `500MB` or `1.5GiB`. Unset, the folder has no limit. See [The size limit](#the-size-limit).",
		Schema: map[string]any{"pattern": spec.SizePattern},
		Rules:  []string{"A size is a number above zero, with an optional fraction, then `B`, `KB`, `MB`, `GB`, `TB`, `KiB`, `MiB`, `GiB` or `TiB`, with no space."},
	},
	"tmpdir.on_full": {
		Desc:   "What happens when the folder holds more than `max_size`: `evict` removes the files changed least recently, `fail` fails the step that found it over. Unset, it is `evict`. Needs `max_size`. See [The size limit](#the-size-limit).",
		Schema: map[string]any{"enum": spec.OnFulls},
	},
	"tmpdir.share": {Desc: "Whether the steps of the looprails this run runs see the folder. Unset, it is true. See [Child looprails](#temp-folders-and-child-looprails)."},

	"inputs.static": {
		Key: "name", Def: "input",
		Desc: "The inputs a caller passes, in the order the file writes them, which is the order a person is asked for them.",
	},
	"inputs.derived": {
		Key:  "name",
		Desc: "Inputs worked out from the static ones before any step runs: a template that may reference only static inputs, rendered as plain text. A derived input is a string, and may not share a name with a static one.",
	},

	"limits.agent": {
		Key: "command", Def: "limit",
		Desc: "Caps agent and agent-gate steps by `agent.command[0]` exactly as written, not its base name: `[\"npx\", \"claude-agent-acp\"]` counts against `agent.npx`. Quote a command that is not a plain name: `[limits.agent.\"/usr/bin/claude-agent-acp\"]`.",
	},
	"limits.shell":  {Def: "limit", Desc: "Caps shell and shell-gate steps."},
	"limits.script": {Def: "limit", Desc: "Caps script steps. Each for_each item takes its own slot, and a retry keeps the slot it has."},
	"limits.decision-model": {
		Key: "provider", Def: "limit",
		Desc:   "Caps the calls of decision-model steps by the provider of the `llm` row that makes each: a preset or a `[decision-providers.<name>]` of the file. A step takes the slot of each row as it tries it.",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
	},
	"limit.max_parallel": {
		Required: true,
		Desc:     "How many such steps, or for_each items, of this run run at once. Every step may also count against a limit of its kind that runs share, set outside the file.",
		Schema:   map[string]any{"minimum": 1},
	},

	"step.kind": {
		Required: true,
		Desc:     "What the step does. See [Kinds](#kinds).",
		Schema:   map[string]any{"enum": spec.Kinds},
	},
	"step.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the step does. A wait step is shown as waiting for it, so it names what the step waits for.",
	},
	"step.needs": {
		Desc: "The steps that must settle before this one starts. A step may reference only the steps it needs, directly or through others. Each name must exist, appear once, not be the step itself, and the needs may not form a cycle.",
	},
	"step.when": {
		Desc: "One `{{ }}` holding a true or false expression. The step is skipped when it is false. On a for_each step it is evaluated per item. See [when](#when).",
	},
	"step.cwd": {
		Desc: "The directory the step's commands or agent run in: a template, rendered as plain text. Unset, it is the directory looprail was started in, and a relative path is relative to that.",
	},
	"step.failover": {
		Desc:   "What happens when the step fails and `on_fail` does not apply. `human`, the default, asks a person. `agent`, only on an agent or agent-gate step, hands the failure to a new session of the agent. See [Failure](#failure).",
		Schema: map[string]any{"enum": spec.Failovers}, Blank: true,
	},
	"step.on_fail": {
		Desc: "The step a failure sends the run back to: this step, or one upstream of it through `needs`. A gate without for_each may instead name a step downstream of it, to send its rejection ahead. See [Failure](#failure).",
	},
	"step.max_loops": {
		Desc:   "How many times `on_fail` may send the run back. Needs `on_fail`. Unset, the loop has no cap, except on a gate that sends its rejection ahead, which must set it.",
		Schema: map[string]any{"minimum": 1},
	},
	"step.max_retries": {
		Desc:   "How many times a person may answer the step's failure with `retry`, counted afresh each time `on_fail` runs the step again. Unset, it is 3; 0 offers only `skip` and `stop`. These retries count toward neither `loops` nor `max_loops`. See [Failure](#failure).",
		Schema: map[string]any{"minimum": 0},
	},
	"step.for_each": {
		Desc: "One reference to a list: an `array` output, or another for_each step's `steps.<name>.outputs`. The step runs once per item, the items at the same time, and `{{ each }}` is the item. See [for_each](#for_each).",
	},
	"step.run": {
		Desc:   "Shell commands, each run through `sh -c` in order, with stdin closed. The step stops at the first that fails. Each is a template under the [shell quoting rules](#shell-quoting).",
		Schema: map[string]any{"minItems": 1},
	},
	"step.accept_exit": {
		Desc:   "The exit codes that pass the gate. A command that exits with another code rejects it.",
		Schema: map[string]any{"minItems": 1},
	},
	"step.timeout": {
		Desc:   "How long one attempt of the step may take. Unset, an attempt has no time limit. See [Timeouts and retries](#timeouts-and-retries).",
		Cell:   "How long one attempt of the step may take. Unset, no time limit. See [Timeouts and retries](#timeouts-and-retries).",
		Schema: map[string]any{"pattern": durationPattern}, Blank: true,
		Rules: []string{durationRule},
	},
	"step.retries": {
		Desc:   "How many more times the step runs when an attempt fails, before the step fails, from 0 to 100. Unset, it is 0, one attempt. A shell-gate's rejection is retried too. See [Timeouts and retries](#timeouts-and-retries).",
		Schema: map[string]any{"minimum": 0, "maximum": spec.RetriesMax},
	},
	"step.retry_delay": {
		Desc:   "The pause before each retry, such as `2s` or `1m`, the same each time. Unset, a retry starts at once. It needs `retries` of 1 or more.",
		Cell:   "The pause before each retry, such as `2s`. Unset, a retry starts at once. Needs `retries` of 1 or more.",
		Schema: map[string]any{"pattern": durationPattern}, Blank: true,
		Rules: []string{durationRule},
	},
	"step.agent": {Def: "agent", Desc: "The named agent the step prompts, as `{ name = \"<name>\" }`."},
	"step.env": {
		Key:  "name",
		Desc: "Environment variables for the harness or MCP server. See [Environment](#environment).",
		Schema: map[string]any{"propertyNames": map[string]any{
			"pattern": spec.EnvNamePattern,
			"not":     map[string]any{"anyOf": []any{map[string]any{"enum": spec.ReservedEnv}, map[string]any{"pattern": "^" + spec.ReservedEnvPrefix}}},
		}},
		Elem:  map[string]any{"pattern": `^[^\x00]*$`},
		Rules: []string{"A name is letters, digits and `_`, not starting with a digit.", "Names looprail uses itself fail at load: " + reservedEnvText() + ".", "A value holds no NUL character."},
	},
	"step.brief": {
		Desc: "The path of the brief, relative to the looprail file. It is read at load, its references are checked, and its text, rendered as plain text, is the prompt. Its hash is part of the checkpoint: see [Briefs](#briefs).",
	},
	"step.accept": {
		Desc: "The verdict that passes the gate. The agent's JSON holds `verdict`, and any other value rejects the gate.",
	},
	"step.idle_limit": {
		Desc:   "How long the step may wait for its background tasks with no update from the harness: a duration such as `30m`, or `unlimited`. Unset, it is `1h`. When the wait runs out, a step whose last message ends with its JSON stops the tasks and goes on to its outputs, and one whose last message has none fails.",
		Cell:   "How long the step may wait for its background tasks with no update. Unset, it is `1h`. See [Background tasks](#background-tasks).",
		Schema: map[string]any{"pattern": `^(unlimited|([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+)$`}, Blank: true,
		Rules: []string{durationRule},
	},
	"step.decision-model": {Def: "step-decision-model", Desc: "The decision model that answers the questions: a `[decision-models.<name>]` of this file or of a looprail that runs it."},
	"step.provider":       {Desc: "A step has no provider: it belongs on an `llm` row of a decision model.", Not: spec.StepProviderMsg},
	"step.state":          {Desc: "What the decision model judges: a template, rendered as plain text."},
	"step.questions": {
		Key: "question", Def: "question",
		Desc:   "The questions, written `[step.<name>.questions.<question>]`. Each sets an output of the step of the same name, and a `choice` or a `score` sets more. See [Questions](#questions).",
		Schema: map[string]any{"minProperties": 1},
	},
	"step.ask": {
		Desc: "What a person is asked: a template, rendered as plain text. The reply is the step's output `answer`, and `stop` ends the run.",
	},
	"step.choices": {
		Desc:   "The answers the step offers, which the `question` event carries as `choices` so a front end can show them as buttons. An answer that names one with `action` sets `answer` to it. A person may still answer with text.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"pattern": `\S`},
		Rules:  []string{"A choice must not be blank or listed twice."},
	},
	"step.input": {
		Def:  "human-input",
		Desc: "On a human step, the kind of answer it asks for, and what goes with it: its options, a form's schema, a default and files to show. Unset, the reply is text. A step sets `choices` or `input`, not both. See [Input](#input). On a script step, any value, the one JSON value the script receives, whose strings are templates rendered as an api step's `body` is, and which may not reference `env`. Unset, it is `{}`. See [Script steps](#script-steps).",
		Cell: "On a human step, the kind of answer it asks for: see [Input](#input). On a script step, any value, the JSON the script receives, its strings templates that may not reference `env`; unset, `{}`. See [Script steps](#script-steps).",
		Type: "[human input](#human-input-fields) on a human step; any value on a script step",
	},
	"step.runtime": {
		Desc: "The runtime a script step runs its script with: a `[runtimes.<name>]` of the file, or a builtin runtime looprail provides: `starlark`, which runs a Starlark script inside looprail, or `jq`, which runs a jq filter inside looprail.",
	},
	"step.script": {
		Desc: "A script step's script, as text, taken as written: a template in it is not rendered. A step sets `script` or `file`, not both.",
	},
	"step.file": {
		Desc: "The path of a file holding a script step's script, relative to the looprail file, as a `brief` is. It is read at load, taken as written, and a continued run runs the text the run first loaded.",
	},
	"human-input.kind": {
		Required: true,
		Desc:     "The kind of the answer: `text`, a string; `confirm`, a boolean; `choice`, the option picked; `multi_choice`, the options picked, in the order of the options; `form`, an object the schema accepts.",
		Schema:   map[string]any{"enum": spec.InputKinds},
	},
	"human-input.options": {
		Desc: "The options of a `choice` or `multi_choice`: a list written in the file, all strings or all tables, or one reference to a list, as `for_each` takes. A table option has an `id`, and may have `label`, `description`, `group`, `selected` and other fields. See [Options](#options).",
		Type: "list of strings or of tables, or a string holding one reference",
	},
	"human-input.schema": {
		Key:  "keyword",
		Desc: "A `form`'s JSON Schema: a flat object of fields in the form subset of `ask_human`. See [Forms](#forms).",
		Type: "table, a JSON Schema",
	},
	"human-input.default": {
		Desc: "The answer an empty reply takes, for `text`, `confirm` and `form`: a whole answer of the kind. A `choice` or `multi_choice` takes none: its default is its options with `selected = true`.",
		Type: "any value",
	},
	"human-input.attachments": {
		Def:    "human-attachment",
		Desc:   "Files shown with the question, at most 10. Each is looked up when the question is asked, and one that is missing, larger than 20 MiB, or outside the step's working directory and the run's folders fails the step.",
		Schema: map[string]any{"maxItems": 10},
	},
	"human-attachment.path": {
		Required: true,
		Desc:     "The file's path: a template, rendered as plain text. A relative path is from the step's `cwd`.",
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
	},
	"human-attachment.label": {Desc: "What the file is shown as. Unset, its name."},
	"step.until": {
		Def:    "wait-until",
		Desc:   "The condition a wait step waits on, as its one key: " + oneOf(spec.UntilConditions) + ". The step passes once it holds. In JSON, an object with the same keys. See [`wait` steps](#wait-steps).",
		Schema: map[string]any{"minProperties": 1, "maxProperties": 1},
	},
	"wait-until.file": {
		Def: "wait-file", OrString: true,
		Desc: "Waits for a file or a folder to exist at a path. A string is the path, the same as `{ path = \"<string>\" }`, and a table may also set `delete_file`. See [Waiting for a file](#waiting-for-a-file).",
	},
	"wait-until.command": {
		Desc:   "Shell commands that block until what the step waits for has happened, run in order each attempt as a shell step's `run` is, under the [shell quoting rules](#shell-quoting). See [Waiting for a command](#waiting-for-a-command).",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"pattern": `\S`},
		Rules:  []string{"Each entry: Must not be blank."},
	},
	"wait-until.signal": {
		Desc:   "`true`: the step runs nothing and looks at nothing, and only a signal from outside the run, a release or a failure, ends the wait. See [Waiting for a signal](#waiting-for-a-signal).",
		Schema: map[string]any{"const": true},
		Rules:  []string{"Must be `true`."},
	},
	"wait-file.path": {
		Required: true,
		Desc:     "The path waited for: a template, rendered as plain text once, when the step starts. A relative path is from the step's `cwd`.",
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
	},
	"wait-file.delete_file": {
		Desc:   "When the step removes the file at `path`. Unset, it never removes it. See [Removing the file](#removing-the-file).",
		Schema: map[string]any{"uniqueItems": true},
		Elem:   map[string]any{"enum": spec.DeleteFileWhens},
	},
	"wait-until.api": {
		Def:  "wait-api",
		Desc: "Sends the request of an api step again and again, and tests each answer by its status, its JSON body or both. See [Waiting for an API](#waiting-for-an-api).",
	},
	"wait-api.url": {
		Required: true,
		Desc:     "The address asked: a template, rendered as plain text once, when the step starts, that may reference `env`. A redirect from it is not followed.",
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
	},
	"wait-api.method": {
		Desc:   "The HTTP method, as on an api step. Unset, it is `GET`.",
		Schema: map[string]any{"enum": spec.Methods}, Blank: true,
	},
	"wait-api.headers": {
		Key:  "name",
		Desc: "HTTP headers for each request, as on an api step. Each value is a template, rendered as plain text, that may reference `env`, as in `Authorization = \"Bearer {{ env.CI_TOKEN }}\"`.",
	},
	"wait-api.body": {
		Desc: "What each request sends, as on an api step: a string is sent as written, and any other value as JSON. Either may reference `env`.",
		Type: "string, or any value sent as JSON",
	},
	"wait-api.poll": {
		Desc:   "The pause from the end of one request to the start of the next. Unset, it is `30s`.",
		Schema: map[string]any{"pattern": durationPattern},
		Rules:  []string{durationRule, "At least `1s`."},
	},
	"wait-api.wait_status": {
		Required: true,
		Desc:     "The status codes that mean \"not yet\": the step asks again after `poll`. May be empty, as `[]`.",
		Schema:   map[string]any{"uniqueItems": true},
		Elem:     map[string]any{"minimum": 100, "maximum": 599},
		Rules:    []string{"No status may be in both `wait_status` and `fail_status`."},
	},
	"wait-api.fail_status": {
		Required: true,
		Desc:     "The status codes that fail the step at once. May be empty, as `[]`.",
		Schema:   map[string]any{"uniqueItems": true},
		Elem:     map[string]any{"minimum": 100, "maximum": 599},
	},
	"wait-api.max_unanswered": {
		Desc:   "How many requests in a row may get no answer before the step fails. Unset, it is 5. Any answer sets the count back to zero.",
		Schema: map[string]any{"minimum": 1},
	},
	"wait-api.done": {
		Def:  "wait-api-test",
		Desc: "The test that ends the wait: the step passes. Unset, the first answer whose status is from 200 to 299 ends it.",
	},
	"wait-api.fail": {
		Def:  "wait-api-test",
		Desc: "A test that fails the step at once. Unset, no answer fails it by its body.",
	},
	"wait-api-test.status": {
		Desc:   "Holds when the answer's status code is one of these.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minimum": 100, "maximum": 599},
	},
	"wait-api-test.json": {
		Desc:   "With `in`, holds when the answer's body is JSON, this path leads to a value in it, and that value equals one of `in`. The path is keys joined by dots, as in `build.state`, and a whole number picks an entry of a list, from 0, as in `checks.0.status`.",
		Schema: map[string]any{"pattern": `\S`},
		Rules:  []string{"Must not be blank.", "Needs `in`."},
	},
	"wait-api-test.in": {
		Desc:   "The values `json` may lead to. A value equals an entry when both have the same type and the same value, so `\"1\"` does not equal `1`.",
		Type:   "list of strings, numbers or booleans",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"type": []string{"string", "number", "boolean"}},
		Rules:  []string{"Needs `json`."},
	},
	"step.method": {
		Desc:   "The HTTP method of an api step. Unset, it is `GET`.",
		Schema: map[string]any{"enum": spec.Methods}, Blank: true,
	},
	"step.url": {
		Desc: "The address an api step requests, or that of the MCP server an mcp step calls over streamable HTTP: a template, rendered as plain text, that may reference `env`. Neither kind follows a redirect from it. An mcp step sets `url` or `command`, not both.",
	},
	"step.headers": {
		Key:  "name",
		Desc: "HTTP headers for an api step's request, or for every request an mcp step sends to the server at its `url`. Each value is a template, rendered as plain text, that may reference `env`, as in `Authorization = \"Bearer {{ env.API_TOKEN }}\"`.",
	},
	"step.body": {
		Desc: "What the step sends. A string is a template, rendered as plain text and sent as written. Any other value, most often a table, is sent as JSON, with `Content-Type: application/json` unless `headers` sets one. Either may reference `env`. See [api steps](#api-steps).",
		Type: "string, or any value sent as JSON",
	},
	"step.command": {
		Desc:   "The MCP server the step starts and calls over stdio: the program, found on `PATH`, and its arguments. Each is a template rendered as plain text that may reference `env`. It runs in the step's `cwd`.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minLength": 1},
	},
	"step.server": {
		Desc: "The `[mcp-servers.<name>]` of the file an mcp step calls, in place of `url` or `command`. The step reaches the server's `url` with its `headers`, and signs in where it sets `auth`. A step that names a server sets no `headers` and no `env` of its own.",
	},
	"step.tool": {Desc: "The tool an mcp step calls, by the name the server lists it under."},
	"step.arguments": {
		Key:  "argument",
		Desc: "The arguments of an mcp step's tool call, sent as a JSON object. Each string in them is a template, and a string that is one reference alone takes the referenced value with its type, as in `body`. They may reference `env`.",
	},
	"step.outputs": {
		Key: "output", Def: "output",
		Desc: "The outputs the step sets, written `[step.<name>.outputs]` after `[[step.<name>]]`. Later steps read them as `{{ steps.<name>.outputs.<output> }}`. See [Outputs](#outputs).",
	},

	"step.state_update": {
		Def:    "state-update",
		Desc:   "Puts outputs of the step into the run's state when it ends: `set` replaces a value, and `append` adds to a list. A step of any kind may set it. See [State from outputs](#state-from-outputs).",
		Schema: map[string]any{"minProperties": 1},
	},
	"state-update.set": {
		Key:    "state",
		Desc:   "A state's name to one reference to an output of the step, `{{ outputs.<output> }}`, with nothing around it. The output's value replaces the state's, so both have the same type. A step with `for_each` may not set it, since each item would replace the last.",
		Schema: map[string]any{"minProperties": 1},
	},
	"state-update.append": {
		Key:    "state",
		Desc:   "Tables of a state's name to one `{{ outputs.<output> }}`, applied in order after `set`. Each adds its output to an `array` state: an `array` output adds each of its items, in order, and an output of another type adds one entry.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minProperties": 1},
	},
	"step.looprail": {
		Desc: "The looprail the step runs: a path relative to the directory looprail was started in, not to this file. It, and every file it runs, is loaded and validated before anything runs, and a file may not run itself, directly or through others. See [Looprail steps](#looprail-steps).",
	},
	"step.override": {
		Def:  "override",
		Desc: "Agents that replace the agent of every agent and agent-gate step of the looprail the step runs, for the `for_each` items they match. An override has only `match` and `agent`. See [Overrides](#overrides).",
	},

	"agent.name": {
		Required: true,
		Desc:     "The named agent, an `[agents.<name>]` of this file or of a looprail that runs it.",
		Schema:   map[string]any{"minLength": 1},
	},
	"agent.lifetime": {Desc: "A step's agent has no lifetime: it belongs to the named agent.", Not: "lifetime belongs on [agents.<name>], not on a step's agent"},

	"named-agent.lifetime": {
		Required: true,
		Desc:     "How long the agent's session lives: `step`, for one step and its `on_fail` retries; `item`, for every step that names it in one for_each item, nested looprails included; `run`, for the whole run. There is no default. See [Sessions](#sessions).",
		Schema:   map[string]any{"enum": spec.Lifetimes},
	},
	"named-agent.llm": {
		Required: true, Def: "llm",
		Desc:   "The models the agent may run on, in order: a session starts on the first that starts, and stays on it until a limited failure, a usage limit or a 4xx or 5xx API error, then the next row. A row pinned for a run never switches.",
		Schema: map[string]any{"minItems": 1},
	},
	"llm.provider": {
		Desc: "Who runs the model: a built-in ACP harness (such as " + harnessList() + ") or a `[harnesses.<name>]` of the file. With `command`, any name is a label. See [Removed providers](#removed-providers).",
	},
	"llm.model": {Desc: "The model, as the harness names it. A claude-agent-acp row takes an alias it offers (`default`, `opus`, `fable`, `sonnet` or `haiku`) or a versioned id of the family " + codeList(harness.ClaudeFamilies, "or") + ", such as `claude-opus-5-5`, which pins it. See [LLM rows](#llm-rows)."},
	"llm.command": {
		Desc:   "The ACP harness and its arguments, in place of the provider's own.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minLength": 1},
	},
	"llm.config": {
		Key:   "option",
		Desc:  "Options of the session, such as `effort = \"high\"`, applied when it starts. A harness that does not offer one fails the session, naming it.",
		Elem:  anyScalar,
		Rules: []string{"Each value is a string, a number, or true or false."},
	},
	"harness.command": {
		Required: true,
		Desc:     "The harness and its arguments. `command[0]` is found on `PATH`.",
		Schema:   map[string]any{"minItems": 1},
		Elem:     map[string]any{"minLength": 1},
	},

	"step-decision-model.name": {
		Required: true,
		Desc:     "The decision model, a `[decision-models.<name>]` of this file or of a looprail that runs it. It is the only field: `provider` and `model` go on `[[decision-models.<name>.llm]]`.",
		Schema:   map[string]any{"minLength": 1},
	},
	"decision-model.llm": {
		Required: true, Def: "decision-llm",
		Desc:   "The models the decision model may call, in order.",
		Schema: map[string]any{"minItems": 1},
	},
	"decision-llm.provider": {
		Required: true,
		Desc:     "Who serves the model: a preset, " + codeList(spec.Providers, "or") + ", or a `[decision-providers.<name>]` of the file. See [Decision-model providers](#decision-model-providers).",
		Schema:   map[string]any{"minLength": 1},
	},
	"decision-llm.model": {
		Required: true,
		Desc:     "The model, as the provider names it, such as `jev-1.14.0` on `typesafe`. It has no default.",
		Schema:   map[string]any{"minLength": 1},
	},
	"decision-llm.endpoint": {
		Desc:   "The URL the row's requests go to, in place of its provider's. The provider's key and wire format still apply.",
		Schema: map[string]any{"pattern": urlPattern},
		Rules:  []string{urlRule},
	},
	"decision-provider.format": {
		Required: true,
		Desc:     "The wire format the provider speaks. `gemini-decisions` is built from Google's documentation and not checked against the live service.",
		Schema:   map[string]any{"enum": spec.DecisionFormats},
	},
	"decision-provider.endpoint": {
		Required: true,
		Desc:     "The URL a request is sent to.",
		Schema:   map[string]any{"pattern": urlPattern},
		Rules:    []string{urlRule},
	},
	"decision-provider.auth_env": {
		Desc:   "The environment variable that holds the key, sent as `Authorization: Bearer <key>`. Unset, no key is sent.",
		Schema: map[string]any{"pattern": spec.EnvNamePattern},
		Rules:  []string{"A name is letters, digits and `_`, not starting with a digit."},
	},

	"mcp-server.url": {
		Required: true,
		Desc:     "The server's address. A template rendered as plain text, which may reference `env` and `inputs`, static or derived, and nothing else. Looprail follows no redirect from it.",
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
	},
	"mcp-server.headers": {
		Key:  "name",
		Desc: "HTTP headers for every request to the server, as on an mcp step. Each value is a template with the same limits as `url`. A server with `auth` sets no `Authorization` header.",
	},
	"mcp-server.auth": {
		Def:  "mcp-auth",
		Desc: "How looprail is authorized at the server. Unset, it sends `headers` and nothing more. See [MCP servers](#mcp-servers).",
	},
	"mcp-auth.type": {
		Required: true,
		Desc:     "`oauth`, the only type: a person signs in through OAuth 2.1, as the MCP authorization specification says, and looprail keeps the grant.",
		Schema:   map[string]any{"enum": []string{spec.AuthOAuth}},
	},
	"mcp-auth.scopes": {
		Desc:  "The scopes asked for. Unset, those the server asks for.",
		Elem:  map[string]any{"pattern": `\S`},
		Rules: []string{"Each scope must not be blank."},
	},
	"mcp-auth.client": {
		Def:  "mcp-client",
		Desc: "A client registered with the authorization server ahead of time. Unset, looprail registers itself once, and the server must allow clients to register themselves.",
	},
	"mcp-client.id": {
		Required: true,
		Desc:     "The client's id: a template that may reference `env`.",
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
	},
	"mcp-client.secret": {
		Desc: "The client's secret: a template that may reference `env`, hidden from all a step writes. Unset, the client has none.",
	},
	"mcp-client.issuer": {
		Desc:   "The issuer the server's authorization server must have, compared exactly, a trailing slash included. Unset, any.",
		Schema: map[string]any{"pattern": `^https://[^/?#\s]+[^?#]*$`},
		Rules:  []string{"An `https` URL with a host, and neither a query nor a fragment."},
	},

	"question.type": {
		Required: true,
		Desc:     "`choice` picks one of its criteria keys, `yes-no` is a number from 0 to 1, and `score` a number from 0 to the index of its last level.",
		Schema:   map[string]any{"enum": spec.QuestionTypes},
	},
	"question.instructions": {Desc: "What the decision model is told about the question."},
	"question.criteria": {
		Key:    "value",
		Desc:   "A choice's values, each with what it means. A choice needs criteria, and only a choice has them.",
		Schema: map[string]any{"minProperties": 1},
	},
	"question.levels": {
		Desc:   "A score's levels, lowest first. A score needs them, and only a score has them.",
		Schema: map[string]any{"minItems": spec.MinLevels, "maxItems": spec.MaxLevels},
	},
	"question.probabilities": {
		Desc: "Also sets `<question>_probabilities`, how likely each answer is. Only a `choice` or a `score` may set it, to true or to false.",
	},

	"input.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the input means. It is shown to whoever passes the input.",
	},
	"output.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the output holds. An agent step's prompt shows it beside the output's schema. The outputs a kind sets itself, such as `answer` or `verdict`, are never declared, so they have none.",
	},
	"input.schema":       {Required: true, Desc: "A JSON Schema for the value: a table, or in JSON an object. See [Types](#types).", Type: "table, a JSON Schema", Schema: schemaRef},
	"output.schema":      {Required: true, Desc: "A JSON Schema for the value: a table, or in JSON an object. See [Types](#types).", Type: "table, a JSON Schema", Schema: schemaRef},
	"state-value.schema": {Required: true, Desc: "A JSON Schema for the value: a table, or in JSON an object. See [Types](#types).", Type: "table, a JSON Schema", Schema: schemaRef},
	"input.default":      {Desc: "The value used when the caller gives none. It must pass the `schema`. An input without one is required.", Type: "any value"},
	"output.default":     {Desc: "Outputs have no default.", Not: "an output has no default"},

	"state-value.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the value holds. An agent step's prompt lists it beside the value's name and schema, without the value.",
	},
	"state-value.default": {
		Desc: "The value the run starts with, checked against the `schema` at load. Unset, it is the empty value of its `type`: `\"\"`, `false`, `0`, `0.0`, `[]` or `{}`. It needs one when its `type` is not exactly one type, or when that empty value fails the schema, as with an `enum` or a `minLength` of 1.",
		Type: "any value",
	},
	"looprail-output.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the output holds. The calling step shows it as one of its outputs.",
	},
	"looprail-output.from": {
		Required: true,
		Desc:     "The step output the value is taken from: one reference, `{{ steps.<name>.outputs.<output> }}`, or a for_each step's `{{ steps.<name>.outputs }}`, or an entry of the state, `{{ state.<name> }}`. It needs no `needs`, since the looprail ends only once every step has settled.",
	},

	"override.match": {
		Required: true, Key: "field",
		Desc:   "The fields of the `for_each` item the override applies to: every key must equal the item's field of that name, numbers by value and strings and booleans exactly. See [Overrides](#overrides).",
		Schema: map[string]any{"minProperties": 1},
		Elem:   anyScalar,
		Rules:  []string{"Each value is a string, a number, or true or false."},
	},
	"override.agent": {
		Required: true, Def: "agent",
		Desc: "The agent that replaces the agent of every agent and agent-gate step of the looprail, for the items `match` holds for. When several overrides match an item, the last one wins.",
	},
}

// kindDescs describes each step kind, and
// providerDescs each decision-model provider. The generator fails on one the
// code lists without a description here.
var kindDescs = map[string]string{
	spec.KindShell:         "Runs `run`, each command through `sh -c`. It fails at the first command that exits non-zero. Its outputs are what the commands write to `$LOOPRAIL_OUTPUTS`.",
	spec.KindShellGate:     "Runs `run` like a shell step, and passes, with `accepted` set, when every command exits with a code in `accept_exit`. Another code rejects it.",
	spec.KindAgent:         "Starts `agent`, sends the brief as the prompt, and takes its outputs from the JSON object the last message ends with. When that message has none, its JSON does not parse or it does not match the outputs, the step asks the agent for it again in the same session, with the reason, up to 2 times before it fails.",
	spec.KindAgentGate:     "An agent that judges and changes nothing. Its prompt tells it to change no file; nothing enforces it for now, so it may make any tool call. Its JSON also holds `verdict`, its own output, and it passes, with `accepted` set, when the verdict equals the step's `accept`. Any other verdict rejects it.",
	spec.KindDecisionModel: "Asks the decision model that `decision-model` names the `questions` about `state`. It tries the `llm` rows of the decision model in order, and moves to the next row when the provider cannot be reached, is overloaded, rejects the key or does not offer the model. Each question sets an output of the same name, and a `choice` or a `score` sets more.",
	spec.KindHuman:         "Asks a person `ask`, offering `choices` when it has them, or asking for the kind of answer `input` names. The answer is the output `answer`, and the reply `stop`, in any case, ends the run.",
	spec.KindAPI:           "Sends one HTTP request to `url`, with `method`, `headers` and `body`. A redirect is not followed: it is the answer, and like any status outside 2xx it fails the step. Its outputs are `status_code` and `body`, plus those it declares, picked by name from the JSON object the response holds.",
	spec.KindLooprail:      "Runs the looprail file `looprail` as one node of this one, once, or once per item with `for_each`, and passes when every run of it passes. Its steps show as `<step>/<its step>`, or `<step>[<item>]/<its step>` with `for_each`. See [Looprail steps](#looprail-steps).",
	spec.KindMCP:           "Calls `tool` on an MCP server, reached at `url` or started with `command`, with `arguments`. A redirect from `url` is not followed, and fails the step. A result marked as an error fails it. Its output is `text`, the result's text, plus those it declares, picked by name from the structured content, or from the text when it is a JSON object.",
	spec.KindWait:          "Waits for something outside the run, the condition `until` holds, and passes once it holds. It fails when its `timeout` runs out or its condition reports a failure, takes no slot of any limit, and is shown as waiting for its `description`, not as a question or a step at work.",
	spec.KindScript:        "Runs a short script, `script` or the text of `file`, through the runtime `runtime` names, with the rendered `input` as one JSON value, and takes its outputs from the one JSON value it returns. A non-zero exit, a termination, or a result that is not exactly one JSON value fails it. See [Script steps](#script-steps).",
}

// kindOutputDescs says what outputs a kind sets itself, for the kinds
// spec.KindOutputs does not list.
var kindOutputDescs = map[string]string{
	spec.KindAgentGate:     "`verdict`, a string, besides those it declares",
	spec.KindHuman:         "`answer`: the reply, a string, or with `input` the answer of its kind; and with a `form`, one output per field",
	spec.KindDecisionModel: "one per question, of the same name; `<question>_confidence` for a `choice` or a `score`; and `<question>_probabilities` for one with `probabilities = true`",
	spec.KindScript:        "none: it declares the outputs its result holds, an object holding exactly them, and with none its result is ignored",
	spec.KindWait:          "on `until.api`, `status_code` (an integer) and `body` (a string) of the answer that ended the wait, besides those it declares; on `until.command`, none, though it may declare those its commands write to `$LOOPRAIL_OUTPUTS`; on `until.file` or `until.signal`, none, so it declares none",
}

// groupDescs says in one sentence what each rule group checks. Its page
// and the index show it.
var groupDescs = map[string]string{
	"file":              "Reading and decoding the file: TOML and JSON, the top level, unknown fields and whole numbers.",
	"metadata":          "The `[metadata]` table and its `spec_version`, and the `[config]` table with its temp folders.",
	"inputs":            "Derived inputs, and the defaults of static ones.",
	"types":             "The `schema` of an input, an output and a state entry, and the declaration around it.",
	"steps":             "A step's name, kind and description, and the fields each kind needs, may set and may not.",
	"questions":         "The `questions` of a decision-model step: their types, criteria, levels and names.",
	"agents":            "Named agents, their lifetimes and sessions, and the agent a step names.",
	"llm-rows":          "The llm rows of a named agent, their providers, commands and models, and the extra harnesses.",
	"decision-models":   "Decision models, their names and rows, and the decision model a step names.",
	"decision-llm-rows": "The llm rows of a decision model, their providers, models and endpoints, and the `[decision-providers]` of the file.",
	"loops":             "`needs`, `on_fail`, `max_loops` and `max_retries`.",
	"templates":         "The form of a `{{ }}` template and the expression it holds.",
	"references":        "What a reference may name, and where it may appear.",
	"when":              "The expression of `when` and the types it compares.",
	"for-each":          "`for_each`, `each` and the fields of an item.",
	"shell":             "Where a reference may sit in a shell command.",
	"looprail-steps":    "Looprail steps, the files they run, and the agents and decision models those files define.",
	"overrides":         "The `overrides` of a looprail step: what each matches and the agent it puts in.",
	"limits":            "The `[limits]` table.",
	"briefs":            "Reading a step's brief.",
	"operator":          "The `[operator]` table: its agent, its `stuck_after`, its `status_every` and its budget.",
	"state":             "The `[state]` table: its entries' names and defaults, and the keys of a step's `state_update`.",
	"human-input":       "A human step's `input`: its kind, its options, a form's schema, its default and its attachments.",
	"wait-steps":        "A wait step's `until` and the condition it holds, its `timeout`, `retries` and `retry_delay`, and the outputs it may declare.",
	"mcp-servers":       "The `[mcp-servers.<name>]` tables of a file, their `auth`, and the mcp steps that name them in `server`.",
	"script-steps":      "A script step's `script` or `file`, its `runtime` and its `input`, and the `[runtimes.<name>]` tables of a file.",
	"state-update":      "What a step's `state_update` names: the state, the one reference it puts, `for_each` and `append`.",
	"state-types":       "Whether what a `state_update` puts fits the state: its type and enum values, and those of its items and of their fields.",
}

var providerDescs = map[string]string{
	"typesafe":    "TypeSafe, at `https://api.typesafe.ai/v1/systemone`, with the key in `TYPESAFE_API_KEY`, in the `system-one` format. It serves Jev, such as `jev-latest` and `jev-1.14.0`, and takes at most 255 criteria for a choice. It was called `jev` before 1.1.0.",
	"commandcode": "Command Code, at `https://api.commandcode.ai/provider/v1/systemone`, with the key in `COMMAND_CODE_API_KEY`, in the `system-one` format. It serves Jev as `typesafe/jev`, and takes at most 100 questions.",
	"opencode":    "opencode, at `https://opencode.ai/inference/systemone/v1/systemone`, with the key in `OPENCODE_API_KEY`, in the `system-one` format. It serves Jev as `jev-1.14`, and `gpt-6-luna-decision` and `gemini-decision-1`.",
	"openrouter":  "OpenRouter, at `https://openrouter.ai/api/v1/systemone`, with the key in `OPENROUTER_API_KEY`, in the `system-one` format. It serves Jev as `typesafe/jev-1.14`, and `openai/gpt-6-luna-decisions` and `google/gemini-decision-1`. It serves the same requests at `https://openrouter.ai/api/alpha/decisions`.",
	"openai":      "OpenAI, at `https://api.openai.com/v1/decisions`, with the key in `OPENAI_API_KEY`, in the `openai-decisions` format. It serves `gpt-6-luna`, and takes at most 400 questions.",
	"google":      "Google, at `https://generativelanguage.googleapis.com/v1beta/decisions`, with the key in `GEMINI_API_KEY` sent as `x-goog-api-key`, in the `gemini-decisions` format. It serves `gemini-decision-1`. It is built from Google's documentation and not checked against the live service.",
}

func reservedEnvText() string {
	return codeList(append(slices.Clone(spec.ReservedEnv), spec.ReservedEnvPrefix+"*"), "and")
}

// harnessList names the built-in harnesses the docs offer, each with its
// command.
func harnessList() string {
	var out []string
	for _, r := range harness.Recipes() {
		if !slices.Contains(spec.OfferedProviders, r.Provider) {
			continue
		}
		out = append(out, fmt.Sprintf("`%s` (`%s`)", r.Provider, strings.Join(r.Command, " ")))
	}
	return strings.Join(out, ", ")
}
