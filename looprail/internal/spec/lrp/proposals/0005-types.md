---
lrp: 5
title: Types
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Values cross from a caller to a step, and from one step to the next, often written by an agent. A declared type with bounds lets the loader check every reference before the run, and lets the run reject a value that does not fit before a later step acts on it.

## Specification

- Inputs, outputs and the fields of a list's items declare a `type`. Inputs have `string`, `enum`, `bool`, `int` and `float`; outputs and item fields also have `list`.
- `string` takes `min_length` and `max_length`, counted in characters. `enum` needs `values`, a non-empty list. `int` and `float` take `min` and `max`, and an `int`'s bounds are whole numbers. `list` takes `items`, the fields each item, an object, holds; a list without `items` holds anything.
- A bound applies to its type only, `min` may not exceed `max` nor `min_length` `max_length`, and an empty `values` or `items` fails.
- Every static input and declared output has a `description`; an item field may have one. Only an input has a `default`, which must check out against its declaration.

The full text is [Types](#types) and [Rules for types](#rules-for-types).

## Examples

```toml
[step.review.outputs]
verdict_note = { 
    type = "string", 
    description = "Why, in a sentence.",
    min_length = 1,
    max_length = 200
}
severity = {
    type = "enum",
    description = "How bad the worst finding is.",
    values = ["low", "high"]
}
findings = {
    type = "list",
    description = "One item per problem.",
    items = {
        title = { type = "string" },
        line = { type = "int", min = 1 }
    }
}
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
