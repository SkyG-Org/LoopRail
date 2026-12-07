# Updating the docs

This page states the rules every doc in this repo follows, and is the one place they are stated. It then gives the layout of `docs/` and the steps a contributor takes to change a doc: finding the file to edit, previewing it, checking it and committing it.

## The rules every doc follows

`looprail-dev check docs` fails on any Markdown file, tracked or not, that breaks one of these four rules. No file has an exemption, generated or not, and fenced code blocks are skipped.

| Rule | Limit |
| ---- | ----- |
| A file's length | 300 lines |
| A table cell | 300 characters |
| A sentence, which ends at `.`, `!` or `?` and a space | 50 words |
| A line that is not a table row | 600 characters |

- The check names the file, the line, the rule and the size of each break. Split a long file by subject, and a long cell, sentence or line into shorter ones.
- A generated page breaks a rule in its source: fix the Go string or template, as [Find the file to edit](#1-find-the-file-to-edit) says, never the page.

These rules the check does not enforce:

- Each file opens by saying what it covers, and covers nothing else.
- Each fact has one home. Another file links to it and does not restate it.
- `README.md` is a map of the docs. It holds no detail of its own.
- `AGENTS.md` holds only what every agent needs. A rule for one way of running goes in that persona's skill and a rule for one job in that job's skill, and a skill points to the human-facing doc instead of copying it.
- Use tables for lookups and flat bullets for rules. Keep a paragraph to three sentences.
- Define a term once, in `docs/guide/glossary.md`, and link it there on its first use in a page.
- Every doc is reachable from the tables in `README.md`.
- Never edit a generated file by hand. Change its source and run `looprail-dev gen`.
- State these rules nowhere else. [Repository checks](checks.md) names the four limits only to say what the `docs` check fails on.

## The layout

| Folder | Holds | Written |
| ------ | ----- | ------- |
| `docs/guide/` | The user guide: installing, running and watching looprails, the glossary and the examples page | By hand |
| `docs/contributing/` | Working on this repo: development, checks, the website and this page | By hand |
| `docs/examples/` | Example looprails, which `README.md` and `docs/guide/examples.md` copy between markers | By hand |

- The spec and reference pages are no files in `docs/`: `looprail spec` serves the spec pages and the site builds both from the code, with the templates of `looprail/internal/docgen/guidedoc/pages/` and `looprail/internal/docgen/specdoc/` their prose's source.

## 1. Find the file to edit

A doc is either hand-written, and you edit it, or generated, and you edit its source instead. [`nix/dev/generated-files.toml`](../../nix/dev/generated-files.toml) is the list to read: each `[[generated]]` entry is a file or folder the generator writes, with the source to edit in its place, and each `[[marked]]` entry a hand-written file holding a generated block.

| The file | Is | Edit |
| -------- | -- | ---- |
| Under a `[[generated]]` path, such as `looprail/looprail.schema.json` | Generated | The `source` that entry names. `looprail-dev gen` overwrites the file, and `looprail-dev gen --check` fails on a hand edit |
| A `[[marked]]` path: `README.md` or `docs/guide/examples.md` | Hand-written, except its marked blocks | The file itself, outside each block between the BEGIN and END `generated` comments. Edit the file of `docs/examples/` a block copies to change it |
| Any other file | Hand-written | The file itself |

- `README.md`, the user docs and the generated pages are also laid out into one page, the guide, so a change to one of them can change that page too.
- [Which doc to update](development.md#which-doc-to-update) says which doc a change to the code or the format belongs in.
- A new page needs a row in a `README.md` table, so a reader can reach it.

## 2. Preview it

Inside `nix develop`, run `looprail-dev gen pages --watch`. It builds the guide as `docs/looprail.html`, which Git ignores, and rebuilds it each time you save a source, so open that file in a browser and reload it as you edit.

- [Generated files](development.md#generated-files) says what the page keeps of your Markdown, and what the watcher does when generation fails.
- Press Ctrl-C to stop the watcher.

## 3. Check it

Run these in order, inside `nix develop`:

1. `looprail-dev check docs`, which checks every Markdown file against the four rules.
2. `looprail-dev gen`, which rewrites every generated file from its source.
3. `looprail-dev gen --check`, which fails when a generated file is still out of date.

[Repository checks](checks.md) says what each check covers, and what the `generated` check adds.

## 4. Commit it

Commit the source you edited and every file `looprail-dev gen` rewrote, together in one change. A source committed without its output, or output without its source, fails `looprail-dev gen --check` for the next person.

- `git status` after `looprail-dev gen` lists what it rewrote. It never lists `docs/looprail.html`, which is not committed.
- "Git" in the [`direct-persona` skill](../../.agents/skills/direct-persona/SKILL.md) says where to commit and how to push.
