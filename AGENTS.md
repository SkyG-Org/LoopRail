# Agent guidelines

This file holds what every agent needs on this repo, and nothing else. Every change runs through a looprail in [.agents/looprails/](.agents/looprails/). The rest is in skills: one persona for how you run, and one skill per job.

## Which persona are you

Load one persona before anything else.

| You are                                                                    | Load             |
| -------------------------------------------------------------------------- | ---------------- |
| A step of a looprail, whose brief names a persona                          | That persona     |
| Anything else: a person talks to you, from an editor, a CLI or a chat      | `direct-persona` |

A skill is the file `.agents/skills/<name>/SKILL.md`. Read that file when your harness does not list the skill.

## Environment

- Work inside `nix develop`, and use its tools rather than system tools.
- Use `looprail-dev` for checks, lint, tests and generating.
- Write no comments in the looprail files in `.agents/looprails/`. Say what a file or a step does in its `description`, and how to run it in [docs/repo-looprails.md](docs/repo-looprails.md).

## Skills

Load the skill for the job before you start it.

| Job                                                             | Skill              |
| --------------------------------------------------------------- | ------------------ |
| Writing or moving Go or Nix code                                | `looprail-code`    |
| Running `looprail-dev`                                          | `looprail-dev`     |
| Choosing or writing tests                                       | `looprail-testing` |
| Changing the file format, the `--std` protocol or the MCP tools | `looprail-codegen` |
| Writing or changing a doc                                       | `looprail-docs`    |
| Filing a GitHub issue                                           | `github-issues`    |
| Running a looprail                                              | `looprail`         |

## Behaviour you must not break

`check format`, `std`, `mcp`, `acp`, `shell` and `generated` exercise the format and load rules, the protocols, the opaque harness argv and the shell environment contracts. Passing them does not prove backwards compatibility. Review an intentional contract change explicitly.

- Any change to the looprail file format, as [LRP-0000](docs/spec/proposals/0000.md) defines it, needs an LRP that specifies it before anything is implemented. With no LRP for it, implement nothing: stop and ask the human for help.
- A change to how looprail implements the format needs no LRP: the CLI, the front ends (`--std`, MCP, the terminal and the web page), the run folder, logs, events, telemetry, scheduling, process control and the operator's internals. Keep an LRP's text to what an author writes and observes, as LRP-0000 says.
