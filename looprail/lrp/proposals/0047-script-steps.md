---
lrp: 47
title: Script steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.2.7
supersedes:
migration:
---

## Motivation

A shell step runs a command, but its result is an exit status and a text file. It has no named runtime, no typed JSON input, and no reusable script file that a run must keep unchanged. Authors should be able to run a short computation over JSON data through a named runtime, whether looprail provides that runtime itself or the file names an external command.

## Specification

### Script steps

`kind = "script"` has `runtime`, one of `script` (inline text) or `file` (a path resolved as a `brief` file is), and may set `input`, `outputs`, `state_update`, `timeout`, `retries` and `retry_delay`. The common fields of a step apply. It has no `accept_exit`, `agent` or `brief`.

The script text is literal; text that looks like a template in it is not rendered. `input`, unset as `{}`, is one JSON value whose strings are templates, rendered as the `body` of an api step is: a string that is one reference alone keeps the referenced value's type. References follow `needs`, and `input` may not reference `env`.

A script receives the rendered `input` as one JSON value and returns one JSON result. A result that is written as text, or printed, is not part of the result. If the step declares `outputs`, the result is an object holding exactly those outputs, each checked by its schema. If it declares none, the result must still be a JSON value and is ignored. A script changes run state only through `state_update`.

`timeout`, `retries` and `retry_delay` work as on a shell step. A script step takes a slot of `[limits.script]`, a new limit key with the same rules and resolution as `[limits.shell]`; each `for_each` item takes its own slot, and a retry keeps the slot it has.

A `file` is read when the looprail loads, and a resumed run uses the contents it loaded.

### Runtimes

`runtime` is a string. It names either a `[runtimes.<name>]` table of the file or a builtin runtime that looprail provides. A runtime that is neither fails to load.

A builtin runtime runs the script itself. Looprail may provide builtin runtimes; their names are reserved, and a `[runtimes.<name>]` table cannot use one. Each builtin runtime's own script language is specified with that runtime; it has the input and result contract above.

`[runtimes.<name>]` describes an external runtime. It is file-local, not inherited by a nested looprail, and no step of another file can name it.

| Field | Type | Required | Holds |
| ----- | ---- | -------- | ----- |
| `command` | list of strings | yes | The command and its arguments; the first is not blank. The script is saved as a file and its path is the last argument. |

An external runtime command is run with the rendered `input` as one JSON value on standard input. It writes one JSON result on standard output and exits 0. Any other exit, termination, or output that is not one JSON value fails the step. Its standard error goes to the step's log. It runs in the step's working directory with the run's environment, as a shell command does.

### Load rules

| Rule | Fails when |
| ---- | ---------- |
| `script-source` | A script step sets neither or both of `script` and `file`, sets a blank `script`, or names a `file` that cannot be read. |
| `script-runtime` | `runtime` names neither a `[runtimes.<name>]` of the file nor a builtin runtime looprail provides. |
| `script-input` | `input` references `env`, an unknown name, or a step it does not need. |
| `runtimes-name` | A runtime name is empty or holds `"`, `{` or `}`, or is the name of a builtin runtime. |
| `runtimes-table` | A runtime has no `command`, holds another key, or its `command` is no list of strings with a non-blank first string. |
| `runtimes-unused` | No script step of the file names the runtime. |

A builtin runtime may reject a script when the file loads. An external runtime's script is checked when it runs.

## Examples

An external runtime, with an inline script and declared outputs:

```toml
[metadata]
name = "Triage"
description = "Counts the open issues."
spec_version = "1.2.7"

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
```

A script that takes its source from a file, through a builtin runtime.

```toml
[[step.notes]]
kind = "script"
description = "Summarizes the notes."
runtime = "builtin-name"  # a builtin runtime this looprail provides
file = "scripts/summarize"
input = { notes = "{{ steps.collect.outputs.notes }}" }
```

Two script steps capped by a run limit:

```toml
[limits.script]
max_parallel = 4

[[step.check]]
kind = "script"
description = "Checks one file."
for_each = "{{ state.files }}"
runtime = "builtin-name"  # a builtin runtime this looprail provides
file = "scripts/check"
input = { file = "{{ each }}" }
```

## Compatibility

This is a `feature` and bumps the PATCH version; every file that does not use `kind = "script"`, `[runtimes.<name>]` or `[limits.script]` loads and means the same. A file that uses one fails on an older looprail naming the unknown kind, field or table. No migration is needed.
