---
lrp: 32
title: State from outputs
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.6.0
supersedes:
migration:
---

## Motivation

A step's outputs reach the run's state ([LRP-0029](#lrp-0029-run-state)) only when a shell step is written to carry them there. A parent that keeps what a child looprail found needs a second step that reads the child's outputs and writes them out again, one line per value. A gate, a person's answer, an API call and a decision model have outputs too, and no way to keep them at all.

A loop feels this most. A gate that sends the run back with `on_fail` returns it to a step upstream, and that step cannot reference the outputs of a step after it ([LRP-0018](#lrp-0018-templates-and-references)). The state is the only place the gate's findings can wait for it, and today they get there through a shell step that rebuilds each one as JSON.

This LRP lets a step say which of its outputs go into the state, in the step itself. It is a feature: it adds one step field and one reference, and every file that loads today loads and means the same.

## Specification

### The field

A step of any kind may set `state_update`, a table that holds `set`, `append` or both.

- **`set`** is a table of `<state name>` to one reference to an output of the step, `{{ outputs.<output> }}`. It replaces the state's value with the output's.
- **`append`** is a list of such tables. Each entry adds its output to a state that is a `list`. A `list` output adds each of its items, in order, so the two lists are joined, and an output of another type adds one entry.
- **Several outputs, one list.** `append` is a list so that more than one entry may name the same state, each with another output.
- **Order.** `set` is applied first, then the entries of `append` in the order written. A state named in both starts from the output `set` gives it and grows by each entry after.
- **The operations** are the two of [LRP-0029](#lrp-0029-run-state). A value is checked against the state's declaration before it is applied, as there.
- **A `looprail` step** may set the field. It names the state of the file the step is written in, and the outputs are the `[outputs]` of the looprail it runs ([LRP-0024](#lrp-0024-outputs-of-a-looprail)).

### The reference

- `{{ outputs.<output> }}` names an output of the step it is written on: one the step declares, or one its kind sets, such as `answer`, `verdict`, `status_code`, `body`, `text` or a decision-model question's ([LRP-0017](#lrp-0017-outputs)).
- It is valid only in `state_update`. Anywhere else it fails at load, and a step still references another step's outputs as `{{ steps.<name>.outputs.<output> }}`.
- Each value of `set`, and of an entry of `append`, is exactly one such reference, with nothing around it, as the `from` of a looprail's output is.

### When an update is applied

- An update is applied when the step ends with a value for its output. It is applied before any step that needs this one starts, and before `on_fail` sends the run back, so the step the run returns to reads the new state.
- A step that passes applies all of its updates.
- A gate that rejects has its outputs, so it applies them too, whether it fails or sends its rejection ahead ([LRP-0022](#lrp-0022-failure)).
- A `looprail` step that fails applies the updates of the outputs that have a value. An output taken from the child's state always has one.
- Any other failed step, and a skipped one, has no outputs and changes nothing.
- A step applies its updates each time it runs: again after `on_fail` or a person's `retry` runs it again, and once, for the last attempt, when `retries` runs it more than once ([LRP-0026](#lrp-0026-step-timeouts-and-retries)).
- A for_each step applies them per item, in item order, once every item has ended ([LRP-0020](#lrp-0020-for-each)). So `append` leaves the entries of every item in item order.
- A value that fails the state's check changes nothing and fails the step, naming the update, the state and the rule it broke. A gate it happens to then failed rather than rejected.

### Gates and the other kinds

[LRP-0029](#lrp-0029-run-state) lets only `agent` and `shell` steps change state. That stays true of what a step does while it runs: a gate's agent gets no state tools, and a shell-gate's commands no `$LOOPRAIL_STATE_UPDATES`. An update is the file's author moving a checked output, so every kind may have one.

### Load rules

- `state_update` with a key other than `set` and `append` fails. So does one with neither, an empty `set`, an empty `append`, or an empty entry of `append`.
- A state name that names no entry of `[state]` fails, listing the entries the file has.
- A value that is not one `{{ outputs.<output> }}` reference fails. So does one that names an output the step does not have, listing the ones it has.
- `set` on a step with `for_each` fails, since each item would replace the last. Use `append`.
- `set` needs the output and the state to have the same type.
- `append` needs the state to be a `list`. An output that is not a `list` fails when that state declares `items`, since no output is an object.
- Where the state's list and the output's list both declare `items`, every field the state declares must be a field of the output with the same type. The output's items may hold other fields, which are kept.
- Where an enum output and an enum state both declare `values`, every value of the output must be one of the state's.
- Where the state's list and the output's list both declare `items`, each item of the output must fit each item of the state by the rules above, its type and its values, and so on into nested lists.
- Bounds, and the items of a list that declares none, are checked when the update is applied.

## Examples

A parent that runs the checks as a child looprail, keeps what failed and sends the run back to the coder until nothing does. `checks.toml` hands its failures back as an output, and the `looprail` step puts them in the state:

```toml
[state.failures]
type = "list"
description = "The checks that failed in the last round."
items = { name = { type = "string" }, report = { type = "string" } }

[[step.code]]
kind = "agent"
description = "Implements the task, or fixes the failures."
agent = { name = "coder" }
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
```

`code.md` tells the coder to read `failures` with `state_get`. A round with no failure sets the list empty, so the gate passes. Without this LRP the file needs a shell step between `checks` and `passing` that writes each failure to `$LOOPRAIL_STATE_UPDATES`, as `tally` does in [LRP-0029](#lrp-0029-run-state).

When `checks.toml` hands back the failed checks and the failed tests as two outputs, the step starts the list afresh from one and adds the other:

```toml
[[step.checks]]
kind = "looprail"
description = "Runs the checks and the tests."
needs = ["code"]
looprail = "checks.toml"
state_update = {
  set = { failures = "{{ outputs.checks }}" },
  append = [{ failures = "{{ outputs.tests }}" }]
}
```

A review gate whose findings wait in the state for the coder it sends the run back to. The update is applied when the gate rejects, before `code` runs again:

```toml
[state.findings]
type = "list"
description = "What the last review asked to have fixed."
items = { title = { type = "string" }, body = { type = "string" } }

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["code"]
agent = { name = "reviewer" }
brief = "review.md"
accept = "accept"
on_fail = "code"
max_loops = 3
state_update = {
  set = { findings = "{{ outputs.findings }}" }
}

[step.review.outputs]
findings = {
  type = "list",
  description = "What needs fixing.",
  items = { title = { type = "string" }, body = { type = "string" } }
}
```

A person's answer kept as a string, and a for_each step whose items each add two of their outputs to one list:

```toml
[state.direction]
type = "string"
description = "What the person asked for."

[state.problems]
type = "list"
description = "Every problem the linters found."
items = { file = { type = "string" }, message = { type = "string" } }

[[step.ask]]
kind = "human"
description = "Asks what to build."
ask = "What should this change do?"
state_update = {
  set = { direction = "{{ outputs.answer }}" }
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
  type = "list",
  description = "The errors in this package.",
  items = { file = { type = "string" }, message = { type = "string" } }
}
warnings = {
  type = "list",
  description = "The warnings in this package.",
  items = { file = { type = "string" }, message = { type = "string" } }
}
```

`problems` ends with the first package's errors, then its warnings, then the second package's, and so on.

Each of these fails to load:

- `set = { nope = "{{ outputs.failures }}" }`, when the file has no `[state.nope]`.
- `set = { failures = "{{ steps.checks.outputs.failures }}" }`, and `"found: {{ outputs.failures }}"`: neither is one reference to the step's own output.
- `set = { direction = "{{ outputs.errors }}" }`: a `list` into a `string`.
- `append = [{ direction = "{{ outputs.answer }}" }]`: `direction` is not a `list`.
- `append = { problems = "{{ outputs.errors }}" }`: `append` is a list of tables, not a table.
- `set` on `lint`, which has `for_each`.
- `run = ["echo {{ outputs.errors }}"]`: the reference stands outside `state_update`.

In JSON `state_update` is an object, `set` an object of strings, and `append` an array of such objects.

## Compatibility

Adds one step field and a reference that is valid only in it, and changes the meaning of no file. A file that does not set the field runs as today. The sentence of [LRP-0029](#lrp-0029-run-state) that only `agent` and `shell` steps change state now covers what a step does while it runs, and an update is the third way a value gets there.
