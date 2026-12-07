# Agent guidelines

Load the persona named in your brief, or `direct-persona` when a person asks you to work directly on this repository. Skills live in `.agents/skills/<name>/SKILL.md`.

## Environment

- Work inside `nix develop`, and use its tools rather than system tools.
- Use `looprail-dev` for checks, lint, tests and generating.

## Skills

Load the skill for the job before you start it.

| Job                                                             | Skill              |
| --------------------------------------------------------------- | ------------------ |
| Writing or moving Go or Nix code                                | `looprail-code`    |
| Running `looprail-dev`                                          | `looprail-dev`     |
| Choosing or writing tests                                       | `looprail-testing` |
| Changing the file format, the `--std` protocol, the MCP tools or the command line | `looprail-codegen` |
| Writing or changing a doc                                       | `looprail-docs`    |
| Filing a GitHub issue                                           | `github-issues`    |
| Running a looprail                                              | `looprail`         |

## Behaviour you must not break

`check format`, `std`, `mcp`, `acp`, `shell` and `generated` exercise the format and load rules, the protocols, the opaque harness argv and the shell environment contracts. Passing them does not prove backwards compatibility. Review an intentional contract change explicitly.

- Any change to the looprail file format, as [LRP-0000](looprail/lrp/proposals/0000-spec-proposals.md) defines it, needs an LRP that specifies it before anything is implemented. With no LRP for it, implement nothing: stop and ask the human for help.
- A change to how looprail implements the format needs no LRP: the CLI, the front ends (`--std`, MCP, the terminal and the web page), the run folder, logs, events, telemetry, scheduling, process control and the operator's internals. Keep an LRP's text to what an author writes and observes, as LRP-0000 says.
