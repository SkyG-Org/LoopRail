package spec

import (
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// StepProviderMsg is the error of a decision-model step that sets provider.
const StepProviderMsg = `a step has no provider; list it under [decision-models.<name>] and set decision-model = { name = "..." }`

// The rules a file must pass to load. Each load error is built by one of
// them, and the spec lists each with an example that breaks it.
var (
	ruleFileRead         = rules.New(rules.File, "file-read", "The looprail file cannot be read, as when it does not exist.", "%v")
	ruleTOMLSyntax       = rules.New(rules.File, "toml-syntax", "The file is not valid TOML.", "line %d: %s")
	ruleTOMLType         = rules.New(rules.File, "toml-type", "The TOML decoder rejects the file for a reason other than its syntax, most often a value of the wrong type for its field, such as a string where a list goes.", "%s")
	ruleUnknownField     = rules.New(rules.File, "unknown-field", "The file sets a field the format does not have.", "unknown field")
	ruleConfigKey        = rules.New(rules.Metadata, "config-unknown-key", "`[config]` sets a key the table does not have.", "%q is not a config key; use %s")
	ruleTmpdirKey        = rules.New(rules.Metadata, "tmpdir-unknown-key", "An entry of `[config.tmpdirs]` sets a key the table does not have.", "%q is not a tmpdir key; use %s")
	ruleTmpdirName       = rules.New(rules.Metadata, "tmpdir-name", "A name in `[config.tmpdirs]` is not letters, digits and `_`, or starts with a digit.", "a variable's name is letters, digits and _, not starting with a digit")
	ruleTmpdirReserved   = rules.New(rules.Metadata, "tmpdir-reserved", "A name in `[config.tmpdirs]` is a variable looprail uses itself.", "%s is reserved; a temp folder may not be one of %s, or start with %s, which looprail uses itself")
	ruleTmpdirMaxSize    = rules.New(rules.Metadata, "tmpdir-max-size", "A tmpdir's `max_size` is not a number above zero then a unit, with no space: `B`, `KB`, `MB`, `GB`, `TB`, `KiB`, `MiB`, `GiB` or `TiB`.", "%q is not a size: write a number above zero then a unit, with no space, as 15GB or 1.5GiB")
	ruleTmpdirOnFull     = rules.New(rules.Metadata, "tmpdir-on-full", "A tmpdir's `on_full` is neither `evict` nor `fail`.", "%q is not evict or fail")
	ruleTmpdirOnFullSize = rules.New(rules.Metadata, "tmpdir-on-full-size", "A tmpdir sets `on_full` without `max_size`.", "needs max_size, which says when the folder is full")
	ruleMetadataKey      = rules.New(rules.Metadata, "metadata-unknown-key", "`[metadata]` sets a key the table does not have.", "%q is not a metadata key; use %s")
	ruleMetaRequired     = rules.New(rules.Metadata, "metadata-required", "The file has no `[metadata]` table.", "is required")
	ruleSpecRequired     = rules.New(rules.Metadata, "spec-version-required", "`[metadata]` has no `spec_version`, or a blank one.", "is required; add spec_version = %q")
	ruleSpecFormat       = rules.New(rules.Metadata, "spec-version-format", "`spec_version` is not a plain `MAJOR.MINOR.PATCH`, such as `v0.1`, `0.1` or `0.1.0-rc1`.", "%q is not MAJOR.MINOR.PATCH, such as %q")
	ruleSpecTooNew       = rules.New(rules.Metadata, "spec-too-new", "`spec_version` has the major this looprail reads, but is higher than the version it supports.", "this file needs spec %s; this looprail supports up to %s, so upgrade looprail")
	ruleSpecMajor        = rules.New(rules.Metadata, "spec-major", "`spec_version` has a major other than the one this looprail reads.", "this file is spec %s; this looprail reads %d.x%s")
	ruleSpecSince        = rules.New(rules.Metadata, "spec-since", "A file sets a field, or uses a kind, that entered the format in a spec version higher than its `spec_version`.", "%sneeds spec_version %s; this file declares %s")
	ruleOverrideStep     = rules.New(rules.Overrides, "override-step", "An override sets anything but `match` and `agent`.", "an override can only replace an agent; it cannot add, remove or reorder a step")
	ruleStepTwice        = rules.New(rules.File, "step-twice", "Two `[[step.<name>]]` tables share a name.", "two steps share the name %q")
	ruleJSONObject       = rules.New(rules.File, "json-object", "A JSON file is not one JSON object.", "the file is not a JSON object: %v")
	ruleJSONNull         = rules.New(rules.File, "json-null", "A JSON file holds `null`.", "null is not allowed")
	ruleJSONNumber       = rules.New(rules.File, "json-number", "A JSON number is too large to hold.", "%s is too large to hold")
	ruleJSONShape        = rules.New(rules.File, "json-shape", "A JSON file has text after its object, or an `inputs` that is not an object.", "%v")
	ruleJSONStep         = rules.New(rules.File, "json-step", "A JSON file's `step` is not an object of step name to step.", "must be an object of step name to step")
	ruleJSONStepEntry    = rules.New(rules.File, "json-step-entry", "A step in a JSON file is not an object, or a list holding one object.", "must be an object, or a list holding one object")
	ruleWholeNumber      = rules.New(rules.File, "whole-number", "A field that takes a whole number holds a fraction, such as `max_loops = 2.5`, an infinity or NaN, or a value that is not a number.", "%s"+notWhole)
	ruleWholeRange       = rules.New(rules.File, "whole-number-range", "A field that takes a whole number holds a float of 2^53 or more, such as `max_loops = 1e300`, which the loader cannot hold exactly.", "%s"+notWhole)
	ruleJSONEncode       = rules.New(rules.File, "json-encode", "A JSON file cannot be turned into TOML.", "%v")

	ruleNameRequired  = rules.New(rules.Metadata, "name-required", "`[metadata]` has no `name`, or a blank one.", "is required")
	ruleNoSteps       = rules.New(rules.File, "no-steps", "The file has no step.", "the file has no steps")
	ruleDerivedShared = rules.New(rules.Inputs, "derived-shares-name", "A derived input is named like a static input.", "a static input and a derived input share the name %q")
	ruleDerivedRef    = rules.New(rules.Inputs, "derived-ref", "A derived input references anything but a static input.", "{{ %s }}: a derived input may only reference a static input")
	ruleStepName      = rules.New(rules.Steps, "step-name", "A step name is empty or holds `\"`, `{` or `}`.", "a step name must not be empty or hold \", { or }")
	ruleDescription   = rules.New(rules.Steps, "description-required", "A static input, a step, a declared output, an entry of `[outputs]` or an entry of `[state]` has no `description`, or a blank one. The outputs a kind sets itself (`answer`, `verdict`, a decision-model step's questions) are never declared, so they carry none.", "is required")
	ruleKind          = rules.New(rules.Steps, "kind", "A step's `kind` is not one of the kinds.", "%q is not a kind; use one of %s")
	ruleKindNeeds     = rules.New(rules.Steps, "kind-needs", "A step leaves out a field its kind needs.", "%s step needs %s")
	ruleKindHasNo     = rules.New(rules.Steps, "kind-has-no", "A step sets a field its kind does not have, or outputs on a kind whose outputs are its own.", "%s step has no %s")
	ruleRunEmpty      = rules.New(rules.Steps, "run-empty", "A shell or shell-gate step's `run` is an empty list.", "is empty; %s step needs at least one command")
	ruleAcceptEmpty   = rules.New(rules.Steps, "accept-exit-empty", "A shell-gate's `accept_exit` is an empty list.", "is empty; a gate that accepts no exit code can never pass")
	ruleChoices       = rules.New(rules.Steps, "choices", "A human step's `choices` is an empty list, or holds a blank or repeated choice.", "%s")

	ruleHumanInput        = rules.New(rules.HumanInput, "human-input", "A human step sets `choices` and `input`; `input` holds a key other than `kind`, `options`, `schema`, `default` and `attachments`; or `input.kind` is unset, or not one of the kinds.", "%s")
	ruleHumanOptionsKind  = rules.New(rules.HumanInput, "human-options-kind", "`input.options` is set and `kind` is not `choice` or `multi_choice`; or `kind` is one of them and `options` is unset or a written list with no entry.", "%s")
	ruleHumanOptionsShape = rules.New(rules.HumanInput, "human-options-shape", "`input.options` is neither a list nor one reference; a written list mixes strings and tables; or an entry is neither.", "%s")
	ruleHumanOptionsRef   = rules.New(rules.HumanInput, "human-options-ref", "`input.options` references no list, by the rules of a `for_each` reference; or a list whose `items` cannot be options: a type other than `string` and `object`, `properties` with no `id`, or `id`, `label`, `description`, `group` or `selected` of another type.", "{{ %s }} %s")
	ruleHumanOption       = rules.New(rules.HumanInput, "human-option", "A written option has no `id`, or one that is blank, no string, has spaces around it, is listed twice or is `stop` in any case; its `label`, `description` or `group` is no string, or its `selected` no boolean; or a `choice` has more than one option selected.", "%s")
	ruleHumanForm         = rules.New(rules.HumanInput, "human-form", "`input.schema` is set and `kind` is not `form`; a `form` has no `schema`; `schema` is outside the form subset; or a property is named `answer`, which every human step sets.", "%s")
	ruleHumanDefault      = rules.New(rules.HumanInput, "human-default", "`input.default` is set on a `choice` or `multi_choice`, which take `selected` on their options, or does not fit the kind.", "%s")
	ruleHumanAttachments  = rules.New(rules.HumanInput, "human-attachments", "`input.attachments` holds more than 10 entries, one with no `path` or a blank one, or a key other than `path` and `label`.", "%s")
	ruleWaitUntil         = rules.New(rules.Wait, "wait-until", "A wait step has no `until`, or one that is no table; `until` holds none of the conditions, or more than one; or it holds a key that is no condition. The conditions are `file`, `command`, `signal` and `api`.", "%s")
	ruleWaitTimeout       = rules.New(rules.Wait, "wait-timeout", "A wait step's `timeout`, `retries` or `retry_delay` would fail on a shell step: `timeout` or `retry_delay` is not a duration above zero, `retries` is not from 0 to 100, or `retry_delay` is set with `retries` unset or 0.", "%s")
	ruleWaitOutputs       = rules.New(rules.Wait, "wait-outputs", "A wait step declares outputs, and its condition has none: `until.file` and `until.signal` have none.", "%s")
	ruleWaitUntilFile     = rules.New(rules.Wait, "wait-until-file", "`until.file` is neither a string nor a table, or its path is blank; or the table holds a key other than `path` and `delete_file`.", "%s")
	ruleWaitUntilCommand  = rules.New(rules.Wait, "wait-until-command", "`until.command` would fail as a shell step's `run`: it is no list of strings, is empty, or holds a blank entry. A string alone fails too: the field is a list.", "%s")
	ruleWaitUntilSignal   = rules.New(rules.Wait, "wait-until-signal", "`until.signal` is not `true`. `false` fails: a step with no signal sets another condition.", "%s")
	ruleWaitDeleteFile    = rules.New(rules.Wait, "wait-delete-file", "`until.file.delete_file` is no list, holds a value other than `on_wait_start`, `on_retry` and `on_success`, or names one twice.", "%s")
	ruleWaitUntilAPI      = rules.New(rules.Wait, "wait-until-api", "`until.api` is no table; `url` is unset or blank; `wait_status` or `fail_status` is unset; or the table holds a key other than `url`, `method`, `headers`, `body`, `poll`, `wait_status`, `fail_status`, `max_unanswered`, `done` and `fail`.", "%s")
	ruleWaitAPIRequest    = rules.New(rules.Wait, "wait-api-request", "`until.api`'s `method`, `headers` or `body` would fail on an api step: `method` is not one of the methods, or `headers` is no table of strings.", "%s")
	ruleWaitAPIPoll       = rules.New(rules.Wait, "wait-api-poll", "`until.api.poll` is no duration, or is under `1s`.", "%s")
	ruleWaitAPIStatus     = rules.New(rules.Wait, "wait-api-status", "`until.api.wait_status` or `fail_status` is no list of whole numbers from 100 to 599, names one twice, or both name the same one.", "%s")
	ruleWaitAPIUnanswered = rules.New(rules.Wait, "wait-api-unanswered", "`until.api.max_unanswered` is no whole number, or is under 1.", "%s")
	ruleWaitAPITest       = rules.New(rules.Wait, "wait-api-test", "`until.api.done` or `fail` is no table, sets neither `status` nor `json`, or holds a key other than `status`, `json` and `in`.", "%s")
	ruleWaitAPITestStatus = rules.New(rules.Wait, "wait-api-test-status", "A test's `status` is empty, or holds a number outside 100 to 599.", "%s")
	ruleWaitAPITestJSON   = rules.New(rules.Wait, "wait-api-test-json", "A test sets `json` with no `in`, or `in` with no `json`; `json` is blank; or `in` is empty, or holds a table or a list.", "%s")
	ruleMCPStepServer     = rules.New(rules.MCPServers, "mcp-step-server", "An mcp step's `server` names no `[mcp-servers.<name>]` of its file, or the step also sets `headers` or `env`.", "%s")
	ruleMCPServersName    = rules.New(rules.MCPServers, "mcp-servers-name", "An `[mcp-servers.<name>]` has an empty name, or one that holds `\"`, `{` or `}`.", "a server's name must not be empty or hold \", { or }")
	ruleMCPServersTable   = rules.New(rules.MCPServers, "mcp-servers-table", "An `[mcp-servers.<name>]` has no `url` or a blank one, or holds a key other than `url`, `headers` and `auth`; or it is no table, its `url` is no string, or its `headers` are no table of strings.", "%s")
	ruleMCPServersRefs    = rules.New(rules.MCPServers, "mcp-servers-refs", "A server's `url` or `headers` reference anything but `env` and `inputs`, or its `auth.client.id` or `auth.client.secret` anything but `env`.", "{{ %s }}: %s")
	ruleMCPServersUnused  = rules.New(rules.MCPServers, "mcp-servers-unused", "No mcp step of the file names an `[mcp-servers.<name>]` in its `server`.", "no step names the server %q")
	ruleMCPServersAuth    = rules.New(rules.MCPServers, "mcp-servers-auth", "A server's `auth` is no table; its `type` is not `oauth`; `scopes` is no list of non-blank strings; `client` is no table, has no `id` or holds another key; `issuer` is no `https` URL, or has a query or fragment; or `auth` holds another key.", "%s")
	ruleMCPServersAuthHdr = rules.New(rules.MCPServers, "mcp-servers-auth-header", "A server sets `auth` and an `Authorization` header, in any case.", "the server sets auth, which sends its own Authorization header; drop the header")
	ruleFailover          = rules.New(rules.Steps, "failover", "`failover` is not one of the failovers.", "%q is not a failover; use %s")
	ruleFailoverAgent     = rules.New(rules.Steps, "failover-agent", "A step that is not an agent or agent-gate sets `failover = \"agent\"`.", "only an agent or agent-gate step can fail over to an agent")
	ruleMaxLoopsAlone     = rules.New(rules.Loops, "max-loops-alone", "A step sets `max_loops` without `on_fail`.", "has no on_fail to cap")
	ruleMaxLoopsLow       = rules.New(rules.Loops, "max-loops-low", "`max_loops` is below 1.", "%d is below 1")
	ruleMaxRetriesLow     = rules.New(rules.Loops, "max-retries-low", "`max_retries` is below 0.", "%d is below 0")
	ruleIdleLimit         = rules.New(rules.Steps, "idle-limit", "An agent or agent-gate step's `idle_limit` is not a duration such as `30m` or `2h`, or `unlimited`.", "%q is not a duration such as 30m or 2h, or unlimited")
	ruleTimeout           = rules.New(rules.Steps, "timeout", "A shell, shell-gate or api step's `timeout` is not a duration such as `30s` or `5m`, or is zero.", "%q is not a duration above zero, such as 30s or 5m; leave it unset for no timeout")
	ruleRetriesRange      = rules.New(rules.Steps, "retries-range", "A shell, shell-gate or api step's `retries` is below 0 or above 100.", "%d is not from 0 to %d")
	ruleRetryDelay        = rules.New(rules.Steps, "retry-delay", "A shell, shell-gate or api step's `retry_delay` is not a duration such as `2s` or `1m`, or is zero.", "%q is not a duration above zero, such as 2s or 1m")
	ruleRetryAlone        = rules.New(rules.Steps, "retry-delay-alone", "A step sets `retry_delay` with `retries` unset or 0.", "there is no retry to pause before; set retries to 1 or more")
	// --set env.NAME=VALUE checks the same as the env rules, with their messages.
	ruleEnvName            = rules.New(rules.Steps, "env-name", "A name in a step's `env` is not letters, digits and `_`, or starts with a digit.", "a variable's name is letters, digits and _, not starting with a digit")
	ruleEnvReserved        = rules.New(rules.Steps, "env-reserved", "A step's `env` sets a variable looprail uses itself.", "%s is reserved; %s may not set %s, or a variable starting with %s, which looprail uses itself")
	ruleEnvNUL             = rules.New(rules.Steps, "env-nul", "A value in a step's `env` holds a NUL character.", "holds a NUL character, which no variable can hold")
	ruleMethod             = rules.New(rules.Steps, "api-method", "An api step's `method` is not one of the methods.", "%q is not a method; use one of %s")
	ruleMCPServer          = rules.New(rules.Steps, "mcp-server", "An mcp step sets none of `url`, `command` and `server`, or more than one.", "an mcp step %s")
	ruleMCPHeaders         = rules.New(rules.Steps, "mcp-headers", "An mcp step sets `headers` with `command`: headers go to a server it reaches at `url`.", "headers go with url; a server started with command gets env instead")
	ruleMCPEnv             = rules.New(rules.Steps, "mcp-env", "An mcp step sets `env` with `url`: env goes to a server it starts with `command`.", "env goes with command; a server reached at url gets headers instead")
	ruleMCPCommand         = rules.New(rules.Steps, "mcp-command", "An mcp step's `command` is an empty list, or holds an empty entry.", "is empty")
	ruleProvider           = rules.New(rules.Limits, "provider", "A decision-model limit names a provider that is neither a preset nor a `[decision-providers.<name>]` of the file.", "%s")
	ruleCommandNone        = rules.New(rules.LLMRows, "command-required", "An llm row's `command` is an empty list.", "is empty; name the harness and its arguments")
	ruleCommandEmpty       = rules.New(rules.LLMRows, "command-empty-arg", "An entry of an llm row's `command` is empty.", "is empty")
	ruleQuestionsNone      = rules.New(rules.Questions, "questions-empty", "A decision-model step's `questions` names no questions.", "names no questions")
	ruleCriteriaNone       = rules.New(rules.Questions, "choice-criteria", "A `choice` question has no criteria.", "a choice needs criteria")
	ruleCriteriaNot        = rules.New(rules.Questions, "criteria-not-choice", "A question that is not a `choice` sets `criteria`.", "only a choice has criteria")
	ruleQuestionType       = rules.New(rules.Questions, "question-type", "A question's `type` is not one of the question types.", "%q is not a question type; use %s")
	ruleScoreLevels        = rules.New(rules.Questions, "score-levels", "A `score` question has no `levels`, too few or too many.", "a score needs %d to %d levels, lowest first, and has %d")
	ruleLevelsNotScore     = rules.New(rules.Questions, "levels-not-score", "A question that is not a `score` sets `levels`.", "only a score has levels")
	ruleProbsYesNo         = rules.New(rules.Questions, "probabilities-yes-no", "A `yes-no` question sets `probabilities`.", "a yes-no question has no probabilities; only a choice or a score does")
	ruleQuestionOutput     = rules.New(rules.Questions, "question-output-name", "A question is named like an output another question sets, such as `category_confidence` beside `category`.", "%q is an output question %q sets")
	ruleQuestionsCap       = rules.New(rules.Questions, "questions-provider-cap", "A decision-model step asks more questions, or a `choice` has more criteria, than the provider of an llm row of its decision model takes.", "%s takes at most %d %s, and this has %d")
	ruleVerdict            = rules.New(rules.Types, "verdict-declared", "An agent-gate declares an output named `verdict`, which is its own.", "verdict is the gate's own output")
	ruleKindOutput         = rules.New(rules.Types, "kind-output-declared", "An api, mcp or wait step declares an output its kind sets itself: `status_code` or `body` on an api step or a wait on `until.api`, `text` on an mcp step.", "%s is %s step's own output")
	ruleOutputDefault      = rules.New(rules.Types, "output-default", "An output sets `default`.", "an output has no default")
	ruleMatchNone          = rules.New(rules.Overrides, "override-match-required", "An override has no `match`, or an empty one.", "is required")
	ruleMatchValue         = rules.New(rules.Overrides, "override-match-value", "An override's `match` holds a value that is not a string, a number or a boolean.", "must be a string, a number or true or false")
	ruleOverrideAgent      = rules.New(rules.Overrides, "override-agent-required", "An override has no `agent`.", "is required")
	ruleAgentsName         = rules.New(rules.Agents, "agents-name", "A named agent's name is empty or holds `\"`, `{` or `}`.", "a named agent's name must not be empty or hold \", { or }")
	ruleAgentsUnused       = rules.New(rules.Agents, "agents-unused", "No step of the file, or of a looprail it runs, names a named agent.", "no step names the agent %q")
	ruleAgentsLLMEmpty     = rules.New(rules.Agents, "agents-llm-empty", "A named agent has no `llm`, or an empty one.", "is required; list at least one llm")
	ruleAgentsLifetime     = rules.New(rules.Agents, "agents-lifetime-required", "A named agent's `lifetime` is missing, empty, or not `step`, `item` or `run`.", "%s")
	ruleHarnessesName      = rules.New(rules.LLMRows, "harnesses-name", "An extra harness's name is empty or holds `\"`, `{` or `}`.", "a harness's name must not be empty or hold \", { or }")
	ruleHarnessesCommand   = rules.New(rules.LLMRows, "harnesses-command", "An extra harness has no `command`, an empty one, or an empty entry in it.", "%s")
	ruleLLMHarness         = rules.New(rules.LLMRows, "llm-harness", "An llm row sets neither `provider` nor `command`.", "an llm needs provider, command or both")
	ruleLLMProvider        = rules.New(rules.LLMRows, "llm-provider", "An llm row's `provider` is not a built-in ACP harness, such as `claude`, `codex`, `grok` or `goose`, or an extra harness of the file, and the row has no `command`.", "%q is not a provider; use one of %s, a [harnesses.<name>] of the file, or set command")
	ruleLLMProviderRemoved = rules.New(rules.LLMRows, "llm-provider-removed", "An llm row names `ollama`, `openai`, `openrouter`, `openai-compatible`, `commandcode` or `goinfer`, which are no longer providers, with no `command` and no `[harnesses]` table of that name.", "%q is no longer a provider; spec 1.0.0 runs ACP harnesses only (LRP-0031); use goose, a [harnesses.<name>] of the file, or set command")
	ruleLLMFieldRemoved    = rules.New(rules.LLMRows, "llm-field-removed", "An llm row sets `endpoint` or `auth_env`, which are no longer fields.", "%s is no longer a field; spec 1.0.0 runs ACP harnesses only (LRP-0031), and a harness takes none")
	ruleAgentNameRequired  = rules.New(rules.Agents, "agent-name-required", "A step's, an override's or the operator's `agent` has no `name`.", "is required; an agent is { name = \"<agent>\" }")
	ruleAgentFieldRemoved  = rules.New(rules.Agents, "agent-field-removed", "A step's, an override's or the operator's `agent` sets `provider`, `command` or `model`, which an inline agent set and are no longer fields.", "%s is no longer a field; spec 1.0.0 removed inline agents (LRP-0031); name a named agent, as the migration guide to 1.0.0 says")
	ruleLLMClaudeFamily    = rules.New(rules.LLMRows, "llm-claude-family", "A claude-agent-acp llm row's `model` is a versioned id, `claude-<family>-<version>` or `<family>-<version>`, of a family with no alias to select: only `opus`, `sonnet` and `haiku` have one.", "%q names the Claude family %q, which has no alias; use one of %s")
	ruleLLMConfig          = rules.New(rules.LLMRows, "llm-config-value", "A value of an llm row's `config` is not a string, a number or a boolean.", "must be a string, a number or true or false")
	ruleAgentNameMissing   = rules.New(rules.Agents, "agent-name-missing", "`agent.name` names no named agent of the file or of a looprail that runs it.", "no named agent is named %q")
	ruleAgentLifetime      = rules.New(rules.Agents, "agent-lifetime-on-step", "A step's or an override's `agent` sets `lifetime`, which belongs to the named agent.", "lifetime belongs on [agents.<name>], not on a step's agent")
	ruleLifetimeCwdEnv     = rules.New(rules.Agents, "lifetime-cwd-env", "Two steps share the session of a named agent whose `lifetime` is `item` or `run`, neither needs the other, and their literal `cwd` or their `env` differ.", "steps %q and %q share the session of agent %q, but their %s differ; a session runs in one cwd and env")
	ruleAgentsRedefine     = rules.New(rules.Looprails, "agents-redefine", "A looprail a looprail step runs defines a named agent of the file, or of a looprail that runs it, with a different `llm` or `lifetime`.", "%s defines agent %q with a different llm or lifetime")
	ruleModelsRedefine     = rules.New(rules.Looprails, "decision-models-redefine", "A looprail a looprail step runs defines a decision model of the file, or of a looprail that runs it, with different `llm` rows.", "%s defines decision model %q with different llm rows")
	_                      = rules.New(rules.Overrides, "override-reusable-inline", "An override puts an inline `command` in place of a named agent whose `lifetime` is `item` or `run`.", "step %q of %s uses agent %q, whose session outlives a step; replace it with agent = { name = \"<agent>\" }")

	ruleStepProvider              = rules.New(rules.Decisions, "step-provider", "A decision-model step sets `provider`, which belongs on an llm row of a decision model.", StepProviderMsg)
	ruleDecisionModelOnlyName     = rules.New(rules.Decisions, "decision-model-only-name", "A step's `decision-model` sets anything but `name`.", "%s")
	ruleDecisionModelName         = rules.New(rules.Decisions, "decision-model-name-required", "A step's `decision-model` has no `name`, or an empty one.", "is required; name a [decision-models.<name>]")
	ruleDecisionModelMissing      = rules.New(rules.Decisions, "decision-model-name-missing", "`decision-model.name` names no decision model of the file or of a looprail that runs it.", "no decision model is named %q")
	ruleDecisionModelsName        = rules.New(rules.Decisions, "decision-models-name", "A decision model's name is empty or holds `\"`, `{` or `}`.", "a decision model's name must not be empty or hold \", { or }")
	ruleDecisionModelsLLMEmpty    = rules.New(rules.Decisions, "decision-models-llm-empty", "A decision model has no `llm`, or an empty one.", "is required; list at least one llm")
	ruleDecisionModelsProvider    = rules.New(rules.DecisionLLMs, "decision-models-llm-provider", "An llm row of a decision model has no `provider`, or names one that is neither a preset nor a `[decision-providers.<name>]` of the file.", "%s")
	ruleDecisionModelsAgent       = rules.New(rules.Decisions, "decision-models-agent-name", "A decision model and a named agent share a name, among those of the file and of the looprails that run it.", "a decision model and an agent share the name %q")
	ruleDecisionModelsUnused      = rules.New(rules.Decisions, "decision-models-unused", "No step of the file, or of a looprail it runs, names a decision model.", "no step names the decision model %q")
	ruleDecisionModelsModel       = rules.New(rules.DecisionLLMs, "decision-models-llm-model", "An llm row of a decision model has no `model`, or an empty one.", "is required; name the model as the provider names it")
	ruleDecisionEndpoint          = rules.New(rules.DecisionLLMs, "decision-endpoint", "The `endpoint` of a decision model's llm row or of a `[decision-providers.<name>]` is not an `http` or `https` URL with a host.", "%q is not an http or https URL")
	ruleDecisionProvidersName     = rules.New(rules.DecisionLLMs, "decision-providers-name", "A `[decision-providers.<name>]` has an empty name, one that holds `\"`, `{` or `}`, or the name of a preset.", "%s")
	ruleDecisionProvidersFormat   = rules.New(rules.DecisionLLMs, "decision-providers-format", "A `[decision-providers.<name>]` has no `format`, or one that is not `system-one`, `openai-decisions` or `gemini-decisions`.", "%s")
	ruleDecisionProvidersEndpoint = rules.New(rules.DecisionLLMs, "decision-providers-endpoint-required", "A `[decision-providers.<name>]` has no `endpoint`, or an empty one.", "is required; give the URL the request is sent to")
	ruleDecisionProvidersAuthEnv  = rules.New(rules.DecisionLLMs, "decision-providers-auth-env", "The `auth_env` of a `[decision-providers.<name>]` is empty or not a variable's name.", "%q is not a variable's name; use letters, digits and _, not starting with a digit")
	ruleDecisionProvidersUnused   = rules.New(rules.DecisionLLMs, "decision-providers-unused", "No llm row of a decision model of the file names a `[decision-providers.<name>]`.", "no llm row names the decision provider %q")

	ruleNoSuchStep  = rules.New(rules.Loops, "no-such-step", "`needs`, `on_fail` or a reference names a step that does not exist.", "no step is named %q")
	ruleNeedsSelf   = rules.New(rules.Loops, "needs-self", "A step lists itself in `needs`.", "a step cannot need itself")
	ruleNeedsTwice  = rules.New(rules.Loops, "needs-twice", "A step lists a step twice in `needs`.", "%q is listed twice")
	ruleNeedsCycle  = rules.New(rules.Loops, "needs-cycle", "The `needs` form a cycle.", "the needs form a cycle: %s")
	ruleOnFailAside = rules.New(rules.Loops, "on-fail-unrelated", "`on_fail` names a step neither upstream nor downstream of this one.", "%q is neither upstream nor downstream of this step through needs")
	ruleOnFailAhead = rules.New(rules.Loops, "on-fail-ahead", "`on_fail` names a step downstream of a step that is not a gate, or of a gate with `for_each`.", "%q is downstream of this step; only a gate without for_each may send its rejection ahead")
	ruleAheadLoops  = rules.New(rules.Loops, "ahead-max-loops", "A gate sends its rejection ahead without `max_loops`.", "must be set, because on_fail sends this gate's rejection ahead to %q")
	ruleBrief       = rules.New(rules.Briefs, "brief-read", "A brief cannot be read.", "%v")

	ruleScriptSource   = rules.New(rules.Scripts, "script-source", "A script step sets neither or both of `script` and `file`, sets a blank `script`, names a `file` that cannot be read, or its builtin runtime rejects its script.", "%s")
	ruleScriptRuntime  = rules.New(rules.Scripts, "script-runtime", "A script step's `runtime` names neither a `[runtimes.<name>]` of the file nor a builtin runtime looprail provides.", "%q is neither a [runtimes.<name>] of this file nor a builtin runtime; %s")
	ruleScriptInput    = rules.New(rules.Scripts, "script-input", "A script step's `input` references `env`, an unknown name, or a step it does not need.", "%s")
	ruleRuntimesName   = rules.New(rules.Scripts, "runtimes-name", "A runtime's name is empty or holds `\"`, `{` or `}`, or is the name of a builtin runtime.", "%s")
	ruleRuntimesTable  = rules.New(rules.Scripts, "runtimes-table", "A `[runtimes.<name>]` has no `command`, holds another key, or its `command` is no list of strings with a non-blank first string.", "%s")
	ruleRuntimesUnused = rules.New(rules.Scripts, "runtimes-unused", "No script step of the file names a `[runtimes.<name>]`.", "no script step names the runtime %q")

	ruleWhenNotBool    = rules.New(rules.When, "when-not-bool", "`when` is known not to be true or false.", "is not a true or false expression")
	ruleWhenOperand    = rules.New(rules.When, "when-operand", "`!`, `&&` or `||` has an operand known not to be true or false.", "%s needs true or false, not %s")
	ruleWhenTypes      = rules.New(rules.When, "when-compare-types", "`==` or `!=` compares two values whose types are known and differ.", "%s compares %s with %s")
	ruleWhenEnum       = rules.New(rules.When, "when-enum-value", "A value whose schema has `enum` or `const` is compared with a string that is not one of them.", "%q is not one of the values of %s (%s)")
	ruleForEachSingle  = rules.New(rules.ForEach, "for-each-single", "`for_each` is not one reference.", "must be one reference to a list, such as {{ steps.review.outputs.findings }}")
	ruleForEachList    = rules.New(rules.ForEach, "for-each-not-list", "`for_each` references something that is not an array.", "{{ %s }} is not an array")
	ruleEachOutside    = rules.New(rules.ForEach, "each-outside", "A step without `for_each` references `each`.", "each is only valid in a step with for_each")
	ruleNamespace      = rules.New(rules.References, "namespace", "A reference starts with something other than `inputs`, `steps`, `state`, `each`, `env` or `outputs`.", "%q is not a namespace; use inputs, steps, state, each or env")
	ruleOutputsPlace   = rules.New(rules.References, "outputs-ref-place", "An `outputs` reference sits anywhere but a value of a step's `state_update`.", "outputs may only be referenced in a step's state_update; reference a step's output as steps.<name>.outputs.<output>")
	ruleEnvPlace       = rules.New(rules.References, "env-ref-place", "An `env` reference sits outside the request fields of an api or mcp step, of `until.api` and of a server: `url`, `headers`, `body`, `command`, `arguments`, and a server's `auth.client.id` and `secret`.", "env may only be referenced in the url, headers, body, command or arguments of an api or mcp step, the url, headers or body of until.api, or a server's url, headers or client, where its value is hidden from what the step writes")
	ruleEnvForm        = rules.New(rules.References, "env-ref-form", "An env reference is not `env.<NAME>`, with a variable's name.", "write a variable as env.<NAME>: letters, digits and _, not starting with a digit")
	ruleInputForm      = rules.New(rules.References, "input-ref-form", "An input reference is not `inputs.<name>`.", "write an input as inputs.<name>")
	ruleNoSuchInput    = rules.New(rules.References, "no-such-input", "A reference names an input the file does not declare.", "no input is named %q")
	ruleStepRefForm    = rules.New(rules.References, "step-ref-form", "A step reference names only the step.", "write a step reference as steps.<name>.outputs.<output>, or .status, .loops or .accepted")
	ruleUnreachable    = rules.New(rules.References, "unreachable", "A reference names a step this one does not reach through `needs`.", "step %q is not reachable through needs, so it may not have run")
	ruleStepFieldParts = rules.New(rules.References, "step-field-parts", "A reference goes past a step's `status`, `loops` or `accepted`.", "%s has no fields")
	ruleStepField      = rules.New(rules.References, "step-field", "A reference names a step field other than `outputs`, `status`, `loops` or `accepted`.", "%q is not a step field; use outputs, status, loops or accepted")
	ruleForEachOutputs = rules.New(rules.ForEach, "for-each-outputs", "A reference names one output of a for_each step, whose outputs are a list.", "step %q has for_each, so its outputs are a list of entries; iterate them with for_each")
	ruleOutputForm     = rules.New(rules.References, "output-ref-form", "A reference to a step's outputs does not name exactly one output.", "name one output: steps.%s.outputs.<output>")
	ruleStateForm      = rules.New(rules.References, "state-ref-form", "A state reference is not `state.<name>`: `state` on its own, or a reference past the entry.", "write a value of the state as state.<name>")
	ruleNoSuchState    = rules.New(rules.References, "no-such-state", "A reference names a state entry the file's `[state]` does not declare.", "no state is named %q")
	ruleNoSuchOutput   = rules.New(rules.References, "no-such-output", "A reference names an output the step does not have.", "step %q has no output %q (it has %s)")
	ruleEachFieldParts = rules.New(rules.ForEach, "each-field-parts", "A reference goes past an item field that has no fields.", "each.%s is %s, which has no fields")
	ruleNoSuchItem     = rules.New(rules.ForEach, "no-such-item-field", "A reference names an item field the items are known not to have.", "the items have no field %q (they have %s)")

	ruleSchemaRequired   = rules.New(rules.Types, "schema-required", "An input, an output or a state entry has no `schema`.", "is required; declare the value as a JSON Schema, such as schema = { type = \"string\" }")
	ruleDeclFieldRemoved = rules.New(rules.Types, "decl-field-removed", "A declaration sets `type`, `values`, `min`, `max`, `min_length`, `max_length` or `items`, which spec 1.0.0 moved into `schema`.", "%s is no longer a field; spec 1.0.0 moved it into schema (LRP-0031), as the migration guide to 1.0.0 says")
	// The messages of the rules below are the schema package's, which finds each
	// keyword and place.
	ruleSchemaTable       = rules.New(rules.Types, schema.RuleTable, "A `schema` is not a table, or a keyword that holds a schema holds a value that is neither a table nor `true` or `false`.", "%s")
	ruleSchemaDraft       = rules.New(rules.Types, schema.RuleDraft, "A schema's `$schema` is not the 2020-12 draft.", "%s")
	ruleSchemaUnknown     = rules.New(rules.Types, schema.RuleUnknownKeyword, "A schema has a key that is not a JSON Schema keyword, such as a misspelt one.", "%s")
	ruleSchemaBanned      = rules.New(rules.Types, schema.RuleBannedKeyword, "A schema has a keyword looprail does not allow: `$ref` and the other keywords that resolve or fetch, `default`, a `description` at the top, `format` and the content keywords.", "%s")
	ruleSchemaType        = rules.New(rules.Types, schema.RuleType, "A schema's `type` names something other than `string`, `integer`, `number`, `boolean`, `array` and `object`, or lists a type twice.", "%s")
	ruleSchemaNull        = rules.New(rules.Types, schema.RuleNull, "A schema takes `null`: as a type, or as an `enum` or `const` value.", "%s")
	ruleSchemaValue       = rules.New(rules.Types, schema.RuleKeywordValue, "A keyword holds a value the 2020-12 meta-schema does not allow, such as a negative `minLength` or a `required` that is not a list of strings.", "%s")
	ruleSchemaKeywordType = rules.New(rules.Types, schema.RuleKeywordType, "A keyword applies only to a type the schema's own `type` excludes, such as `minLength` with `type = \"integer\"`.", "%s")
	ruleSchemaPattern     = rules.New(rules.Types, schema.RulePattern, "A `pattern` or a name of `patternProperties` is not an RE2 regular expression.", "%s")
	ruleBoundOrder        = rules.New(rules.Types, schema.RuleBoundOrder, "A schema's lower bound exceeds its upper bound: `minimum` and `maximum`, `minLength` and `maxLength`, `minItems` and `maxItems`, `minContains` and `maxContains`, `minProperties` and `maxProperties`.", "%s")
	ruleEnumValues        = rules.New(rules.Types, schema.RuleEnumValues, "A schema's `enum` is empty.", "%s")
	ruleDefault           = rules.New(rules.Inputs, "default", "The `default` of an input or a state entry does not pass its `schema`.", "%v")

	ruleLimitNone = rules.New(rules.Limits, "limit-required", "A limit has no `max_parallel`.", "is required")
	ruleLimitLow  = rules.New(rules.Limits, "limit-low", "A limit's `max_parallel` is below 1.", "%d is below 1")

	ruleRunPath     = rules.New(rules.Looprails, "looprail-path", "A looprail step's looprail path cannot be made absolute.", "%v")
	ruleRunSelf     = rules.New(rules.Looprails, "looprail-self", "A looprail step runs the file it is in, directly or through other looprails.", "%s runs itself%s")
	ruleRunInvalid  = rules.New(rules.Looprails, "looprail-invalid", "The looprail a looprail step names does not load.", "%s is not valid:\n%v")
	ruleRunNested   = rules.New(rules.Looprails, "looprail-nested", "A looprail step of the looprail a looprail step names fails.", "%s:\n%v")
	ruleRunNoAgents = rules.New(rules.Looprails, "looprail-override-no-agent", "A looprail step has overrides, but its looprail has no agent or agent-gate step.", "%s has no agent or agent-gate step for an override to replace")
	ruleOutputFrom  = rules.New(rules.Looprails, "looprail-output-from", "An entry of `[outputs]` has no `from`, or one that is not one reference to a step's outputs or to the state.", "must be one reference to a step's outputs or to the state, such as {{ steps.build.outputs.path }} or {{ state.errors }}")

	ruleStateDefaultRequired = rules.New(rules.State, "state-default-required", "A `[state]` entry has no `default`, and its `schema` has no empty value for the run to start from: its `type` is not exactly one type, or the empty value of its type fails the schema, as with an `enum` or a `minLength` of 1.", "is required; this schema has no empty value for the run to start from")
	ruleStateNameTaken       = rules.New(rules.State, "state-name-taken", "A `[state]` entry is named like an input or a step.", "%q is also the name of %s")

	ruleStateUpdateKey         = rules.New(rules.State, "state-update-key", "A step's `state_update` sets a key other than `set` and `append`.", "%q is not a state_update key; use set or append")
	ruleStateUpdateEmpty       = rules.New(rules.State, "state-update-empty", "A step's `state_update` sets neither `set` nor `append`, or sets an empty `set`, an empty `append` or an empty entry of `append`.", "%s")
	ruleStateUpdateState       = rules.New(rules.StateNames, "state-update-state", "A `state_update` names a state the file's `[state]` does not declare.", "no state is named %q; %s")
	ruleStateUpdateValue       = rules.New(rules.StateNames, "state-update-value", "A value of `state_update` is not one `{{ outputs.<output> }}` reference, with nothing around it.", "must be one reference to an output of this step, such as {{ outputs.<output> }}")
	ruleStateUpdateForEach     = rules.New(rules.StateNames, "state-update-for-each", "A step with `for_each` sets `state_update.set`.", "a step with for_each would set the value once per item, each replacing the last; use append")
	ruleStateUpdateType        = rules.New(rules.StateTypes, "state-update-type", "A `state_update` puts an output into a state of another type, with `set` or as the list `append` joins, or the items of a list output, or a field the state's items declare, have another type than the state's.", "%s is %s, and %s is %s; they need the same type")
	ruleStateUpdateAppend      = rules.New(rules.StateNames, "state-update-append", "`state_update.append` names a state that is not a `list`.", "%s is %s, and only a list takes append")
	ruleStateUpdateAppendItems = rules.New(rules.StateTypes, "state-update-append-items", "`state_update.append` adds an output that is not a `list` to a state whose list declares `items`.", "%s is %s, but %s holds objects with items, and no output is an object")
	ruleStateUpdateItemField   = rules.New(rules.StateTypes, "state-update-item-field", "A `state_update` puts a list output whose `items` lack a field the state's `items` declare.", "the items of %s have no field %q, which the items of %s have")
	ruleStateUpdateEnum        = rules.New(rules.StateTypes, "state-update-enum", "A `state_update` puts an enum output, or an enum field of its items, where the state's enum lacks one of its values.", "%s may be %q, which is not one of the values of %s (%s)")

	ruleOperatorAgent       = rules.New(rules.Operator, "operator-agent-required", "`[operator]` has no `agent`.", "is required; the operator runs on a named agent, { name = \"<agent>\" }")
	ruleOperatorStuckAfter  = rules.New(rules.Operator, "operator-stuck-after", "The operator's `stuck_after` is not a duration above zero, such as `30m` or `2h`.", "%q is not a duration above zero, such as 30m or 2h")
	ruleOperatorStatusEvery = rules.New(rules.Operator, "operator-status-every", "The operator's `status_every` is neither `\"off\"` nor a duration above zero, such as `10m` or `1h`.", "%q is neither \"off\" nor a duration above zero, such as 10m or 1h")
	ruleOperatorBudgetLow   = rules.New(rules.Operator, "operator-budget-low", "A field of `[operator.budget]` is below 1.", "%d is below 1")
)

func at(field string, r *rules.Rule, args ...any) FieldError {
	return FieldError{Field: field, Msg: r.Msg(args...), Rule: r.ID}
}

func atErr(field, prefix string, err error) FieldError {
	fe := FieldError{Field: field, Msg: prefix + err.Error()}
	if r := rules.Of(err); r != nil {
		fe.Rule = r.ID
	}
	return fe
}

func article(name string) string {
	if name != "" && strings.ContainsRune("aeiou", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}

// schemaRules are the rules a schema's problems break, by the id the schema
// package reports them with.
var schemaRules = map[string]*rules.Rule{
	schema.RuleTable:          ruleSchemaTable,
	schema.RuleDraft:          ruleSchemaDraft,
	schema.RuleUnknownKeyword: ruleSchemaUnknown,
	schema.RuleBannedKeyword:  ruleSchemaBanned,
	schema.RuleType:           ruleSchemaType,
	schema.RuleNull:           ruleSchemaNull,
	schema.RuleKeywordValue:   ruleSchemaValue,
	schema.RuleKeywordType:    ruleSchemaKeywordType,
	schema.RulePattern:        ruleSchemaPattern,
	schema.RuleBoundOrder:     ruleBoundOrder,
	schema.RuleEnumValues:     ruleEnumValues,
}
