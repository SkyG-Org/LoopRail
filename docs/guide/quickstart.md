# Your first looprail

## Before you start

- **looprail**, from the [install guide](looprail-install.md).
- **An agent [harness](glossary.md#harness)**: the file below runs `claude-agent-acp`. [Setting up agents](agent-setup.md) says how to install and check it, or any other.
- Run `looprail install` or `looprail install --global` these will install the MCP server and a helpful skill to get all your agents to know about Looprails natively.

## Write the file

Write up (or get an agent to write one) your first looprail!

```toml
# tidy.toml
[metadata]
spec_version = "1.0.0"
name = "tidy"
description = "Formats a folder, then has an agent check the result."

[inputs.static]
target = {
  description = "The folder to tidy.",
  schema = { type = "string", minLength = 1 }
}

# The agent that checks: a fresh session each step, on Claude's sonnet.
[agents.checker]
lifetime = "step"
llm = [{
  provider = "claude",
  model = "sonnet"
}]

[[step.format]]
kind = "shell"
description = "Runs the formatter over the folder."
run = ["gofmt -w {{ inputs.target }}"]

[[step.check]]
kind = "agent-gate"
description = "An agent reads the change and accepts it when it is clean."
needs = ["format"]
agent = {
  name = "checker"
}
brief = "briefs/check.md"
accept = "clean"
```

```md
# briefs/check.md

The Go files in `{{ inputs.target }}` were just formatted with `gofmt -w`.

Read them, and change nothing. Look for what a formatter cannot fix: unused imports, names that do not follow Go's conventions, and comments that no longer match the code.

End your reply with a JSON object whose `verdict` is `clean` when you found nothing, and `dirty` when you found something. Say what you found before the JSON.
```

## Check the file

```
looprail validate docs/examples/tidy/tidy.toml
```

It prints `docs/examples/tidy/tidy.toml is valid` and exits 0. Nothing runs. A broken file lists each error by field and exits 2, as in [validate](../reference/cli/validate.md).

## Run it in a terminal

Make a scratch folder outside the checkout, with some badly formatted Go in it, then run the looprail on it:

```
dir=$(mktemp -d)
printf 'package hello\n\n// Hello says hello.\nfunc Hello( ) string {\n  return "hello"\n}\n' > "$dir/hello.go"
looprail run --tui docs/examples/tidy/tidy.toml "{\"target\": \"$dir\"}"
```

- **Mode.** `--tui` opens the terminal UI. With no mode flag, `run` first asks how to follow the run, the browser first, as [Ways to run one](running.md#ways-to-run-one) says.
- **Inputs.** The JSON argument gives the [static input](glossary.md#static-input) `target`. Leave it out and the terminal asks for it first.
- **Confirmation.** The run first shows its confirmation and waits: the input `target` as given, with no models to choose and the limits. Enter on "Start the run" starts it, as [Confirming a new run](running.md#confirming-a-new-run) says.
- **Steps.** The list shows `format` running, then `passed`, and then `check`, which [`needs`](glossary.md#needs) it, running with a pane that follows the agent's tool calls.
- **A question.** None comes when the verdict is `clean`. A `dirty` verdict fails `check`, and since the file names no `on_fail`, the [failover](glossary.md#failover), a person by default, gets the question at the bottom of the screen: retry the step, skip it, or stop.
- **The end.** The run exits 0 once every step passed or was skipped, and 1 when you answer `stop`. The [exit codes](../reference/cli/run.md#exit-codes) are the same in every mode.

A `dirty` verdict's question reads like this, with the step's log folder and the agent's own summary in place of the angle brackets, and then the choices it offers. [Answering a failure](run-control.md#answering-a-failure) lists every answer.

```
check failed: the verdict is "dirty", not "clean"
Log folder: <the step run's logs>
Explanation: <what the agent found>
```

`$dir/hello.go` is now formatted, and the checkout is as it was. The run left a folder of logs and a [checkpoint](glossary.md#checkpoint), as [The run folder](run-folder.md) describes. [In a terminal](running.md#in-a-terminal) covers the screen in full.

## Run it as a program

`--std` runs the same file with no screen. looprail writes JSON lines on stdout, and reads replies on stdin. In the same shell, so `$dir` is still set:

```
looprail run --std docs/examples/tidy/tidy.toml "{\"target\": \"$dir\"}"
```

These lines come from a real run, with timestamps, token counts, the brief's path and the agent's commands trimmed, the scratch folder shown as `$dir`, and the `run`, `design` and `limits` lines and the repeats of a running step left out:

```json
{"event":"step","step":"format","status":"running","loops":1,"input":"Runs the formatter over the folder.","log":"logs/0001/format~1","output_log":"steps/format/1/output.log"}
{"event":"step","step":"check","status":"pending","loops":0,"accepted":false,"model":"claude-agent-acp sonnet","input":"brief check.md [needs format]"}
{"event":"step","step":"format","status":"passed","loops":1,"input":"Runs the formatter over the folder.","files":{"commands":["gofmt -w '$dir'"]},"log":"logs/0001/format~1","output_log":"steps/format/1/output.log"}
{"event":"step","step":"check","status":"running","loops":1,"accepted":false,"model":"claude-agent-acp sonnet","input":"brief check.md [needs format]","log":"logs/0001/check~1"}
{"event":"step","step":"check","status":"passed","loops":1,"accepted":true,"model":"claude-agent-acp sonnet","input":"brief check.md [needs format]","output":"verdict=clean","changes":{"added":0,"removed":0,"files_read":1},"run_changes":{"added":0,"removed":0,"files_read":1},"files":{"read":["$dir/hello.go"]},"log":"logs/0001/check~1","outputs":{"verdict":"clean"},"tools":2}
{"event":"done","exit":0,"end":"passed","changes":{"added":0,"removed":0,"files_read":1}}
```

- A `step` event comes each time a step changes. Its `status`, the [step state](glossary.md#step-state), is `pending`, `running`, `passed`, `failed` or `skipped`, as below.
- A step's `log` names the folder, in the run folder, that holds what it does: an agent's thinking and tool calls, and a shell step's `output_log` the whole output of its commands. The stream itself carries none of it.
- `done` is the last line, but for a `run` event with a title a person set once the run ended. It holds the exit code and `end`, how the run ended.
- A failure is a `question` event with an `id`. A program answers it by that id with a line on stdin, such as `{"answer": "q1", "action": "stop"}`.
- Stdout carries nothing but events: commands' output and looprail's own messages go to stderr.

<img src="../../assets/diagrams/step-states.svg" alt="A step's states: pending, then running once its needs settle, then passed or failed. A step whose when is false goes from pending to skipped, and on_fail sends a failed step's run back to pending.">

The [stdio protocol](../reference/protocol/README.md) lists every event and reply, and their fields.

## Next

| To                                    | Read                                                                         |
| ------------------------------------- | ---------------------------------------------------------------------------- |
| See a coder, checks and a review loop | [Worked examples](examples.md)                                               |
| Write your own looprail               | [The format](../LRPS/README.md)                                                 |
| Name agents and fall back on a limit  | [Named agents](../LRPS/agents.md#named-agents)                                  |
| Time out and retry a command          | [Timeouts and retries](../LRPS/failure.md#timeouts-and-retries)                 |
| Keep values across steps              | [State](../LRPS/state.md)                                                       |
| Have an agent watch the run           | [The operator](operator.md)                                                  |
| Watch and answer a run in a browser   | [In a browser](running.md#in-a-browser)                                      |
| Let an agent run looprails            | [Let an agent run looprails](looprail-install.md#let-an-agent-run-looprails) |
| Look a word up                        | [Glossary](glossary.md)                                                      |
