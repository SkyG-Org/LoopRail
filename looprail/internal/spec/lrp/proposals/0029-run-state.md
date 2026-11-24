---
lrp: 29
title: Run state
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.4.0
supersedes:
migration:
---

## Motivation

A run has no place to keep what it learns as it goes. A check step that finds errors can only hand them on as its outputs, which the next step must name, or write them to a file in the worktree, which nothing checks and every later step must parse. A loop that checks, fixes and checks again has nowhere to keep the errors still open, and a fixer that clears some of them has no way to say so but through outputs of its own, which the check step cannot read back.

This LRP gives a file a `[state]` table: named, typed values that live for the whole run, that any step may read, and that agent and shell steps may change while they run. It is a feature: it adds a table and a reference namespace, and every file that loads today loads and means the same.

## Specification

### Declaring state

- A file's top-level `[state.<name>]` declares one value, with the fields of an output: `type`, `description` (required), `values`, `min`, `max`, `min_length`, `max_length` and `items` ([LRP-0017](#lrp-0017-outputs)). The types are those of an output: `string`, `enum`, `bool`, `int`, `float` and `list`.
- `default` sets the value the run starts with, checked against the declaration when the file loads. Without it a `string` starts empty, a `bool` as `false`, an `int` as `0`, a `float` as `0.0` and a `list` empty. An `enum` with no `default` fails to load.
- A state name follows the rules of an output name, and may not be the name of an input or a step.

### Reading state

- `state.<name>` is a reference ([LRP-0018](#lrp-0018-templates-and-references)) wherever a step's reference may stand: in a brief, a `run` entry, `when`, `for_each`, a request field, and a child's `inputs`. It always has a value, so it never skips a step the way a reference with no value does.
- A step reads the state as it was when the step started. What another step changes while it runs is seen by the steps that start after the change.
- The reference takes the type of the declaration: a `when` that compares an `enum` is checked against its `values`, and a `for_each` over a `list` gets its `items`.

### Changing state

Only `agent` and `shell` steps change state. There are two operations: `set` replaces a value, and `append` adds entries to a `list`. Each value is checked against its declaration before it is applied, and a value that fails the check changes nothing.

- **Agent.** The agent's session gets a tool server of looprail's own, besides the servers the file names, with three tools: `state_get` returns one value or all of them, `state_set` sets one value, and `state_append` appends entries to a list. A failed check comes back as the tool's error, naming the state and the rule it broke, so the agent can try again. The prompt lists the state the file declares, with each description.
- **Shell.** `$LOOPRAIL_STATE` names a file holding the state as one JSON object, written when the step starts. `$LOOPRAIL_STATE_UPDATES` names a file, empty when the step starts, that the commands write to: `KEY=value` lines set a value, `KEY+=value` lines append to a list, and a `list` or an appended entry must be JSON, as in `$LOOPRAIL_OUTPUTS`. The file is read after each entry of `run`, its lines applied in order and then cleared, so a later entry and the steps that start after it see the change. A line that fails the check fails the step at that command, naming the state and the rule.
- A gate reads state and does not change it: an `agent-gate` gets no state tools, and a `shell-gate` gets `$LOOPRAIL_STATE` but no `$LOOPRAIL_STATE_UPDATES`. A `decision-model`, `human`, `api`, `mcp` or `looprail` step reads it through references only.
- Changes are applied in the order they reach the run. Steps running at once each read the state as it was when they started, so two that `set` the same value leave the last one's, and two that `append` to the same list leave both their entries.
- Each change is written to the step's log, with the step that made it.

### State across runs and looprails

- The state is kept in the run folder and in its checkpoint. `--continue` picks it up as it was, with or without `--redo`; a step run again does not undo what it changed. `on_fail` sending the run back to a step does not reset it either. Only `--fresh` starts from the defaults, as it starts the run over.
- State belongs to the file that declares it. A looprail a `looprail` step runs has its own, from its own `[state]` and defaults, and so does each run of a for_each looprail step. A child reads none of its parent's.
- A file's `[outputs.<name>].from` may name `{{ state.<name> }}` as well as a step's outputs ([LRP-0024](#lrp-0024-outputs-of-a-looprail)). The output takes the state's type, holds the value the run ended with, and always has a value. That is how a parent reads a child's state: as the child's outputs, which a shell step of the parent may fold into the parent's own state.

### Load rules

- A `[state]` entry whose `type` is not one of the six, or whose `default`, `values` or bounds break the rules of an output, fails as the output would.
- `state.<name>` naming no entry of `[state]` fails, naming the reference. `state` on its own, with no name, fails.
- `[outputs.<name>].from` naming `state.<name>` is checked when the file loads, like one naming a step's outputs.

## Examples

`check-fix.toml` keeps the open errors in state. The check sets what it finds, the fixer clears what it fixed, and a gate that reads the state sends the run back to the check until nothing is left open:

```toml
[metadata]
spec_version = "0.4.0"
name = "check-fix"
description = "Runs the checks, fixes what they find, and checks again."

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
brief = "fix.md"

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
```

`fix.md` tells the coder to call `state_get` for `errors`, fix each one, and `state_set` `errors` to the ones it could not fix. If it sets `errors` to a string, the tool refuses, says `errors` is a list, and the coder tries again. A reference sits in a shell command as its own word ([LRP-0021](#lrp-0021-shell-quoting)), so the check copies `{{ state.passes }}` into a variable before its arithmetic, and the gate reads the list from `$LOOPRAIL_STATE`, since a `when` has no list to compare it with.

`release.toml` runs it and keeps the errors it left in a list of its own:

```toml
[metadata]
spec_version = "0.4.0"
name = "release"

[state.open_errors]
type = "list"
description = "The errors the check-fix run left open."
items = { file = { type = "string" }, message = { type = "string" } }

[[step.child]]
kind = "looprail"
description = "Checks and fixes the tree."
looprail = "check-fix.toml"

[[step.tally]]
kind = "shell"
description = "Records each error the child left open."
needs = ["child"]
for_each = "{{ steps.child.outputs.errors }}"
run = ["F={{ each.file }} M={{ each.message }}; jq -cn --arg file \"$F\" --arg message \"$M\" '$ARGS.named' | sed 's/^/open_errors+=/' >> $LOOPRAIL_STATE_UPDATES"]
```

Each item of `tally` runs at once and appends its own entry, so `open_errors` ends with them all.

`check-fix.toml` fails to load if `[state.errors]` has no `description`, if a step reads `{{ state.nope }}`, or if `[state.mode]` is an `enum` with no `default`. A step's `env` may not set `LOOPRAIL_STATE` or `LOOPRAIL_STATE_UPDATES`, by the rule that reserves the prefix ([LRP-0006](#lrp-0006-steps)).

## Compatibility

Adds a table, a reference namespace, two environment variables of a shell step and a tool server of an agent step, and changes the meaning of no 0.2.0 file. A file with no `[state]` runs as today: no tool server is added, and the two variables are set to empty files.
