---
name: looprail-codegen
description: Use when a change to the LoopRail repo touches the looprail file format, its load rules, the --std protocol, or the MCP tools. These files are generated, never edited by hand; this skill says which generator rewrites which.
---

# Generated files

Run `looprail-dev gen` after the change, and commit what it rewrites. The generator's package is `generator` in `nix/dev/go-packages.toml`, which looprail-dev reads from the checkout. `looprail-dev gen --check` fails when generating would change a file, or add, remove or rewrite an untracked one, which is what to run before you push. Add a new page of `docs/spec/` to Git, and commit a page the generator removes.

| Generator | Reads | Writes | Run it when you change |
| --- | --- | --- | --- |
| `looprail-dev gen spec` (`go run ./cmd/looprail-gen` from `looprail/`) | the Go descriptions, the page templates in `pages/` and the examples in `looprail/internal/docgen/specdoc`, the LRPs in `looprail/internal/spec/lrp/proposals/`, the migration guides in `looprail/internal/spec/lrp/migrations/`, the `--std` types, and the MCP tool inputs | every page of `docs/spec/` (removing one it no longer writes), including `docs/spec/proposals/`, `docs/spec/migrations/` and `docs/spec/CHANGELOG.md`, `looprail/looprail.schema.json`, the marked tables in `PROTOCOL.md` and `MCP.md` | a field of the looprail format, a load rule, an LRP or migration guide, a `--std` event or an MCP tool |
| `looprail-dev gen pages` (`go run ./cmd/looprail-gen -pages`) | the install guide and the generated looprail files | `docs/looprail.html`, the one page with the guide, the spec's pages in index order and the other generated files | only when a person asks for the page: `looprail-dev gen` and `gen all` leave it alone |

- Never edit those outputs by hand. Change `internal/docgen/specdoc`, a `--std` type or an MCP tool input, and regenerate.
- The spec is `docs/spec/`: `README.md` is the index, then a page per subject (`pages/<name>.md.tmpl`), one per step kind (`pages/kinds/<kind>.md.tmpl`, under a header generated from `spec.KindFields` and its neighbours) one per rule group (`rules/<group>.md`, generated whole, with its line in `groupDescs`), and the proposals, migrations and changelog pages (`proposals/`, `migrations/`, `CHANGELOG.md`) generated from the LRPs and guides. The generator fails on a breaking LRP with no migration guide. A new kind with no template, or a rule group with no line, fails the generator, naming it.
- Write a link as `#anchor` wherever its heading is: anchors are unique across the pages, and the generator points each link at the page that holds it, failing on one that goes nowhere. Each field table and each example section is shown exactly once across the pages.
- A new load check adds a rule (`internal/spec/rules.go` or `internal/spec/tmpl/rules.go`) and an example in `internal/docgen/specdoc` that breaks only that rule. The generator fails, naming the field or rule, when a description or example is missing.
- `TestSpecMatchesTheCommittedFiles` and `TestGeneratedGuideIsCurrent` fail when the files are stale, and the first when `docs/spec/` lacks a page or holds a file the generator does not write.
