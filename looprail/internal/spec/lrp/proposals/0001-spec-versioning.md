---
lrp: 1
title: Spec versioning
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A file that does not say which spec it was written for can be broken silently by any later change to the spec, its fields, step kinds or load rules. A loader that reads a file written for a newer spec should say so, and an agent that meets a file of an older major version should be able to find what to change.

## Specification

### The metadata table

A file declares its spec version in a `[metadata]` table, which also holds what the file is:

| Field          | Holds                                                |
| -------------- | ---------------------------------------------------- |
| `spec_version` | The spec version the file is written for. Required.  |
| `name`         | The looprail's name. Required.                       |
| `description`  | One sentence on what it does.                        |

A key the table does not have fails, naming it, like a key of `[config]`. A file with no `[metadata]` table fails to load, and `name` or `description` at the top level is an unknown field.

### Versions

`spec_version` is three numbers, `MAJOR.MINOR.PATCH`, with no `v`, no pre-release and no short form such as `0.1`. The first version is `0.1.0`. Each LRP that is implemented bumps one of the three, as [LRP-0000](#the-type-of-an-lrp-lrp-0000) sets out: PATCH for a feature or a clarification, MINOR for a change, MAJOR for a break. These bumps apply from 0.6.0; up to 0.5.0, a feature or a change bumped the MINOR.

A looprail built for spec X.Y.Z loads a file whose major version is X and whose version is no higher than X.Y.Z. So a looprail for 1.2.3 loads 1.0.1 and 1.2.0. It fails on 1.2.4 and 2.0.1, saying to upgrade looprail, and on 0.3.5, an older major version, pointing to the migration guide the file needs.

### Since

Every field and step kind records the spec version that added it, its `since`, and the LRP that did. A file may use only what exists at the version it declares: a file that declares 0.1.0 and sets a field added in 0.1.3 fails, naming the field and both versions. Everything in the spec when this LRP is implemented is since 0.1.0.

### Moving a file over

There is no `looprail migrate`. A file moves to a new major version by hand, following the version's migration guide. The guides are pages of the spec.

## Examples

A file at spec 0.1.0:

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

0.1.0 is the first version of the spec, so there are no earlier files to move over.
