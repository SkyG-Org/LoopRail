---
lrp: 13
title: API steps
author: Ariel Sosnovsky
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

A looprail may sometimes need to interact with external services, with no agent and no shell script that builds JSON by hand, and without writing its token into the file.

## Specification

- `kind = "api"` needs `url`, and may set `method`, `headers` and `body`. It declares outputs, and sets `status_code`, an int, and `body`, the answer as text, itself.
- It sends one request to `url`, a template rendered as plain text, with `method` (one of `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE` or `OPTIONS`, `GET` when unset) and `headers`, each value a template. A string `body` is a template sent as written; any other value is sent as JSON, with `Content-Type: application/json` unless `headers` sets one, and a string in it that is one reference alone takes the referenced value with its type.
- A redirect is not followed, and like any status outside 2xx it fails the step. Declared outputs are picked by name from the JSON object the answer holds. The step's log records the call and its status, and keeps the answer only when the status is outside 2xx.
- The request fields may reference `{{ env.<NAME> }}`, a variable of looprail's environment. Its value is hidden from all the step writes, and it fails at load anywhere but the request fields of an api or mcp step.

`url` and `headers` are shared with mcp steps ([LRP-0014](#lrp-0014-mcp-steps)). The full text is [`api` steps](#api-steps) and [Secrets](#secrets).

## Examples

```toml
[[step.notify]]
kind = "api"
description = "Posts the summary to Slack."
needs = ["code"]
method = "POST"
url = "https://slack.com/api/chat.postMessage"
headers = {
  Authorization = "Bearer {{ env.SLACK_TOKEN }}"
}
body = {
  channel = "#dev",
  text = "{{ steps.code.outputs.summary }}"
}
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
