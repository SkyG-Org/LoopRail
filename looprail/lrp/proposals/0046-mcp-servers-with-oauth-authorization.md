---
lrp: 46
title: MCP servers with OAuth authorization
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.2.6
supersedes:
migration:
---

## Motivation

An mcp step ([LRP-0014](#lrp-0014-mcp-steps)) reaches a server with a fixed token in `headers`. Many MCP servers instead follow the MCP authorization specification (2025-11-25): a person signs in through OAuth 2.1, and the client holds a grant. A looprail cannot call those today.

This LRP lets a file name such a server once. Looprail gets the grant before the steps of the file start, so a run does not begin work it cannot finish for want of a sign-in. It is a `feature`.

## Specification

### A server of the file

`[mcp-servers.<name>]` names an MCP server reached over streamable HTTP. A server started with `command` stays on its step.

| Field | Type | Required | Holds |
| ----- | ---- | -------- | ----- |
| `url` | string | yes | The server's address. A template rendered as plain text, which may reference `env` and `inputs`, static or derived, and nothing else. |
| `headers` | table | no | As on an mcp step. Each value is a template with the same limits as `url`. |
| `auth` | table | no | How looprail is authorized at the server. Unset, it sends `headers` and nothing more. |

`auth` holds:

| Field | Type | Required | Holds |
| ----- | ---- | -------- | ----- |
| `type` | string | yes | `oauth`, the only type. |
| `scopes` | list of strings | no | The scopes asked for. Unset, those the server asks for. |
| `client` | table | no | A client registered with the authorization server ahead of time: `id`, required, and `secret` and `issuer`, optional. `id` and `secret` are templates that may reference `env`. Unset, no registration is needed ahead of time, and the server must allow clients to register themselves. |

When `client.issuer` is set, authorization fails unless the server's authorization server is that issuer, compared exactly.

### A step that names a server

An mcp step may set `server`, the name of an `[mcp-servers.<name>]` of its own file, in place of `url` or `command`. It sets `tool` and `arguments` as before.

### Load rules

| Rule | Fails when |
| ---- | ---------- |
| `mcp-server` (changed) | An mcp step sets none of `url`, `command` and `server`, or more than one. |
| `mcp-step-server` | A step's `server` names no `[mcp-servers.<name>]` of the file, or the step also sets `headers` or `env`. |
| `mcp-servers-name` | A server's name is empty, or holds `"`, `{` or `}`. |
| `mcp-servers-table` | A server has no `url`, or holds a key other than the three above. |
| `mcp-servers-refs` | A server's `url` or `headers` reference anything but `env` and `inputs`. |
| `mcp-servers-unused` | No step of the file names the server. |
| `mcp-servers-auth` | `type` is not `oauth`; `scopes` is no list of non-blank strings; `client` has no `id` or holds another key; `issuer` is no `https` URL, or has a query or fragment; or `auth` holds another key. |
| `mcp-servers-auth-header` | A server sets `auth` and an `Authorization` header, in any case. |
| `env-ref-place` (changed) | An `env` reference sits anywhere but the places it had, or a server's `url`, `headers`, `auth.client.id` or `auth.client.secret`. |

### How a run authorizes

- Looprail resolves each server with `auth` that a step names once the inputs of its file are known, before any step of that file starts. An `env` variable that is not set fails the run then.
- Servers with the same `url` and client are authorized once, for all their scopes together.
- For each one with no grant that covers the scopes asked for, a person is asked to sign in. The steps start once every server is authorized. Where no person can be asked, the run fails then and none of those steps runs.
- A grant is kept after the run and used by later runs of any looprail that reaches the same server with the same client. A grant that can be renewed needs no new sign-in.
- A grant is sent only to the server it was given for. Redirects are still not followed.
- Tokens and `client.secret` are hidden from all a step writes.

## Examples

A server that lets clients register themselves, shared by two steps:

```toml
[metadata]
name = "Triage"
description = "Finds the open issues and comments on the oldest."
spec_version = "1.2.6"

[mcp-servers.tracker]
url = "https://mcp.example.com/mcp"
auth = {
  type = "oauth",
  scopes = ["issues:read", "issues:write"],
}

[[step.find]]
kind = "mcp"
description = "Finds the open issues."
server = "tracker"
tool = "search"
arguments = {
  query = "is:open sort:created-asc"
}
outputs = {
  oldest = {
    description = "The id of the oldest open issue.",
    schema = { type = "string" }
  }
}

[[step.comment]]
kind = "mcp"
description = "Comments on the oldest issue."
needs = ["find"]
server = "tracker"
tool = "add_comment"
arguments = {
  issue = "{{ steps.find.outputs.oldest }}",
  body = "Still open: is this one planned?"
}
```

A server that needs a client registered ahead of time, with its address and client from the environment:

```toml
[metadata]
name = "Notes"
description = "Saves a note."
spec_version = "1.2.6"

[inputs.static]
text = {
  description = "The note to save.",
  schema = { type = "string", minLength = 1 },
}

[mcp-servers.notes]
url = "{{ env.NOTES_MCP_URL }}"
auth = {
  type = "oauth",
  client = {
    id = "{{ env.NOTES_CLIENT_ID }}",
    secret = "{{ env.NOTES_CLIENT_SECRET }}",
    issuer = "https://login.example.com",
  },
}

[[step.save]]
kind = "mcp"
description = "Saves the note."
server = "notes"
tool = "create_note"
arguments = {
  text = "{{ inputs.text }}"
}
```

A server whose address differs by run, built from an input by a derived input:

```toml
[metadata]
name = "Team Board"
description = "Lists a team's open cards."
spec_version = "1.2.6"

[inputs.static]
team = {
  description = "The team whose board is read.",
  schema = { type = "string", pattern = "^[a-z0-9-]+$" },
}

[inputs.derived]
board_url = "https://{{ inputs.team }}.example.com/mcp"

[mcp-servers.board]
url = "{{ inputs.board_url }}"
auth = {
  type = "oauth",
}

[[step.cards]]
kind = "mcp"
description = "Lists the open cards."
server = "board"
tool = "list_cards"
arguments = {
  state = "open"
}
```

Each team's address is a server of its own, so each is signed in to once.

A step with a fixed token, as before this LRP, beside a server of the file:

```toml
[[step.post]]
kind = "mcp"
description = "Posts the summary."
url = "https://chat.example.com/mcp"
headers = {
  Authorization = "Bearer {{ env.CHAT_TOKEN }}"
}
tool = "post_message"
arguments = {
  channel = "team",
  text = "Triage is done."
}
```

## Compatibility

Every file that loaded still loads and means the same. One behaviour is new and deliberate: a missing `env` variable of a server with `auth` fails the run before any step of its file starts, where a step's own missing variable fails only that step.
