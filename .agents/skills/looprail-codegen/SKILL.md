---
name: looprail-codegen
description: Use when a change to the Looprail repo touches the looprail file format, its load rules, the --std protocol, the MCP tools, the command line or the telemetry events. Their two JSON Schemas, the Python protocol module and the Python Looprail model are generated, and their spec and reference pages are built from the code, so neither is edited by hand; this skill points to the doc that says which source makes which.
---

# Generated files and pages built from the code

1. Read "Generated files" in `docs/contributing/development.md`. It says the four generated files are the two JSON Schemas, `python/src/looprail/protocol.py` and `python/src/looprail/looprail_model.py`, which source makes each reference page, how the spec's pages are laid out, and what a new load check needs.
2. A generated file's source is the one its entry of `nix/dev/generated-files.toml` names.
3. Change the source, never the output.
4. Run `looprail-dev gen`, and keep what it rewrites in the same change. The spec and reference pages are written nowhere: `looprail-dev gen site` builds them into the site to preview.

A change to the file format needs an LRP first, under the rule in "Behaviour you must not break" in `AGENTS.md`, which the `lrp` check enforces. A change only to the `--std` protocol, the MCP tools, the command line or the telemetry events needs none. "Which doc to update" in `docs/contributing/development.md` says where it goes.
