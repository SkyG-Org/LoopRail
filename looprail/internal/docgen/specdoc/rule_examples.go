package specdoc

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

var examples = slices.Concat(sectionExamples, ruleOnlyExamples, humanRuleExamples, waitExamples, signalExamples, waitAPIExamples, mcpServerExamples, scriptExamples, agentRuleExamples, decisionRuleExamples, operatorRuleExamples, attemptRuleExamples, stateExamples, stateUpdateExamples, tmpdirExamples)

// exNextMinor is the spec version just above the one this looprail reads.
var exNextMinor = spec.SpecVersion{Major: spec.Current().Major, Minor: spec.Current().Minor + 1}.String()

const (
	exSpec  = "[metadata]\nspec_version = \"1.0.0\"\n"
	exTop   = "\n" + exSpec + "name = \"x\"\n"
	exNoVer = "\n[metadata]\nname = \"x\"\n"
	exShell = "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
	exBase  = exTop + exShell
	exChild = exSpec + "name = \"child\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
	exRun   = "\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n"
	exEach  = "\n[[step.plan]]\nkind = \"shell\"\ndescription = \"Runs plan.\"\nrun = [\"true\"]\n\n[step.plan.outputs]\nchanges = {\n  description = \"The changes.\",\n  schema = {\n    type = \"array\",\n    items = { type = \"object\", required = [\"hard\"], properties = { hard = { type = \"boolean\" } } }\n  }\n}\n" + exRun + "needs = [\"plan\"]\nfor_each = \"{{ steps.plan.outputs.changes }}\"\n"
	exCode  = "\n[[step.code]]\nkind = \"agent\"\ndescription = \"Codes.\"\nbrief = \"brief.md\"\n"
	exNamed = exCode + "agent = {\n  name = \"coder\"\n}\n"
	exCoder = "\n[agents.coder]\nlifetime = \"step\"\n\n[[agents.coder.llm]]\nprovider = \"claude\"\nmodel = \"opus\"\n"
	exItem  = "\n[agents.coder]\nlifetime = \"item\"\n\n[[agents.coder.llm]]\nprovider = \"claude\"\n"
	exLLM   = exTop + exNamed + "\n[agents.coder]\nlifetime = \"step\"\n\n[[agents.coder.llm]]\n"
)

const (
	exTriage     = "\n[[decision-models.triage.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-1.14.0\"\n"
	exDecide     = "\n[[step.d]]\nkind = \"decision-model\"\ndescription = \"Decides.\"\nstate = \"s\"\n"
	exUses       = exDecide + "decision-model = {\n  name = \"triage\"\n}\n"
	exYesNo      = "\n[step.d.questions.ok]\ntype = \"yes-no\"\n"
	exDecision   = exTop + exUses + exYesNo
	exDecision11 = "\n[metadata]\nspec_version = \"1.1.0\"\nname = \"x\"\n" + exUses + exYesNo
	exLocalRow   = "\n[[decision-models.triage.llm]]\nprovider = \"local\"\nmodel = \"jev-latest\"\n"
	exLocal      = "\n[decision-providers.local]\nformat = \"system-one\"\nendpoint = \"http://localhost:8080/v1/systemone\"\n"
)

var exBrief = map[string]string{"brief.md": "Do it.\n"}

// decisionRuleExamples break the rules of decision models and of the
// questions asked of them.
var decisionRuleExamples = []example{
	{Name: "step-provider", Rule: "step-provider", TOML: exTop + exUses + "provider = \"typesafe\"\n" + exYesNo + exTriage, Err: "step.d.provider: a step has no provider; list it under [decision-models.<name>]", SchemaRejects: true},
	{Name: "decision-model-provider", Rule: "decision-model-only-name", TOML: exTop + exDecide + "decision-model = {\n  name = \"triage\",\n  provider = \"typesafe\"\n}\n" + exYesNo + exTriage, Err: "step.d.decision-model.provider: provider belongs on [[decision-models.<name>.llm]]", SchemaRejects: true},
	{Name: "decision-model-model", Rule: "decision-model-only-name", TOML: exTop + exDecide + "decision-model = {\n  name = \"triage\",\n  model = \"jev-1.14.0\"\n}\n" + exYesNo + exTriage, Err: "step.d.decision-model.model: model belongs on [[decision-models.<name>.llm]]", SchemaRejects: true},
	{Name: "decision-model-other-field", Rule: "decision-model-only-name", TOML: exTop + exDecide + "decision-model = {\n  name = \"triage\",\n  lifetime = \"run\"\n}\n" + exYesNo + exTriage, Err: "step.d.decision-model.lifetime: a step's decision-model has only name", SchemaRejects: true},
	{Name: "decision-model-name-required", Rule: "decision-model-name-required", TOML: exTop + exDecide + "decision-model = {}\n" + exYesNo, Err: "step.d.decision-model.name: is required", SchemaRejects: true},
	{Name: "decision-model-name-missing", Rule: "decision-model-name-missing", TOML: exDecision, Err: `step.d.decision-model.name: no decision model is named "triage"`},
	{Name: "decision-models-name", Rule: "decision-models-name", TOML: exTop + exDecide + "decision-model = {\n  name = \"a{\"\n}\n" + exYesNo + "\n[[decision-models.\"a{\".llm]]\nprovider = \"typesafe\"\nmodel = \"jev-1.14.0\"\n", Err: "a decision model's name must not be empty or hold", SchemaRejects: true},
	{Name: "decision-models-llm-empty", Rule: "decision-models-llm-empty", TOML: exDecision + "\n[decision-models.triage]\n", Err: "decision-models.triage.llm: is required", SchemaRejects: true},
	{Name: "decision-models-llm-no-provider", Rule: "decision-models-llm-provider", TOML: exDecision + "\n[[decision-models.triage.llm]]\nmodel = \"jev-1.14.0\"\n", Err: "decision-models.triage.llm[0].provider: is required; use one of typesafe", SchemaRejects: true},
	{Name: "decision-models-llm-provider", Rule: "decision-models-llm-provider", TOML: exDecision + "\n[[decision-models.triage.llm]]\nprovider = \"gpt\"\nmodel = \"m\"\n", Err: `decision-models.triage.llm[0].provider: "gpt" is not a provider; use one of typesafe, commandcode, opencode, openrouter, openai, google, or a [decision-providers.<name>] of the file`},
	{Name: "decision-models-agent-name", Rule: "decision-models-agent-name", TOML: exDecision + exTriage + exCode + "agent = {\n  name = \"triage\"\n}\n\n[agents.triage]\nlifetime = \"step\"\n\n[[agents.triage.llm]]\nprovider = \"claude\"\n", Files: exBrief, Err: `decision-models.triage: a decision model and an agent share the name "triage"`},
	{Name: "decision-models-unused", Rule: "decision-models-unused", TOML: exBase + exTriage, Err: `decision-models.triage: no step names the decision model "triage"`},
	{Name: "decision-models-redefine", Rule: "decision-models-redefine", TOML: exTop + exRun + exTriage, Files: map[string]string{"child.toml": exSpec + "name = \"child\"\n" + exUses + exYesNo + "\n[[decision-models.triage.llm]]\nprovider = \"typesafe\"\nmodel = \"jev-1.13.0\"\n"}, Err: `step.c.looprail: child.toml defines decision model "triage" with different llm rows`},
	{Name: "decision-models-llm-model", Rule: "decision-models-llm-model", TOML: exDecision + "\n[[decision-models.triage.llm]]\nprovider = \"typesafe\"\n", Err: "decision-models.triage.llm[0].model: is required; name the model as the provider names it", SchemaRejects: true},
	{Name: "decision-models-llm-jev", Rule: "decision-models-llm-provider", TOML: exDecision + "\n[[decision-models.triage.llm]]\nprovider = \"jev\"\nmodel = \"jev-latest\"\n", Err: `decision-models.triage.llm[0].provider: "jev" is "typesafe" since spec 1.1.0 (LRP-0036), as the migration guide to 1.1.0 says`},
	{Name: "decision-endpoint", Rule: "decision-endpoint", TOML: exDecision11 + exTriage + "endpoint = \"ftp://example.com/decisions\"\n", Err: `decision-models.triage.llm[0].endpoint: "ftp://example.com/decisions" is not an http or https URL`, SchemaRejects: true},
	{Name: "decision-providers-name", Rule: "decision-providers-name", TOML: exDecision11 + exTriage + "\n[decision-providers.openai]\nformat = \"system-one\"\nendpoint = \"http://localhost:8080/v1/systemone\"\n", Err: `decision-providers.openai: "openai" is a preset; give the decision provider another name`, SchemaRejects: true},
	{Name: "decision-providers-format", Rule: "decision-providers-format", TOML: exDecision11 + exLocalRow + "\n[decision-providers.local]\nformat = \"anthropic\"\nendpoint = \"http://localhost:8080/v1/systemone\"\n", Err: `decision-providers.local.format: "anthropic" is not a format; use one of system-one, openai-decisions, gemini-decisions`, SchemaRejects: true},
	{Name: "decision-providers-endpoint-required", Rule: "decision-providers-endpoint-required", TOML: exDecision11 + exLocalRow + "\n[decision-providers.local]\nformat = \"system-one\"\n", Err: "decision-providers.local.endpoint: is required; give the URL the request is sent to", SchemaRejects: true},
	{Name: "decision-providers-auth-env", Rule: "decision-providers-auth-env", TOML: exDecision11 + exLocalRow + exLocal + "auth_env = \"LOCAL-KEY\"\n", Err: `decision-providers.local.auth_env: "LOCAL-KEY" is not a variable's name`, SchemaRejects: true},
	{Name: "decision-providers-unused", Rule: "decision-providers-unused", TOML: exDecision11 + exTriage + exLocal, Err: `decision-providers.local: no llm row names the decision provider "local"`},
	{Name: "questions-provider-cap", Rule: "questions-provider-cap", TOML: exTop + exUses + "\n[step.d.questions.kind]\ntype = \"choice\"\ncriteria = " + manyCriteria(256) + "\n" + exTriage, Err: "step.d.questions.kind.criteria: typesafe takes at most 255 criteria, and this has 256"},
	{Name: "score-levels", Rule: "score-levels", TOML: exTop + exUses + exTriage + "\n[step.d.questions.risk]\ntype = \"score\"\n", Err: "step.d.questions.risk.levels: a score needs 2 to 10 levels, lowest first, and has 0", SchemaRejects: true},
	{Name: "score-one-level", Rule: "score-levels", TOML: exTop + exUses + exTriage + "\n[step.d.questions.risk]\ntype = \"score\"\nlevels = [\"low\"]\n", Err: "a score needs 2 to 10 levels, lowest first, and has 1", SchemaRejects: true},
	{Name: "levels-not-score", Rule: "levels-not-score", TOML: exDecision + "levels = [\"no\", \"yes\"]\n" + exTriage, Err: "step.d.questions.ok.levels: only a score has levels", SchemaRejects: true},
	{Name: "probabilities-yes-no", Rule: "probabilities-yes-no", TOML: exDecision + "probabilities = true\n" + exTriage, Err: "step.d.questions.ok.probabilities: a yes-no question has no probabilities", SchemaRejects: true},
	{Name: "question-output-name", Rule: "question-output-name", TOML: exTop + exUses + exTriage + "\n[step.d.questions.category]\ntype = \"choice\"\ncriteria = {\n  bug = \"A bug.\"\n}\n\n[step.d.questions.category_confidence]\ntype = \"yes-no\"\n", Err: `step.d.questions.category_confidence: "category_confidence" is an output question "category" sets`},
}

// agentRuleExamples break the rules of named agents.
var agentRuleExamples = []example{
	{Name: "agents-name", Rule: "agents-name", TOML: exTop + exCode + "agent = {\n  name = \"a{\"\n}\n\n[agents.\"a{\"]\nlifetime = \"step\"\n\n[[agents.\"a{\".llm]]\nprovider = \"claude\"\n", Files: exBrief, Err: "a named agent's name must not be empty or hold", SchemaRejects: true},
	{Name: "agents-unused", Rule: "agents-unused", TOML: exBase + exCoder, Err: `agents.coder: no step names the agent "coder"`},
	{Name: "agents-llm-empty", Rule: "agents-llm-empty", TOML: exTop + exNamed + "\n[agents.coder]\nlifetime = \"step\"\n", Files: exBrief, Err: "agents.coder.llm: is required", SchemaRejects: true},
	{Name: "agents-lifetime-required", Rule: "agents-lifetime-required", TOML: exTop + exNamed + "\n[agents.coder]\nlifetime = \"forever\"\n\n[[agents.coder.llm]]\nprovider = \"claude\"\n", Files: exBrief, Err: `agents.coder.lifetime: "forever" is not a lifetime; use step, item or run`, SchemaRejects: true},
	{Name: "harnesses-name", Rule: "harnesses-name", TOML: exBase + "\n[harnesses.\"a{\"]\ncommand = [\"amp-acp\"]\n", Err: "a harness's name must not be empty or hold", SchemaRejects: true},
	{Name: "harnesses-command", Rule: "harnesses-command", TOML: exBase + "\n[harnesses.amp]\ncommand = []\n", Err: "harnesses.amp.command: is required", SchemaRejects: true},
	{Name: "llm-harness", Rule: "llm-harness", TOML: exLLM + "model = \"opus\"\n", Files: exBrief, Err: "agents.coder.llm[0]: an llm needs provider, command or both", SchemaRejects: true},
	{Name: "llm-provider", Rule: "llm-provider", TOML: exLLM + "provider = \"acme\"\n", Files: exBrief, Err: `agents.coder.llm[0].provider: "acme" is not a provider`},
	{Name: "llm-provider-removed", Rule: "llm-provider-removed", TOML: exLLM + "provider = \"ollama\"\nmodel = \"gemma4\"\n", Files: exBrief, Err: `agents.coder.llm[0].provider: "ollama" is no longer a provider; spec 1.0.0 runs ACP harnesses only (LRP-0031)`},
	{Name: "llm-field-removed", Rule: "llm-field-removed", TOML: exLLM + "provider = \"claude\"\nendpoint = \"https://api.anthropic.com\"\n", Files: exBrief, Err: "agents.coder.llm[0].endpoint: endpoint is no longer a field; spec 1.0.0 runs ACP harnesses only (LRP-0031), and a harness takes none", SchemaRejects: true},
	{Name: "llm-auth-env-removed", Rule: "llm-field-removed", TOML: exLLM + "provider = \"goose\"\nauth_env = \"OPENROUTER_API_KEY\"\n", Files: exBrief, Err: "agents.coder.llm[0].auth_env: auth_env is no longer a field; spec 1.0.0 runs ACP harnesses only (LRP-0031), and a harness takes none", SchemaRejects: true},
	{Name: "agent-name-required", Rule: "agent-name-required", TOML: exTop + exCode + "agent = {}\n", Files: exBrief, Err: `step.code.agent.name: is required; an agent is { name = "<agent>" }`, SchemaRejects: true},
	{Name: "agent-provider-removed", Rule: "agent-field-removed", TOML: exTop + exCode + "agent = {\n  provider = \"claude\"\n}\n", Files: exBrief, Err: "step.code.agent.provider: provider is no longer a field; spec 1.0.0 removed inline agents (LRP-0031); name a named agent, as the migration guide to 1.0.0 says", SchemaRejects: true},
	{Name: "agent-command-removed", Rule: "agent-field-removed", TOML: exTop + exCode + "agent = {\n  command = [\"claude-agent-acp\"],\n  model = \"opus\"\n}\n", Files: exBrief, Err: "step.code.agent.command: command is no longer a field; spec 1.0.0 removed inline agents (LRP-0031)", SchemaRejects: true},
	{Name: "llm-claude-family", Rule: "llm-claude-family", TOML: exLLM + "provider = \"claude\"\nmodel = \"claude-foo-1-0\"\n", Files: exBrief, Err: `agents.coder.llm[0].model: "claude-foo-1-0" names the Claude family "foo", which has no alias; use one of opus, sonnet, haiku`},
	{Name: "llm-config-value", Rule: "llm-config-value", TOML: exLLM + "provider = \"codex\"\nconfig = {\n  effort = {\n    level = \"high\"\n  }\n}\n", Files: exBrief, Err: "agents.coder.llm[0].config.effort: must be a string, a number or true or false", SchemaRejects: true},
	{Name: "agent-name-missing", Rule: "agent-name-missing", TOML: exTop + exNamed, Files: exBrief, Err: `step.code.agent.name: no named agent is named "coder"`},
	{Name: "agent-lifetime-on-step", Rule: "agent-lifetime-on-step", TOML: exTop + exCode + "agent = {\n  name = \"coder\",\n  lifetime = \"run\"\n}\n" + exCoder, Files: exBrief, Err: "step.code.agent.lifetime: lifetime belongs on [agents.<name>]", SchemaRejects: true},
	{Name: "lifetime-cwd-env", Rule: "lifetime-cwd-env", TOML: exTop + exNamed + "\n[[step.docs]]\nkind = \"agent\"\ndescription = \"Writes the docs.\"\nbrief = \"brief.md\"\nagent = {\n  name = \"coder\"\n}\ncwd = \"docs\"\n" + exItem, Files: exBrief, Err: `step.docs.cwd: steps "code" and "docs" share the session of agent "coder", but their cwd differ`},
	{Name: "agents-redefine", Rule: "agents-redefine", TOML: exTop + exNamed + exRun + exItem, Files: map[string]string{"brief.md": "Do it.\n", "child.toml": exSpec + "name = \"child\"\n" + exNamed + exCoder}, Err: `step.c.looprail: child.toml defines agent "coder" with a different llm or lifetime`},
}

const (
	exOpTop   = "\n[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n" + exShell
	exOp      = exOpTop + "\n[operator]\n"
	exOpAgent = exOp + "agent = {\n  name = \"watcher\"\n}\n"
	exWatcher = "\n[agents.watcher]\nlifetime = \"step\"\n\n[[agents.watcher.llm]]\nprovider = \"claude\"\n"
	// exOpStatus is exOpAgent at the spec version status_every entered in.
	exOpStatus = "\n[metadata]\nspec_version = \"1.1.2\"\nname = \"x\"\n" + exShell + "\n[operator]\nagent = {\n  name = \"watcher\"\n}\n"
)

// operatorRuleExamples break the rules of the [operator] table, and the
// rules of a step's agent and brief where the operator's break them.
var operatorRuleExamples = []example{
	{Name: "operator-agent-required", Rule: "operator-agent-required", TOML: exOp + "stuck_after = \"30m\"\n", Err: "operator.agent: is required; the operator runs on a named agent", SchemaRejects: true},
	{Name: "operator-agent-name-required", Rule: "agent-name-required", TOML: exOp + "agent = {}\n", Err: "operator.agent.name: is required", SchemaRejects: true},
	{Name: "operator-agent-field-removed", Rule: "agent-field-removed", TOML: exOp + "agent = {\n  command = [\"claude-agent-acp\"]\n}\n", Err: "operator.agent.command: command is no longer a field", SchemaRejects: true},
	{Name: "operator-agent-name-missing", Rule: "agent-name-missing", TOML: exOp + "agent = {\n  name = \"watcher\"\n}\n", Err: `operator.agent.name: no named agent is named "watcher"`},
	{Name: "operator-brief-read", Rule: "brief-read", TOML: exOpAgent + "brief = \"briefs/operator.md\"\n" + exWatcher, Err: "operator.brief: open briefs/operator.md: " + systemError},
	{Name: "operator-stuck-after", Rule: "operator-stuck-after", TOML: exOpAgent + "stuck_after = \"0s\"\n" + exWatcher, Err: `operator.stuck_after: "0s" is not a duration above zero, such as 30m or 2h`},
	{Name: "operator-stuck-after-unlimited", Rule: "operator-stuck-after", TOML: exOpAgent + "stuck_after = \"unlimited\"\n" + exWatcher, Err: `operator.stuck_after: "unlimited" is not a duration above zero`, SchemaRejects: true},
	{Name: "operator-status-every", Rule: "operator-status-every", TOML: exOpStatus + "status_every = \"0s\"\n" + exWatcher, Err: `operator.status_every: "0s" is neither "off" nor a duration above zero, such as 10m or 1h`},
	{Name: "operator-status-every-word", Rule: "operator-status-every", TOML: exOpStatus + "status_every = \"soon\"\n" + exWatcher, Err: `operator.status_every: "soon" is neither "off" nor a duration above zero`, SchemaRejects: true},
	{Name: "operator-status-every-type", Rule: "toml-type", TOML: exOpStatus + "status_every = 10\n" + exWatcher, Err: "operator.status_every: line 15: is a whole number, but must be a string", SchemaRejects: true},
	{Name: "operator-budget-low", Rule: "operator-budget-low", TOML: exOpAgent + "\n[operator.budget]\nmax_turn_seconds = 0\n" + exWatcher, Err: "operator.budget.max_turn_seconds: 0 is below 1", SchemaRejects: true},
	{Name: "operator-budget-tokens-low", Rule: "operator-budget-low", TOML: exOpAgent + "\n[operator.budget]\nmax_tokens_per_investigation = -5\n" + exWatcher, Err: "operator.budget.max_tokens_per_investigation: -5 is below 1", SchemaRejects: true},
	{Name: "operator-budget-whole", Rule: "whole-number", TOML: exOpAgent + "\n[operator.budget]\nmax_turn_seconds = 2.5\n" + exWatcher, Err: "operator.budget.max_turn_seconds: line 17: 2.5 is not a whole number", SchemaRejects: true},
}

// ruleOnlyExamples break the rules no example in a section shows. The
// spec shows each under its rule, in the list of load rules.
var ruleOnlyExamples = []example{
	{Name: "file-read", Rule: "file-read", Missing: "missing.toml", Err: "open missing.toml: " + systemError},
	{Name: "toml-syntax", Rule: "toml-syntax", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"\n", Err: "line 9: expected a comma", SchemaRejects: true},
	{Name: "toml-type", Rule: "toml-type", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = \"true\"\n", Err: "run: line 9: is a string, but must be a list", SchemaRejects: true},
	{Name: "config-unknown-key", Rule: "config-unknown-key", TOML: exBase + "\n[config]\nenable_flakes = true\n", Err: `config.enable_flakes: "enable_flakes" is not a config key; use enable_nix`, SchemaRejects: true},
	{Name: "config-enable-nix-type", Rule: "toml-type", TOML: exBase + "\n[config]\nenable_nix = \"yes\"\n", Err: "config.enable_nix: line 12: is a string, but must be true or false", SchemaRejects: true},
	{Name: "metadata-required", Rule: "metadata-required", TOML: exShell, Err: "metadata: is required", SchemaRejects: true},
	{Name: "name-required", Rule: "name-required", TOML: "\n" + exSpec + exShell, Err: "metadata.name: is required", SchemaRejects: true},
	{Name: "metadata-unknown-key", Rule: "metadata-unknown-key", TOML: exTop + "version = \"1\"\n" + exShell, Err: `metadata.version: "version" is not a metadata key; use spec_version, name or description`, SchemaRejects: true},
	{Name: "spec-version-required", Rule: "spec-version-required", TOML: exNoVer + exShell, Err: `metadata.spec_version: is required; add spec_version = "` + spec.Version + `"`, SchemaRejects: true},
	{Name: "spec-version-format", Rule: "spec-version-format", TOML: exNoVer + "spec_version = \"v0.1\"\n" + exShell, Err: `metadata.spec_version: "v0.1" is not MAJOR.MINOR.PATCH, such as "` + spec.Version + `"`, SchemaRejects: true},
	{Name: "spec-too-new", Rule: "spec-too-new", TOML: exNoVer + "spec_version = \"" + exNextMinor + "\"\n" + exShell, Err: "metadata.spec_version: this file needs spec " + exNextMinor + "; this looprail supports up to " + spec.Version + ", so upgrade looprail"},
	{Name: "spec-major-old", Rule: "spec-major", TOML: exNoVer + "spec_version = \"0.10.0\"\n" + exShell, Err: "metadata.spec_version: this file is spec 0.10.0; this looprail reads 1.x. See migration 1.0.0 (get_looprail_migration)", SchemaRejects: true},
	{Name: "spec-major-new", Rule: "spec-major", TOML: exNoVer + "spec_version = \"2.0.0\"\n" + exShell, Err: "metadata.spec_version: this file is spec 2.0.0; this looprail reads 1.x, so upgrade looprail", SchemaRejects: true},
	{Name: "no-steps", Rule: "no-steps", TOML: exTop, Err: "the file has no steps", SchemaRejects: true},
	{Name: "step-twice", Rule: "step-twice", TOML: exBase + exShell, Err: `step.a: two steps share the name "a"`, SchemaRejects: true},
	{Name: "json-object", Rule: "json-object", JSON: true, TOML: "\n[\"x\"]\n", Err: "the file is not a JSON object: it is an array", SchemaRejects: true},
	{Name: "json-null", Rule: "json-null", JSON: true, TOML: "\n{\"metadata\": {\"spec_version\": \"1.0.0\", \"name\": \"x\", \"description\": null}, \"step\": {\"a\": {\"kind\": \"shell\", \"run\": [\"true\"]}}}\n", Err: "metadata.description: null is not allowed", SchemaRejects: true},
	{Name: "json-number", Rule: "json-number", JSON: true, TOML: "\n{\"metadata\": {\"spec_version\": \"1.0.0\", \"name\": \"x\"}, \"step\": {\"a\": {\"kind\": \"shell\", \"description\": \"Runs a.\", \"run\": [\"true\"], \"accept_exit\": [1e999]}}}\n", Err: "step.a.accept_exit[0]: 1e999 is too large to hold", SchemaRejects: true},
	{Name: "json-shape", Rule: "json-shape", JSON: true, TOML: "\n{\"metadata\": {\"spec_version\": \"1.0.0\", \"name\": \"x\"}, \"step\": {\"a\": {\"kind\": \"shell\", \"description\": \"Runs a.\", \"run\": [\"true\"]}}} {}\n", Err: jsonError, SchemaRejects: true},
	{Name: "json-step", Rule: "json-step", JSON: true, TOML: "\n{\"metadata\": {\"spec_version\": \"1.0.0\", \"name\": \"x\"}, \"step\": [{\"kind\": \"shell\", \"run\": [\"true\"]}]}\n", Err: "step: must be an object of step name to step", SchemaRejects: true},
	{Name: "json-step-entry", Rule: "json-step-entry", JSON: true, TOML: "\n{\"metadata\": {\"spec_version\": \"1.0.0\", \"name\": \"x\"}, \"step\": {\"a\": \"shell\"}}\n", Err: "step.a: must be an object, or a list holding one object", SchemaRejects: true},
	{Name: "derived-shares-name", Rule: "derived-shares-name", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\" }\n}\n\n[inputs.derived]\ntitle = \"{{ inputs.title }}!\"\n", Err: `a static input and a derived input share the name "title"`},
	{Name: "step-name", Rule: "step-name", TOML: exTop + "\n[[step.\"a{\"]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", Err: "a step name must not be empty or hold", SchemaRejects: true},
	{Name: "kind", Rule: "kind", TOML: exTop + "\n[[step.a]]\nkind = \"bash\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n", Err: `step.a.kind: "bash" is not a kind`, SchemaRejects: true},
	{Name: "choices", Rule: "choices", TOML: exTop + "\n[[step.a]]\nkind = \"human\"\ndescription = \"Asks a.\"\nask = \"Ship it?\"\nchoices = []\n", Err: "step.a.choices: is empty", SchemaRejects: true},
	{Name: "failover", Rule: "failover", TOML: exBase + "failover = \"nobody\"\n", Err: `step.a.failover: "nobody" is not a failover`, SchemaRejects: true},
	{Name: "max-loops-low", Rule: "max-loops-low", TOML: exBase + "on_fail = \"a\"\nmax_loops = 0\n", Err: "step.a.max_loops: 0 is below 1", SchemaRejects: true},
	{Name: "max-retries-low", Rule: "max-retries-low", TOML: exBase + "max_retries = -1\n", Err: "step.a.max_retries: -1 is below 0", SchemaRejects: true},
	{Name: "whole-number", Rule: "whole-number", TOML: exBase + "on_fail = \"a\"\nmax_loops = 2.5\n", Err: "step.a.max_loops: line 11: 2.5 is not a whole number", SchemaRejects: true},
	{Name: "whole-number-range", Rule: "whole-number-range", TOML: exBase + "on_fail = \"a\"\nmax_loops = 1e300\n", Err: "step.a.max_loops: line 11: 1e+300 is not a whole number"},
	{Name: "command-required", Rule: "command-required", TOML: exLLM + "command = []\n", Files: exBrief, Err: "agents.coder.llm[0].command: is empty", SchemaRejects: true},
	{Name: "command-empty-arg", Rule: "command-empty-arg", TOML: exLLM + "command = [\"claude-agent-acp\", \"\"]\n", Files: exBrief, Err: "agents.coder.llm[0].command[1]: is empty", SchemaRejects: true},
	{Name: "env-name", Rule: "env-name", TOML: exTop + "\n[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = {\n  name = \"coder\"\n}\nbrief = \"brief.md\"\nenv = {\n  \"1A\" = \"x\"\n}\n" + exCoder, Files: map[string]string{"brief.md": "Do it.\n"}, Err: "step.a.env.1A: a variable's name is letters, digits and _", SchemaRejects: true},
	{Name: "env-nul", Rule: "env-nul", TOML: exTop + "\n[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = {\n  name = \"coder\"\n}\nbrief = \"brief.md\"\nenv = {\n  A = \"a\\u0000b\"\n}\n" + exCoder, Files: map[string]string{"brief.md": "Do it.\n"}, Err: "step.a.env.A: holds a NUL character", SchemaRejects: true},
	{Name: "questions-empty", Rule: "questions-empty", TOML: exTop + "\n[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = {\n  name = \"triage\"\n}\nstate = \"s\"\nquestions = {}\n" + exTriage, Err: "step.a.questions: names no questions", SchemaRejects: true},
	{Name: "choice-criteria", Rule: "choice-criteria", TOML: exTop + "\n[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = {\n  name = \"triage\"\n}\nstate = \"s\"\n\n[step.a.questions.next]\ntype = \"choice\"\n" + exTriage, Err: "a choice needs criteria", SchemaRejects: true},
	{Name: "criteria-not-choice", Rule: "criteria-not-choice", TOML: exTop + "\n[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = {\n  name = \"triage\"\n}\nstate = \"s\"\n\n[step.a.questions.ok]\ntype = \"yes-no\"\ncriteria = {\n  yes = \"It works.\"\n}\n" + exTriage, Err: "only a choice has criteria", SchemaRejects: true},
	{Name: "question-type", Rule: "question-type", TOML: exTop + "\n[[step.a]]\nkind = \"decision-model\"\ndescription = \"Runs a.\"\ndecision-model = {\n  name = \"triage\"\n}\nstate = \"s\"\n\n[step.a.questions.q]\ntype = \"rank\"\n" + exTriage, Err: `"rank" is not a question type`, SchemaRejects: true},
	{Name: "looprail-kind-needs", Rule: "kind-needs", TOML: exBase + "\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\n", Err: "step.c.looprail: a looprail step needs looprail", SchemaRejects: true},
	{Name: "override-match-required", Rule: "override-match-required", TOML: exBase + exRun + "\n[[step.c.override]]\nagent = {\n  name = \"coder\"\n}\n" + exCoder, Files: map[string]string{"child.toml": exChild}, Err: "step.c.override[0].match: is required", SchemaRejects: true},
	{Name: "override-match-value", Rule: "override-match-value", TOML: exBase + exEach + "\n[[step.c.override]]\nmatch = {\n  hard = [true]\n}\nagent = {\n  name = \"coder\"\n}\n" + exCoder, Files: map[string]string{"child.toml": exChild}, Err: "must be a string, a number or true or false", SchemaRejects: true},
	{Name: "override-agent-required", Rule: "override-agent-required", TOML: exBase + exEach + "\n[[step.c.override]]\nmatch = {\n  hard = true\n}\n", Files: map[string]string{"child.toml": exChild}, Err: "step.c.override[0].agent: is required", SchemaRejects: true},
	{Name: "no-such-step", Rule: "no-such-step", TOML: exBase + "needs = [\"build\"]\n", Err: `step.a.needs[0]: no step is named "build"`},
	{Name: "needs-self", Rule: "needs-self", TOML: exBase + "needs = [\"a\"]\n", Err: "a step cannot need itself"},
	{Name: "needs-twice", Rule: "needs-twice", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\", \"a\"]\nrun = [\"true\"]\n", Err: `"a" is listed twice`},
	{Name: "needs-cycle", Rule: "needs-cycle", TOML: exBase + "needs = [\"b\"]\n\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"true\"]\n", Err: "the needs form a cycle"},
	{Name: "on-fail-unrelated", Rule: "on-fail-unrelated", TOML: exBase + "\n[[step.check]]\nkind = \"shell-gate\"\ndescription = \"Runs check.\"\nrun = [\"true\"]\naccept_exit = [0]\non_fail = \"a\"\n", Err: `"a" is neither upstream nor downstream of this step`},
	{Name: "brief-read", Rule: "brief-read", TOML: exTop + "\n[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nagent = {\n  name = \"coder\"\n}\nbrief = \"briefs/missing.md\"\n" + exCoder, Err: "step.a.brief: open briefs/missing.md: " + systemError},
	{Name: "when-not-bool", Rule: "when-not-bool", TOML: exBase + "when = \"{{ inputs.title }}\"\n" + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\" }\n}\n", Err: "step.a.when: is not a true or false expression"},
	{Name: "when-operand", Rule: "when-operand", TOML: exBase + "when = \"{{ !inputs.title }}\"\n" + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\" }\n}\n", Err: "! needs true or false, not a string"},
	{Name: "for-each-single", Rule: "for-each-single", TOML: exBase + "for_each = \"files: {{ inputs.title }}\"\n" + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\" }\n}\n", Err: "step.a.for_each: must be one reference to a list"},
	{Name: "for-each-not-list", Rule: "for-each-not-list", TOML: exBase + "for_each = \"{{ inputs.title }}\"\n" + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\" }\n}\n", Err: "{{ inputs.title }} is not an array"},
	{Name: "each-outside", Rule: "each-outside", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ each }}\"]\n", Err: "each is only valid in a step with for_each"},
	{Name: "namespace", Rule: "namespace", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ vars.HOME }}\"]\n", Err: `"vars" is not a namespace`},
	{Name: "input-ref-form", Rule: "input-ref-form", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ inputs }}\"]\n", Err: "write an input as inputs.<name>"},
	{Name: "no-such-input", Rule: "no-such-input", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ inputs.title }}\"]\n", Err: `no input is named "title"`},
	{Name: "step-ref-form", Rule: "step-ref-form", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a }}\"]\n", Err: "write a step reference as steps.<name>.outputs.<output>"},
	{Name: "step-field-parts", Rule: "step-field-parts", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a.status.text }}\"]\n", Err: "has no fields"},
	{Name: "step-field", Rule: "step-field", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a.exit }}\"]\n", Err: `"exit" is not a step field`},
	{Name: "for-each-outputs", Rule: "for-each-outputs", TOML: exTop + "\n[[step.list]]\nkind = \"shell\"\ndescription = \"Runs list.\"\nrun = [\"true\"]\n\n[step.list.outputs]\nfiles = {\n  description = \"The files.\",\n  schema = { type = \"array\" }\n}\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nneeds = [\"list\"]\nfor_each = \"{{ steps.list.outputs.files }}\"\nrun = [\"true\"]\n\n[step.a.outputs]\nn = {\n  description = \"The n.\",\n  schema = { type = \"integer\" }\n}\n\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a.outputs.n }}\"]\n", Err: `step "a" has for_each, so its outputs are a list of entries`},
	{Name: "output-ref-form", Rule: "output-ref-form", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a.outputs }}\"]\n", Err: "name one output: steps.a.outputs.<output>"},
	{Name: "each-field-parts", Rule: "each-field-parts", TOML: exTop + "\n[[step.list]]\nkind = \"shell\"\ndescription = \"Runs list.\"\nrun = [\"true\"]\n\n[step.list.outputs]\nfiles = {\n  description = \"The files.\",\n  schema = {\n    type = \"array\",\n    items = { type = \"object\", required = [\"path\"], properties = { path = { type = \"string\" } } }\n  }\n}\n\n[[step.lint]]\nkind = \"shell\"\ndescription = \"Runs lint.\"\nneeds = [\"list\"]\nfor_each = \"{{ steps.list.outputs.files }}\"\nrun = [\"gofmt -l {{ each.path.dir }}\"]\n", Err: "each.path is a string, which has no fields"},
	{Name: "schema-required", Rule: "schema-required", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\"\n}\n", Err: `inputs.static.title.schema: is required; declare the value as a JSON Schema, such as schema = { type = "string" }`, SchemaRejects: true},
	{Name: "decl-field-removed", Rule: "decl-field-removed", TOML: exBase + "\n[inputs.static]\nissue = {\n  type = \"int\",\n  description = \"The issue.\",\n  schema = { type = \"integer\" }\n}\n", Err: "inputs.static.issue.type: type is no longer a field; spec 1.0.0 moved it into schema (LRP-0031), as the migration guide to 1.0.0 says", SchemaRejects: true},
	{Name: "decl-field-removed-items", Rule: "decl-field-removed", TOML: exBase + "\n[step.a.outputs]\nfiles = {\n  description = \"The files.\",\n  schema = { type = \"array\" },\n  items = {\n    path = {\n      type = \"string\"\n    }\n  }\n}\n", Err: "step.a.outputs.files.items: items is no longer a field; spec 1.0.0 moved it into schema (LRP-0031), as the migration guide to 1.0.0 says", SchemaRejects: true},
	{Name: "schema-table", Rule: "schema-table", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = \"string\"\n}\n", Err: "inputs.static.title.schema: must be a table holding a JSON Schema, such as { type = \"string\" }", SchemaRejects: true},
	{Name: "schema-draft", Rule: "schema-draft", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = {\n    \"$schema\" = \"http://json-schema.org/draft-07/schema#\",\n    type = \"string\"\n  }\n}\n", Err: `inputs.static.title.schema.$schema: "http://json-schema.org/draft-07/schema#" is not a draft looprail reads; leave $schema out, or set it to "https://json-schema.org/draft/2020-12/schema"`, SchemaRejects: true},
	{Name: "schema-unknown-keyword", Rule: "schema-unknown-keyword", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\", minlength = 1 }\n}\n", Err: `inputs.static.title.schema.minlength: "minlength" is not a JSON Schema keyword`, SchemaRejects: true},
	{Name: "schema-banned-keyword", Rule: "schema-banned-keyword", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\", format = \"uri\" }\n}\n", Err: `inputs.static.title.schema.format: "format" is not allowed in a looprail schema; they would check nothing`, SchemaRejects: true},
	{Name: "schema-type", Rule: "schema-type", TOML: exBase + "\n[inputs.static]\nissue = {\n  description = \"The issue.\",\n  schema = { type = \"int\" }\n}\n", Err: `inputs.static.issue.schema.type: "int" is not a JSON Schema type; use integer`, SchemaRejects: true},
	{Name: "schema-null", Rule: "schema-null", TOML: exBase + "\n[inputs.static]\nissue = {\n  description = \"The issue.\",\n  schema = { type = \"null\" }\n}\n", Err: "inputs.static.issue.schema.type: a value is never null; leave the property out of required instead", SchemaRejects: true},
	{Name: "schema-keyword-value", Rule: "schema-keyword-value", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\", minLength = -1 }\n}\n", Err: "inputs.static.title.schema.minLength: minLength must be a whole number of 0 or more", SchemaRejects: true},
	{Name: "schema-keyword-type", Rule: "schema-keyword-type", TOML: exBase + "\n[inputs.static]\nn = {\n  description = \"The n.\",\n  schema = { type = \"integer\", minLength = 1 }\n}\n", Err: "inputs.static.n.schema.minLength: minLength applies to a string, and this schema's type is integer"},
	{Name: "schema-pattern", Rule: "schema-pattern", TOML: exBase + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\", pattern = \"(?<=a)b\" }\n}\n", Err: `inputs.static.title.schema.pattern: "(?<=a)b" is not a regular expression looprail reads`},
	{Name: "bound-order", Rule: "bound-order", TOML: exBase + "\n[inputs.static]\nn = {\n  description = \"The n.\",\n  schema = { type = \"integer\", minimum = 5, maximum = 2 }\n}\n", Err: "inputs.static.n.schema.minimum: minimum 5 exceeds maximum 2"},
	{Name: "enum-values", Rule: "enum-values", TOML: exBase + "\n[inputs.static]\nmode = {\n  description = \"The mode.\",\n  schema = { type = \"string\", enum = [] }\n}\n", Err: "inputs.static.mode.schema.enum: an enum needs at least one value", SchemaRejects: true},
	{Name: "limit-required", Rule: "limit-required", TOML: exBase + "\n[limits.shell]\n", Err: "limits.shell.max_parallel: is required", SchemaRejects: true},
	{Name: "limit-low", Rule: "limit-low", TOML: exBase + "\n[limits.shell]\nmax_parallel = 0\n", Err: "limits.shell.max_parallel: 0 is below 1", SchemaRejects: true},
	{Name: "looprail-invalid", Rule: "looprail-invalid", TOML: exBase + exRun, Files: map[string]string{"child.toml": exSpec + "name = \"child\"\n"}, Err: "step.c.looprail: child.toml is not valid:\nstep: the file has no steps"},
	{Name: "looprail-nested", Rule: "looprail-nested", TOML: exBase + "\n[[step.m]]\nkind = \"looprail\"\ndescription = \"Runs the middle.\"\nlooprail = \"middle.toml\"\n", Files: map[string]string{"middle.toml": exSpec + "name = \"middle\"\n" + exRun, "child.toml": exSpec + "name = \"child\"\n"}, Err: "step.m.looprail: middle.toml:\nstep.c.looprail: child.toml is not valid"},
	{Name: "looprail-override-no-agent", Rule: "looprail-override-no-agent", TOML: exBase + exEach + "\n[[step.c.override]]\nmatch = {\n  hard = true\n}\nagent = {\n  name = \"coder\"\n}\n" + exCoder, Files: map[string]string{"child.toml": exChild}, Err: "child.toml has no agent or agent-gate step for an override to replace"},
	{Name: "template-unclosed", Rule: "template-unclosed", TOML: exTop + "\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ inputs.title\"]\n", Err: "has no closing }}"},
	{Name: "template-expression", Rule: "template-expression", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a.loops == 1 }}\"]\n", Err: "must hold one reference, not an expression"},
	{Name: "when-form", Rule: "when-form", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nwhen = \"steps.a.accepted\"\nrun = [\"true\"]\n", Err: "step.b.when: must be one {{ }} expression"},
	{Name: "expr-unexpected", Rule: "expr-unexpected", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nwhen = \"{{ steps.a.loops > 1 }}\"\nrun = [\"true\"]\n", Err: `unexpected "> 1 " at position 16`},
	{Name: "expr-ends-early", Rule: "expr-ends-early", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nwhen = \"{{ steps.a.loops == }}\"\nrun = [\"true\"]\n", Err: "expression ends early"},
	{Name: "expr-paren", Rule: "expr-paren", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nwhen = \"{{ (steps.a.loops == 1 }}\"\nrun = [\"true\"]\n", Err: "missing ) at position"},
	{Name: "expr-string", Rule: "expr-string", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nwhen = \"{{ steps.a.status == 'passed }}\"\nrun = [\"true\"]\n", Err: "unterminated string at position"},
	{Name: "expr-number", Rule: "expr-number", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nwhen = \"{{ steps.a.loops == 1.2.3 }}\"\nrun = [\"true\"]\n", Err: `bad number "1.2.3"`},
	{Name: "expr-name", Rule: "expr-name", TOML: exBase + "\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nneeds = [\"a\"]\nrun = [\"echo {{ steps.a. }}\"]\n", Err: "missing name after . at position"},
	{Name: "shell-backslash", Rule: "shell-backslash", TOML: exTop + "\n[inputs.static]\ntitle = {\n  description = \"The title.\",\n  schema = { type = \"string\" }\n}\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo \\\\{{ inputs.title }}\"]\n", Err: "follows a backslash, which would undo its quoting"},
	{Name: "api-method", Rule: "api-method", TOML: exTop + "\n[[step.a]]\nkind = \"api\"\ndescription = \"Runs a.\"\nurl = \"https://example.com\"\nmethod = \"get\"\n", Err: `step.a.method: "get" is not a method`, SchemaRejects: true},
	{Name: "kind-output-declared", Rule: "kind-output-declared", TOML: exTop + "\n[[step.a]]\nkind = \"api\"\ndescription = \"Runs a.\"\nurl = \"https://example.com\"\n\n[step.a.outputs]\nbody = {\n  description = \"The body.\",\n  schema = { type = \"string\" }\n}\n", Err: "step.a.outputs.body: body is an api step's own output"},
	{Name: "mcp-headers", Rule: "mcp-headers", TOML: exTop + "\n[[step.a]]\nkind = \"mcp\"\ndescription = \"Runs a.\"\ncommand = [\"slack-mcp\"]\nheaders = {\n  Authorization = \"x\"\n}\ntool = \"post\"\n", Err: "step.a.headers: headers go with url"},
	{Name: "mcp-env", Rule: "mcp-env", TOML: exTop + "\n[[step.a]]\nkind = \"mcp\"\ndescription = \"Runs a.\"\nurl = \"http://127.0.0.1:1985/mcp\"\nenv = {\n  A = \"x\"\n}\ntool = \"post\"\n", Err: "step.a.env: env goes with command"},
	{Name: "mcp-command", Rule: "mcp-command", TOML: exTop + "\n[[step.a]]\nkind = \"mcp\"\ndescription = \"Runs a.\"\ncommand = [\"slack-mcp\", \"\"]\ntool = \"post\"\n", Err: "step.a.command[1]: is empty", SchemaRejects: true},
	{Name: "env-ref-form", Rule: "env-ref-form", TOML: exTop + "\n[[step.a]]\nkind = \"api\"\ndescription = \"Runs a.\"\nurl = \"https://example.com/{{ env.TOKEN.x }}\"\n", Err: "write a variable as env.<NAME>"},
}

const exAttempts = "\n[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n" + exShell

// attemptRuleExamples break the rules of timeout, retries and retry_delay.
var attemptRuleExamples = []example{
	{Name: "timeout-zero", Rule: "timeout", TOML: exAttempts + "timeout = \"0s\"\n", Err: `step.a.timeout: "0s" is not a duration above zero, such as 30s or 5m; leave it unset for no timeout`},
	{Name: "timeout-unit", Rule: "timeout", TOML: exAttempts + "timeout = \"90\"\n", Err: `step.a.timeout: "90" is not a duration above zero`, SchemaRejects: true},
	{Name: "retries-range", Rule: "retries-range", TOML: exAttempts + "retries = 101\n", Err: "step.a.retries: 101 is not from 0 to 100", SchemaRejects: true},
	{Name: "retries-below", Rule: "retries-range", TOML: exAttempts + "retries = -1\n", Err: "step.a.retries: -1 is not from 0 to 100", SchemaRejects: true},
	{Name: "retry-delay", Rule: "retry-delay", TOML: exAttempts + "retries = 1\nretry_delay = \"soon\"\n", Err: `step.a.retry_delay: "soon" is not a duration above zero, such as 2s or 1m`, SchemaRejects: true},
	{Name: "retry-delay-alone", Rule: "retry-delay-alone", TOML: exAttempts + "retry_delay = \"1s\"\n", Err: "step.a.retry_delay: there is no retry to pause before; set retries to 1 or more"},
	{Name: "retry-delay-no-retries", Rule: "retry-delay-alone", TOML: exAttempts + "retries = 0\nretry_delay = \"1s\"\n", Err: "step.a.retry_delay: there is no retry to pause before"},
}

// manyCriteria is a choice's criteria with n values, in TOML.
func manyCriteria(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = fmt.Sprintf("c%d = \"C %d.\"", i, i)
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}
