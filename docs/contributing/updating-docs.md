# Updating the docs

This page covers the rules every doc in this repo follows, and the steps a contributor takes to change one: finding the file to edit, previewing it, checking it and committing it. It links to the pages that hold the detail.

## The rules every doc follows

- A Markdown file stays under 300 lines, unless there is a really good reason. `looprail-dev check docs` enforces it, and lists the files let off.
- Each file opens by saying what it covers, and covers nothing else.
- Each fact has one home. Another file links to it and does not restate it.
- `README.md` is a map of the docs. It holds no detail of its own.
- `AGENTS.md` holds only what every agent needs. A rule for one way of running goes in that persona's skill and a rule for one job in that job's skill, and a skill points to the human-facing doc instead of copying it.
- Use tables for lookups and flat bullets for rules. Keep a paragraph to three sentences.
- Define a term once, in `docs/guide/glossary.md`, and link it there on its first use in a page.
- Every doc is reachable from the tables in `README.md`.
- Never edit a generated file by hand: the pages of `docs/spec/`, `looprail.schema.json`, the marked tables of `PROTOCOL.md`, `MCP.md` and `docs/telemetry.md`, and the marked copies of `docs/examples/` files in `README.md` and `docs/guide/examples.md`. Change its source and run `looprail-dev gen`.
- State these rules nowhere else.

## 1. Find the file to edit

A doc is either hand-written, and you edit it, or generated, and you edit its source instead. Never edit generated output by hand: the next `looprail-dev gen` overwrites it, and `looprail-dev gen --check` fails on it.

| The file | Is | Edit |
| -------- | -- | ---- |
| `README.md` | Hand-written, except its marked block | The file itself, outside the block between the BEGIN and END `generated file` comments. `looprail-dev gen` copies that block from `docs/examples/tidy/tidy.toml`, so edit that file to change it |
| `docs/telemetry.md` and `docs/guide/examples.md` | Hand-written, except their marked blocks | The page itself, outside each block between BEGIN and END `generated` comments. Edit the source [Generated files](development.md#generated-files) names for a block to change it |
| Any file [Generated files](development.md#generated-files) lists as a whole output, such as the pages of `docs/spec/` and the guide page, `docs/looprail.html`, which is not committed | Generated | The source that table names for it |
| Any other page of `docs/` | Hand-written | The page itself. Check first that [Generated files](development.md#generated-files) lists no output in it |

- `README.md`, the user docs and the generated pages are also laid out into one page, the guide, so a change to one of them can change that page too.
- [Which doc to update](development.md#which-doc-to-update) says which doc a change to the code or the format belongs in.
- A new page needs a row in a `README.md` table, so a reader can reach it.

## 2. Preview it

Inside `nix develop`, run `looprail-dev gen pages --watch`. It builds the guide as `docs/looprail.html`, which Git ignores, and rebuilds it each time you save a source, so open that file in a browser and reload it as you edit.

- [Generated files](development.md#generated-files) says what the page keeps of your Markdown, and what the watcher does when generation fails.
- Press Ctrl-C to stop the watcher.

## 3. Check it

Run these in order, inside `nix develop`:

1. `looprail-dev check docs`, which checks the length of every Markdown file.
2. `looprail-dev gen`, which rewrites every generated file from its source.
3. `looprail-dev gen --check`, which fails when a generated file is still out of date.

[Repository checks](checks.md) says what each check covers, and what the `generated` check adds.

## 4. Commit it

Commit the source you edited and every file `looprail-dev gen` rewrote, together in one change. A source committed without its output, or output without its source, fails `looprail-dev gen --check` for the next person.

- `git status` after `looprail-dev gen` lists what it rewrote. It never lists `docs/looprail.html`, which is not committed.
- "Git" in the [`direct-persona` skill](../../.agents/skills/direct-persona/SKILL.md) says where to commit and how to push.
