# Notifications

This page covers the notifications a run sends when it needs a person, fails or ends: to the desktop, and to a command of your own. It says what is on by default, what each one shows, how to turn them off or pick the events, and where nothing is sent. The command that sets them is [`looprail notify`](#setting-them-with-looprail-notify), and `run`'s flags are on [its page](../../docs/reference/cli/run.md#flags).

## What notifies

On Linux, every run tells the desktop when it needs a person, fails or ends, through the freedesktop notification server, `org.freedesktop.Notifications`, on the session bus. It is on by default, and a run notifies the same way whoever started it: a person, with any mode, `--detach` included, or the MCP server for an agent. A run also runs [your notify command](#running-a-command-for-each-notification), when one is set, for the same notifications, on any machine.

- The [runner](glossary.md#runner) sends them, the one process that runs the run. So a run sends each notification once, however many front ends attach, and attaching later, with `runs status`, `runs status --watch` or `runs status --web`, or to a run that ended, sends none. A run goes on notifying after looprail stopped following it.
- By default a run notifies when a person is asked: a `human` step's question, a failed step's question and a step agent's [question](agent-questions.md).
- It notifies when something fails with nobody asked: a step that failed under `--unattended` or with a failure policy that asks nobody, a step its provider refused, a run that could not start on a looprail of an older spec major, and the [operator](glossary.md#operator) failing or running out. A routine status turn that runs out is no failure and notifies nothing: it posts no update, and the next one follows on schedule. One that fails raises `operator.failed`, as any operator turn that fails does.
- It notifies when the run ends: passed, failed, cancelled (by a signal, a kill or its client, in the foreground or detached alike) or interrupted.
- A failed step whose failure question follows shows only as the question. A step's notification waits up to 12 seconds for that question, the time the failed agent's summary may take, and goes out at once under `--unattended`.
- Answering a question closes its notification, and so does the end of the run. A question the operator sends again with its response replaces nothing unless `question.revised` is on, and never raises a second notification.
- A runner that dies with no end, as on `kill -9`, sends no notification of its end, to the desktop or the command. `looprail runs status <run id>` says how such a run stands.

## What a notification shows

The title names the run and what happened, such as `Looprail: fix-login needs an answer`: the run's title once a person or the operator set one, else the looprail's file name. The body shows the run, not the question or the error, one line each:

- the step, with its full path in a looprail step's run, such as `step ticket[1]/checks/lint`;
- how the run was started and its id, such as `started with --web, run change-ab12cd34`: `--detach`, `--web`, `--tui` or `--std`, which a run the MCP server started says too;
- the run folder, such as `/work/.tmp/agents/looprail/runs/change-ab12cd34`;
- how to respond: `looprail runs status change-ab12cd34`.

A run's end names the failed step when it failed, the changes its agents made when it passed (`+1231 -123, 17 files`), and the command that continues the run in place of `runs status` when it kept its checkpoint.

- `looprail config set notify.detail true` adds one more line: the first line of the question or the error, cut to 300 characters. That line can hold paths, command output and secrets, and a notification shows on a lock screen and stays in the server's history, so detail is off by default.
- The run's title already hides the values of `{{ env.<NAME> }}`, but it, the looprail's name, the step and the folder do show.
- Each notification carries the app name `Looprail`, the run's waiting, failed or passed icon, and one hint, its category: `im.received` for a question, `transfer.complete` or `transfer.error` for a run's end. Urgency, sound and how long it stays are left to the server's own rules.
- The body is escaped for a server that reads it as markup.

## Opening the page

A run started with `looprail run --web` opens its page in the browser when a person clicks a notification of a question or an error, on a server that offers actions. The browser is `$BROWSER`, or the desktop's opener, as `run --web` uses, and the page is the one [`web.first_page`](configuration.md#every-setting) names.

- No other run has a click: `--tui`, `--std`, `--detach`, an MCP server's run, and a run `runs status --web` attached to later.
- A run's end has no click, since the runner that would hear it ends with the run.
- After looprail stopped following a run, as [Leaving a run](running.md#leaving-a-run) says, its page is gone and a click opens a dead address. Once the run ended, a click on a notification still shown does nothing. The body still names `looprail runs status <run id>`.
- The page's address holds its token. The runner keeps it in memory and passes it only to the browser: no notification's text, event or log holds it.

## Running a command for each notification

A notify command reaches what the desktop does not: a run over SSH, in a container or in CI, a phone through `ntfy` or a chat webhook, `terminal-notifier` on a Mac, or a tmux status line. looprail runs it with `sh -c` for each notification, with the event as one JSON object on stdin. The first of these that names one decides:

1. `looprail run --notify-command <command>`, for one run. `--notify-command ''` runs none.
2. `LOOPRAIL_NOTIFY_COMMAND`.
3. `notify.command` in your [config file](configuration.md), `~/.looprail/config.toml`, which `looprail config set notify.command <command>` writes.

```sh
looprail config set notify.command 'jq -r ".summary + \"\n\" + .body" | curl -s --data-binary @- https://ntfy.sh/my-topic'
looprail config set notify.command 'jq -e ".group == \"needs-input\"" >/dev/null && tmux display-message "looprail needs you"'
```

- It gets the same notifications as the desktop, with the same events, rate limit and detail rule, and runs with no session bus too. One command takes every event; it picks its own by `event` or `group`.
- It runs in the runner, one at a time and in order, with the runner's environment and nothing added. Its stdout and stderr are dropped.
- It has 10 seconds. Then it is killed with its process group, and whatever it started in that group is killed once it exits too.
- Up to 32 notifications wait for it, and more are dropped with one line in the run's log, but for the notification that the run ended, which always has room. A failure, its exit status and the end of its stderr are logged once, and again only after it worked. It is never switched off for the run, and the run's events and exit code are those of any run.
- It replaces and closes nothing: an answered question, a revised one and a summary's update send it nothing more.
- When the run ends, the runner waits up to 10 seconds for what is queued, `done` included, then kills it.
- `--no-notify`, `LOOPRAIL_NOTIFY=off` and `looprail notify off` stop it as they stop the desktop.

### The JSON on stdin

The object's `version` is 1, and later versions only add fields. A field with no value is left out, but for the six always there.

| Field | Holds |
| ----- | ----- |
| `version` | Always: `1`. |
| `event` | Always: the event key, such as `question.human` or `done.failed`; `summary.<group>` for a rate limit's summary; `test` from `looprail notify test`. |
| `group` | Always: `needs-input`, `error`, `done`, or empty for an event in none. |
| `run_id`, `run_dir` | The run's id and its folder. |
| `title`, `looprail` | The run's title, and the looprail's file name. |
| `started` | How the run was started: `detached`, `web`, `tui` or `std`, which a run the MCP server started says. |
| `step`, `item` | The step, with its path in a looprail step's run, and the `for_each` item. |
| `failed`, `resume`, `changes` | On a run's end: the failed step, the command that continues the run, and `added`, `removed`, `files_edited` and `files_read` of its agents' changes. |
| `count` | How many notifications a summary stands for. |
| `detail` | With `looprail config set notify.detail true`, the first line of the question or the error. |
| `summary`, `body` | Always: the title and the body a desktop notification shows; `body` may be empty. |
| `time` | Always: when it was sent, in RFC 3339, UTC. |

### Trust

- The command is as trusted as the shell that set it, and runs as you. Only `run`'s flag, the environment and the config file set it: no looprail file, input, event, agent's output or MCP tool argument can. A run the MCP server starts takes the server's.
- The text of an event is data on stdin, never part of a command line, a variable or a shell string, however it is quoted.
- With `looprail config set notify.detail true`, the first line of a question or an error goes to the command, and leaves the machine when it posts to a chat or a phone. Detail is off by default.
- The run's page and its token are never given to it.
- The config file has every later run start a program, so it must be yours alone, or managed and read-only, as [Who may read and write it](configuration.md#who-may-read-and-write-it) says. Any other file stops `run`, `mcp` and `notify` with exit 2 and the fix, and never falls back to the defaults.
- An older `~/.looprail/notify/config.json` that is a symbolic link, another user's or open to others is never moved into the config file. It is ignored with a warning on stderr, and the MCP server says so in its log.

## Turning them off, or picking the events

The first of these that says anything decides:

1. `looprail run --no-notify`, for one run.
2. `looprail run --notify <events>`, for one run.
3. `LOOPRAIL_NOTIFY`: the same list, or `off`, `0` or `false`. Set it in an agent's environment to keep the runs it starts quiet.
4. `notify.enabled` and `notify.events` in your [config file](configuration.md), which `looprail notify` writes.
5. The default events.

`<events>` is comma-separated event keys and the groups `needs-input`, `error` and `done`, which name all their keys, with `default` for the default events and `all` for every one. It is read left to right from none, and `-key` takes a key or a group away; a list that starts with a `-key` starts from the default events. Such as `--notify needs-input,done`, `--notify -done.passed` or `--notify all,-step.passed`. An unknown key is exit 2, from `run`, `notify on` and a wrong `LOOPRAIL_NOTIFY` alike.

| Group | On by default | Off by default |
| ----- | ------------- | -------------- |
| `needs-input` | `question.human`, `question.failure`, `question.agent`, `question.operator-command`, `authorize` | `question.revised`, `question.operator-queue`, `migrate`, `confirm`, `inputs`, `checkpoint`, `proceed` |
| `error` | `step.failed`, `step.limited`, `error.older-spec`, `operator.failed` | `step.rejected`, `step.item-failed`, `error.reply`, `done.invalid`, `operator.gave-up`, `operator.proposal`, `step.session-replaced` |
| `done` | `done.passed`, `done.failed`, `done.cancelled`, `done.interrupted` | `step.passed`, `step.retry` |
| none | | `run.paused`, `run.started`, `migrated`, and `operator.note`, `operator.title`, `operator.investigation`, `operator.script`, `operator.reflect`, `operator.fix`, `operator.started`, `operator.replaced` |

- `question.operator-command` is a command the operator asks you to run. `authorize` is a sign-in to an [MCP server](mcp-sign-in.md) or an [agent harness](harness-sign-in.md) the run waits for, and closes once the sign-in ends. `question.revised` updates a question's notification in place when the operator sends it again. `question.operator-queue`, `migrate`, `confirm`, `inputs`, `checkpoint` and `proceed` are the questions and forms a person usually answers at the screen, and close once the run starts or the question closes.
- `step.item-failed` is one `for_each` item that failed, `step.rejected` a gate that did not accept, `done.invalid` a file or an invocation that was wrong, and `error.reply` a reply the run refused.
- Nothing notifies for the design, the state, the limits or the operator's work. An operator's [status update](glossary.md#status-update) notifies nothing either, and no event key turns it on: every front shows it instead, as [Where each run mode shows it](operator.md#where-each-run-mode-shows-it) says.

At most 5 notifications of one run go out in 10 seconds. Beyond that, one per group stands for the rest of the window, such as `7 more steps failed in fix-login` or `4 more questions wait in fix-login`, updated in place where the server can. The steps of a looprail step's run and the items of a `for_each` step share their run's count. The notification that the run ended always goes out, says how it ended and counts against nothing. Many runs at once each have their own.

## Where nothing is sent

A run with nowhere to send them sends nothing, and its events, exit code and time are those of any run. Nothing is printed, and the run's log holds one line that says why, such as `notifications: no session bus`. A notify command still runs in each case below.

- With no session bus: no `DBUS_SESSION_BUS_ADDRESS` and no `$XDG_RUNTIME_DIR/bus`, as over SSH, in a container, in CI or from cron. `DBUS_SESSION_BUS_ADDRESS=disabled:` counts as none, and so do Flatpak and snap, whose notification portal looprail does not use. looprail never starts a bus.
- With a bus and no notification server, or a server that goes away while the run goes: the notification that failed or timed out is logged once, and a later one is tried again at most once a minute. A server that fails from the first notification is never switched off for the run.
- Every call to the server gives up after 2 seconds, and none holds up the run or its events.
- Up to 32 notifications wait for a server that is behind, and more are dropped with one line in the run's log, but for the notification that the run ended, which always has room.
- On any OS but Linux, nothing is sent: `--notify` is taken, and `looprail notify status` says it is not supported on this platform.
- Only a `--notify <events>` given to `run` warns, once, on stderr, when there is no session bus, and says the run notifies through the notify command only when one is set. The default, the file and `LOOPRAIL_NOTIFY` stay silent.
- A run inside the [Nix dev shell](nix-shell.md) keeps `DBUS_SESSION_BUS_ADDRESS`, and notifies as any other.

## Setting them with looprail notify

`looprail notify` writes the notify keys of `~/.looprail/config.toml`, as [`looprail config set`](configuration.md#looprail-config) does, and says how notifications stand. A managed, read-only config file refuses every write with exit 2.

| Command | Does |
| ------- | ---- |
| `looprail notify on [<events>]` | Turns them on, with the events named, or the default events. |
| `looprail notify off` | Turns them off: no run sends one, or opens a connection to the bus. |
| `looprail config set notify.detail true\|false` | Adds the first line of a question or an error, or takes it away again. |
| `looprail config set notify.command <command>` | Sets the [notify command](#running-a-command-for-each-notification) every run runs, and says when `LOOPRAIL_NOTIFY_COMMAND` still wins. |
| `looprail config unset notify.command` | Takes the command away. |
| `looprail config get [--json] notify.command` | Prints the command in force, or `none`; `--json` adds its source, `{"kind": "env", "name": "LOOPRAIL_NOTIFY_COMMAND"}`, `{"kind": "file"}` or `{"kind": "default"}`. |
| `looprail notify status [--json]` | Prints whether they are on, which switch decided (`default`, `config`, `LOOPRAIL_NOTIFY` or `test_binary`), the events and detail. It prints whether a session bus and a notification server were found, with its name, version and capabilities, and the command with its source. |
| `looprail notify test` | Sends one sample notification, and says what took it, or why none was sent. It runs the command once with a sample event, whose `event` is `test`, and prints its exit status. |

`on` and `off` print the resulting state, and say when `LOOPRAIL_NOTIFY` still decides. Exit 0 is done, and 2 a wrong command, event or flag. Exit 1 is a switch that could not be written, a command that failed in `test`, or, with no command, a `test` that sent nothing.

A Go test binary sends nothing and runs no command: notifications are off there unless a test hands the runner a sink of its own.
