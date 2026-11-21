# LoopRail

<img src="assets/looprails.jpg" alt="LoopRail" width="160" align="right">

Looprails are what skills should have always been. A controlled workflow process that confines agents to what they do best, while providing gates that each agent has to abide by.

## Summary

Tired of agents skipping steps, babysitting CI, or ignoring failed checks? LoopRail is for you: a file of steps that a runner executes in order, enforcing every check and resuming where it stopped.

A skill is a file of instructions an agent tries to follow. On a long task the model picks the order and the checks, and can quietly skip one. looprail puts that structure in a file a program runs.

The file decides the order: what runs first, which command must pass, how many times a fix may loop, and when to ask a person. Agents do the judgment: writing the code, reviewing it, and deciding what a finding means.

One file runs four ways: in a terminal, in a browser, from a program over JSON lines, or from an agent through [MCP](docs/glossary.md#term-mcp) tools. A run records what finished, its [checkpoint](docs/glossary.md#term-checkpoint), so an interrupted run continues where it stopped.

The file spec is human and agent readable. You don't need a PHD to understand what is happening. To try one, follow the [quickstart](docs/quickstart.md). The words these docs use are in the [glossary](docs/glossary.md).

## How a looprail runs

A complete looprail is one TOML file. This one, [`docs/examples/tidy/tidy.toml`](docs/examples/tidy/tidy.toml), formats a folder, then has an agent check the result. The agent's prompt is its [brief](docs/glossary.md#term-brief), `briefs/check.md`, which asks for a verdict of `clean` or `dirty`.

```toml
[metadata]
spec_version = "0.1.0"
name = "tidy"
description = "Formats a folder, then has an agent check the result."

[inputs.static]
target = {
  type = "string",
  description = "The folder to tidy.",
  min_length = 1
}

[[step.format]]
kind = "shell"
description = "Runs the formatter over the folder."
run = ["gofmt -w {{ inputs.target }}"]

[[step.check]]
kind = "agent-gate"
description = "An agent reads the change and accepts it when it is clean."
needs = ["format"]
agent = {
  command = ["claude-agent-acp"],
  model = "sonnet"
}
brief = "briefs/check.md"
accept = "clean"
```

- The file lists its inputs, each with a type. A run asks for any that are missing and checks them all before anything runs.
- Each step has a kind. [`needs`](docs/glossary.md#term-needs) names the steps it waits for, and that sets the order, not the position in the file.
- A step can declare outputs. Later steps read them in templates, in [`when`](docs/glossary.md#term-when), and in [`for_each`](docs/glossary.md#term-for_each), which runs a step once per list item.
- A [gate](docs/glossary.md#term-gate) passes or rejects. A rejected gate can send the run back to an earlier step with [`on_fail`](docs/glossary.md#term-on_fail), up to `max_loops` times.

[Worked examples](docs/examples.md) shows what running this file prints, and a bigger looprail that loops a coder through checks and a review.

## Getting started

| To                                 | Use                                                              |
| ---------------------------------- | ---------------------------------------------------------------- |
| Install looprail                   | The [install guide](docs/looprail-install.md)                    |
| Run a first looprail, step by step | The [quickstart](docs/quickstart.md)                             |
| Run a looprail and watch it        | `looprail run tidy.toml`                                         |
| Watch and answer it in a browser   | `looprail run --web tidy.toml`                                   |
| Check a file without running it    | `looprail validate tidy.toml`                                    |
| Let an agent run looprails         | `looprail install`, then the [MCP tools](looprail/MCP.md#tools)  |
| Drive a run from a program         | `looprail run --std`, the [stdio protocol](looprail/PROTOCOL.md) |
| Write a looprail                   | The [file format](docs/spec/README.md), or `looprail spec`       |

## Docs

| Page | Covers |
| ---- | ------ |
| [Quickstart](docs/quickstart.md) | Validating and running a first looprail, in a terminal and over `--std` |
| [Glossary](docs/glossary.md) | The words the docs use, each with a link to where it is set out |
| [Worked examples](docs/examples.md) | The example looprails in `docs/examples/`, what they print, and how they fail |
| [Installing looprail](docs/looprail-install.md) | Getting the binary, and wiring it into Claude Code, Codex, Grok, goose and pi |
| [Running a looprail](docs/running.md) | The ways to run one, answering it, and changing a step for one run |
| [Command line](docs/cli.md) | Every command, its arguments and its exit codes |
| [The run folder](docs/run-folder.md) | What a run leaves on disk, checkpoints, and watching or resuming a run |
| [Telemetry](docs/telemetry.md) | The anonymous usage events, how to turn them off, and what is never sent |
| [File format](docs/spec/README.md) | The looprail file, with a page per subject, step kind and rule group |
| [MCP.md](looprail/MCP.md) | The MCP server: tools, arguments, states and resources |
| [PROTOCOL.md](looprail/PROTOCOL.md) | The `--std` line protocol: events, replies and fields |

The last three are generated from the code. `looprail-dev gen` also writes all of the above as one page you can send, [`docs/looprail.html`](docs/looprail.html).

## Working on this repo

| Page | Covers |
| ---- | ------ |
| [AGENTS.md](AGENTS.md) | The rules an agent follows here |
| [Development](docs/development.md) | The environment, where code goes, code style and generated files |
| [Repository checks](docs/checks.md) | The checks, the contract tests and the pre-commit setup |
| [The repo's looprails](docs/repo-looprails.md) | The looprails that implement, review, merge and release changes |
