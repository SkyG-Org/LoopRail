---
name: looprail-codegen
description: Use when a change to the Looprail repo touches the looprail file format, its load rules, the --std protocol, the MCP tools, or the telemetry events. These files are generated, never edited by hand; this skill points to the doc that says which generator rewrites which.
---

# Generated files

1. Read "Generated files" in `docs/contributing/development.md`. It says which source each generated file comes from, how the spec's pages are laid out, and what a new load check needs.
2. Change the source, never the output.
3. Run `looprail-dev gen`, and keep what it rewrites in the same change.

The telemetry events, their fields and the error classes are a generated page too, `docs/reference/telemetry.md`: change the structs and `desc` tags in `internal/telemetry/events.go`, and its prose in the template `internal/docgen/guidedoc/pages/telemetry.md.tmpl`.

A change to the file format needs an LRP first, under the rule in "Behaviour you must not break" in `AGENTS.md`, which the `lrp` check enforces. A change only to the `--std` protocol, the MCP tools or the telemetry events needs none. "Which doc to update" in `docs/contributing/development.md` says where it goes.
