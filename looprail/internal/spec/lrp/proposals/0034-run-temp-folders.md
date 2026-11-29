---
lrp: 34
title: Temp folders for a run
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.7.0
supersedes:
migration:
---

## Motivation

A step's tools write their temporary files and caches wherever the environment points them: `TMPDIR`, Go's `GOTMPDIR` and `GOCACHE`, and many more. A looprail cannot ask for a folder of its own, so every step inherits the folder looprail was started with, often `/tmp`. Nothing empties it when the run ends.

That costs a run in three ways:

- **Space.** A `/tmp` held in memory fills up partway through a build, and the step fails.
- **Leftovers.** Files a run leaves behind stay until someone removes them.
- **Copies of the workaround.** Each author repeats the same work by hand: an `export` in front of every command, or a rule in each agent's brief. A shell step has no `env` to set it once. With `enable_nix`, the Nix dev shell sets `TMPDIR` to a folder of its own, so a value set before the run is lost.

This LRP lets a file name the variables that should point at folders of the run's own. looprail makes each folder, points its variable at it for every step, can keep it under a size, shares it with the looprails the run runs, and removes it when the run ends.

## Specification

### `tmpdirs`

`tmpdirs` is a new field of `[config]`: a table of `<name>` to [tmpdir settings](#tmpdir-settings-lrp-0034). Each name is an environment variable, and each entry asks for one temp folder that the variable names.

- **The name** is letters, digits and `_`, and does not start with a digit, as a name in a step's `env` is. It may not be `PATH` or `PWD`, or start with `LOOPRAIL_`, which looprail uses itself.
- **An entry may be empty.** `NAME = {}` and a bare `[config.tmpdirs.NAME]` header each ask for a folder with every setting at its default.
- **A file without `tmpdirs`,** or with an empty table, runs exactly as before.

### Tmpdir settings

| Field | Type | Default | Meaning |
|---|---|---|---|
| `max_size` | string | no limit | The most the folder may hold: a number then a unit, with no space. The decimal units are `B`, `KB`, `MB`, `GB` and `TB`, each 1000 times the last. The binary units are `KiB`, `MiB`, `GiB` and `TiB`, each 1024 times the last. The number is more than zero, and may have a fraction, as `1.5GiB`. |
| `on_full` | `evict` or `fail` | `evict` | What happens when the folder holds more than `max_size`. See [The size limit](#the-size-limit-lrp-0034). Needs `max_size`. |
| `share` | true or false | true | Whether the steps of the looprails this run runs see the folder. See [Child looprails](#child-looprails-lrp-0034). |

An entry with any other key fails at load, naming it.

### The folder

- **One folder per name.** Two names never share a folder.
- **New and empty** before the first step that sees it starts. No other run uses it.
- **A short path.** Its path is short enough that a Unix socket can be made inside it. Where looprail makes it is not part of the spec.
- **Every step that starts a process sees it,** with the variable set to the folder's absolute path. That covers a `shell` or `shell-gate` step's commands, an `agent` or `agent-gate` step's harness, and the server an `mcp` step starts with `command`.
- **Shared by the whole run.** Every step and every `for_each` item of the run uses the same folder, including items that run at the same time. A step that needs a file name no other step uses makes one, as tools that write to a shared temp folder already do.
- **A step's `env` wins.** A step whose `env` sets the same variable gets its own value.
- **With `enable_nix`,** steps see the run's folders, not the folders the Nix dev shell names.

### The size limit

With `max_size`, the folder is kept at or under its limit. Steps may take it over the limit while they run. looprail checks it each time a step that sees it ends.

- **`evict`.** looprail removes the files changed least recently until the folder is at or under `max_size`. It may also remove files while steps run, but only files no step has changed recently. A step must not rely on a file in an `evict` folder outliving the step that wrote it. This suits a cache, which rebuilds what it lost.
- **`fail`.** The step whose end finds the folder over `max_size` fails, with an error that names the variable, the folder's size and its limit. The failure goes to the step's `on_fail` and `failover` as any failure does. This suits a folder whose files a later step needs.

### Child looprails

A `looprail` step runs another file as part of this run. Its folders follow these rules:

- **A shared folder reaches every descendant.** With `share = true`, every step of every looprail the run runs sees the folder, at any depth, whether or not that file declares the name.
- **A child that declares a shared name uses the parent's folder.** The settings of the outermost file that declares the name apply. A child's own `max_size`, `on_full` and `share` for that name have no effect.
- **A child's own names get folders of its own.** They follow the same rules for its descendants, and are removed when the child's run ends.
- **`share = false` keeps the folder to the run that declares it.** The steps of its child looprails do not see the folder. A child that declares the same name gets its own folder.
- **Parallel children share.** Children that run at the same time, as the items of a `for_each` looprail step, use the same shared folder at once.

### When the folders go

Every folder a run made is removed when that run ends, however it ends: passed, failed or cancelled. A child's folders go when the child's run ends, and a parent's folders go when the parent's run ends.

- **A resumed run** gets new, empty folders. Nothing in them survives from the run it continues.
- **A run whose process died** leaves its folders behind. looprail removes them later, and never while a run that uses them is still going.
- **Out of scope:** keeping a folder between runs. Files that must outlast the run belong somewhere else, such as the outputs a step hands on.

### Load rules

A file fails to load when:

- a name in `tmpdirs` is not a valid variable name, or is reserved;
- an entry has a key the table does not have;
- `max_size` has no unit, a unit not listed above, a space, or a number that is not more than zero;
- `on_full` is neither `evict` nor `fail`;
- `on_full` is set without `max_size`;
- `share` is not true or false.

## Examples

A run gives its steps a temp folder, a folder for a tool of its own, and a Go build cache of at most 15 GB that every child looprail shares:

```toml
[metadata]
spec_version = "0.7.0"
name = "build"

[config.tmpdirs]
TMPDIR = {}
MYTMPFOLDER = { share = false }
GOCACHE = { max_size = "15GB" }

[[step.build]]
kind = "shell"
description = "Builds the module."
run = ["go build ./..."]

[[step.tests]]
kind = "looprail"
description = "Runs the tests, with the same Go cache."
needs = ["build"]
looprail = "looprails/tests.toml"
```

The same table as headers:

```toml
[config.tmpdirs.TMPDIR]

[config.tmpdirs.MYTMPFOLDER]
share = false

[config.tmpdirs.GOCACHE]
max_size = "15GB"
```

The same in JSON:

```json
{
  "config": {
    "tmpdirs": {
      "TMPDIR": {},
      "MYTMPFOLDER": { "share": false },
      "GOCACHE": { "max_size": "15GB" }
    }
  }
}
```

`looprails/tests.toml` declares nothing, and its steps still see the run's `TMPDIR` and `GOCACHE`, but not `MYTMPFOLDER`. Had it declared `GOCACHE = { max_size = "1GB" }`, it would still use the parent's folder, with the parent's 15 GB limit.

A folder whose files a later step needs, which stops the run rather than lose them:

```toml
[config.tmpdirs]
WORKDIR = { max_size = "2GiB", on_full = "fail" }
```

These fail to load:

```toml
[config.tmpdirs]
PATH = {}                               # PATH is reserved
GOCACHE = { max_size = "15" }           # max_size has no unit
TMPDIR = { on_full = "fail" }           # on_full needs max_size
```

## Compatibility

Every file that loads today still loads and means the same: a file without `tmpdirs` runs with the environment it had before. A file that uses `tmpdirs` needs the spec version that implements this LRP.
