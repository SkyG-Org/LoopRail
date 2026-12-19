package specdoc

// exScriptTop is a [metadata] of the spec that brought in script steps
// (LRP-0047), exScriptStep a script step that runs on the runtime helper,
// and exHelper that runtime. exStarlarkStep is a script step on the builtin
// runtime starlark, and exStarlarkText a script it runs. exJQStep is a
// script step on the builtin runtime jq.
const (
	exScriptTop  = "\n[metadata]\nspec_version = \"1.2.7\"\nname = \"x\"\n"
	exScriptStep = "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"helper\"\n"
	exHelper     = "\n[runtimes.helper]\ncommand = [\"python3\", \"-I\"]\n"
	exScriptText = "script = \"print(1)\"\n"

	exStarlarkStep = "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"starlark\"\n"
	exStarlarkText = "script = \"def main(input):\\n    return 1\\n\"\n"

	exJQStep = "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"jq\"\n"
)

var scriptExamples = []example{
	{
		Name: "script-inline", Section: "script",
		Title: "An external runtime, with an inline script and declared outputs. The script reads its input from standard input and prints its result.",
		TOML: `
[metadata]
name = "Triage"
description = "Counts the open issues."
spec_version = "1.2.7"

[state.issues]
description = "The open issues."
schema = { type = "array", items = { type = "string" } }

[state.total]
description = "How many issues are open."
schema = { type = "integer" }

[runtimes.helper]
command = ["python3", "-I"]

[[step.count]]
kind = "script"
description = "Counts the open issues."
runtime = "helper"
input = { issues = "{{ state.issues }}" }
script = '''
import json, sys
data = json.load(sys.stdin)
print(json.dumps({"total": len(data["issues"])}))
'''
state_update = { set = { total = "{{ outputs.total }}" } }

[step.count.outputs]
total = {
  description = "How many issues are open.",
  schema = { type = "integer", minimum = 0 }
}
`,
	},
	{
		Name: "script-file", Section: "script",
		Title: "A script read from a file when the looprail loads, once per item, two at a time.",
		TOML: `
[metadata]
name = "Checks"
description = "Checks each file."
spec_version = "1.2.7"

[state.files]
description = "The files to check."
schema = { type = "array", items = { type = "string" } }

[limits.script]
max_parallel = 2

[runtimes.node]
command = ["node"]

[[step.check]]
kind = "script"
description = "Checks one file."
for_each = "{{ state.files }}"
runtime = "node"
file = "scripts/check.js"
input = { file = "{{ each }}" }
timeout = "30s"
retries = 1
`,
		Files: map[string]string{"scripts/check.js": "const input = JSON.parse(require('fs').readFileSync(0, 'utf8'));\nconsole.log(JSON.stringify({ checked: input.file }));\n"},
	},
	{
		Name: "runtimes-shell", Section: "runtimes",
		Title: "A runtime that runs its script through `sh`, with arguments before the script's path.",
		TOML: exScriptTop + `
[runtimes.sh]
command = ["sh", "-eu"]

[[step.hello]]
kind = "script"
description = "Says hello as JSON."
runtime = "sh"
script = "printf '{\"greeting\": \"hello\"}'"
`,
	},

	{
		Name: "starlark-inline", Section: "starlark",
		Title: "A script on the builtin runtime `starlark`. `main` receives the rendered input and returns the result, whose `total` sets the state.",
		TOML: `
[metadata]
name = "Triage"
description = "Counts the open issues."
spec_version = "1.2.7"

[state.issues]
description = "The open issues."
schema = { type = "array", items = { type = "string" } }

[state.total]
description = "How many issues are open."
schema = { type = "integer" }

[[step.count]]
kind = "script"
description = "Counts the open issues."
runtime = "starlark"
input = { issues = "{{ state.issues }}" }
script = '''
def main(input):
    return {"total": len(input["issues"])}
'''
state_update = { set = { total = "{{ outputs.total }}" } }

[step.count.outputs]
total = {
  description = "How many issues are open.",
  schema = { type = "integer", minimum = 0 }
}
`,
	},

	{
		Name: "jq-inline", Section: "jq",
		Title: "A filter on the builtin runtime `jq`. It takes the rendered input and emits one object, whose `titles` sets the state.",
		TOML: `
[metadata]
name = "Triage"
description = "Lists the open issues."
spec_version = "1.2.7"

[state.issues]
description = "The issues, each with its title and state."
schema = { type = "array", items = { type = "object" } }

[state.titles]
description = "The titles of the open issues."
schema = { type = "array", items = { type = "string" } }

[[step.list_titles]]
kind = "script"
description = "Lists the titles of the open issues."
runtime = "jq"
input = { issues = "{{ state.issues }}" }
script = '{ titles: [.issues[] | select(.state == "open") | .title] }'
state_update = { set = { titles = "{{ outputs.titles }}" } }

[step.list_titles.outputs]
titles = {
  description = "The titles of the open issues.",
  schema = { type = "array", items = { type = "string" } }
}
`,
	},

	{Name: "script-source-none", Rule: "script-source", TOML: exScriptTop + exScriptStep + exHelper, Err: "step.count: needs script, the script's text, or file"},
	{Name: "script-source-both", Rule: "script-source", TOML: exScriptTop + exScriptStep + exScriptText + "file = \"count.py\"\n" + exHelper, Files: map[string]string{"count.py": "print(1)\n"}, Err: "step.count.file: a script step sets script or file, not both"},
	{Name: "script-source-blank", Rule: "script-source", TOML: exScriptTop + exScriptStep + "script = \"  \"\n" + exHelper, Err: "step.count.script: is blank"},
	{Name: "script-source-file", Rule: "script-source", TOML: exScriptTop + exScriptStep + "file = \"scripts/missing.py\"\n" + exHelper, Err: "step.count.file: open scripts/missing.py: " + systemError},
	{Name: "script-source-starlark-syntax", Rule: "script-source", TOML: exScriptTop + exStarlarkStep + "script = \"def main(input)\\n    return 1\\n\"\n", Err: "step.count.script: the starlark runtime rejects the script: line 2, column 1: got newline, want ':'"},
	{Name: "script-source-starlark-main", Rule: "script-source", TOML: exScriptTop + exStarlarkStep + "file = \"count.star\"\n", Files: map[string]string{"count.star": "def count(input):\n    return 1\n"}, Err: "step.count.file: the starlark runtime rejects the script: script must define def main(input) at top level"},
	{Name: "script-source-jq-syntax", Rule: "script-source", TOML: exScriptTop + exJQStep + "script = '.issues | length)'\n", Err: `step.count.script: the jq runtime rejects the script: line 1, column 17: unexpected token ")"`},
	{Name: "script-runtime", Rule: "script-runtime", TOML: exScriptTop + "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"anything\"\n" + exScriptText, Err: `step.count.runtime: "anything" is neither a [runtimes.<name>] of this file nor a builtin runtime; looprail provides jq or starlark`},
	{Name: "script-input-env", Rule: "script-input", TOML: exScriptTop + exScriptStep + exScriptText + "input = { token = \"{{ env.TOKEN }}\" }\n" + exHelper, Err: "step.count.input.token: {{ env.TOKEN }}: a script step's input may not reference env"},
	{Name: "script-input-unknown", Rule: "script-input", TOML: exScriptTop + exScriptStep + exScriptText + "input = { issues = \"{{ inputs.issues }}\" }\n" + exHelper, Err: `step.count.input.issues: {{ inputs.issues }}: no input is named "issues"`},
	{Name: "script-input-unneeded", Rule: "script-input", TOML: exScriptTop + exShell + "\n[step.a.outputs]\nn = { description = \"A number.\", schema = { type = \"integer\" } }\n" + exScriptStep + exScriptText + "input = \"{{ steps.a.outputs.n }}\"\n" + exHelper, Err: `step.count.input: {{ steps.a.outputs.n }}: step "a" is not reachable through needs`},
	{Name: "runtimes-name", Rule: "runtimes-name", TOML: exScriptTop + "\n[[step.count]]\nkind = \"script\"\ndescription = \"Counts.\"\nruntime = \"a{\"\n" + exScriptText + "\n[runtimes.\"a{\"]\ncommand = [\"python3\"]\n", Err: "runtimes.\"a{\": a runtime's name must not be empty or hold", SchemaRejects: true},
	{Name: "runtimes-name-builtin", Rule: "runtimes-name", TOML: exScriptTop + exStarlarkStep + exStarlarkText + "\n[runtimes.starlark]\ncommand = [\"python3\"]\n", Err: `runtimes.starlark: "starlark" is the name of a builtin runtime`},
	{Name: "runtimes-table-command", Rule: "runtimes-table", TOML: exScriptTop + exScriptStep + exScriptText + "\n[runtimes.helper]\n", Err: "runtimes.helper.command: is required", SchemaRejects: true},
	{Name: "runtimes-table-key", Rule: "runtimes-table", TOML: exScriptTop + exScriptStep + exScriptText + exHelper + "env = { A = \"1\" }\n", Err: `runtimes.helper.env: "env" is not a field of a runtime; use command`, SchemaRejects: true},
	{Name: "runtimes-table-blank", Rule: "runtimes-table", TOML: exScriptTop + exScriptStep + exScriptText + "\n[runtimes.helper]\ncommand = [\" \", \"-I\"]\n", Err: "runtimes.helper.command: its first entry, the command, is blank"},
	{Name: "runtimes-table-type", Rule: "runtimes-table", TOML: exScriptTop + exScriptStep + exScriptText + "\n[runtimes.helper]\ncommand = \"python3\"\n", Err: "runtimes.helper.command: must be a list of strings", SchemaRejects: true},
	{Name: "runtimes-unused", Rule: "runtimes-unused", TOML: exScriptTop + exShell + exHelper, Err: `runtimes.helper: no script step names the runtime "helper"`},
}
