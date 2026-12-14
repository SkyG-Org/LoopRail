# The structure check

This page covers `looprail-dev check structure`, which fails when a change adds to the module's design debt, and how to answer its failures. [Repository checks](checks.md) lists every other check.

The check runs the tests of `looprail/internal/structure` at the `commit` tier, so `looprail-dev hook pre-commit` runs it. Each gate is a test file there, with a TOML table beside it that lists what the gate lets pass and why, as `internal/structure/doc.go` says: `baseline.toml` lists what the tree already holds and why it may stay, and `layers.toml` holds the layer rules.

## Function copies

`copies_test.go` fails when a function body is in a second package and `baseline.toml` does not list it.

- A group is two or more function or method declarations, in different packages, whose bodies are equal once printed without comments and with all white space removed. The name, the receiver and the signature do not count.
- A body under 40 characters, once normalized, does not count, and nor does a function literal or a function in a `_test.go` file. The walk skips the folders named `testdata` or starting with `.` or `_`.
- A near-copy that differs by a name, a literal or a line is not a copy, and the check does not look for one.

The check fails on:

- A group no entry of `baseline.toml` lists.
- A place of a group that its entry lacks: a new copy of a listed body.
- A place an entry lists that the tree no longer has in that group, because the copy was removed, renamed or changed.
- An entry with both `debt` and `keep`, or neither.

So the file only shrinks, apart from a `keep` a reviewer accepted.

## The baseline

Each `[[function]]` entry is one group: its `places`, and exactly one of `debt` or `keep`.

```toml
[[function]]
places = [
  "internal/front/model/model.go sameItem",
  "internal/runner/confirm.go samePin",
]
debt = "#1561"
```

| Key | What it holds |
| --- | ------------- |
| `places` | Each place of the group, as its file, from `looprail/`, and its name, such as `internal/runner/confirm.go samePin`. A method is `T.Name`. There is no line, so an edit above it changes nothing |
| `debt` | The open issue whose fix removes the copy, as `#<number>` |
| `keep` | Why the copy is right by design |

No command writes `baseline.toml`: removing a copy is a design change, and each entry is edited by hand.

## Answering a failure

A new copy fails with its place and line, every other place of its group, what `baseline.toml` says of the group, and what to do:

```text
internal/front/tui/trail.go:809: sameItem has the body of 5 functions in other packages:
    internal/front/model/model.go:508  sameItem
    …
  baseline.toml lists this group as debt, with 5 places; this change makes it 6.
  Call one of them, or move it to a package both import. To keep a copy, give the group keep = "<reason>" in internal/structure/baseline.toml.
```

- Call one of the copies, or move the function to a package every place can import, as "Where code goes" in [Development](development.md#where-code-goes) says.
- When the fix removes a copy, delete its place from the entry, and the entry when fewer than two places are left. The check fails on a stale place until you do.
- Never add a place to a `debt` entry. To keep a copy, a reviewer must accept it, and its group's entry then takes `keep = "<reason>"` in place of `debt`. A group has one entry, so it cannot be split into a `debt` part and a `keep` part.

## When keep is right

`keep` is for a copy that is right by design, such as a package whose doc comment says it imports nothing of looprail and so cannot import the one place both would share. The reason says why, and a reviewer accepts it in the pull request. A copy that is simply not yet removed is `debt`, never `keep`.

## Layers

`layers_test.go` fails when a package a rule of `layers.toml` holds imports what the rule denies and no exemption covers the edge. Each `[[rule]]` names the packages it holds (`from`), what they may not import (`deny`) and what is allowed inside that (`allow`), with a `why`:

| Key | What it holds |
| --- | ------------- |
| `name` | The rule's name, as a failure quotes it |
| `from` | The packages the rule holds. A pattern ending in `/...` names that package and every package below it, by path segment |
| `deny` | What the held packages may not import, as patterns of `from`'s shape |
| `allow` | What is allowed inside `deny`, as patterns of `from`'s shape |
| `why` | Why the rule holds, which a failure quotes |
| `exempt` | Each edge the rule lets pass |

An exemption is one edge, `from` and `to`, with exactly one of `debt` or `keep`:

| Key | What it holds |
| --- | ------------- |
| `from` | The package that imports |
| `to` | The package it imports |
| `debt` | The open issue whose fix removes the edge, as `#<number>`. Unlike `baseline.toml`, a `debt` there may name a review finding as well: `layers.toml` uses `ST-01`, the structure-review finding the gate's `layerFindings` holds |
| `keep` | Why the edge is right by design |

The check fails on:

- A rule with no `why`.
- An exemption without exactly one of `debt` and `keep`.
- An exemption whose `debt` names no issue or finding.
- An import a rule denies that no exemption covers.
- An exemption for an edge the tree does not have or the rule does not deny.
- A key no gate reads.

A hit says to drop the import, or to add `{ from = ..., to = ..., keep = "<reason>" }` to the rule's `exempt`, naming `layers.toml`.
