## Write a looprail

Put a project's looprails in `.agents/looprails/<name>.toml`, and your own in `~/.agents/looprails/`. A small one:

```toml
[metadata]
spec_version = "1.0.0"
name = "release"
description = "Tag a release after the tests pass and a person agrees."

[inputs.static]
version = {
  description = "The version to tag, without the leading v.",
  schema = { type = "string", minLength = 1 }
}

[[step.test]]
kind = "shell"
description = "Runs the test suite."
run = ["go test ./..."]

[[step.approve]]
kind = "human"
description = "Asks a person whether to tag the release."
needs = ["test"]
ask = "Tag {{ inputs.version }}?"

[[step.tag]]
kind = "shell"
description = "Tags the commit with the version."
needs = ["approve"]
run = ["git tag v{{ inputs.version }}"]
```

- `[metadata]` declares the spec the file is written for in `spec_version`, with its `name` and `description`.
- When `validate_looprail` reports a file of another spec major (`spec-major`), call `get_looprail_migration` with `file`. It says which steps are automatic for that file, each place left by hand with its line and guide step, and the guides that move it to the spec this looprail reads.
- For a file of an older major, `migrate_looprail` with `file` answers with the diff of the automatic steps and changes nothing. Once the user agrees, call it with `write` to write the file and every looprail it runs. Change what is left by hand as the guides say, and validate the file again.
- `start_looprail` refuses a file that is, or runs, a file of an older major, and names the `migrate_looprail` call.
- Each step is `[[step.<name>]]` with a `kind`: `shell`, `shell-gate`, `agent`, `agent-gate`, `decision-model`, `human`, `api`, `mcp`, `looprail`, which runs another looprail file, or `wait`. A `wait` step waits until something outside the run holds, such as a file appearing (`until = { file = "<path>" }`) or a signal sent to the run (`until = { signal = true }`). It can also poll an API until it answers (`until = { api = { url = "<url>", wait_status = [], fail_status = [] } }`).
- `needs` orders the steps; steps with nothing between them run at the same time.
- Every static input, step and declared output has a `description`, one sentence on what it is for; a file that leaves one out does not load.
- `{{ }}` references pass inputs and outputs between steps. A shell step writes outputs to `$LOOPRAIL_OUTPUTS` and declares them under `[step.<name>.outputs]`.
- A top-level `[state]` table keeps typed values across the whole run. Any step reads one as `{{ state.<name> }}`; a shell step changes it with `KEY=value` or `KEY+=value` lines in `$LOOPRAIL_STATE_UPDATES`, and an agent step with its `state_set` and `state_append` tools. A step of any kind, a gate or a looprail step too, puts its own outputs there when it ends with `state_update = { set = { <state> = "{{ outputs.<output> }}" } }`, or `append` to add to a list. The spec's `state` page has the detail.
- `for_each` runs a step once per item of a list, and `on_fail` sends a failed step back to an earlier one.
- An agent step names its harness and model in `agent` and reads its instructions from a `brief` file next to the looprail.
- `agent = { name = "<name>" }` names a named agent instead, an `[agents.<name>]` with a required `lifetime` (`step`, `item` or `run`) and `llm` list; the spec's `agents` page has its fields, and `rules/agents` its rules.
- An `api` step sends one HTTP request, and an `mcp` step calls one tool on an MCP server. A token comes from looprail's environment as `{{ env.<NAME> }}`, which only their `url`, `headers`, `body`, `command` and `arguments` may hold, and its value is hidden from everything the run writes.

Two habits make a looprail easier to run and to change:

- Share data between steps through `[state]`, not through files a step writes and a later one reads. An agent reads a value with `state_get` when it needs it; its prompt names each value with its type and description but does not hold it, so long text can live there. A child looprail gets what it needs as inputs and hands back what it found through `[outputs]` taken from its state.
- Declare each agent once as a named `[agents.<name>]` and name it from every step that uses it, rather than writing a harness and model on each step. Its `llm` rows fall back in order, its `lifetime` lets a session span steps, and changing its models is one edit.

The spec has every field, with examples: read the page of each kind you use. After you write or change a file, call `validate_looprail` and fix what it names before you start a run.

## Update a looprail

Change the file, then validate it. A run loads its looprail when it starts, so a change reaches the runs started after it. A stopped run whose file changed cannot be resumed from its checkpoint, because the checkpoint records the hash of every file it ran: start a new run.
