---
lrp: 45
title: Wait for an API
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.2.5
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
| `until.api.wait_status` | list of integers | Required | The status codes that mean "not yet": the step asks again. May be empty. |
| `until.api.fail_status` | list of integers | Required | The status codes that fail the step at once. May be empty. |
| `until.api.max_unanswered` | integer | `5` | How many requests in a row may get no answer before the step fails. At least `1`. |
| `until.api.done` | table | any 2xx status | The test that ends the wait: the step passes. |
| `until.api.fail` | table | none | A test on the answer that fails the step at once. |

With no `done`, the wait ends on the first answer whose status is from 200 to 299, as an api step passes on one.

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
| `wait-until-api` | `until.api` is no table; `url` is unset or blank; `wait_status` or `fail_status` is unset; or the table holds a key other than the ten above. |
| `wait-api-request` | `method`, `headers` or `body` would fail on an api step. |
| `wait-api-poll` | `poll` is no duration, or is under `1s`. |
| `wait-api-status` | `wait_status` or `fail_status` is no list of whole numbers from 100 to 599, names one twice, or both name the same one. |
| `wait-api-unanswered` | `max_unanswered` is no whole number, or is under `1`. |
| `wait-api-test` | `done` or `fail` is no table, sets neither `status` nor `json`, or holds another key. |
| `wait-api-test-status` | `status` is empty, or holds a number outside 100 to 599. |
| `wait-api-test-json` | `json` is set with no `in`, or `in` with no `json`; `json` is blank; or `in` is empty, or holds a table or a list. |

### How the wait runs

- The request is rendered once, when the step starts, and sent then. A reference with no value skips the step.
- Each answer is tested in this order, and the first row that fits decides:

| The answer | The step |
| ---------- | -------- |
| `fail` holds | The attempt fails at once, naming the status and the part that held. |
| `done` holds, or with no `done` the status is 2xx | Passes, and its outputs are read. |
| Its status is in `fail_status` | The attempt fails at once, naming the status. |
| Its status is in `wait_status`, or is 2xx | Keeps waiting, and sends the request again after `poll`. |
| Any other status | The attempt fails at once, naming the status as one the step does not expect. |
| No answer: the address cannot be reached, or the connection ends before an answer comes | Keeps waiting, and sends the request again after `poll`, until `max_unanswered` requests in a row have had none. The attempt then fails, saying the address gave no answer. |

- So every status outside 2xx is named by the author as "not yet" or as a failure, and one that is not named fails the step. A wrong token, which answers 401 each time, fails on the first request and does not poll until the timeout.
- An answer of any status sets the count of unanswered requests back to zero. So a short outage is ridden out, and a host name that does not exist fails the step after `max_unanswered` requests.
- A 2xx answer that `done` does not hold for is "not yet": the server answered, and the body says the thing has not ended.
- A redirect is not followed, as on an api step. It is the answer, and its status is tested like any other.
- Two requests never overlap. `poll` is measured from the end of one to the start of the next.
- An answer that is "not yet" is the normal case. It counts toward nothing and is shown as no failure.
- The step takes no slot of any limit, as [LRP-0041](#lrp-0041-wait-steps) says of every wait.
- The step's `timeout` caps one attempt, its requests and pauses together. A request has no time limit of its own, so a server that answers slowly, or holds a long poll, is waited on, and a request under way when the timeout runs out is dropped.
- With `retries`, a failed attempt starts over: it sends the request at once and polls again.

### Outputs

- A step on `until.api` sets `status_code`, an int, and `body`, the answer as text, itself, as an api step does. They are those of the answer that ended the wait.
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
    wait_status = [404, 429, 502, 503],
    fail_status = [401, 403],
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
- A 404 before the build exists, and a 502 from the server, are "not yet". With no `passed` in 90 minutes the step fails as timed out.
- A 401 or a 403 fails the step at once, and so does a status neither list names, such as a 500.

With no `done`, for a health check that answers 200 once a deploy is up. Any 2xx status ends the wait:

```toml
until = {
  api = {
    url = "https://app.example.com/healthz",
    poll = "10s",
    wait_status = [502, 503],
    fail_status = [],
  },
}
```

Files that fail to load:

- `until = { api = "https://example.com" }`: `until.api` is a table.
- `done = {}`, `done = { json = "state" }` with no `in`, and `done = { status = [99] }`.
- `poll = "500ms"`, which is under `1s`, and `max_unanswered = 0`.
- An `until.api` with no `wait_status` or no `fail_status`, and one that names 503 in both.
- `poll = "30s"` on the step itself, or beside another condition: only `until.api` has it.

## Compatibility

Every file that loads today still loads and means the same. `until` is a field of the `wait` kind alone, which [LRP-0041](#lrp-0041-wait-steps) adds, so no file used `until.api`.

An api step is unchanged. `{{ env.<NAME> }}` loads in one more place, the request fields of `until.api`, and still fails everywhere else.
