package specdoc

const (
	exStateTop   = "\n[metadata]\nspec_version = \"0.1.4\"\nname = \"x\"\n"
	exStatePass  = "\n[state.passes]\ntype = \"int\"\ndescription = \"How many times the check ran.\"\n"
	exStateCheck = "\n[[step.check]]\nkind = \"shell\"\ndescription = \"Runs the checks.\"\n"
)

// stateExamples show the [state] table, and break the rules of its
// entries and of the references to them.
var stateExamples = []example{
	{
		Name: "state", Section: "state",
		Title: "A check that keeps the errors it finds, an agent that fixes them and clears what it fixed, and a gate that reads the state and sends the run back to the check until none is left. The file hands the errors still open back to a looprail step that runs it.",
		TOML: `
[metadata]
spec_version = "0.1.4"
name = "check-fix"

[state.errors]
type = "list"
description = "The check failures not yet fixed."
items = { file = { type = "string" }, message = { type = "string" } }

[state.passes]
type = "int"
description = "How many times the check has run."

[[step.check]]
kind = "shell"
description = "Runs the checks and records what failed."
run = [
  "./check.sh --json > .tmp/errors.json",
  "echo \"errors=$(cat .tmp/errors.json)\" >> $LOOPRAIL_STATE_UPDATES",
  "P={{ state.passes }}; echo \"passes=$((P + 1))\" >> $LOOPRAIL_STATE_UPDATES",
]

[[step.fix]]
kind = "agent"
description = "Fixes the open errors."
needs = ["check"]
agent = { command = ["claude-agent-acp"] }
brief = "briefs/fix.md"

[[step.clean]]
kind = "shell-gate"
description = "Passes once no error is left open."
needs = ["fix"]
run = ["test \"$(jq '.errors | length' $LOOPRAIL_STATE)\" = 0"]
accept_exit = [0]
on_fail = "check"
max_loops = 5

[outputs.errors]
description = "The errors still open when the run ended."
from = "{{ state.errors }}"
`,
		Files: map[string]string{"briefs/fix.md": "Read errors with state_get, fix each one, and set errors with state_set to the ones you could not fix.\n"},
	},
	{
		Name: "state-defaults", Section: "state",
		Title: "Defaults. An enum needs one; the other types start empty without it. A `when` compares an enum against its values, and a `for_each` over a list knows its items' fields.",
		TOML: `
[metadata]
spec_version = "0.1.4"
name = "review"

[state.mode]
type = "enum"
description = "How hard to review."
values = ["quick", "deep"]
default = "quick"

[state.todo]
type = "list"
description = "The files left to review."
items = { path = { type = "string" } }
default = [{ path = "main.go" }]

[[step.review]]
kind = "shell"
description = "Reviews each file left."
for_each = "{{ state.todo }}"
when = "{{ state.mode == 'deep' }}"
run = ["review {{ each.path }}"]
`,
	},
	{Name: "state-no-description", Rule: "description-required", TOML: exStateTop + "\n[state.passes]\ntype = \"int\"\n" + exStateCheck + "run = [\"true\"]\n", Err: "state.passes.description: is required", SchemaRejects: true},
	{Name: "state-bad-type", Rule: "type", TOML: exStateTop + "\n[state.passes]\ntype = \"counter\"\ndescription = \"How many times the check ran.\"\n" + exStateCheck + "run = [\"true\"]\n", Err: `state.passes.type: "counter" is not a type; use one of string, enum, bool, int, float, list`, SchemaRejects: true},
	{Name: "state-enum-default", Rule: "state-enum-default", TOML: exStateTop + "\n[state.mode]\ntype = \"enum\"\ndescription = \"How hard to check.\"\nvalues = [\"fast\", \"full\"]\n" + exStateCheck + "run = [\"true\"]\n", Err: "state.mode.default: is required; an enum in [state] starts from its default, one of its values"},
	{Name: "state-bad-default", Rule: "default", TOML: exStateTop + "\n[state.passes]\ntype = \"int\"\ndescription = \"How many times the check ran.\"\ndefault = 1.5\n" + exStateCheck + "run = [\"true\"]\n", Err: "state.passes.default: 1.5 is not a whole number"},
	{Name: "state-name-taken", Rule: "state-name-taken", TOML: exStateTop + "\n[state.check]\ntype = \"bool\"\ndescription = \"Whether the check passed.\"\n" + exStateCheck + "run = [\"true\"]\n", Err: `state.check: "check" is also the name of a step`},
	{Name: "no-such-state", Rule: "no-such-state", TOML: exStateTop + exStatePass + exStateCheck + "run = [\"echo {{ state.nope }}\"]\n", Err: `step.check.run[0]: {{ state.nope }}: no state is named "nope"`},
	{Name: "state-ref-form", Rule: "state-ref-form", TOML: exStateTop + exStatePass + exStateCheck + "run = [\"echo {{ state }}\"]\n", Err: "step.check.run[0]: {{ state }}: write a value of the state as state.<name>"},
	{Name: "state-output-from", Rule: "no-such-state", TOML: exStateTop + exStatePass + exStateCheck + "run = [\"true\"]\n\n[outputs.passes]\ndescription = \"How many times the check ran.\"\nfrom = \"{{ state.runs }}\"\n", Err: `outputs.passes.from: {{ state.runs }}: no state is named "runs"`},
	{Name: "state-spec-since", Rule: "spec-since", TOML: exTop + exStatePass + exStateCheck + "run = [\"true\"]\n", Err: "state: needs spec_version 0.1.4; this file declares 0.1.0"},
}
