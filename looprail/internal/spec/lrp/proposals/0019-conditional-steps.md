---
lrp: 19
title: Conditional steps
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A loop branches: merge only when the review accepted, notify only when something changed, act on a decision model's choice. A step needs a condition, checked at load against the types of what it compares, that skips it when false.

## Specification

- `when` is one `{{ }}` holding an expression, true or false; the step is skipped when it is false. A `looprail` step has no `when`.
- The expression may hold references, `'strings'` or `"strings"` with no escapes, numbers, `true` and `false`, `==` and `!=`, `!`, `&&`, `||` and parentheses. `||` binds loosest, then `&&`, then `!`, then `==` and `!=`, which do not chain.
- Numbers compare by value, and values of different types are never equal. The file fails to load when it compares two known types that differ, uses a known non-boolean with `!`, `&&` or `||`, or compares an enum with a string that is not one of its values.
- A reference with no value equals nothing, so `==` is false and `!=` true.
- On a for_each step `when` is evaluated per item; items where it is false are skipped, and a step whose items were all skipped is skipped.

The full text is [when](#when) and [Rules for `when`](#rules-for-when).

## Examples

```toml
[[step.merge]]
kind = "shell"
description = "Merges the pull request once the review accepts it."
needs = ["review"]
when = "{{ steps.review.accepted && inputs.draft == false }}"
run = ["gh pr merge --merge"]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
