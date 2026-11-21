# Quickstart

This page takes you through a first run: checking a looprail file, running it in a terminal, and running it again from a program over `--std`. The file is the `tidy` example of [Worked examples](examples.md).

## Your first looprail

You need `looprail` on your `PATH` (see [Install](looprail-install.md)), Go's `gofmt`, and Claude Code's ACP [harness](glossary.md#term-harness), `claude-agent-acp`, logged in. `looprail doctor docs/examples/tidy/tidy.toml` checks the harness and its model before you start.

Get the example files, which are part of this repo:

```sh
git clone https://github.com/SkyG-Org/LoopRail
cd LoopRail
```

### Check the file

`validate` loads the file and its brief, and runs nothing.

```sh
looprail validate docs/examples/tidy/tidy.toml
```

```
docs/examples/tidy/tidy.toml is valid
```

It exits 0. A broken file lists each error by field and exits 2.

### Run it

```sh
looprail run docs/examples/tidy/tidy.toml
```

The file declares one [static input](glossary.md#term-static-input), `target`, and none was passed, so the run asks for it first. Type a folder and press Enter: `looprail/lrinfo` is one that is already formatted.

```
The folder to tidy.
target (string, min_length 1): looprail/lrinfo
```

Then the steps run under a live list, one row per step. These two rows are from a real run, cut to four of the list's columns; the others are tokens, the brief, what each step is given and what it gave back.

```
  STATUS      STEP    ELAPSED  MODEL
  ok passed   format  0s       -
  .. running  check   1s       claude-agent-acp sonnet
```

Each step moves through these states. `check` waits as `pending` until `format`, the step it [needs](glossary.md#term-needs), has passed.

<img src="../assets/step-states.svg" alt="The states of a step, from pending to passed, failed or skipped">

When the agent's verdict is `clean`, the [gate](glossary.md#term-gate) passes. The screen ends with the outputs, a box that reads `S U C C E S S F U L L Y` `F I N I S H E D`, and exit 0. Pass the input up front to skip the question: `looprail run docs/examples/tidy/tidy.toml '{"target": "looprail/lrinfo"}'`.

### When a step fails

A verdict of `dirty` fails the gate. The file sends it nowhere with [`on_fail`](glossary.md#term-on_fail), so the run asks you. This question is put together from the messages in looprail's code, not copied from a run, and the angle brackets stand for the agent's own words:

```
check failed: the verdict is "dirty", not "clean"
Log folder: /home/you/LoopRail/.tmp/agents/looprail/runs/tidy-67e70ee24270/logs/0001/check~1
Explanation: <the agent's own summary of what it found>
Choose retry, skip, stop, or type an answer.
>
```

`retry` runs the check again, `skip` passes it, and `stop` ends the run with exit 1. [Answering a failure](running.md#answering-a-failure) lists every answer, and [Exit codes](cli.md#exit-codes) every exit code.

## The same run from a program

`--std` runs the same file with no screen. looprail writes one JSON object per line to stdout, and reads your answers, also one per line, from stdin. Run it without the input to see the question a program gets:

```sh
looprail run --std docs/examples/tidy/tidy.toml
```

```json
{"event":"inputs","fields":[{"name":"target","type":"string","description":"The folder to tidy.","min_length":1}]}
```

Answer it with a line on stdin:

```json
{"inputs": {"target": "looprail/lrinfo"}}
```

Each step's change of state is then a `step` event, and `done` is always the last line. The block below is illustrative, not one run's output:

- The first four lines are from a real run, in the order it printed them, with `started_at`, `finished_at`, `brief`, the `limits` and `live` events and repeated events of an unchanged state left out.
- The last two are written by hand for an agent that accepts, which the real run could not show: its harness was not logged in. Their fields follow [PROTOCOL.md](../looprail/PROTOCOL.md), where a passed agent-gate also has `started_at`, `finished_at`, `tokens` and the `files` its agent touched, and `done` has `changes` once an agent read or changed a file.

```json
{"event":"step","step":"format","status":"running","loops":1,"input":"Runs the formatter over the folder."}
{"event":"step","step":"check","status":"pending","loops":0,"accepted":false,"model":"claude-agent-acp sonnet","input":"brief check.md [needs format]"}
{"event":"step","step":"format","status":"passed","loops":1,"input":"Runs the formatter over the folder.","files":{"commands":["gofmt -w 'looprail/lrinfo'"]}}
{"event":"step","step":"check","status":"running","loops":1,"accepted":false,"model":"claude-agent-acp sonnet","input":"brief check.md [needs format]"}
{"event":"step","step":"check","status":"passed","loops":1,"accepted":true,"model":"claude-agent-acp sonnet","input":"brief check.md [needs format]","output":"verdict=clean"}
{"event":"done","exit":0}
```

- `accepted` is on every event of a gate, `false` until it passes, and on no other step's.
- The input in `files.commands` is single-quoted, so no value can change the command: see [Shell quoting](spec/shell-quoting.md).
- A failure is a `question` event with an `id`, and you answer it by that id, as `{"answer": "q1", "action": "stop"}`.
- Commands' output and looprail's own messages go to stderr, never stdout.

[PROTOCOL.md](../looprail/PROTOCOL.md) lists every event and reply. To have an agent run the file in place of a program, see [From an agent](running.md#from-an-agent).
