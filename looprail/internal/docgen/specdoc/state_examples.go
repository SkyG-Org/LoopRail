package specdoc

// exUpdateVer is the spec version that brought in state_update.
const exUpdateVer = "1.0.0"

const (
	exStateTop   = "\n[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n"
	exStatePass  = "\n[state.passes]\ndescription = \"How many times the check ran.\"\nschema = { type = \"integer\" }\n"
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
spec_version = "1.0.0"
name = "check-fix"

[state.errors]
description = "The check failures not yet fixed."
schema = {
  type = "array",
  items = { type = "object", required = ["file", "message"], properties = { file = { type = "string" }, message = { type = "string" } } }
}

[state.passes]
description = "How many times the check has run."
schema = { type = "integer" }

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
agent = { name = "claude" }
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

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files: map[string]string{"briefs/fix.md": "Read errors with state_get, fix each one, and set errors with state_set to the ones you could not fix.\n"},
	},
	{
		Name: "state-defaults", Section: "state",
		Title: "Defaults. A schema with no empty value needs one; the others start empty without it. A `when` compares an enum against its values, and a `for_each` over a list knows its items' fields.",
		TOML: `
[metadata]
spec_version = "1.0.0"
name = "review"

[state.mode]
description = "How hard to review."
schema = { type = "string", enum = ["quick", "deep"] }
default = "quick"

[state.todo]
description = "The files left to review."
schema = {
  type = "array",
  items = { type = "object", required = ["path"], properties = { path = { type = "string" } } }
}
default = [{ path = "main.go" }]

[[step.review]]
kind = "shell"
description = "Reviews each file left."
for_each = "{{ state.todo }}"
when = "{{ state.mode == 'deep' }}"
run = ["review {{ each.path }}"]
`,
	},
	{Name: "state-no-description", Rule: "description-required", TOML: exStateTop + "\n[state.passes]\nschema = { type = \"integer\" }\n" + exStateCheck + "run = [\"true\"]\n", Err: "state.passes.description: is required", SchemaRejects: true},
	{Name: "state-default-required", Rule: "state-default-required", TOML: exStateTop + "\n[state.mode]\ndescription = \"How hard to check.\"\nschema = { type = \"string\", enum = [\"fast\", \"full\"] }\n" + exStateCheck + "run = [\"true\"]\n", Err: "state.mode.default: is required; this schema has no empty value for the run to start from"},
	{Name: "state-bad-default", Rule: "default", TOML: exStateTop + "\n[state.passes]\ndescription = \"How many times the check ran.\"\nschema = { type = \"integer\" }\ndefault = 1.5\n" + exStateCheck + "run = [\"true\"]\n", Err: "state.passes.default: 1.5 is not a whole number"},
	{Name: "state-name-taken", Rule: "state-name-taken", TOML: exStateTop + "\n[state.check]\ndescription = \"Whether the check passed.\"\nschema = { type = \"boolean\" }\n" + exStateCheck + "run = [\"true\"]\n", Err: `state.check: "check" is also the name of a step`},
	{Name: "no-such-state", Rule: "no-such-state", TOML: exStateTop + exStatePass + exStateCheck + "run = [\"echo {{ state.nope }}\"]\n", Err: `step.check.run[0]: {{ state.nope }}: no state is named "nope"`},
	{Name: "state-ref-form", Rule: "state-ref-form", TOML: exStateTop + exStatePass + exStateCheck + "run = [\"echo {{ state }}\"]\n", Err: "step.check.run[0]: {{ state }}: write a value of the state as state.<name>"},
	{Name: "state-output-from", Rule: "no-such-state", TOML: exStateTop + exStatePass + exStateCheck + "run = [\"true\"]\n\n[outputs.passes]\ndescription = \"How many times the check ran.\"\nfrom = \"{{ state.runs }}\"\n", Err: `outputs.passes.from: {{ state.runs }}: no state is named "runs"`},
}

const (
	exUpdateTop   = "\n[metadata]\nspec_version = \"" + exUpdateVer + "\"\nname = \"x\"\n"
	exUpdateState = "\n[state.notes]\ndescription = \"What the steps noted.\"\nschema = {\n  type = \"array\",\n  items = { type = \"object\", required = [\"text\"], properties = { text = { type = \"string\" } } }\n}\n\n[state.last]\ndescription = \"The last note.\"\nschema = { type = \"string\" }\n"
	exUpdateStep  = "\n[[step.note]]\nkind = \"shell\"\ndescription = \"Notes what it found.\"\nrun = [\"./note.sh > $LOOPRAIL_OUTPUTS\"]\n"
	exUpdateOuts  = "\n[step.note.outputs]\nfound = {\n  description = \"What it found.\",\n  schema = {\n    type = \"array\",\n    items = { type = \"object\", required = [\"text\"], properties = { text = { type = \"string\" } } }\n  }\n}\nlines = {\n  description = \"The lines it read.\",\n  schema = {\n    type = \"array\",\n    items = { type = \"object\", required = [\"line\"], properties = { line = { type = \"integer\" } } }\n  }\n}\nsummary = { description = \"One line on it.\", schema = { type = \"string\" } }\n"
)

// exUpdate is a file whose note step sets state_update to update.
func exUpdate(update string) string {
	return exUpdateTop + exUpdateState + exUpdateStep + "state_update = " + update + "\n" + exUpdateOuts
}

// stateUpdateExamples show state_update, and break the rules of it and of
// the outputs reference.
var stateUpdateExamples = []example{
	{
		Name: "state-from-a-looprail", Section: "state-updates",
		Title: "A parent that runs the checks as a looprail, keeps what failed in the state, and sends the run back to the coder until nothing does. A round with no failure sets the list empty, so the gate passes.",
		TOML: `
[metadata]
spec_version = "` + exUpdateVer + `"
name = "fix-until-green"

[state.failures]
description = "The checks that failed in the last round."
schema = {
  type = "array",
  items = { type = "object", required = ["name", "report"], properties = { name = { type = "string" }, report = { type = "string" } } }
}

[[step.code]]
kind = "agent"
description = "Implements the task, or fixes the failures."
agent = { name = "claude" }
brief = "code.md"

[[step.checks]]
kind = "looprail"
description = "Runs the checks."
needs = ["code"]
looprail = "checks.toml"
state_update = {
  set = { failures = "{{ outputs.failures }}" }
}

[[step.passing]]
kind = "shell-gate"
description = "Passes when no check failed."
needs = ["checks"]
run = ["test \"$(jq '.failures | length' $LOOPRAIL_STATE)\" = 0"]
accept_exit = [0]
on_fail = "code"
max_loops = 100

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files: map[string]string{
			"code.md": "Implement the task. Read failures with state_get, and fix each one.\n",
			"checks.toml": `[metadata]
spec_version = "` + exUpdateVer + `"
name = "checks"

[[step.check]]
kind = "shell"
description = "Runs every check."
run = ["./checks.sh --json > $LOOPRAIL_OUTPUTS"]

[step.check.outputs]
failures = {
  description = "The checks that failed.",
  schema = {
    type = "array",
    items = { type = "object", required = ["name", "report"], properties = { name = { type = "string" }, report = { type = "string" } } }
  }
}

[outputs.failures]
description = "The checks that failed."
from = "{{ steps.check.outputs.failures }}"
`,
		},
	},
	{
		Name: "state-from-a-gate", Section: "agent-gate",
		Title: "A person's answer kept as a string, and a review gate whose findings wait in the state for the coder it sends the run back to. The gate's update is applied when it rejects, before `code` runs again.",
		TOML: `
[metadata]
spec_version = "` + exUpdateVer + `"
name = "review-loop"

[state.direction]
description = "What the person asked for."
schema = { type = "string" }

[state.findings]
description = "What the last review asked to have fixed."
schema = {
  type = "array",
  items = { type = "object", required = ["title", "body"], properties = { title = { type = "string" }, body = { type = "string" } } }
}

[[step.ask]]
kind = "human"
description = "Asks what to build."
ask = "What should this change do?"
state_update = {
  set = { direction = "{{ outputs.answer }}" }
}

[[step.code]]
kind = "agent"
description = "Builds the change, or fixes the findings."
needs = ["ask"]
agent = { name = "claude" }
brief = "code.md"

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["code"]
agent = { name = "claude" }
brief = "review.md"
accept = "accept"
on_fail = "code"
max_loops = 3
state_update = {
  set = { findings = "{{ outputs.findings }}" }
}

[step.review.outputs]
findings = {
  description = "What needs fixing.",
  schema = {
    type = "array",
    items = { type = "object", required = ["title", "body"], properties = { title = { type = "string" }, body = { type = "string" } } }
  }
}

[agents.claude]
lifetime = "step"

[[agents.claude.llm]]
provider = "claude"
`,
		Files: map[string]string{
			"code.md":   "Build {{ state.direction }}. Read findings with state_get, and fix each one.\n",
			"review.md": "Review the change, and list what needs fixing.\n",
		},
	},
	{
		Name: "state-from-each-item", Section: "state-updates",
		Title: "A for_each step whose items each add two of their outputs to one list. `problems` ends with the first package's errors, then its warnings, then the second package's, and so on.",
		TOML: `
[metadata]
spec_version = "` + exUpdateVer + `"
name = "lint-all"

[state.problems]
description = "Every problem the linters found."
schema = {
  type = "array",
  items = { type = "object", required = ["file", "message"], properties = { file = { type = "string" }, message = { type = "string" } } }
}

[[step.list]]
kind = "shell"
description = "Lists the packages."
run = ["./packages.sh > $LOOPRAIL_OUTPUTS"]

[step.list.outputs]
packages = {
  description = "The packages.",
  schema = {
    type = "array",
    items = { type = "object", required = ["path"], properties = { path = { type = "string" } } }
  }
}

[[step.lint]]
kind = "shell"
description = "Lints one package."
needs = ["list"]
for_each = "{{ steps.list.outputs.packages }}"
run = ["./lint.sh {{ each.path }} > $LOOPRAIL_OUTPUTS"]
state_update = {
  append = [
    { problems = "{{ outputs.errors }}" },
    { problems = "{{ outputs.warnings }}" },
  ]
}

[step.lint.outputs]
errors = {
  description = "The errors in this package.",
  schema = {
    type = "array",
    items = { type = "object", required = ["file", "message"], properties = { file = { type = "string" }, message = { type = "string" } } }
  }
}
warnings = {
  description = "The warnings in this package.",
  schema = {
    type = "array",
    items = { type = "object", required = ["file", "message"], properties = { file = { type = "string" }, message = { type = "string" } } }
  }
}
`,
	},
	{Name: "state-update-key", Rule: "state-update-key", TOML: exUpdate(`{ put = { last = "{{ outputs.summary }}" } }`), Err: `step.note.state_update.put: "put" is not a state_update key; use set or append`, SchemaRejects: true},
	{Name: "state-update-neither", Rule: "state-update-empty", TOML: exUpdate(`{}`), Err: "step.note.state_update: needs set, append or both", SchemaRejects: true},
	{Name: "state-update-empty-set", Rule: "state-update-empty", TOML: exUpdate(`{ set = {} }`), Err: "step.note.state_update.set: is empty; name a state and the output it takes", SchemaRejects: true},
	{Name: "state-update-empty-entry", Rule: "state-update-empty", TOML: exUpdate(`{ append = [{}] }`), Err: "step.note.state_update.append[0]: is empty", SchemaRejects: true},
	{Name: "state-update-append-table", Rule: "toml-type", TOML: exUpdate(`{ append = { notes = "{{ outputs.found }}" } }`), Err: "step.note.state_update.append: line 21: is a table, but must be a list", SchemaRejects: true},
	{Name: "state-update-state", Rule: "state-update-state", TOML: exUpdate(`{ set = { nope = "{{ outputs.summary }}" } }`), Err: `step.note.state_update.set.nope: no state is named "nope"; the looprail declares notes, last`},
	{Name: "state-update-value", Rule: "state-update-value", TOML: exUpdate(`{ set = { last = "{{ steps.note.outputs.summary }}" } }`), Err: "step.note.state_update.set.last: must be one reference to an output of this step, such as {{ outputs.<output> }}"},
	{Name: "state-update-text", Rule: "state-update-value", TOML: exUpdate(`{ set = { last = "found: {{ outputs.summary }}" } }`), Err: "step.note.state_update.set.last: must be one reference to an output of this step"},
	{Name: "state-update-no-output", Rule: "no-such-output", TOML: exUpdate(`{ set = { last = "{{ outputs.title }}" } }`), Err: `step.note.state_update.set.last: {{ outputs.title }}: step "note" has no output "title" (it has found, lines, summary)`},
	{Name: "state-update-for-each", Rule: "state-update-for-each", TOML: exUpdate(`{ set = { last = "{{ outputs.summary }}" } }` + "\nfor_each = \"{{ state.notes }}\""), Err: "step.note.state_update.set: a step with for_each would set the value once per item, each replacing the last; use append"},
	{Name: "state-update-type", Rule: "state-update-type", TOML: exUpdate(`{ set = { last = "{{ outputs.found }}" } }`), Err: "step.note.state_update.set.last: outputs.found is an array, and state last is a string; they need the same type"},
	{Name: "state-update-item-type", Rule: "state-update-type", TOML: exUpdate(`{ append = [{ waves = "{{ outputs.tickets }}" }] }`) + "tickets = { description = \"The tickets it checked.\", schema = { type = \"array\", items = { type = \"integer\" } } }\n\n[state.waves]\ndescription = \"The waves checked, each a list of tickets.\"\nschema = { type = \"array\", items = { type = \"array\", items = { type = \"integer\" } } }\n", Err: "step.note.state_update.append[0].waves: each item of outputs.tickets is a whole number, and each item of state waves is an array; they need the same type"},
	{Name: "state-update-append", Rule: "state-update-append", TOML: exUpdate(`{ append = [{ last = "{{ outputs.summary }}" }] }`), Err: "step.note.state_update.append[0].last: state last is a string, and only a list takes append"},
	{Name: "state-update-append-items", Rule: "state-update-append-items", TOML: exUpdate(`{ append = [{ notes = "{{ outputs.summary }}" }] }`), Err: "step.note.state_update.append[0].notes: outputs.summary is a string, but state notes holds objects with items, and no output is an object"},
	{Name: "state-update-item-field", Rule: "state-update-item-field", TOML: exUpdate(`{ append = [{ notes = "{{ outputs.lines }}" }] }`), Err: `step.note.state_update.append[0].notes: the items of outputs.lines have no field "text", which the items of state notes have`},
	{Name: "state-update-enum", Rule: "state-update-enum", TOML: exUpdate(`{ set = { mode = "{{ outputs.mode }}" } }`) + "mode = { description = \"How hard to check next.\", schema = { type = \"string\", enum = [\"fast\", \"slow\"] } }\n\n[state.mode]\ndescription = \"How hard to check.\"\nschema = { type = \"string\", enum = [\"fast\", \"full\"] }\ndefault = \"fast\"\n", Err: `step.note.state_update.set.mode: outputs.mode may be "slow", which is not one of the values of state mode (fast, full)`},
	{Name: "outputs-ref-place", Rule: "outputs-ref-place", TOML: exUpdateTop + exUpdateState + "\n[[step.note]]\nkind = \"shell\"\ndescription = \"Notes what it found.\"\nrun = [\"echo {{ outputs.summary }}\"]\n" + exUpdateOuts, Err: "step.note.run[0]: {{ outputs.summary }}: outputs may only be referenced in a step's state_update; reference a step's output as steps.<name>.outputs.<output>"},
}
