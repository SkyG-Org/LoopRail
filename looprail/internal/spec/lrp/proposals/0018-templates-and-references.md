---
lrp: 18
title: Templates and references
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Steps are only useful together when one can use what another produced. Text fields need a way to name an input or an earlier step's output, plain enough for anyone to read, and strict enough that every name is checked at load rather than failing halfway through a run.

## Specification

- A template is text holding references in `{{ }}`, each holding exactly one reference, never an expression. Templates may appear in `run`, a brief's text, `ask`, `cwd`, `state`, `for_each`, the request fields of an api or mcp step, a derived input, and `when`, which holds an expression ([LRP-0019](#lrp-0019-conditional-steps)).
- A reference is `inputs.<name>`; `steps.<name>.outputs.<output>`, `.outputs` (a for_each step's entries), `.status`, `.loops` or `.accepted`; `each` or `each.<field>` ([LRP-0020](#lrp-0020-for-each)); or `env.<NAME>`, only in the request fields of an api or mcp step ([LRP-0013](#lrp-0013-api-steps)).
- A name is letters, digits, `_` and `-`, starting with a letter or `_`; any other name is written in double quotes.
- A reference to a step must go through `needs`, directly or through other steps. Every reference is checked at load: its step, its output and, where known, its type.
- In a shell command a reference becomes one quoted word ([LRP-0021](#lrp-0021-shell-quoting)). Elsewhere it is plain text, and a list or object is written as JSON. A reference to something with no value fails the step when it is substituted.

The full text is [References](#references), [Rules for templates](#rules-for-templates) and [Rules for references](#rules-for-references).

## Examples

```toml
[[step.merge]]
kind = "human"
description = "Asks a person whether to merge."
needs = ["code", "review"]
ask = "Merge {{ inputs.branch }} after {{ steps.review.loops }} reviews? {{ steps.code.outputs.summary }}"
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
