# Updating the docs

This page states the rules every doc in this repo follows, and is the one place they are stated. It then gives the layout of the docs and the steps a contributor takes to change a doc: finding the file to edit, previewing it, checking it and committing it.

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
- `README.md` is a short hand-written pitch. It links the site and `CONTRIBUTING.md`, and holds no detail of its own.
- `AGENTS.md` holds only what every agent needs. A rule for one way of running goes in that persona's skill and a rule for one job in that job's skill, and a skill points to the human-facing doc instead of copying it.
- Use tables for lookups and flat bullets for rules. Keep a paragraph to three sentences.
- Define a term once, in `site/mds/glossary.md`, and link it there on its first use in a page.
- Every user doc is reachable from the site's pages, and every contributing doc from the others in `docs/contributing/`.
- Never edit a generated file by hand. Change its source and run `looprail-dev gen`.
- State these rules nowhere else. [Repository checks](checks.md) names the four limits only to say what the `docs` check fails on.

## The layout

| Folder | Holds | Written |
| ------ | ----- | ------- |
| `site/mds/` | The guides: installing, running and watching looprails, the glossary and the examples page | By hand |
| `docs/contributing/` | Working on this repo: development, checks, the website and this page | By hand |
| `docs/examples/` | Example looprails, which `site/mds/examples.md` shows with a `<div data-file="path"></div>` line | By hand |

- `site/mds/` is the source of the spec page `looprail-dev gen site` builds; its `examples.md`'s `data-file` lines are filled with the files of `docs/examples/` at build time.
- The spec and reference pages are no files in `docs/`: `looprail spec` serves the spec pages and the site builds both from the code, with the templates of `looprail/sitegen/guide/pages/` and `looprail/internal/docgen/specdoc/` their prose's source.

## 1. Find the file to edit

A doc is either hand-written, and you edit it, or generated, and you edit its source instead. [`nix/dev/generated-files.toml`](../../nix/dev/generated-files.toml) is the list to read: each `[[generated]]` entry is a file the generator writes, with the source to edit in its place.

| The file | Is | Edit |
| -------- | -- | ---- |
| Under a `[[generated]]` path, such as `looprail/looprail.schema.json` | Generated | The `source` that entry names. `looprail-dev gen` overwrites the file, and `looprail-dev gen --check` fails on a hand edit |
| Any other file | Hand-written | The file itself |

- `site/mds/examples.md` shows each file of `docs/examples/` with a `<div data-file="path"></div>` line, which the site's build fills. Edit the file of `docs/examples/` the line names.
- The guides of `site/mds/` are laid out into one page, the site's spec page, so a change to one of them can change that page too.
- [Which doc to update](development.md#which-doc-to-update) says which doc a change to the code or the format belongs in.
- A new page of `site/mds/` needs an entry in `splitGuides` or `wholeGuides` of `looprail/sitegen/guide/guide.go`, so the spec page holds it.

## 2. Preview it

Inside `nix develop`, run `looprail-dev gen site --watch`. It builds the site into `site/out/`, which Git ignores, and rebuilds it each time you save a source listed in `site_sources` of [`nix/dev/go-packages.toml`](../../nix/dev/go-packages.toml). Open the page you are editing in `site/out/` in a browser and reload it as you edit.

- Press Ctrl-C to stop the watcher.

## 3. Check it

Run these in order, inside `nix develop`:

1. `looprail-dev check docs`, which checks every Markdown file against the four rules.
2. `looprail-dev gen`, which rewrites every generated file from its source.
3. `looprail-dev gen --check`, which fails when a generated file is still out of date.

[Repository checks](checks.md) says what each check covers, and what the `generated` check adds.

## 4. Commit it

Commit the source you edited and every file `looprail-dev gen` rewrote, together in one change. A source committed without its output, or output without its source, fails `looprail-dev gen --check` for the next person.

- `git status` after `looprail-dev gen` lists what it rewrote.
- "Git" in the [`direct-persona` skill](../../.agents/skills/direct-persona/SKILL.md) says where to commit and how to push.
