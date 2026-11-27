---
lrp: 24
title: Outputs of a looprail
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.1
supersedes:
migration:
---

## Motivation

A looprail step runs another looprail as one node, but gets nothing back from it but pass or fail. A caller that needs what the child made, such as the archive it built or the pull request it opened, has to pass it through files in the worktree, which nothing checks and every caller must parse.

## Specification

- A file's top-level `[outputs.<name>]` hands a value back to the `looprail` step that runs it. The caller reads it as `{{ steps.<step>.outputs.<name> }}`, or, for a for_each looprail step, in each entry of `{{ steps.<step>.outputs }}`.
- Each output has a `description`, required, and a `from`: exactly one reference to a step's outputs, `{{ steps.<name>.outputs.<output> }}`, or a for_each step's whole list, `{{ steps.<name>.outputs }}`. Nothing else may be in `from`, not text around the reference and not a step's `status`. The output takes the type of what `from` names: an enum keeps its values, so a caller's `when` that compares it is checked against them, and a list keeps its items, so a caller can run a for_each over it.
- Each `from` is checked when the file loads: the step must exist and have that output. The caller's references to a child's outputs are checked once the child has loaded, by the same rules as any step's outputs.
- A `looprail` step declares no outputs of its own. Its outputs are the `[outputs]` of the looprail it runs.
- An output has a value only when the step `from` names passed. If that step was skipped, failed or never ran, the output has no value, like any reference with no value, and there is no default. A child that fails still hands back the outputs its passed steps set, on the failed looprail step.

## Examples

`build.toml` builds an archive and hands back where it is, how it was built and which files went in:

```toml
[metadata]
spec_version = "0.1.1"
name = "build"
description = "Builds the release archive."

[[step.build]]
kind = "shell"
description = "Builds the archive and lists what went in."
run = ["./build.sh > $LOOPRAIL_OUTPUTS"]

[step.build.outputs]
path = { type = "string", description = "The archive." }
mode = { type = "enum", description = "How it was built.", values = ["fast", "full"] }
files = { type = "list", description = "The files in the archive.", items = { name = { type = "string" } } }

[outputs.archive]
description = "The archive it built."
from = "{{ steps.build.outputs.path }}"

[outputs.mode]
description = "Whether it was a fast or a full build."
from = "{{ steps.build.outputs.mode }}"

[outputs.files]
description = "The files in the archive."
from = "{{ steps.build.outputs.files }}"
```

`release.toml` runs it, checks each file, and publishes only a full build:

```toml
[metadata]
spec_version = "0.1.1"
name = "release"
description = "Builds, checks and publishes a release."

[[step.child]]
kind = "looprail"
description = "Builds the archive."
looprail = "build.toml"

[[step.check]]
kind = "shell"
description = "Checks that each file in the archive is not empty."
needs = ["child"]
for_each = "{{ steps.child.outputs.files }}"
run = ["test -s {{ each.name }}"]

[[step.publish]]
kind = "shell"
description = "Publishes a full build."
needs = ["check"]
when = "{{ steps.child.outputs.mode == 'full' }}"
run = ["./publish.sh {{ steps.child.outputs.archive }}"]
```

`release.toml` fails at load if it reads `{{ steps.child.outputs.nope }}` (step "child" has no output "nope"), or compares `mode` with `'slow'` ("slow" is not one of its values, fast and full). `build.toml` fails at load if a `from` names a step or output it does not have.

## Compatibility

Adds a field and changes the meaning of no 0.1.0 file.
