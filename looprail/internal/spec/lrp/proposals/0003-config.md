---
lrp: 3
title: Config
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Some settings apply to a whole run rather than to one step, such as running every step inside the project's Nix dev shell so each has the same tools. They need one place in the file, apart from the steps.

## Specification

- A `[config]` table holds the settings for the whole file. A file without it loads with every setting off, and a key the table does not have fails, naming it.
- `enable_nix`, true or false, runs the whole of `looprail run` inside the Nix dev shell of the directory it was started in: from its `flake.nix` through `nix develop`, or else from its `shell.nix` through `nix-shell`. Parent directories are not searched. A run already inside a Nix shell, with `IN_NIX_SHELL` set, carries on as it is. Outside one, the looprail must come from a file, not stdin. Only the file given to `run` counts; `enable_nix` in a file a `looprail` step runs has no effect.

The full text is [Config](#config) and [The Nix dev shell](#the-nix-dev-shell).

## Examples

```toml
[metadata]
spec_version = "0.1.0"
name = "config"

[config]
enable_nix = true

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
