---
lrp: 33
title: Version bump by type
author: Ariel Sosnovsky
status: implemented
type: change
since: 0.8.0
supersedes:
migration:
---

## Motivation

[LRP-0000](#lrp-0000-spec-proposals) bumps the MINOR version for a feature and for a change alike. A feature adds something no file used before, and a change keeps a part the format already has working in a second way, or deprecates it. Both take a MINOR, so the version does not say which of the two a release brought, and a deprecation costs as much as a new kind.

This LRP lets the type of an LRP pick the part of the version it bumps, so that a file author reads from the version how much the format grew and how much of it moved.

## Specification

### The type picks the bump

An LRP's type says what it does to the files that already load. Implementing it bumps the part of the spec version, `MAJOR.MINOR.PATCH`, that its type names:

| Type            | What it does                                                                                                                                              | Bumps |
| --------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ----- |
| `feature`       | Adds to the format something no file used before, such as a field, a kind, a type or a table. Every file that loaded still loads and means the same.     | PATCH |
| `change`        | Changes a part the format already has and keeps the old way working: a second way to write it beside the first, or a deprecation. Every file that loaded still loads and means the same. | MINOR |
| `breaking`      | Removes or changes a part of the format, so a file that loaded may fail or mean something else.                                                          | MAJOR |
| `clarification` | Says what the format already does.                                                                                                                        | PATCH |

- An LRP that does more than one of these takes the type with the largest bump.
- A MINOR bump sets PATCH to 0, and a MAJOR bump sets MINOR and PATCH to 0.
- A deprecation warns and removes nothing, so it is a `change`. Removing the part is a `breaking` LRP of its own.
- Adding a field to a step is a `feature`. A second schema for types that loads beside the first is a `change`, and dropping the first is `breaking`.

### Where it applies from

This LRP is a `change`, so it bumps the MINOR of the spec that was current when it was implemented, which was 0.7.0, and the spec that implements it is 0.8.0. (The 0.7.0 it first named was taken by [LRP-0034](#lrp-0034-temp-folders-for-a-run), a feature that bumped the MINOR under the old rule.) The table applies to every LRP implemented from this one on. Every version up to and including 0.7.0 keeps its number and meaning, and bumped as before: the MINOR for a feature or a change. So the versions 0.2.0 to 0.7.0 each brought one feature, and stay as they are.

### Text it changes

Implementing this LRP edits these, and no file format rule:

- [LRP-0000](#lrp-0000-spec-proposals): a section on the type of an LRP that holds the table, the `type` row of the front matter, and step 2 of the life of an LRP.
- [LRP-0001](#lrp-0001-spec-versioning): the sentence of its Versions section on what each LRP bumps.
- The Versions section of the file page, which says what the patch, the minor and the major are.

### LRP-0030

[LRP-0030](#lrp-0030-deprecate-inline-agents) is a `change`: it deprecates a part the format already has and keeps it working. Under this table it is a MINOR bump of the version that is current when it is implemented, instead of the patch its text first asked for, and its Version section and examples name that version.

## Examples

The front matter of a feature, once implemented on top of spec 0.8.0, the version that implements LRP-0033:

```markdown
---
lrp: 7
title: Step timeouts
author: A. Writer
status: implemented
type: feature
since: 0.8.1
supersedes:
migration:
---
```

A `change` implemented next would be `since: 0.9.0`, and a `breaking` LRP after it `since: 1.0.0`.

## Compatibility

Changes no file. A file written to any version loads and means what it did, and a file keeps declaring the `spec_version` it needs. Only the number a later LRP takes changes: after 0.8.0, a feature that would have made 0.9.0 makes 0.8.1, and a `change` makes 0.9.0.
