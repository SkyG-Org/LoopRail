---
lrp: 8
title: Shell steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Much of a loop is plain commands: making a branch, building, running the tests, pushing. They need no agent, and should run as written, with their results passed on to later steps.

## Specification

- `kind = "shell"` needs `run`, a non-empty list of shell commands. It declares outputs ([LRP-0017](#lrp-0017-outputs)).
- Each entry of `run` runs through `sh -c` in the step's `cwd`, in order, with stdin closed, and the step fails at the first that exits non-zero. Each is a template under the shell quoting rules ([LRP-0021](#lrp-0021-shell-quoting)). Its line and exit go to the step run's log folder in the run folder, with its whole output when it fails.
- The commands write the step's outputs to the file named by `$LOOPRAIL_OUTPUTS`, as `KEY=value` lines or one JSON object, and `$LOOPRAIL_CURRENT_RUN_DIR` holds the run folder's path.

The full text is [`shell` steps](#shell-steps).

## Examples

```toml
[[step.branch]]
kind = "shell"
description = "Makes the branch and says its name."
run = [
  "git switch -c {{ inputs.branch }}",
  "echo name={{ inputs.branch }} >> \"$LOOPRAIL_OUTPUTS\""
]

[step.branch.outputs]
name = {
  type = "string",
  description = "The branch it made."
}
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
