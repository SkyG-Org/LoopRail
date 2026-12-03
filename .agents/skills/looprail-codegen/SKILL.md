---
name: looprail-codegen
description: Use when a change to the Looprail repo touches the looprail file format, its load rules, the --std protocol, the MCP tools, or the telemetry events. These files are generated, never edited by hand; this skill points to the doc that says which generator rewrites which.
---

# Generated files

1. Find the file in `nix/dev/generated-files.toml`, which lists every file the generator writes with the source it comes from.
2. Read "Generated files" in `docs/contributing/development.md`. It says how the spec's pages are laid out, and what a new load check needs.
3. Change the source, never the output.
4. Run `looprail-dev gen`, and keep what it rewrites in the same change.

A change to the file format needs an LRP first, under the rule in "Behaviour you must not break" in `AGENTS.md`, which the `lrp` check enforces. A change only to the `--std` protocol, the MCP tools or the telemetry events needs none. "Which doc to update" in `docs/contributing/development.md` says where it goes.
