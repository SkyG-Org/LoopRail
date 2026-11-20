---
lrp: 14
title: MCP steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Many services already offer their actions as MCP tools. A loop should be able to call one directly, with typed arguments and outputs, rather than prompting an agent to call it.

## Specification

- `kind = "mcp"` needs `tool`, and may set `url`, `headers`, `command`, `env` and `arguments`. It sets `url` or `command`, not both. It declares outputs, and sets `text`, a string, itself.
- It reaches its server at `url` over streamable HTTP, with `headers` on every request ([LRP-0013](#lrp-0013-api-steps)), or starts `command`, a non-empty argv whose entries are templates, in the step's `cwd` and talks to it over stdio, with `env` merged over its environment.
- It calls `tool` with `arguments`, a table sent as a JSON object, whose strings are templates; a string that is one reference alone takes the referenced value with its type.
- A redirect from `url` is not followed and fails the step, as does a result marked as an error. Its output `text` is the result's text, and declared outputs are picked by name from the structured content, or from `text` when it is a JSON object. The step's log records the call, whether it was an error, and a started server's stderr, and keeps the result only when the call failed.
- Its request fields may reference `{{ env.<NAME> }}`, hidden from all the step writes, as an api step's do.

The full text is [`mcp` steps](#mcp-steps).

## Examples

```toml
[[step.file]]
kind = "mcp"
description = "Files the issue."
command = ["github-mcp-server", "stdio"]
env = { GITHUB_TOOLSETS = "issues" }
tool = "create_issue"
arguments = {
  owner = "acme",
  repo = "app",
  title = "{{ inputs.title }}"
}
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
