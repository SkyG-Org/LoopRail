# Migrating a looprail

This page covers `looprail migrate`, which updates a looprail of an older spec to the spec this looprail reads, and the offer to update one that `validate`, `doctor` and `render` make at a terminal. Its synopsis and the other commands are in [Command line](cli.md).

## The command

`looprail migrate [--write] [--to version] [--json] <looprail | folder>` updates a looprail of an older spec to the spec this looprail reads. A migrator makes each automatic step of the [migration guide](spec/migrations/1.0.0.md), and leaves each step by hand to you.

| Flags              | What it does                                                         |
| ------------------ | -------------------------------------------------------------------- |
| none               | Prints the diff of the automatic steps of each file, and the steps left by hand. Changes nothing. |
| `--write`          | Rewrites the files in place, each whole or not at all.               |
| `--to <version>`   | Updates to that spec version. The one this looprail reads by default. |
| `--json`           | Prints the plan, and what `--write` did, as JSON.                    |

- A file brings the files its looprail steps run, at any depth, each once. A folder brings every `.toml` and `.json` file under it that declares a `spec_version`, and leaves out the folders whose names start with a dot, except `.agents`.
- Each step left by hand is listed with its file, its line, its field and the text of the guide's step.
- A file git tracks is left to git to undo. Any other file first gets a copy beside it, `<file>.<version>.bak`, and `--write` names it.
- A file that changed since it was planned, or cannot be written, is left as it was, and the others are still written.
- A file already at the target prints `nothing to do`. So a second `--write` prints only that, and exits 0.
- `--json` prints `to` and `files`. Each file has `path`, `from`, `status` (`rewrite`, `current`, `newer` or `failed`), `hops`, `run_by` (the `file` and `step` that run it), `changes` and `by_hand` (each with `fix`, `key`, `line` and `note`), `load_errors`, `before`, `after`, `diff` and `error`. After `--write` it also has `written`, `backup`, `tracked`, `uncommitted` and `write_error`. Fields may be added later. An empty array is left out, never `null`.

Its exit codes are in [the exit tables](cli.md#exit-codes): 0 when nothing is left by hand, 1 when a step is, or a file does not load once updated, and 2 on an error or a wrong invocation.

## The offer to update

`validate`, `doctor` and `render` load a file without running it. When the file, or a file it runs, is of an older spec major, they offer to update it, if stdin and stdout are terminals and no flag that prints for a program is set:

```text
single-ticket.toml is spec 0.10.0; this looprail reads 1.x.
It can be updated to 1.0.0:
  single-ticket.toml   14 automatic, 0 by hand
  review.toml           6 automatic, 1 by hand   (run by step code/review)

[u] update the files   [d] show the diff   [c] cancel
```

- `u` writes the files as `migrate --write` does, and the command goes on with them as with a file that loads.
- `d` prints the diff and asks again.
- `c`, the end of stdin or Ctrl-C changes nothing, and the command ends as it did before, exit 2. Any other answer asks again.
- With a step left by hand, the offer lists each place, and `u` is `update what is automatic and stop`: it writes the automatic steps, and the command ends, exit 2.
- The offer says when a file git tracks has changes not yet committed, and names a file that cannot be written.
- With no terminal, the command asks nothing and writes nothing. In text it adds a line that names `looprail migrate <file>`.
- A file is never rewritten without a `u` or `--write`.

