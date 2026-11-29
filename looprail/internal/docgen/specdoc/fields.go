package specdoc

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/harness"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/kinds"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// field describes one field of the file at one place. fields is keyed by
// the table's name and the field's TOML key, as in step.kind: the
// generator walks the schema structs and fails on a field with no entry,
// and on an entry no field has. Keying by place rather than by struct tag
// lets one Go type mean different things in different places: a Decl is a
// static input, an output or a list item's field, and only an input has a
// default.
type field struct {
	Desc     string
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
	durationRule    = "A duration is a number and a unit, `ns`, `us`, `ms`, `s`, `m` or `h`, or several, as `1h30m`, and more than zero."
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
	"limit":  {Title: "Limit", Where: "`[limits.shell]`, `[limits.agent.<command>]` and `[limits.decision-model.<provider>]`"},
	"config": {Title: "Config", Where: "`[config]`"},
	"tmpdir": {
		Title: "Tmpdir", Where: "`[config.tmpdirs.<NAME>]`",
		Desc: "One temp folder of the run, named by an environment variable.",
	},
	"step": {Title: "Step", Where: "`[[step.<name>]]`", Desc: "One step. Which fields it needs and may set depends on its kind."},
	"agent": {
		Title: "Agent", Where: "`agent = { ... }`, on a step, an override or `[operator]`",
		Desc: "An agent sets `name`, for a named agent, or an inline harness by `provider`, `command` or both.",
	},
	"named-agent":    {Title: "Named agent", Where: "`[agents.<name>]`"},
	"llm":            {Title: "LLM", Where: "`[[agents.<name>.llm]]`"},
	"harness":        {Title: "Harness", Where: "`[harnesses.<name>]`"},
	"decision-model": {Title: "Decision model", Where: "`[decision-models.<name>]`"},
	"decision-llm":   {Title: "Decision model LLM", Where: "`[[decision-models.<name>.llm]]`"},
	"step-decision-model": {
		Title: "Step decision model", Where: "`decision-model = { ... }`, on a decision-model step",
		Desc: "The decision model the step asks, by name. Its provider and model are on the decision model's `llm` rows.",
	},
	"question": {Title: "Question", Where: "`[step.<name>.questions.<question>]`"},
	"decl":     {Title: "Declaration"},
	"input":    {Title: "Static input", Where: "`inputs.static.<name>`", Base: "decl"},
	"output":   {Title: "Output", Where: "`[step.<name>.outputs]`, one key per output", Base: "decl"},
	"item":     {Title: "Item field", Where: "`items = { <field> = { ... } }`, on a `list`", Base: "decl"},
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
		Title: "State value", Where: "`[state.<name>]`", Base: "decl",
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
		Desc:   "The steps, by name. In TOML a step is `[[step.<name>]]`, an array of tables that holds exactly one element; in JSON, `step.<name>` is an object, or a list holding one object. The order in the file is only the order of the list: `needs` gives the run order.",
		Schema: map[string]any{"minProperties": 1, "propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"agents": {
		Key: "name", Def: "named-agent",
		Desc:   "Named agents, by name, which agent and agent-gate steps use with `agent = { name = \"<name>\" }`. A step of a looprail this one runs may name them too. Every named agent must be named by a step, here or in a looprail this one runs. See [Named agents](#named-agents).",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"harnesses": {
		Key: "name", Def: "harness",
		Desc:   "Extra ACP harnesses, by name, which an inline agent's or an llm row's `provider` may name, besides the built-in ones. One named like a built-in provider replaces its command in this file.",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
	},
	"decision-models": {
		Key: "name", Def: "decision-model",
		Desc:   "Decision models, by name, which decision-model steps use with `decision-model = { name = \"<name>\" }`. A step of a looprail this one runs may name them too. Every decision model must be named by a step, here or in a looprail this one runs, and none may share its name with a named agent. See [Decision models](#decision-models).",
		Schema: map[string]any{"propertyNames": map[string]any{"pattern": namePattern}},
		Rules:  []string{"A name must not be empty or hold `\"`, `{` or `}`."},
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
		Desc: "The harness and model the operator runs on, in the shape of a step's `agent`: `{ name = \"<name>\" }` for a named agent, which then counts as used, or an inline agent, which is deprecated. One agent runs every turn.",
	},
	"operator.brief": {
		Desc: "The path of a brief, relative to the looprail file. It is read at load, and its text, taken as written with no references, is added to the default brief that ships with looprail; it does not replace it. Its hash is part of the checkpoint, as a step's brief is.",
	},
	"operator.stuck_after": {
		Desc:   "How long a running step may go without an event before the operator checks on it: a duration such as `30m` or `2h`, more than zero. Unset, it is `30m`.",
		Schema: map[string]any{"pattern": durationPattern}, Blank: true,
		Rules: []string{durationRule},
	},
	"operator.budget": {Def: "operator-budget", Desc: "Caps on one turn of the operator. See [Operator budget fields](#operator-budget-fields)."},
	"operator-budget.max_turn_seconds": {
		Desc:   "The wall time, in seconds, of one investigation, answer or reflection. Unset, it is 300.",
		Schema: map[string]any{"minimum": 1},
	},
	"operator-budget.max_tokens_per_investigation": {
		Desc:   "The tokens one investigation may spend. Unset, it is 200000.",
		Schema: map[string]any{"minimum": 1},
	},

	"config.enable_nix": {Desc: "Runs the whole run inside the Nix dev shell of the directory it was started in, from its `flake.nix` or else its `shell.nix`. Off when unset. A run already inside a Nix shell carries on as it is. Outside one, the looprail must come from a file, not stdin."},
	"config.tmpdirs": {
		Key: "name", Def: "tmpdir",
		Desc: "The temp folders of the run, by the name of the environment variable that points at each, such as `TMPDIR`, `GOCACHE` or `MYTMPFOLDER`. Each is made new and empty before the first step, set for every step that starts a process, and removed when the run ends. See [Temp folders](#temp-folders).",
		Schema: map[string]any{"propertyNames": map[string]any{
			"pattern": spec.EnvNamePattern,
			"not":     map[string]any{"anyOf": []any{map[string]any{"enum": spec.ReservedEnv}, map[string]any{"pattern": "^" + spec.ReservedEnvPrefix}}},
		}},
		Rules: []string{"A name is letters, digits and `_`, not starting with a digit.", "The names looprail uses itself are reserved, and fail at load: " + reservedEnvText() + "."},
	},
	"tmpdir.max_size": {
		Desc:   "The most the folder may hold: a number then a unit, with no space. The decimal units are `B`, `KB`, `MB`, `GB` and `TB`, each 1000 times the last. The binary units are `KiB`, `MiB`, `GiB` and `TiB`, each 1024 times the last. The number is more than zero, and may have a fraction, as `1.5GiB`. Unset, the folder has no limit. See [The size limit](#the-size-limit).",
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
		Desc: "Caps agent and agent-gate steps by `agent.command[0]` exactly as written (a step naming an agent counts against the harness of its agent's pinned `llm` row, or of its first row), not its base name: `[\"npx\", \"claude-agent-acp\"]` counts against `agent.npx`. Quote a command that is not a plain name: `[limits.agent.\"/usr/bin/claude-agent-acp\"]`.",
	},
	"limits.shell": {Def: "limit", Desc: "Caps shell and shell-gate steps."},
	"limits.decision-model": {
		Key: "provider", Def: "limit",
		Desc:   "Caps decision-model steps by the provider of the first `llm` row of their decision model.",
		Schema: map[string]any{"propertyNames": map[string]any{"enum": spec.Providers}},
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
		Desc:     "One sentence on what the step does.",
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
		Desc:   "What happens when the step fails and `on_fail` does not apply. `human`, the default, asks a person to continue or stop. `agent` hands the brief and the failure to a new session of the same agent, and only an agent or agent-gate step may set it. See [Failure](#failure).",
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
		Desc:   "How many times a person may answer the step's failure with `retry`, counted afresh each time `on_fail` runs the step again. Unset, it is 3; 0 offers only `skip` and `stop`. These retries count toward neither `loops` nor `max_loops`. `retry` and `feedback` each spend one retry, and `ask` spends none. See [Failure](#failure).",
		Schema: map[string]any{"minimum": 0},
	},
	"step.for_each": {
		Desc: "One reference to a list: a `list` output, or another for_each step's `steps.<name>.outputs`. The step runs once per item, the items at the same time, and `{{ each }}` is the item. See [for_each](#for_each).",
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
		Desc:   "How long one attempt of a shell, shell-gate or api step may take: a duration such as `30s` or `10m`, more than zero. Unset, an attempt has no time limit. It covers every entry of `run` together, or the whole request, and not the pause of `retry_delay`. An attempt past it fails as timed out, which `accept_exit` cannot accept: its commands are asked to exit, then killed after a short grace period. See [Timeouts and retries](#timeouts-and-retries).",
		Schema: map[string]any{"pattern": durationPattern}, Blank: true,
		Rules: []string{durationRule},
	},
	"step.retries": {
		Desc:   "How many more times a shell, shell-gate or api step runs when an attempt fails, before the step fails: each attempt runs all of `run` again, or sends the request again. From 0 to 100. Unset, it is 0, one attempt. A shell-gate's rejection is retried too. These retries happen inside one run of the step, so they count toward neither `loops`, `max_loops` nor `max_retries`. See [Timeouts and retries](#timeouts-and-retries).",
		Schema: map[string]any{"minimum": 0, "maximum": spec.RetriesMax},
	},
	"step.retry_delay": {
		Desc:   "The pause before each retry of a shell, shell-gate or api step: a duration such as `2s` or `1m`, more than zero, the same each time. Unset, a retry starts at once. It needs `retries` of 1 or more.",
		Schema: map[string]any{"pattern": durationPattern}, Blank: true,
		Rules: []string{durationRule},
	},
	"step.agent": {Def: "agent", Desc: "The agent the step prompts: a named agent, or an ACP harness written inline, which is deprecated and which the step starts with the model it applies."},
	"step.env": {
		Key:  "name",
		Desc: "Environment variables for the harness of an agent or agent-gate step, or for the server an mcp step starts with `command`, merged over the environment looprail runs in: a variable set here replaces the one of the same name, and the others are passed on. Each value is taken as written, with no `{{ }}` references, and may be empty. A shell step's commands do not get them.",
		Schema: map[string]any{"propertyNames": map[string]any{
			"pattern": spec.EnvNamePattern,
			"not":     map[string]any{"anyOf": []any{map[string]any{"enum": spec.ReservedEnv}, map[string]any{"pattern": "^" + spec.ReservedEnvPrefix}}},
		}},
		Elem:  map[string]any{"pattern": `^[^\x00]*$`},
		Rules: []string{"A name is letters, digits and `_`, not starting with a digit.", "The names looprail uses itself are reserved, and fail at load: " + reservedEnvText() + ".", "A value must not hold a NUL character."},
	},
	"step.brief": {
		Desc: "The path of the brief, relative to the looprail file. It is read at load, its references are checked, and its text, rendered as plain text, is the prompt. Its hash is part of the checkpoint: see [Briefs](#briefs).",
	},
	"step.accept": {
		Desc: "The verdict that passes the gate. The agent's JSON holds `verdict`, and any other value rejects the gate.",
	},
	"step.idle_limit": {
		Desc:   "How long an agent or agent-gate step may wait for its background tasks with no update from the harness before it fails: a duration such as `30m` or `2h`, or `unlimited`. Unset, it is `1h`. The wait starts when the agent's turn ends while a background task or an autonomous turn is live (see [Kinds](#kinds)), and each update the harness sends starts the time again. A step that hits it fails with an error naming the tasks it waited for, and goes to its `failover` as any failure does.",
		Schema: map[string]any{"pattern": `^(unlimited|([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+)$`}, Blank: true,
		Rules: []string{"A duration is a number and a unit, `ns`, `us`, `ms`, `s`, `m` or `h`, or several, as `1h30m`, and more than zero."},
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
		Desc:   "The answers a human step offers, which the `question` event carries as `choices` so a front end can show them as buttons. An answer that names one with `action` sets `answer` to it. A person may still answer with text, and `stop` still ends the run.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"pattern": `\S`},
		Rules:  []string{"A choice must not be blank or listed twice."},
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
		Desc: "HTTP headers for an api step's request, or for every request an mcp step sends to the server at its `url`. Redirects are never followed, so neither the headers nor the body reach another address. Each value is a template, rendered as plain text, that may reference `env`, as in `Authorization = \"Bearer {{ env.API_TOKEN }}\"`.",
	},
	"step.body": {
		Desc: "What an api step sends. A string is a template, rendered as plain text and sent as written. Any other value, most often a table, is sent as JSON, with `Content-Type: application/json` unless `headers` sets one: each string in it is a template, and a string that is one reference alone takes the referenced value with its type, so a list stays a list. Either may reference `env`.",
		Type: "string, or any value sent as JSON",
	},
	"step.command": {
		Desc:   "The MCP server an mcp step starts and calls over stdio: the program, found on `PATH`, and its arguments, each a template rendered as plain text that may reference `env`. It runs in the step's `cwd`, with the environment looprail runs in and the step's `env` merged over it.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minLength": 1},
	},
	"step.tool": {Desc: "The tool an mcp step calls, by the name the server lists it under."},
	"step.arguments": {
		Key:  "argument",
		Desc: "The arguments of an mcp step's tool call, sent as a JSON object. Each string in them is a template, and a string that is one reference alone takes the referenced value with its type, as in `body`. They may reference `env`.",
	},
	"step.outputs": {
		Key: "output", Def: "output",
		Desc: "The outputs the step sets, written `[step.<name>.outputs]` after `[[step.<name>]]`. Later steps read them as `{{ steps.<name>.outputs.<output> }}`. Only agent, agent-gate, shell, shell-gate, api and mcp steps declare outputs. See [Outputs](#outputs).",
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
		Desc:   "Tables of a state's name to one `{{ outputs.<output> }}`, applied in order after `set`. Each adds its output to a `list` state: a `list` output adds each of its items, in order, and an output of another type adds one entry. Several entries may name the same state.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minProperties": 1},
	},
	"step.looprail": {
		Desc: "The looprail a looprail step runs: a path relative to the directory looprail was started in, not to this file. It, and every file it runs, is loaded and validated before anything runs, and a file may not run itself, directly or through others. See [Looprail steps](#looprail-steps).",
	},
	"step.override": {
		Def:  "override",
		Desc: "Agents that replace the agent of every agent and agent-gate step of the looprail a looprail step runs, for the `for_each` items they match, written `[[step.<name>.override]]` after `[[step.<name>]]`. Overrides need `for_each`: without it there is no item, and an override never applies. An override has only `match` and `agent`: anything else fails with \"an override can only replace an agent; it cannot add, remove or reorder a step\".",
	},

	"agent.name": {
		Desc:   "The named agent, an `[agents.<name>]` of this file or of a looprail that runs it. Set `name`, or `provider` and `command`, not both.",
		Schema: map[string]any{"minLength": 1},
	},
	"agent.provider": {
		Desc: "An inline harness by name: one of the file's `[harnesses]`, or a built-in one: " + harnessList() + ". Loading fills in `command` from it, so `command[0]` of that argv names the agent limit: `provider = \"grok\"` counts against `agent.grok`. A `command` set as well wins.",
	},
	"agent.command": {
		Desc:   "An inline harness and its arguments, started afresh for every prompt. `command[0]` is found on `PATH`, and names the agent limit. Needed when neither `name` nor `provider` is set.",
		Schema: map[string]any{"minItems": 1},
		Elem:   map[string]any{"minLength": 1},
	},
	"agent.model": {
		Desc: "The model of an inline harness, as the harness names it in its session's model option: claude-agent-acp offers `default`, `opus`, `fable`, `sonnet` and `haiku`, so an API model id such as `claude-opus-5-5` fails. The step fails when the harness does not offer the model or does not apply it. Unset, the harness's default applies. Only with `provider` or `command`: a named agent's model is in its `llm`.",
	},
	"agent.lifetime": {Desc: "A step's agent has no lifetime: it belongs to the named agent.", Not: "lifetime belongs on [agents.<name>], not on a step's agent"},

	"named-agent.lifetime": {
		Required: true,
		Desc:     "How long the agent's session lives: `step`, for one step and its `on_fail` retries; `item`, for every step that names it in one for_each item, nested looprails included; `run`, for the whole run. There is no default. A session that outlives its step keeps its conversation, so an agent that `on_fail` sends back, or a later step that names it, already knows what it did and why.",
		Schema:   map[string]any{"enum": spec.Lifetimes},
	},
	"named-agent.llm": {
		Required: true, Def: "llm",
		Desc:   "The models the agent may run on, in order: a session starts on the first that starts, and stays on it until a usage-limit failure, then the next row. A row pinned for a run never switches.",
		Schema: map[string]any{"minItems": 1},
	},
	"llm.provider": {
		Desc: "Who runs the model: an ACP harness (" + codeList(spec.ACPProviders, "or") + ", or a `[harnesses.<name>]` of the file), or a backend looprail calls itself (" + codeList(spec.HTTPProviders, "or") + "). With `command`, any name is a label. Set `provider`, `command` or both.",
	},
	"llm.model": {Desc: "The model, as the provider names it; for `" + spec.ProviderGoinfer + "`, the path to a `.gguf` file, absolute or from the step's `cwd`. A claude-agent-acp row, provider `claude` with no `command` or a `command` that starts `claude-agent-acp`, takes an alias it offers (`default`, `opus`, `fable`, `sonnet` or `haiku`) or a versioned id, `claude-<family>-<version>` or `<family>-<version>`, such as `claude-opus-5-5` or `opus-5-5`, of the family " + codeList(harness.ClaudeFamilies, "or") + ". A versioned id selects its family's alias and pins it, in that row's harness env only, with `ANTHROPIC_DEFAULT_<FAMILY>_MODEL=claude-<family>-<version>`; a step's `env` that sets the same variable wins."},
	"llm.endpoint": {
		Desc:   "The base URL of an HTTP backend: required for `" + spec.EndpointRequired + "`, and an override for " + codeList(spec.EndpointProviders, "and") + ". Any other provider, an ACP harness among them, takes none.",
		Schema: map[string]any{"pattern": "^https?://"},
		Rules:  []string{"Must start with `http://` or `https://`."},
	},
	"llm.auth_env": {
		Desc:   "The name of the environment variable that holds the API key. The file never holds the key.",
		Schema: map[string]any{"pattern": `^[A-Z_][A-Z0-9_]*$`},
		Rules:  []string{"Capital letters, digits and `_`, not starting with a digit."},
	},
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
		Desc:     "Who runs the model.",
		Schema:   map[string]any{"enum": spec.Providers},
	},
	"decision-llm.model": {Desc: "The model, as the provider names it. Unset, it is `" + spec.DefaultDecisionLLM + "`."},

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

	"input.type": {
		Required: true,
		Desc:     "The input's type. See [Types](#types).",
		Schema:   map[string]any{"enum": spec.InputTypes},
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
		Desc:     "One sentence on what the output holds. An agent step's prompt shows it beside the output's type. The outputs a kind sets itself, such as `answer` or `verdict`, are never declared, so they have none.",
	},
	"item.description": {Desc: "What the field holds. Unlike an input's or an output's, it may be left out."},
	"output.type": {
		Required: true,
		Desc:     "The output's type. See [Types](#types).",
		Schema:   map[string]any{"enum": spec.OutputTypes},
	},
	"item.type": {
		Required: true,
		Desc:     "The field's type. See [Types](#types).",
		Schema:   map[string]any{"enum": spec.OutputTypes},
	},
	"decl.default": {
		Desc:   "The value used when the caller gives none. It must check out against the declaration. An input without one is required.",
		Type:   "string, number, or true or false",
		Schema: anyScalar,
	},
	"output.default": {Desc: "Outputs have no default.", Not: "an output has no default"},
	"item.default":   {Desc: "Item fields have no default.", Not: "an item field has no default"},
	"decl.values": {
		Desc:   "An enum's values. An enum needs them, and only an enum has them.",
		Schema: map[string]any{"minItems": 1},
	},
	"decl.min_length": {
		Desc:   "A string's least length, in characters.",
		Schema: map[string]any{"minimum": 0},
	},
	"decl.max_length": {Desc: "A string's greatest length, in characters. Not below `min_length`."},
	"decl.min":        {Desc: "A number's lower bound. An int's bounds are whole numbers."},
	"decl.max":        {Desc: "A number's upper bound. Not below `min`."},
	"decl.items": {
		Key: "field", Def: "item",
		Desc:   "The fields every item of a list holds. Each item must then be an object holding those fields with those types, and may hold others too. A list without `items` holds anything, and `each.<field>` on its items is not checked at load.",
		Schema: map[string]any{"minProperties": 1},
	},
	"input.items": {Desc: "Inputs cannot be lists, so they have no items.", Not: "only a list has items"},

	"state-value.type": {
		Required: true,
		Desc:     "The value's type. See [Types](#types).",
		Schema:   map[string]any{"enum": spec.OutputTypes},
	},
	"state-value.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the value holds. An agent step's prompt lists it beside the value's name and type, without the value.",
	},
	"state-value.default": {
		Desc:   "The value the run starts with, checked against the declaration when the file loads. Without it a `string` starts empty, a `bool` as `false`, an `int` as `0`, a `float` as `0.0` and a `list` empty. An `enum` needs one.",
		Type:   "a value of the declared type",
		Schema: map[string]any{"type": []string{"string", "number", "boolean", "array"}},
	},
	"looprail-output.description": {
		Required: true,
		Schema:   map[string]any{"pattern": `\S`},
		Rules:    []string{"Must not be blank."},
		Desc:     "One sentence on what the output holds. The calling step shows it as one of its outputs.",
	},
	"looprail-output.from": {
		Required: true,
		Desc:     "The step output the value is taken from: one reference, `{{ steps.<name>.outputs.<output> }}`, or a for_each step's `{{ steps.<name>.outputs }}`, or an entry of the state, `{{ state.<name> }}`. Its type is the type of what it references. It needs no `needs`, since the looprail ends only once every step has settled. The value is set only when that step passed; one from the state always has the value the run ended with.",
	},

	"override.match": {
		Required: true, Key: "field",
		Desc:   "The fields of the `for_each` item the override applies to: every key must equal the item's field of that name, numbers by value and strings and booleans exactly. The item comes from the list `for_each` goes over in this file, not from the looprail the step runs, so a field may be one only `match` reads. An item missing the field, or that is not an object, does not match.",
		Schema: map[string]any{"minProperties": 1},
		Elem:   anyScalar,
		Rules:  []string{"Each value is a string, a number, or true or false."},
	},
	"override.agent": {
		Required: true, Def: "agent",
		Desc: "The agent that replaces the agent of every agent and agent-gate step of the looprail, for the items `match` holds for; an inline agent is deprecated, so name one. When several overrides match an item, the last one wins.",
	},
}

// typeFields lists the fields each declaration type may set besides type
// and default. TestTypeFieldsMatchTheLoader checks it against the loader.
var typeFields = map[string][]string{
	"string": {"min_length", "max_length"},
	"enum":   {"values"},
	"bool":   {},
	"int":    {"min", "max"},
	"float":  {"min", "max"},
	"list":   {"items"},
}

// kindDescs describes each step kind, typeDescs each declaration type, and
// providerDescs each decision-model provider. The generator fails on one the
// code lists without a description here.
var kindDescs = map[string]string{
	spec.KindShell:         "Runs `run`, each command through `sh -c`. It fails at the first command that exits non-zero. Its outputs are what the commands write to `$LOOPRAIL_OUTPUTS`.",
	spec.KindShellGate:     "Runs `run` like a shell step, and passes, with `accepted` set, when every command exits with a code in `accept_exit`. Another code rejects it.",
	spec.KindAgent:         "Starts `agent`, sends the brief as the prompt, and takes its outputs from the JSON object the last message ends with. When that message has none, its JSON does not parse or it does not match the outputs, the step asks the agent for it again in the same session, with the reason, up to 2 times before it fails.",
	spec.KindAgentGate:     "An agent that judges and changes nothing. Its prompt tells it to change no file; nothing enforces it for now, so it may make any tool call. Its JSON also holds `verdict`, its own output, and it passes, with `accepted` set, when the verdict equals the step's `accept`. Any other verdict rejects it.",
	spec.KindDecisionModel: "Asks the decision model that `decision-model` names the `questions` about `state`. Each question sets an output of the same name, and a `choice` or a `score` sets more. No provider is built yet, so the step always fails when it runs.",
	spec.KindHuman:         "Asks a person `ask`, offering `choices` when it has them. The reply is the output `answer`, and `stop`, in any case, ends the run.",
	spec.KindAPI:           "Sends one HTTP request to `url`, with `method`, `headers` and `body`. A redirect is not followed: it is the answer, and like any status outside 2xx it fails the step. Its outputs are `status_code` and `body`, plus those it declares, picked by name from the JSON object the response holds.",
	spec.KindLooprail:      "Runs the looprail file `looprail` as one node of this one, once, or once per item with `for_each`, and passes when every run of it passes. Its steps show as `<step>/<its step>`, or `<step>[<item>]/<its step>` with `for_each`. See [Looprail steps](#looprail-steps).",
	spec.KindMCP:           "Calls `tool` on an MCP server, reached at `url` or started with `command`, with `arguments`. A redirect from `url` is not followed, and fails the step. A result marked as an error fails it. Its output is `text`, the result's text, plus those it declares, picked by name from the structured content, or from the text when it is a JSON object.",
}

var typeDescs = map[string]string{
	"string": "Text. `min_length` and `max_length` count characters.",
	"enum":   "One of `values`.",
	"bool":   "true or false.",
	"int":    "A whole number, within `min` and `max`.",
	"float":  "A number, within `min` and `max`.",
	"list":   "A JSON list. With `items`, each item is an object holding those fields.",
}

// kindOutputDescs says what outputs a kind sets itself, for the kinds
// spec.KindOutputs does not list.
var kindOutputDescs = map[string]string{
	spec.KindAgentGate:     "`verdict`, a string, besides those it declares",
	spec.KindHuman:         "`answer`, a string: the reply",
	spec.KindDecisionModel: "one per question, of the same name; `<question>_confidence` for a `choice` or a `score`; and `<question>_probabilities` for one with `probabilities = true`",
}

// groupDescs says in one sentence what each rule group checks. Its page
// and the index show it.
var groupDescs = map[string]string{
	"file":            "Reading and decoding the file: TOML and JSON, the top level, unknown fields and whole numbers.",
	"inputs":          "Derived inputs, and the defaults of static ones.",
	"types":           "The declarations of inputs, outputs and item fields: their types, bounds and defaults.",
	"steps":           "A step's name, kind and description, and the fields each kind needs, may set and may not.",
	"agents":          "Named agents, their llm rows, harnesses, and the agent a step names.",
	"decision-models": "Decision models, their llm rows, and the decision model a step names.",
	"loops":           "`needs`, `on_fail`, `max_loops` and `max_retries`.",
	"templates":       "The form of a `{{ }}` template and the expression it holds.",
	"references":      "What a reference may name, and where it may appear.",
	"when":            "The expression of `when` and the types it compares.",
	"for-each":        "`for_each`, `each` and the fields of an item.",
	"shell":           "Where a reference may sit in a shell command.",
	"looprail-steps":  "Looprail steps, the files they run, and their overrides.",
	"limits":          "The `[limits]` table.",
	"briefs":          "Reading a step's brief.",
	"operator":        "The `[operator]` table: its agent, its `stuck_after` and its budget.",
	"state":           "The `[state]` table: its entries' names and defaults, and the `state_update` of a step.",
}

var providerDescs = map[string]string{
	"jev": "Not built yet: a step that reaches it fails with \"not implemented\".",
}

func reservedEnvText() string {
	return codeList(append(slices.Clone(spec.ReservedEnv), spec.ReservedEnvPrefix+"*"), "and") +
		" (looprail finds `agent.command[0]` on its own `PATH`, starts the harness in the step's `cwd`, and sets `$" + kinds.CurrentRunDirEnv + "` for it)"
}

func harnessList() string {
	var out []string
	for _, r := range harness.Recipes() {
		out = append(out, fmt.Sprintf("`%s` (`%s`)", r.Provider, strings.Join(r.Command, " ")))
	}
	return strings.Join(out, ", ")
}
