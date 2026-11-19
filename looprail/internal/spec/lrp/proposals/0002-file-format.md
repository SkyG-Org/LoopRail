---
lrp: 2
title: The file format
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A looprail is written by people and by agents, and read by a loader that must reject a mistake before any step runs. The file needs one plain shape, in a format both can write, with errors that say exactly which field is wrong.

## Specification

- A looprail is TOML, or JSON for a file named `.json` or a document on stdin that starts with `{`. JSON is turned into the same TOML document before it is decoded, so both give the same errors with the same field names, and `null` is not allowed anywhere.
- The top level holds `metadata` ([LRP-0001](#lrp-0001-spec-versioning)), `inputs`, `step`, `agents`, `harnesses`, `decision-models`, `limits` and `config`, each set out by the LRP of its part. Only `metadata` and `step` are required.
- A step is `[[step.<name>]]` in TOML, an array of tables holding exactly one element; in JSON, `step.<name>` is an object or a list holding one object. The order of the file is only the order of the list.
- A name of a step, named agent, harness or decision model must not be empty or hold `"`, `{` or `}`. A name that is not letters, digits, `_` and `-`, starting with a letter or `_`, is written in double quotes in references and errors.
- A field the format does not have fails, naming it. A field that takes a whole number also takes one written as a float, such as `2.0`; `2.5` fails.
- The whole file, every brief it reads and every looprail it runs are checked before anything is asked or run. A file that is not valid exits 2. Every error names its field by its path, as `step.fix.run[0]`, and the loader lists every error it finds.

The full text is [The file](#the-file) and [Rules for the file](#rules-for-the-file).

## Examples

The same looprail in TOML and in JSON:

```toml
[metadata]
spec_version = "0.1.0"
name = "hello"

[[step.hello]]
kind = "shell"
description = "Prints a greeting."
run = ["echo hello"]
```

```json
{
  "metadata": { "spec_version": "0.1.0", "name": "hello" },
  "step": {
    "hello": {
      "kind": "shell",
      "description": "Prints a greeting.",
      "run": ["echo hello"]
    }
  }
}
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
