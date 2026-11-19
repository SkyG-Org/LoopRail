---
lrp: 1
title: Spec versioning
author: Ariel Sosnovsky
status: implemented
type: breaking
since: 0.1.0
supersedes:
migration: 0.1.0
---

## Motivation

A looprail file has no version marker. Once files are in use, any change to the spec, its fields, step kinds or load rules, can break them silently, and a file cannot say which spec it was written for. A loader that reads a file written for a newer spec should say so, and an agent that meets an old file should be able to find what to change.

## Specification

### The metadata table

A file declares its spec version in a `[metadata]` table, which also holds what used to sit at the top level:

| Field          | Holds                                                    |
| -------------- | -------------------------------------------------------- |
| `spec_version` | The spec version the file is written for. Required.      |
| `name`         | The looprail's name, moved from the top level. Required. |
| `description`  | One sentence on what it does, moved from the top level.  |

A key the table does not have fails, naming it, like a key of `[config]`. A file that sets `name` or `description` both at the top level and in `[metadata]` fails. Once this LRP is implemented, a file with no `[metadata]` table is unversioned and fails to load.

### Versions

`spec_version` is plain semver, `MAJOR.MINOR.PATCH`, with no `v`, no pre-release and no short form such as `0.1`. The first version is `0.1.0`. Each LRP that is implemented bumps the spec's version, as [LRP-0000](#lrp-0000-spec-proposals) sets out: MINOR for a feature or a change, MAJOR for a break, PATCH for a clarification.

A looprail built for spec X.Y.Z loads a file whose major version is X and whose version is no higher than X.Y.Z. So a looprail for 1.2.3 loads 1.0.1 and 1.2.0. It fails on 1.2.4 and 2.0.1, saying to upgrade looprail, and on 0.3.5, an older major version, pointing to the migration guide the file needs.

### Since

Every field and step kind records the spec version that added it, its `since`, and the LRP that did. A file may use only what exists at the version it declares: a file that declares 0.1.0 and sets a field added in 0.1.3 fails, naming the field and both versions. Everything in the spec when this LRP is implemented is since 0.1.0.

### Moving a file over

There is no `looprail migrate`. A file moves to a new major version by hand, following the version's migration guide. The guides are pages of the spec, as `looprail spec migrations/0.1.0`, and the MCP tool `get_looprail_migration` returns the guides a file needs, from its declared version, or from no version, to the spec of the running looprail. `validate_looprail` points to the tool when a file is unversioned or of an older major version.

## Examples

Before, an unversioned file:

```toml
name = "hello"
description = "Says hello."

[[step.greet]]
kind = "shell"
description = "Greets."
run = ["echo", "hello"]
```

After, spec 0.1.0:

```toml
[metadata]
spec_version = "0.1.0"
name = "hello"
description = "Says hello."

[[step.greet]]
kind = "shell"
description = "Greets."
run = ["echo", "hello"]
```

## Compatibility

Every existing file is unversioned, and fails to load once this LRP is implemented, until it gains a `[metadata]` table. While the spec moves over, the loader takes both forms; the release that implements this LRP takes only the new one.

## Migration

Add a `[metadata]` table with `spec_version = "0.1.0"`, and move `name` and `description` into it. See [Migrating to 0.1.0](#migrating-to-010).
