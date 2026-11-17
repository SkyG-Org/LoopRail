---
name: looprail-codegen
description: Use when a change to the LoopRail repo touches the looprail file format, its load rules, the --std protocol, or the MCP tools. These files are generated, never edited by hand; this skill says which generator rewrites which.
---

# Generated files

Run `looprail-dev gen` after the change, and commit what it rewrites. The generator's package is `generator` in `nix/dev/go-packages.toml`, which looprail-dev reads from the checkout. `looprail-dev gen --check` fails when generating would change a file, which is what to run before you push.

| Generator | Reads | Writes | Run it when you change |
| --- | --- | --- | --- |
| `looprail-dev gen spec` (`go run ./cmd/looprail-gen` from `looprail/`) | the Go descriptions and examples in `looprail/internal/docgen/specdoc`, the `--std` types, and the MCP tool inputs | `looprail/SPEC.md`, `looprail/looprail.schema.json`, the marked tables in `PROTOCOL.md` and `MCP.md` | a field of the looprail format, a load rule, a `--std` event or an MCP tool |
| `looprail-dev gen pages` (`go run ./cmd/looprail-gen -pages`) | the install guide and the generated looprail files | `docs/looprail.html`, the one page with the guide and the three generated files | only when a person asks for the page: `looprail-dev gen` and `gen all` leave it alone |

- Never edit those outputs by hand. Change `internal/docgen/specdoc`, a `--std` type or an MCP tool input, and regenerate.
- A new load check adds a rule (`internal/spec/rules.go` or `internal/spec/tmpl/rules.go`) and an example in `internal/docgen/specdoc` that breaks only that rule. The generator fails, naming the field or rule, when a description or example is missing.
- `TestSpecMatchesTheCommittedFiles` and `TestGeneratedGuideIsCurrent` fail when the files are stale.
