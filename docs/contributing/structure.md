# The structure check

This page covers `looprail-dev check structure`, which fails when a change adds to the module's design debt, and how to answer its failures. [Repository checks](checks.md) lists every other check.

The check runs the tests of `looprail/internal/structure` at the `commit` tier, so `looprail-dev hook pre-commit` runs it. Each gate is a test file there, and reads its table of `looprail/internal/structure/baseline.toml`, which lists what the tree already holds and why it may stay.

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

## Struct copies

`TestNoNewStructCopies` in `copies_test.go` fails when the fields of a named struct type are in a second package and `baseline.toml` does not list the group in a `[[struct]]` entry.

- A group is two or more named struct types, declared at the top of the files, in different packages, whose fields are equal once each field's name, type and tag print, in declaration order, with the type's parameters first. The type's name does not count, and comments and spacing do not either.
- A struct under 3 fields does not count, nor does a type alias (`type A = B`), a type defined from another named type (`type A B`), a struct declared inside a function, or one in a `_test.go` file.
- A failure reads `has the fields of … structs in other packages`, and its fix is `Use the other type.`; the rules of [Answering a failure](#answering-a-failure) hold for it too.

## The baseline

Each `[[function]]` or `[[struct]]` entry is one group: its `places`, and exactly one of `debt` or `keep`.

```toml
[[function]]
places = [
  "internal/front/model/model.go sameItem",
  "internal/runner/confirm.go samePin",
]
debt = "#1561"

[[struct]]
places = [
  "internal/front/web/views.go limitView",
  "internal/run/engine/slots.go Usage",
]
debt = "#1561"
```

| Key | What it holds |
| --- | ------------- |
| `places` | Each place of the group, as its file, from `looprail/`, and its name, such as `internal/runner/confirm.go samePin`. A method is `T.Name`; a `[[struct]]` entry's places name the types, such as `internal/run/engine/slots.go Usage`. There is no line, so an edit above it changes nothing |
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
