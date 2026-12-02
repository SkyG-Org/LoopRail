# Notifications

This page covers the desktop notifications a run sends when it needs a person, fails or ends: what is on by default, what each one shows, how to turn them off or pick the events, and where nothing is sent. The command that sets them is [`looprail notify`](#the-notify-command), and `run`'s flags are in [Command line](../cli.md#arguments-of-run).

## What notifies

On Linux, every run tells the desktop when it needs a person, fails or ends, through the freedesktop notification server, `org.freedesktop.Notifications`, on the session bus. It is on by default, and a run notifies the same way whoever started it: a person, with any mode, `--detach` included, or the MCP server for an agent.

- The [runner](glossary.md#runner) sends them, the one process that runs the run. So a run sends each notification once, however many front ends attach, and attaching later, with `status`, `status --watch` or `status --web`, or to a run that ended, sends none. A run goes on notifying after looprail stopped following it.
- By default a run notifies when a person is asked: a `human` step's question, a failed step's question and a step agent's [question](agent-questions.md).
- It notifies when something fails with nobody asked: a step that failed under `--unattended` or with a failure policy that asks nobody, a step a usage limit stopped, a run that could not start on a looprail of an older spec major, and the [operator](glossary.md#operator) failing or running out.
- It notifies when the run ends: passed, failed, cancelled (by a signal, a kill or its client, in the foreground or detached alike) or interrupted.
- A failed step whose failure question follows shows only as the question. A step's notification waits up to 12 seconds for that question, the time the failed agent's summary may take, and goes out at once under `--unattended`.
- Answering a question closes its notification, and so does the end of the run. A question the operator sends again with its response replaces nothing unless `question.revised` is on, and never raises a second notification.
- A runner that dies with no end, as on `kill -9`, sends no notification of its end.

## What a notification shows

The title names the run and what happened, such as `Looprail: fix-login needs an answer`: the run's title once a person or the operator set one, else the looprail's file name. The body shows the run, not the question or the error, one line each:

- the step, with its full path in a looprail step's run, such as `step ticket[1]/checks/lint`;
- how the run was started and its id, such as `started with --web, run change-ab12cd34`: `--detach`, `--web`, `--tui` or `--std`, which a run the MCP server started says too;
- the run folder, such as `/work/.looprail/runs/change-ab12cd34`;
- how to respond: `looprail status change-ab12cd34`.

A run's end names the failed step when it failed, the changes its agents made when it passed (`+1231 -123, 17 files`), and the command that continues the run in place of `status` when it kept its checkpoint.

- `looprail notify detail on` adds one more line: the first line of the question or the error, cut to 300 characters. That line can hold paths, command output and secrets, and a notification shows on a lock screen and stays in the server's history, so detail is off by default.
- The run's title already hides the values of `{{ env.<NAME> }}`, but it, the looprail's name, the step and the folder do show.
- Each notification carries the app name `Looprail`, the run's waiting, failed or passed icon, and one hint, its category: `im.received` for a question, `transfer.complete` or `transfer.error` for a run's end. Urgency, sound and how long it stays are left to the server's own rules.
- The body is escaped for a server that reads it as markup.

## Opening the page

A run started with `looprail run --web` opens its page in the browser when a person clicks a notification of a question or an error, on a server that offers actions. The browser is `$BROWSER`, or the desktop's opener, as `run --web` uses.

- No other run has a click: `--tui`, `--std`, `--detach`, an MCP server's run, and a run `status --web` attached to later.
- A run's end has no click, since the runner that would hear it ends with the run.
- After looprail stopped following a run, as [Leaving a run](running.md#leaving-a-run) says, its page is gone and a click opens a dead address. Once the run ended, a click on a notification still shown does nothing. The body still names `looprail status <run id>`.
- The page's address holds its token. The runner keeps it in memory and passes it only to the browser: no notification's text, event or log holds it.

## Turning them off, or picking the events

The first of these that says anything decides:

1. `looprail run --no-notify`, for one run.
2. `looprail run --notify <events>`, for one run.
3. `LOOPRAIL_NOTIFY`: the same list, or `off`, `0` or `false`. Set it in an agent's environment to keep the runs it starts quiet.
4. `~/.looprail/notify/config.json`, which `looprail notify` writes. A file that exists and cannot be read keeps them off.
5. The default events.

`<events>` is comma-separated event keys and the groups `needs-input`, `error` and `done`, which name all their keys, with `default` for the default events and `all` for every one. It is read left to right from none, and `-key` takes a key or a group away; a list that starts with a `-key` starts from the default events. Such as `--notify needs-input,done`, `--notify -done.passed` or `--notify all,-step.passed`. An unknown key is exit 2, from `run`, `notify on` and a wrong `LOOPRAIL_NOTIFY` alike.

| Group | On by default | Off by default |
| ----- | ------------- | -------------- |
| `needs-input` | `question.human`, `question.failure`, `question.agent` | `question.revised`, `question.operator-queue`, `migrate`, `confirm`, `inputs`, `checkpoint`, `proceed` |
| `error` | `step.failed`, `step.limited`, `error.older-spec`, `operator.failed` | `step.rejected`, `step.item-failed`, `error.reply`, `done.invalid`, `operator.gave-up`, `operator.proposal`, `step.session-replaced` |
| `done` | `done.passed`, `done.failed`, `done.cancelled`, `done.interrupted` | `step.passed`, `step.retry` |
| none | | `run.paused`, `run.started`, `migrated`, and `operator.note`, `operator.title`, `operator.investigation`, `operator.script`, `operator.reflect`, `operator.fix`, `operator.started`, `operator.replaced` |

- `question.revised` updates a question's notification in place when the operator sends it again. `question.operator-queue`, `migrate`, `confirm`, `inputs`, `checkpoint` and `proceed` are the questions and forms a person usually answers at the screen, and close once the run starts or the question closes.
- `step.item-failed` is one `for_each` item that failed, `step.rejected` a gate that did not accept, `done.invalid` a file or an invocation that was wrong, and `error.reply` a reply the run refused.
- Nothing notifies for the design, the state, the limits or the operator's work.

At most 5 notifications of one run go out in 10 seconds. Beyond that, one per group stands for the rest of the window, such as `7 more steps failed in fix-login` or `4 more questions wait in fix-login`, updated in place where the server can. The steps of a looprail step's run and the items of a `for_each` step share their run's count. The notification that the run ended always goes out, says how it ended and counts against nothing. Many runs at once each have their own.

## Where nothing is sent

A run with nowhere to send them sends nothing, and its events, exit code and time are those of any run. Nothing is printed, and the run's log holds one line that says why, such as `notifications: no session bus`.

- With no session bus: no `DBUS_SESSION_BUS_ADDRESS` and no `$XDG_RUNTIME_DIR/bus`, as over SSH, in a container, in CI or from cron. `DBUS_SESSION_BUS_ADDRESS=disabled:` counts as none, and so do Flatpak and snap, whose notification portal looprail does not use. looprail never starts a bus.
- With a bus and no notification server: the first notification fails or times out, and the run sends no more.
- A server that goes away while the run goes: the notification that failed is logged once, and a later one is tried again at most once a minute.
- Every call to the server gives up after 2 seconds, and none holds up the run or its events.
- On any OS but Linux, nothing is sent: `--notify` is taken, and `looprail notify status` says it is not supported on this platform.
- Only a `--notify <events>` given to `run` warns, once, on stderr, when there is no session bus. The default, the file and `LOOPRAIL_NOTIFY` stay silent.
- A run inside the [Nix dev shell](../cli.md#the-nix-dev-shell) keeps `DBUS_SESSION_BUS_ADDRESS`, and notifies as any other.

## The notify command

`looprail notify` writes `~/.looprail/notify/config.json` and says how notifications stand.

| Command | Does |
| ------- | ---- |
| `looprail notify on [<events>]` | Turns them on, with the events named, or the default events. |
| `looprail notify off` | Turns them off: no run sends one, or opens a connection to the bus. |
| `looprail notify detail on`, `detail off` | Adds the first line of a question or an error, or takes it away again. |
| `looprail notify status [--json]` | Prints whether they are on, which switch decided (`default`, `config`, `LOOPRAIL_NOTIFY` or `test_binary`), the events, detail, and whether a session bus and a notification server were found, with its name, version and capabilities. |
| `looprail notify test` | Sends one sample notification, and says what took it, or why none was sent. |

`on` and `off` print the resulting state, and say when `LOOPRAIL_NOTIFY` still decides. Exit 0 is done, 1 a switch that could not be written or a `test` that sent nothing, and 2 a wrong action, event or flag. A Go test binary sends nothing: notifications are off there unless a test hands the runner a sink of its own.
