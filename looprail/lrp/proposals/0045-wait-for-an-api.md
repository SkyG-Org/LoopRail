---
lrp: 45
title: Wait for an API
author: Ariel Sosnovsky
status: draft
type: feature
since:
supersedes:
migration:
---

## Motivation

Many outside systems say how far along they are at a URL: a CI server's build, a deploy's status, a queue's job. Waiting on one today takes a script that asks in a loop, reads the JSON by hand and holds the token.

An `api` step ([LRP-0013](#lrp-0013-api-steps)) already sends a request with no script and keeps its token out of the file, but it asks once.

This LRP adds the condition `until.api` to the `wait` kind of [LRP-0041](#lrp-0041-wait-steps). It sends the request of an api step again and again, and tests each answer by its status, its body or both. It is the one condition that polls, so `poll` is its field. It is a `feature`.

## Specification

### The fields

`until.api` is a table. Its request fields are those of an api step, with the same meaning.

| Field | Type | Default | Holds |
| ----- | ---- | ------- | ----- |
| `until.api.url` | string | Required | The address asked. A template rendered as plain text. |
| `until.api.method` | string | `GET` | As on an api step. |
| `until.api.headers` | table | none | As on an api step. Each value is a template. |
| `until.api.body` | string or any value | none | As on an api step. |
| `until.api.poll` | duration | `30s` | The pause between an answer and the next request. At least `1s`. |
| `until.api.done` | table | Required | The test that ends the wait: the step passes. |
| `until.api.fail` | table | none | The test that fails the step at once. |

A test, `done` or `fail`, holds one or both of these parts, and holds when every part it sets holds:

| Field | Type | The part holds when |
| ----- | ---- | ------------------- |
| `status` | list of integers | The answer's status code is one of them. |
| `json`, with `in` | string, with a list of strings, numbers or booleans | The answer's body is JSON, the path `json` leads to a value in it, and that value equals one of `in`. |

- A `json` path is keys joined by dots, as in `build.state`. A whole number picks an entry of a list, counted from 0, as in `checks.0.status`.
- A value equals an entry of `in` when both have the same type and the same value. `"1"` does not equal `1`.
- A body that is not JSON, or a path that leads nowhere, makes the `json` part not hold. It is no error.
- A test looks at one value. It cannot say "every check has ended and none failed" over a list, which stays a script behind `until.command` ([LRP-0043](#lrp-0043-wait-for-a-command)).
- The request fields may reference `{{ env.<NAME> }}`, as those of an api step may, and its value is hidden from all the step writes. This LRP adds them to the places that rule of [LRP-0013](#lrp-0013-api-steps) allows.

### Load rules

| Rule | Fails when |
| ---- | ---------- |
| `wait-until-api` | `until.api` is no table; `url` is unset or blank; `done` is unset; or the table holds a key other than the seven above. |
| `wait-api-request` | `method`, `headers` or `body` would fail on an api step. |
| `wait-api-poll` | `poll` is no duration, or is under `1s`. |
| `wait-api-test` | `done` or `fail` is no table, sets neither `status` nor `json`, or holds another key. |
| `wait-api-test-status` | `status` is empty, or holds a number outside 100 to 599. |
| `wait-api-test-json` | `json` is set with no `in`, or `in` with no `json`; `json` is blank; or `in` is empty, or holds a table or a list. |

### How the wait runs

- The request is rendered once, when the step starts, and sent then. A reference with no value skips the step.
- Each answer is tested, `fail` first:

| The answer | The step |
| ---------- | -------- |
| `fail` holds | Fails at once, naming the status and the part that held. |
| Else `done` holds | Passes, and its outputs are read. |
| Neither holds | Keeps waiting, and sends the request again after `poll`. |
| No answer: the address cannot be reached, or the request gives none in time | Keeps waiting, and sends the request again after `poll`. |

- A redirect is not followed, as on an api step. It is the answer, and its status is tested like any other.
- No status fails the step by itself. A 404 or a 500 is "not yet" unless `fail` names it.
- Two requests never overlap. `poll` is measured from the end of one to the start of the next.
- An answer that is "not yet" is the normal case. It counts toward nothing and is shown as no failure.
- The step takes no slot of any limit, as [LRP-0041](#lrp-0041-wait-steps) says of every wait.
- The step's `timeout` caps the whole wait, requests and pauses together. A request under way when it runs out is dropped.

### Outputs

- A step on `until.api` sets `status_code`, an int, and `body`, the answer as text, itself, as an api step does. They are those of the answer for which `done` held.
- It may declare outputs ([LRP-0017](#lrp-0017-outputs)), picked by name from the JSON object that answer holds, as on an api step.
- A wait that fails sets no outputs.

### Resuming

On resume the request is sent at once, before any pause, so an answer that changed while the run was stopped ends the wait.

## Examples

A build on a CI server. The address and the JSON are the server's own, and the format holds no logic for either:

```toml
[[step.ci]]
kind = "wait"
description = "The CI build of the pull request"
needs = ["push"]
timeout = "90m"
on_fail = "code"
max_loops = 3
until = {
  api = {
    url = "https://ci.example.com/api/builds/{{ steps.push.outputs.build }}",
    headers = {
      Authorization = "Bearer {{ env.CI_TOKEN }}",
    },
    poll = "30s",
    done = {
      status = [200],
      json = "state",
      in = ["passed"],
    },
    fail = {
      json = "state",
      in = ["failed", "cancelled"],
    },
  },
}

[step.ci.outputs]
log_url = { type = "string", description = "Where the build's log is." }
```

- Every 30 seconds the step asks for the build. While `state` is `running`, neither test holds, and it asks again.
- A 200 whose `state` is `passed` passes the step, and `log_url` is picked from that answer.
- A `state` of `failed` or `cancelled` fails the step at once and sends the run back to `code`.
- A 502 from the server is "not yet". With no `passed` in 90 minutes the step fails as timed out.

A test on the status alone, for a health check that answers 200 once a deploy is up:

```toml
until = {
  api = {
    url = "https://app.example.com/healthz",
    poll = "10s",
    done = {
      status = [200],
    },
  },
}
```

Files that fail to load:

- `until = { api = "https://example.com" }`: `until.api` is a table, and needs `done`.
- `done = {}`, `done = { json = "state" }` with no `in`, and `done = { status = [99] }`.
- `poll = "500ms"`, which is under `1s`.
- `poll = "30s"` on the step itself, or beside another condition: only `until.api` has it.

## Compatibility

Every file that loads today still loads and means the same. `until` is a field of the `wait` kind alone, which [LRP-0041](#lrp-0041-wait-steps) adds, so no file used `until.api`.

An api step is unchanged. `{{ env.<NAME> }}` loads in one more place, the request fields of `until.api`, and still fails everywhere else.

## Open questions

The text above takes the first option of each.

- **A default for `done`.** `done` is required, as above. Or with none, any 2xx status ends the wait.
- **An error status.** A 4xx or 5xx is "not yet" unless `fail` names it, as above. Or a 4xx other than 429 fails the step, since asking again will not mend it.
- **A request with no answer.** It is "not yet" however often it happens, as above. Or the step fails after a number of them in a row.
- **Webhooks.** A system that calls back, and is not asked, is out of scope. It sends a signal ([LRP-0044](#lrp-0044-wait-for-a-signal)).
