# The structure checks

This page covers `looprail-dev check structure` and `looprail-dev check structure-vocabulary`, which fail when a change adds to the module's design debt, and how to answer their failures. [Repository checks](checks.md) lists every other check.

Both run the tests of `looprail/internal/structure`. Each gate is a test file there, with a TOML table beside it that lists what the tree already holds and why it may stay. No command writes a table: each entry is edited by hand.

## The three gates

| Gate | Test and table | Fails on | Check and tier |
| ---- | -------------- | -------- | -------------- |
| [The copy census](#the-copy-census) | `copies_test.go`, `baseline.toml` | A function body or a struct that a second package holds and the table does not list | `structure`, at the `commit` tier |
| [The layer map](#the-layer-map) | `layers_test.go`, `layers.toml` | An import a rule denies and no exemption allows | `structure`, at the `commit` tier |
| [The vocabulary owners](#the-vocabulary-owners) | `vocabulary_test.go`, `vocabulary.toml` | A held package that declares one of an owner's values again | `structure-vocabulary`, at the `push` tier |

- `looprail-dev hook pre-commit` runs `structure`, and `looprail-dev hook pre-push` runs `structure-vocabulary`.
- The vocabulary test type-checks the packages its rows name, which is too slow for a commit. So its tests are all named `TestVocabulary…`, and the two checks split the package on that prefix.
- Every gate reads non-test Go files only.

## The copy census

`copies_test.go` finds two kinds of group, each in two or more different packages:

| Group | What makes one | What does not count |
| ----- | -------------- | ------------------- |
| Function | Function or method declarations whose bodies are equal once printed without comments and with all white space removed. The name, the receiver and the signature do not count | A body under 40 characters once normalized, and a function literal |
| Struct | Named struct types declared at package level with the same field names, types and tags, compared as printed and in declaration order, with the type's parameters first. An embedded field is a field | A struct of fewer than 3 fields, a type alias (`type A = B`) and a type defined from another named type (`type A B`) |

- The census's walk skips the folders named `testdata` or starting with `.` or `_`.
- A near-copy that differs by a name, a literal, a line, one field or the order of its fields is not a copy, and the census does not look for one.

The census fails, for either kind, on:

- A group no entry of `baseline.toml` lists.
- A place of a group that its entry lacks: a new copy of a listed body or struct.
- A place an entry lists that the tree no longer has in that group, because the copy was removed, renamed or changed.
- An entry with both `debt` and `keep`, or neither.

**The baseline.** Each `[[function]]` or `[[struct]]` entry of `baseline.toml` is one group: its `places`, and exactly one of `debt` or `keep`.

```toml
[[function]]
places = [
  "internal/front/model/model.go sameItem",
  "internal/runner/confirm.go samePin",
]
debt = "#1561"

[[struct]]
places = ["internal/front/web/views.go limitView", "internal/run/engine/slots.go Usage"]
keep = "a front end's own view of the engine's usage"
```

| Key | What it holds |
| --- | ------------- |
| `places` | Each place of the group, as its file, from `looprail/`, and its name, such as `internal/runner/confirm.go samePin`. A method is `T.Name`, and a struct is its type name. There is no line, so an edit above it changes nothing |
| `debt` | The open issue whose fix removes the copy, as `#<number>` |
| `keep` | Why the copy is right by design |

## The layer map

`layers_test.go` holds packages to the rules of `layers.toml`. It reads the direct imports of each held package's non-test files.

```toml
[[rule]]
name = "run-and-spec-import-no-front-end"
from = ["internal/run/...", "internal/spec/..."]
deny = ["internal/front/..."]
why = "a front end attaches to the runner, never the other way round"
exempt = [
  { from = "internal/run/supervisor", to = "internal/front/attach", debt = "ST-01" },
  { from = "internal/run/operator/optools", to = "internal/front/model", keep = "the operator's progress tools read the model" },
]
```

| Key | What it holds |
| --- | ------------- |
| `name` | The rule's name, which a failure gives |
| `from` | The packages the rule holds |
| `deny` | What they may not import |
| `allow` | Optional: what they may import inside `deny` |
| `why` | Why the rule holds, which a failure gives. A rule with none fails |
| `exempt` | The edges allowed to break the rule, each `{ from, to }` with exactly one of `debt` or `keep` |

- A pattern ending in `/...` is that package and every package below it, matched by path segment: `internal/run/...` does not hold `internal/runner`.
- Every pattern and every exemption names a package by its path from `looprail/`, such as `internal/front/attach`.
- An exemption's `debt` is `#<number>`, or `ST-01`, the review finding the two `front/attach` edges are left of, which no issue owns. No other finding id is allowed.

The map has two rules:

- `run-and-spec-import-no-front-end`: nothing under `internal/run/` or `internal/spec/` imports a package under `internal/front/`.
- `harness-sign-in-imports-no-run-or-front-end`: `internal/harnessauth` and `internal/procpty` import no package under `internal/run/` or `internal/front/`. The runner, the front ends and `looprail login` all drive a harness's sign-in, which asks a person through `mcpauth.Asker`.

The import rules of the front ends stay in `internal/front/parity/layering_test.go`, and [Front-end parity](parity.md) says what they hold.

The layer map fails on:

- A denied import that no exemption names.
- An exemption for an edge the tree does not have: the import is gone.
- An exemption for an edge the rule does not deny.
- An exemption with both `debt` and `keep`, or neither, and a `debt` that is neither `#<number>` nor `ST-01`.
- A rule with no `why`.
- A key of `layers.toml` that no gate reads, such as a misspelt `kep`.

## The vocabulary owners

`vocabulary_test.go` holds a set of words or a limit to the one package that owns it. Each `[[vocabulary]]` row of `vocabulary.toml` names an owner and the packages held to it.

```toml
[[vocabulary]]
name = "std-line-cap"
owner = "internal/protocol/events"
values = [16777216]
held = ["internal/front/std", "internal/runner"]
```

| Key | What it holds |
| --- | ------------- |
| `name` | The vocabulary's name, which a failure gives |
| `owner` | The package that declares the values |
| `values` | The values, strings or integers |
| `held` | The packages that must use the owner's names for them |

- The test type-checks each held package with `go/types`, so it compares a value, however it is written: `1 << 24` is `16 << 20`.
- A row lists its packages because a word is not one vocabulary. Many packages declare a constant `"failed"` that means something else, and a package a row does not hold may.
- A row lands in the pull request that creates its owner.

The vocabulary owners fail on:

- A held package that declares, in a non-test file, a constant or a package variable whose value is one of the row's values.
- A row that is itself incomplete or wrong: no `name`, a `name` two rows share, no `owner`, no `values`, no `held`, a `held` that names the row's own `owner`, or a value that is neither a string nor an integer.
- A row whose `owner` or `held` names a package the module does not have, so a moved package does not empty a row unseen.

## Answering a failure

A failure names the place, what the table says, and what to do. A new function copy, for one:

```text
internal/front/tui/trail.go:809: sameItem has the body of 5 functions in other packages:
    internal/front/model/model.go:508  sameItem
    …
  baseline.toml lists this group as debt, with 5 places; this change makes it 6.
  Call one of them, or move it to a package both import. To keep a copy, give the group keep = "<reason>" in internal/structure/baseline.toml.
```

| Gate | Fix it by |
| ---- | --------- |
| The copy census | Calling one of the copies or using the other type, or moving it to a package every place can import, as [Where code goes](development.md#where-code-goes) says |
| The layer map | Dropping the import, moving the code that needs it to a package the rule does not hold |
| The vocabulary owners | Using the owner's name for the value |

- When the fix removes a copy or an import, delete its place or its exemption, and a census entry when fewer than two places are left. The check fails on a stale place or exemption until you do.
- Never add a place to a `debt` entry. A group has one entry, so it cannot be split into a `debt` part and a `keep` part.

## When keep is right

- `keep` is for a copy or an import that is right by design, such as a package whose doc comment says it imports nothing of looprail and so cannot import the one place both would share.
- The reason says why, and a reviewer accepts it in the pull request. A census entry that takes `keep` takes it in place of `debt`.
- A copy or an import that is simply not yet removed is `debt`, never `keep`. `debt` names the open issue whose fix removes the entry.
- A stale entry fails, so `baseline.toml` and the exemptions of `layers.toml` only shrink, apart from a `keep` a reviewer accepted.

## Adding a layer rule

1. Add a `[[rule]]` to `layers.toml` with its `name`, `from`, `deny` and `why`, and `allow` when part of `deny` is fine.
2. Run `looprail-dev check structure`. It names each import of the tree that breaks the new rule.
3. Remove each such import, or give it an exemption: `debt` with the open issue that removes it, or `keep` with a reason a reviewer accepts.

## Adding a vocabulary row

1. Add the row in the pull request that creates its owner, once the held packages use the owner's names.
2. Give it a `name`, the `owner`, the `values` the owner declares, and the packages `held` to it. Hold only the packages where the values mean the owner's vocabulary.
3. Run `looprail-dev check structure-vocabulary`. It names each held package that still declares a value.
