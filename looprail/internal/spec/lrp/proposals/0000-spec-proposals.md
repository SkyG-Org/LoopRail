---
lrp: 0
title: Spec proposals
author: Ariel Sosnovsky
status: implemented
type: clarification
since: 0.1.0
supersedes:
migration:
---

## Motivation

Files written for one version of the looprail spec must keep working, or say plainly what to change. A change to the spec that lands with no record of what changed, why, and how to move a file over leaves the people and agents who write looprails guessing. Specs such as the Compose spec and Nostr's NIPs solve this with numbered proposals: one short document per change, kept for good.

## Specification

Every change to the looprail file format is a proposal, an LRP, numbered from 0000 up. A change to the format is any change to its fields, step kinds, types, load rules or their meaning. A fix to the wording of a page that changes no meaning needs no LRP.

An LRP is a Markdown file, `looprail/internal/spec/lrp/proposals/<NNNN>-<slug>.md`, so the binary embeds it and `looprail spec` and the MCP tools serve it. It starts with front matter, `key: value` lines between two `---` lines:

| Key          | Holds                                                                                                                                                                                                                                                                                     |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `lrp`        | Its number, which the file's name starts with, four digits wide.                                                                                                                                                                                                                          |
| `title`      | A few words on what it changes.                                                                                                                                                                                                                                                           |
| `author`     | Who wrote it.                                                                                                                                                                                                                                                                             |
| `status`     | `draft`, `accepted`, `implemented`, `rejected` or `superseded`.                                                                                                                                                                                                                           |
| `type`       | `feature` (adds to the format), `change` (changes it, and every file that loaded and could run still loads, and a field that did nothing may now do what it names), `breaking` (a file that ran may fail, or mean something else) or `clarification` (says what the format already does). |
| `since`      | The spec version that implemented it. Required once it is `implemented`.                                                                                                                                                                                                                  |
| `supersedes` | The numbers of the LRPs it replaces, separated by commas.                                                                                                                                                                                                                                 |
| `migration`  | The version of the migration guide it needs. Required for a `breaking` LRP.                                                                                                                                                                                                               |

The body has no title of its own, since the generator writes one from `title`, and holds these sections, in this order:

- **Motivation**: the problem, and why the format should change.
- **Specification**: exactly what changes, field by field and rule by rule.
- **Examples**: files before and after, in TOML and JSON where they differ.
- **Compatibility**: which files still load, and which fail or change meaning.
- **Migration**, for a breaking LRP: what a file must change, in short. The full steps are in the migration guide.

Each breaking version has a migration guide, `looprail/internal/spec/lrp/migrations/<version>.md`, whose front matter holds `to` (its version, which names the file), `from` (the version before it) and `lrp` (the breaking LRPs it covers, separated by commas). It says what changed and why, shows files before and after in TOML and JSON, and lists the steps to move a file by hand. There is no command that rewrites a file.

### The life of an LRP

1. A proposal's pull request adds its file with the status `draft`, or `accepted` once the maintainers agree to it. It may merge before any code changes.
2. The pull request that implements it sets the status `implemented` and `since` to the new spec version, and bumps `spec.Version`: the MINOR version for a feature or a change, the MAJOR version for a breaking LRP, and the PATCH version for a clarification. A breaking LRP adds its migration guide in the same pull request.
   - A new or changed field or kind needs an entry in `spec.SinceTable`, keyed by its place (`KindPlace(kind)` for a kind).
   - The entry names the LRP and the spec version. Once the LRP is implemented, the version must match the LRP's `since`.
   - The implementing pull request adds these entries along with the `spec.Version` bump.
3. An LRP that will not be built is `rejected`. One that a later LRP replaces is `superseded`, and the later one names it in `supersedes`.

An LRP's number never changes and its file is never removed.

### What the generator checks

The generator writes each LRP and guide into the spec's pages, with an index of the LRPs and a changelog of the implemented ones by version. It fails on two LRPs with one number, an unknown status or type, an implemented LRP with no `since`, a breaking LRP with no migration guide, and a guide that names an LRP that does not exist. It also fails on:

- a field or kind with no `since` entry;
- a `since` that names an LRP that is missing, or is neither implemented nor accepted;
- a `since` whose version differs from the LRP's `since`;
- a `spec.Version` lower than the highest `since`.

The generator adds the LRP's number to each heading of its body, and a guide's version to each of its headings, so their anchors stay unique across the spec.

## Examples

The front matter of a feature, once implemented:

```markdown
---
lrp: 7
title: Step timeouts
author: A. Writer
status: implemented
type: feature
since: 0.2.0
supersedes:
migration:
---
```

## Compatibility

This LRP changes no file. It sets out how every later change is made.
