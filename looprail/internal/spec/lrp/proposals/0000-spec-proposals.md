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

Every change to the looprail file format is a proposal, an LRP, numbered from 0000 up. A fix to the wording of a page that changes no meaning needs no LRP.

### What an LRP covers

An LRP specifies the file: what an author writes, in TOML or JSON, and what a run of it means. That is:

- the file's fields, tables, step kinds and types, and the load rules that accept or reject a file;
- what each field means when the file runs, as far as an author can observe and rely on it, such as the order of a retry, which steps take a slot of a limit, what a timeout does to a step, and what the operator does on an event;
- the contracts a step reads or writes at run time, such as the `$LOOPRAIL_*` variables, the outputs file and the names of the tools a step's agent is given.

### What an LRP leaves out

An LRP says nothing of how looprail implements the file. Each of these can change without an LRP:

- the command line: commands, flags, exit codes and what `validate` or `doctor` print;
- the front ends: the terminal, the web page, the `--std` protocol and the MCP tools;
- the run folder: its layout, its logs, checkpoints, events and telemetry;
- the engine: how steps are scheduled, how a process is stopped and how long it is given, how harnesses are spoken to, and the operator's internal tools and sandbox;
- the code: its packages, its generator and its checks.

Where the meaning of a field depends on one of these, the LRP states the behaviour an author sees and leaves the mechanism open. "A step that runs past its timeout is stopped, and is given a short grace period first" is spec; the signal sent and the length of the grace period are not. The user docs describe the current implementation.

### The file of an LRP

An LRP is a Markdown file in the repo's proposals folder, named `<NNNN>-<slug>.md`. It starts with front matter, `key: value` lines between two `---` lines:

| Key          | Holds                                                                                                                                                                                                                   |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `lrp`        | Its number, which the file's name starts with, four digits wide.                                                                                                                                                        |
| `title`      | A few words on what it changes.                                                                                                                                                                                         |
| `author`     | Who wrote it.                                                                                                                                                                                                           |
| `status`     | `draft`, `accepted`, `implemented`, `rejected` or `superseded`.                                                                                                                                                         |
| `type`       | `feature` (adds to the format), `change` (changes a part it has and keeps the old way working, or deprecates it), `breaking` (a file that loaded may fail, or mean something else) or `clarification` (says what the format already does). [The type picks the bump](#the-type-of-an-lrp-lrp-0000). |
| `since`      | The spec version that implemented it. Required once it is `implemented`.                                                                                                                                                |
| `supersedes` | The numbers of the LRPs it replaces, separated by commas.                                                                                                                                                               |
| `migration`  | The version of the migration guide it needs. Required for a `breaking` LRP.                                                                                                                                             |

The body has no title of its own, since the generator writes one from `title`, and holds these sections, in this order:

- **Motivation**: the problem, and why the format should change.
- **Specification**: exactly what changes, field by field and rule by rule. It names no command, flag, file of the run folder, event or signal.
- **Examples**: files before and after, in TOML and JSON where they differ.
- **Compatibility**: which files still load, and which fail or change meaning.
- **Migration**, for a breaking LRP: what a file must change, in short. The full steps are in the migration guide.

Each breaking version has a migration guide, a Markdown file in the repo's migrations folder named `<version>.md`. Its front matter holds `to` (its version, which names the file), `from` (the version before it) and `lrp` (the breaking LRPs it covers, separated by commas).

A guide says what changed and why, shows files before and after in TOML and JSON, and lists the steps to move a file in its `## Steps` section. Each step starts with its fix id, a short name such as `schema-from-type` that no other step of the guide has, then its mark, **automatic** or **by hand**, as in `` `schema-from-type` (automatic): ``.

An automatic step is a rewrite with one right answer; a by hand step needs the author's choice. A breaking LRP ships a migrator for its automatic steps, in the pull request that implements it, which rewrites a file by those steps and names each place a by hand step left.

### The type of an LRP

An LRP's type says what it does to the files that already load. Implementing it bumps the part of the spec version, `MAJOR.MINOR.PATCH`, that its type names:

| Type            | What it does                                                                                                                                                                           | Bumps |
| --------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----- |
| `feature`       | Adds to the format something no file used before, such as a field, a kind, a type or a table. Every file that loaded still loads and means the same.                                  | PATCH |
| `change`        | Changes a part the format already has and keeps the old way working: a second way to write it beside the first, or a deprecation. Every file that loaded still loads and means the same. | MINOR |
| `breaking`      | Removes or changes a part of the format, so a file that loaded may fail or mean something else.                                                                                        | MAJOR |
| `clarification` | Says what the format already does.                                                                                                                                                     | PATCH |

- An LRP that does more than one of these takes the type with the largest bump.
- A MINOR bump sets PATCH to 0, and a MAJOR bump sets MINOR and PATCH to 0.
- A deprecation warns and removes nothing, so it is a `change`. Removing the part is a `breaking` LRP of its own.
- Adding a field to a step is a `feature`. A second schema for types that loads beside the first is a `change`, and dropping the first is `breaking`.
- The table applies to every LRP implemented from [LRP-0033](#lrp-0033-version-bump-by-type), which is spec 0.8.0. The versions up to 0.7.0 bumped the MINOR for a feature or a change, and keep their numbers.

### The life of an LRP

1. A proposal's pull request adds its file with the status `draft`, or `accepted` once the maintainers agree to it. It may merge before any code changes.
2. The pull request that implements it sets the status `implemented` and `since` to the new spec version. It bumps the spec version by its type, as [The type of an LRP](#the-type-of-an-lrp-lrp-0000) sets out: the PATCH version for a feature or a clarification, the MINOR version for a change, and the MAJOR version for a breaking LRP. A breaking LRP adds its migration guide in the same pull request, and the migrator for the guide's automatic steps beside it. Every field and kind it adds or changes records the LRP and the version that brought it.
3. An LRP that will not be built is `rejected`. One that a later LRP replaces is `superseded`, and the later one names it in `supersedes`.

An LRP's number never changes and its file is never removed. Its text may be edited to take out what this LRP leaves out, which changes no file and needs no new version.

How the repo checks LRPs and lays them out in the spec's pages is in its development docs.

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
