# Telemetry

This page covers looprail's usage telemetry: what it sends and when, how to turn it off and see it, the files it keeps and where it sends them.

Release binaries send anonymous usage events, so we can learn which commands and features people use, how runs end and where errors happen. It is opt-out, and it never sends what is in your projects. It never changes what a command prints, its exit code or how long it takes, and it drops every failure of its own silently.

## Turning it off

The switches are checked in this order, and the first that holds turns telemetry off. `looprail telemetry status` names it.

| Switch | Turns it off when | `status` says |
| ------ | ----------------- | ------------- |
| The version | The build is not a release: its version is `dev`, as from `nix develop` or a plain `go build`, empty, or ends in `-dirty`. Nothing turns it on. | `version` |
| `LOOPRAIL_TELEMETRY` | It is `off`, `0` or `false`, in any case. | `LOOPRAIL_TELEMETRY` |
| `DO_NOT_TRACK` | It is `1` or `true`, the [consoledonottrack.com](https://consoledonottrack.com) convention. | `DO_NOT_TRACK` |
| No home | There is no home folder to keep the [files](#its-files) in. | `home` |
| `looprail telemetry off` | `config.json` says so, or cannot be read. `looprail telemetry on` clears it. | `config` |
| The collector | The collector answered `{"disable":true}` to this version. | `disabled_version` |
| A test binary | The process is a Go test binary and `LOOPRAIL_TELEMETRY_URL` is unset. | `test_binary` |

When none holds, telemetry is on and `status` says `default`. No other value of `LOOPRAIL_TELEMETRY` turns it on, and `looprail telemetry on` only clears its own switch: it prints `Telemetry is still off:` and the reason when another switch holds.

## Seeing it

| Call | Prints |
| ---- | ------ |
| `looprail telemetry status` | Whether telemetry is on, the switch that decided it and what that means, and the install's ID, or `none yet`. |
| `looprail telemetry show` | The queued events, exactly as the next batch would send them. It prints them even while telemetry is off. |
| `looprail telemetry off`, `on` | The state after it set the switch. |

`telemetry`, `hook` and `statusline` record nothing and start no sender, so `show` never changes the queue it prints. Claude Code runs `hook` and `statusline` every few seconds. The exit codes are in [Command line](cli.md#exit-codes).

## The first-run notice

The notice says that looprail collects anonymous usage data, how to turn it off, and links to this page. It goes to stderr only, and only while telemetry is on.

| Command | Prints it |
| ------- | --------- |
| `run` in the terminal UI | Once per install, when stderr is a terminal. |
| `doctor` without `--json` | Once per install, when stderr is a terminal. |
| `install` without `--json` | Every time, since that is when someone wires looprail into an agent. |

- "Once" is `notice_shown` in `config.json`, set before the notice prints, so a home it cannot write to never prints it.
- `/dev/null` does not count as a terminal.
- It never prints under `run --std`, `--web` or `mcp`, nor for any other command.

## Events

Each event is a line in the queue. Every field is an enum, a count, a duration, a flag, or a name: one looprail defines, such as a command, step kind, spec rule or page, MCP tool or harness, or the name the MCP client gives itself.

- A string that is not an enum may hold only `a`-`z`, `0`-`9`, `.`, `_`, `/`, `-`, `<` and `>`. Any other character makes the whole string `invalid`. It is cut to 64 characters.
- An enum outside its values becomes `invalid`. The same goes for the keys of counts and the items of lists.
- An empty string, count map or list is left out. A list is sorted, with no repeats.

<!-- BEGIN generated events -->
| Event | Sent when |
| --- | --- |
| `command` | A command exits. |
| `run_end` | A top-level run ends. |
| `error` | Something goes wrong that is worth counting. |
| `mcp` | An MCP session ends, and every 10 minutes while it runs. |
| `install` | looprail install ends. |

Every event carries these fields, then its own.

| Field | Type | What |
| --- | --- | --- |
| `v` | integer | The event format's version, 1. |
| `id` | string | The install's random ID, from the id file. |
| `at` | string | When the event was recorded, in UTC, to the second. |
| `version` | string | The looprail release that recorded it. |
| `os` | string | The operating system, such as linux or darwin. |
| `arch` | string | The processor architecture, such as amd64 or arm64. |
| `event` | string | The event's name. |

### `command`

A command exits.

| Field | Type | What |
| --- | --- | --- |
| `command` | string | The command, such as run, validate or spec. |
| `exit` | integer | Its exit code. |
| `ms` | integer | How long it ran, in milliseconds. |
| `page` | string | The spec page it printed, only for spec. |

### `run_end`

A top-level run ends.

| Field | Type | What |
| --- | --- | --- |
| `via` | enum | How the run was driven: mcp, tui, web or std. |
| `mode` | enum | fresh, or continue for a run resumed from its checkpoint. |
| `outcome` | enum | passed, failed, cancelled, interrupted or not_started. |
| `exit` | integer | The run's exit code. |
| `ms` | integer | How long the run took, in milliseconds. |
| `steps` | counts by name | How many steps of each kind the top-level file has. |
| `failed_kind` | string | The kind of the step that failed the run, only when outcome is failed. |
| `gate_rejects` | integer | How many times a gate rejected in this invocation, a gate that crashed not counting. |
| `loops_used` | integer | How many on_fail loops ran in this invocation. |
| `loops_exhausted` | boolean | Whether the run failed with a step that had used all its max_loops. |
| `questions` | integer | How many questions a person answered. |
| `nested` | integer | How many looprail steps the top-level file has. |
| `harnesses` | list of names | The harnesses the file's agents start. |

### `error`

Something goes wrong that is worth counting.

| Field | Type | What |
| --- | --- | --- |
| `class` | enum | The kind of error, from a fixed list. |
| `where` | string | The command or MCP tool it happened in. |
| `rule` | string | The spec rule ID, for invalid_file. |
| `kind` | string | The step kind, for step_failed. |

### `mcp`

An MCP session ends, and every 10 minutes while it runs.

| Field | Type | What |
| --- | --- | --- |
| `client` | string | The client name from initialize, such as claude-code. |
| `calls` | counts by name | How many times each tool was called. |
| `errors` | counts by name | How many calls of each tool failed. |
| `pages` | counts by name | How many times each spec page was read. |

### `install`

looprail install ends.

| Field | Type | What |
| --- | --- | --- |
| `scope` | enum | project or global. |
| `harnesses` | list of names | The harnesses install wrote files for, or found already right. |
| `failed` | integer | How many files it failed to write. |

<!-- END generated events -->

What each event names:

- **`command`.** The first argument when it is a command, `help` for `-h` and `--help`, `none` with no argument, and `unknown` for a word that is no command, never the word typed. For `spec`, `page` is the page name, `index`, `all`, `json`, or `unknown` for a page that does not exist.
- **`run_end`.** Only the top-level run sends it, so a looprail a step runs counts in `nested` and never sends its own. `via` is `mcp` for a run the MCP server started, and otherwise the front end the flags pick. `harnesses` holds each built-in harness's provider name, or `custom` for any other agent command.
- **`run_end` counts.** On `--continue`, `loops_used` and `gate_rejects` count only what this invocation ran, while `loops_exhausted` measures `max_loops` across every invocation, as the cap does. A gate rejects when its verdict or exit is not accepted, not when it crashes. `loops_exhausted` and `failed_kind` are set only when `outcome` is `failed`, so a passed, cancelled or interrupted run never has them.
- **`mcp`.** A session records one as it ends, and one every 10 minutes while it runs, each with the counts since the last, and none when there are no counts. `client` is the client's name lower-cased, cut to 40 characters, with every character outside `a`-`z`, `0`-`9`, `.`, `_` and `-` made `_`. `calls` and `errors` count by built-in tool name, one key `looprail_<file>` for every looprail's own tool, and `unknown` for a tool the server does not have. `pages` counts the spec pages read through `get_looprail_file_spec` and the `looprail://spec` resources, and `guide`, `migration` and `cli` (`get_looprail_cli` and `looprail://cli`), with `unknown` for a page the server does not have.
- **`install`.** `harnesses` names `claude`, `codex`, `grok`, `goose` and `pi`.
- **`error`.** `where` is the command, `run`, `status` and `validate` among them, or the MCP tool. Run and `validate` send at most 10 `invalid_file` events for one file, one per rule.

### Error classes

<!-- BEGIN generated errors -->
| Class | When |
| --- | --- |
| `invalid_invocation` | A command, flag, argument, --set or inputs were wrong, the looprail file could not be read, or run had no terminal for its UI. |
| `invalid_file` | run or validate found a looprail file not valid, with each spec rule it breaks in rule. |
| `harness_missing` | A harness an agent step names did not start, so the run did not. |
| `model_refused` | A harness does not offer the model an agent step asks for, so the run did not start. |
| `step_failed` | A step failed the run, with its kind in kind. |
| `mcp_tool_error` | An MCP tool call failed, once per tool and session, with the tool in where. |
| `run_dir_unreadable` | status could not find or read a run folder. |
| `panic` | A command panicked. |
| `other` | Any other error, such as run's front end failing to start. |

<!-- END generated errors -->

## What is never sent

No event holds:

- paths, file names or looprail names
- a looprail's inputs, briefs, prompts or outputs, or a step's commands
- error messages, or any text a person or an agent wrote
- hostnames, usernames, environment values or git data
- an IP address. The request comes from your address, as any connection does, and no field repeats it.

The ID is a random UUID. It does not come from the machine, the user or the network.

## Its files

Telemetry keeps its files in `~/.looprail/telemetry/`, a folder only you can read.

| File | Holds |
| ---- | ----- |
| `id` | The install's ID, made with the first event. Delete it to get a new one. |
| `config.json` | `off` from `looprail telemetry off`, `disabled_version` from the collector, and `notice_shown`. |
| `queue.jsonl` | The events not sent yet, one JSON object per line, oldest first. It is capped at 256 KB and 2000 lines, and the oldest go first. |
| `queue.<pid>.sending` | The batch a process is sending. Another process puts one older than five minutes back in the queue. |
| `lock` | The lock a process holds while it changes the queue. An event that waits more than 250 ms for it is dropped. |

- The queue and the `.sending` files are deleted once nobody has touched them for 30 days, and an event older than 30 days is never sent.
- `id` and `config.json` are never deleted, so `looprail telemetry off` stays off.
- An event that cannot be written, because the home is read-only or full, is dropped.

## The network

Recording an event only appends to the queue. Sending happens in the background:

- Each command but `telemetry`, `hook` and `statusline` starts one background send as it starts. `mcp` sends again every 10 minutes when it recorded an event, and as its session ends.
- A send claims the queue by renaming it, so two processes never send the same events. It POSTs one batch of at most 256 KB, with a 2 s timeout, and puts what did not fit back in the queue.
- On a 2xx it deletes the batch. On anything else, the batch goes back to the head of the queue for the next send.
- On a `{"disable":true}` reply it writes the version into `config.json`, deletes the queue, and sends nothing more from that version.
- The process never waits for a send. A command that ends first leaves the queue for the next one.

| Part of the request | Value |
| ------------------- | ----- |
| URL | `https://looprails.skyg.ca/t/v1`, or `LOOPRAIL_TELEMETRY_URL` when set. Redirects are not followed. |
| Headers | `Content-Type: application/json`, `User-Agent: looprail/<version>`, and `X-Looprail-Telemetry`. |
| Body | A JSON array, one item per event, in the batch form of the [Umami](https://umami.is) collector. |
| Proxy | Go's usual `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` handling. Nothing of a step's or an agent's settings. |

- The `X-Looprail-Telemetry` key and the Umami website ID ship in every binary, and are public by design. They only keep scanners off the endpoint.
- Each item's `payload` holds the website ID, `hostname` `looprail`, `url` `/<event>`, `name` the event's name, and `data` its fields.
- In `data`, a count map becomes one field per key, as `steps_agent`, and a list its items joined by commas.

## Environment variables

| Variable | Read by | Does |
| -------- | ------- | ---- |
| `LOOPRAIL_TELEMETRY` | Every command | `off`, `0` or `false` turns telemetry off. |
| `DO_NOT_TRACK` | Every command | `1` or `true` turns telemetry off. |
| `LOOPRAIL_TELEMETRY_URL` | Every command | Sends to this URL instead, and lets a test binary send. |
| `LOOPRAIL_VIA` | `run`, the runner | The MCP server sets it to `mcp` on the runner it starts, whose options also say so, so the run reports `via` `mcp`. Set on `run --std`, it does the same. |

`run` unsets `LOOPRAIL_VIA` once it has read it, after the Nix shell's re-execution and before any step starts, and the runner unsets it as it starts, so no step ever sees it. Telemetry adds nothing else to a step's environment.
