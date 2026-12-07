<img src="assets/looprails.svg" alt="Looprail" width="70" align="left">

# Looprail

Tired of agents skipping steps, babysitting CI, or ignoring failed checks? Looprail is for you! Enforcing every check and resume where it stopped.

[![ci](https://github.com/SkyG-Org/LoopRail/actions/workflows/main-checks.yml/badge.svg)](https://github.com/SkyG-Org/LoopRail/actions/workflows/main-checks.yml)
![Latest Release](https://img.shields.io/github/v/release/SkyG-Org/LoopRail?display_name=tag&label=Latest)



## Summary

Looprails are what skills should have always been. A **controlled workflow process** that confines agents to what they do best, while providing gates that each agent has to abide by.

A skill is a file of instructions an agent tries to follow. On a long task the model picks the order and the checks, and can quietly skip one. looprail puts that structure in a file a program runs. New here? Start with [Your first looprail](docs/guide/quickstart.md), and look words up in the [glossary](docs/guide/glossary.md).

The file decides the order: what runs first, which command must pass, how many times a fix may loop, and when to ask a person. Agents do the judgment: writing the code, reviewing it, and deciding what a finding means.

One file runs four ways: in a terminal, in a browser, from a program over JSON lines, or from an agent through [MCP](docs/guide/glossary.md#mcp) tools. A run is a background process, and each of these is a front end attached to it: you can leave one, or attach another with `looprail runs status`, while the run goes on. A run records what finished, its [checkpoint](docs/guide/glossary.md#checkpoint), so an interrupted run continues where it stopped. An optional [operator](docs/guide/glossary.md#operator) watches with you and investigates what fails.

The file spec is human and agent readable. You don't need a PHD to understand what is happening.

## How a looprail runs

A complete [looprail](docs/guide/glossary.md#looprail) is one TOML file. This one, [`docs/examples/tidy/tidy.toml`](docs/examples/tidy/tidy.toml), formats a folder, then has an agent check the result. The agent is a named one, `checker`, and its prompt is its [brief](docs/guide/glossary.md#brief), `briefs/check.md`, which asks for a verdict of `clean` or `dirty`.

<!-- BEGIN generated file docs/examples/tidy/tidy.toml -->
```toml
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
llm = [{ provider = "claude", model = "sonnet" }]

[[step.format]]
kind = "shell"
description = "Runs the formatter over the folder."
run = ["gofmt -w {{ inputs.target }}"]

[[step.check]]
kind = "agent-gate"
description = "An agent reads the change and accepts it when it is clean."
needs = ["format"]
agent = { name = "checker" }
brief = "briefs/check.md"
accept = "clean"
```
<!-- END generated file docs/examples/tidy/tidy.toml -->

- The file lists its inputs, each with a type. A run asks for any that are missing and checks them all before anything runs.
- Each step has a kind. [`needs`](docs/guide/glossary.md#needs) names the steps it waits for, and that sets the order, not the position in the file.
- A step can declare outputs. Later steps read them in templates, in [`when`](docs/guide/glossary.md#when), and in [`for_each`](docs/guide/glossary.md#for_each), which runs a step once per list item.
- A [gate](docs/guide/glossary.md#gate) passes or rejects. A rejected gate can send the run back to an earlier step with [`on_fail`](docs/guide/glossary.md#on_fail), up to `max_loops` times.
- An agent step runs on a [named agent](docs/guide/glossary.md#named-agent), an `[agents.<name>]` table. Its [lifetime](docs/guide/glossary.md#lifetime) can keep one session across steps, and its `llm` rows are models in order: when one hits a usage limit or a 4xx or 5xx API error, the next takes over.
- A shell or API step can cap each [attempt](docs/guide/glossary.md#attempt) with `timeout`, and run again by itself with `retries`, before `on_fail` or a person hears of it.
- A file's `[state]` holds [run state](docs/guide/glossary.md#run-state): typed values every step reads, agents and shell steps change, and any step's `state_update` sets from its outputs, for the whole run.
- A file's `[operator]` adds the [operator](docs/guide/glossary.md#operator), an agent that watches the run, investigates each failure and proposes a fix. It proposes; a person decides.

[Your first looprail](docs/guide/quickstart.md) runs this file and shows what it prints. The [glossary](docs/guide/glossary.md) defines every term these pages use.

## Getting started

| To                                 | Use                                                              |
| ---------------------------------- | ---------------------------------------------------------------- |
| Install looprail                   | The [install guide](docs/guide/looprail-install.md)                    |
| Run a first looprail, step by step | [Your first looprail](docs/guide/quickstart.md)                        |
| Run a looprail, asked how to watch it | `looprail run tidy.toml`                                      |
| Watch and answer it in a browser   | `looprail run --web tidy.toml`, the default at the prompt        |
| Watch and answer it in a terminal  | `looprail run --tui tidy.toml`                                   |
| Check a file without running it    | `looprail validate tidy.toml`                                    |
| Update a file of an older spec     | [`looprail migrate --write tidy.toml`](https://looprails.skyg.ca/guide/#command-migrate) |
| Let an agent run looprails         | `looprail install`, then the [MCP tools](https://looprails.skyg.ca/guide/#mcp)       |
| Drive a run from a program         | `looprail run --std`, the [stdio protocol](https://looprails.skyg.ca/guide/#protocol) |
| Write a looprail                   | The [file format](https://looprails.skyg.ca/guide/#format), or `looprail spec`       |

## Docs

| Page                                            | Covers                                                                                                                |
| ----------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| [Your first looprail](docs/guide/quickstart.md)       | Checking and running one small looprail, in a terminal and with `--std`                                               |
| [Glossary](docs/guide/glossary.md)                    | Every term the docs use, defined once, with where the spec sets it out                                                |
| [Worked examples](docs/guide/examples.md)             | The looprails in `docs/examples/`, what they print, and how they fail                                                 |
| [Installing looprail](docs/guide/looprail-install.md) | Getting the binary, and wiring it into Claude Code, Codex, Grok and goose                                             |
| [Setting up agents](docs/guide/agent-setup.md)        | Installing, naming and checking each agent backend: claude, codex, grok, goose and others                            |
| [Agent questions](docs/guide/agent-questions.md)      | The `ask_human` tool an agent step asks a person with, what it returns, and what its wait means for the run           |
| [Running a looprail](docs/guide/running.md)           | The ways to run one, in a terminal, in a browser or from an agent, and leaving and confirming a run                   |
| [The simple page](docs/guide/simple-page.md)          | What the `--web2` page shows: the Now strip, the cards, Run details with the run's inputs and state, and the time line |
| [Starting a run from the list](docs/guide/list.md)    | `looprail list` at a terminal: the table of looprails, the run form in a row, and the overrides of one run            |
| [Run control](docs/guide/run-control.md)              | Answering a failure or from another terminal, running unattended, changing a step for one run, the limits across runs and agent steps |
| [Notifications](docs/guide/notifications.md)            | The notifications a run sends when it needs a person, fails or ends, to the desktop and to a notify command of your own, and how to turn them off |
| [Configuration](docs/guide/configuration.md)          | Your own settings in `~/.looprail/config.toml`: which source wins, who may read and write it, `looprail config`, shell completion and the move of the older files |
| [The `--web` server](docs/guide/web-server.md)        | The routes of the `--web` and `--web2` pages' server, the replies and content its page sends and reads, and the page before the file loads |
| [The looprail page](docs/guide/looprail-page.md)      | What `render` draws of a looprail, and what the live pages add: the Line, Setup and State views and the margin notes |
| [The Nix dev shell](docs/guide/nix-shell.md)          | How `run` enters the shell `enable_nix` asks for, and the errors it prints when it cannot                            |
| [The State view](docs/guide/state-view.md)            | What the live page shows of a run's state: the State view, the chips on the Line and the State part of In and out |
| [The operator](docs/guide/operator.md)                | The agent that watches a run, investigates failures, proposes fixes and reflects on the loop, and how to work with it |
| [The run folder](docs/guide/run-folder.md)            | What a run leaves on disk, checkpoints, and watching or resuming a run                                                |

### Reference pages

| Page                                          | Covers                                                                   |
| --------------------------------------------- | ------------------------------------------------------------------------ |
| [File format](https://looprails.skyg.ca/guide/#format)            | The looprail file, with a page per subject, step kind and rule group     |
| [MCP server](https://looprails.skyg.ca/guide/#mcp)    | The MCP server's tools, states and resources, with a page per tool       |
| [Protocol](https://looprails.skyg.ca/guide/#protocol) | The `--std` line protocol, with a page per event and reply               |
| [Telemetry](https://looprails.skyg.ca/guide/#telemetry)                   | The anonymous usage events, how to turn them off, and what is never sent |
| [Command line](https://looprails.skyg.ca/guide/#cli)  | Every command by group, with a page per command: its arguments, flags and exit codes |

These pages are generated from the code. `looprail-dev gen pages` also lays them and the pages above out as one page you can send, `docs/looprail.html`, which is not committed. The site serves it as its guide.

## Working on this repo

| Page                                                    | Covers                                                                                                          |
| ------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| [AGENTS.md](AGENTS.md)                                  | The rules an agent follows here                                                                                 |
| [Development](docs/contributing/development.md)         | The environment, where code goes, code style and generated files                                                |
| [Repository checks](docs/contributing/checks.md)        | The checks, the contract tests and the Git hooks                                                                |
| [The website](docs/contributing/site.md)                | The landing page, what the site publishes and how it is checked                                                 |
| [Updating the docs](docs/contributing/updating-docs.md) | The rules every doc follows, the layout of docs/, and finding, previewing, checking and committing a docs change|
