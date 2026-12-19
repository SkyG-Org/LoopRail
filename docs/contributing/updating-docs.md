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
- The spec's pages are not files of the repo, and a test of their generator holds them to the same four limits. Its one exception is the index: the rows of its table of pages, one per page, do not count towards its length, so the index can list every proposal.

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

| Where | Holds | Published |
| ----- | ----- | --------- |
| `site/mds/` | The guides: running and watching looprails, the glossary, configuration, the examples page, and Docs' Quick start and Install | On the site |
| `site/templates/`, `site/static/` | The pages' markup, styles and scripts: Home, Docs' recipes, the cheat sheet, and the layout they share | On the site |
| `looprail/internal/docgen/specdoc/` | The spec's page templates, its field descriptions and its examples | On the site, and by `looprail spec` |
| `looprail/lrp/` | The proposals, LRPs, in `proposals/`, and the migration guides in `migrations/` | On the site, and by `looprail spec` |
| `looprail/sitegen/guide/pages/` | The reference's templates: the command line, the MCP server, the stdio protocol and telemetry | On the site |
| `docs/examples/` | Example looprails, which the guides and Docs show | On the site |
| `docs/contributing/` | Working on this repo: development, checks, parity and structure, the website and this page | No |
| `README.md`, `CONTRIBUTING.md`, `AGENTS.md`, `.agents/skills/` | The pitch, the way in for human contributors, and the rules for agents | No |

- The site's pages are built from these sources into `site/out/`, which Git ignores. [The website](site.md) says how.
- The spec and the reference are committed nowhere as pages. `looprail spec` serves the spec's pages from the code, and the site builds both into its Spec page.
- `docs/contributing/` is for maintainers and agents. The site does not publish it and `README.md` does not link it: a human contributor starts at `CONTRIBUTING.md`.

## 1. Find the file to edit

| To change | Edit |
| --------- | ---- |
| A guide page | `site/mds/<page>.md`. A new page needs an entry in `splitGuides` or `wholeGuides` of `looprail/sitegen/guide/guide.go`, or the build fails |
| A term | Its one definition in `site/mds/glossary.md` |
| A spec page: the file format, a kind or a load rule | Its template in `looprail/internal/docgen/specdoc/pages/`, or a field's description in `fields.go` there, as [Generated files](development.md#generated-files) lays out |
| A proposal or a migration guide | `looprail/lrp/proposals/<NNNN>-<slug>.md` or `looprail/lrp/migrations/<version>.md` |
| A reference page: the command line, the MCP server, the stdio protocol or telemetry | Its template in `looprail/sitegen/guide/pages/` for its prose, and the code for its facts, as [Generated files](development.md#generated-files) lists |
| Home, Docs' recipes or the cheat sheet | `site/templates/<page>/body.html`, and its `site/static/<page>/` |
| An example a page shows | The file of `docs/examples/` that a `<div data-file="path"></div>` line or an `{{example}}` names |
| A JSON Schema, `python/src/looprail/protocol.py` or `python/src/looprail/looprail_model.py` | Never the file: the source its entry of [`nix/dev/generated-files.toml`](../../nix/dev/generated-files.toml) names. The two schemas, `protocol.py` and `looprail_model.py` are the only four generated files |
| Anything else | The file itself |

- `site/mds/quickstart.md` and `site/mds/install.md` are on Docs. Every other guide is a section of Spec.
- [Which doc to update](development.md#which-doc-to-update) says which doc a change to the code or the format belongs in.

## 2. Preview it

Run `looprail-dev gen site --watch` inside `nix develop`. It builds the site into `site/out/` and builds it again each time you save one of its sources, until Ctrl-C. Open the page you are editing under `site/out/`, `guide/index.html` for a guide, the spec or the reference, and reload it after each build.

- A build that fails writes nothing and names each broken link or missing page. [Building and previewing it](site.md#building-and-previewing-it) has the other ways to build.

## 3. Check it

Run these inside `nix develop`:

1. `looprail-dev check docs`, which checks every Markdown file against the four rules.
2. `looprail-dev gen site`, which fails on a link of the site's pages that lands nowhere.
3. `looprail-dev check generated`, whose `sitegen/guide` tests hold every relative link of `docs/`, `README.md` and `.agents/skills/` to a file, and every glossary term to a link.
4. When you changed the source of a generated file, `looprail-dev gen`, then `looprail-dev gen --check`, which fails while a generated file is still out of date.

[Repository checks](checks.md) says what each check covers.

## 4. Commit it

Commit the sources you edited. The site's pages, the spec and the reference are built, not committed. A generated file `looprail-dev gen` rewrote goes in the same change as its source, or `looprail-dev gen --check` fails for the next person.

- "Git" in the [`direct-persona` skill](../../.agents/skills/direct-persona/SKILL.md) says where to commit and how to push.
