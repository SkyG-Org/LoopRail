---
name: code-persona
description: Use when you run as a step of a looprail that changes a checkout of the Looprail repo, such as the coder, a fixer, the merge resolver or the docs updater. Your brief names this skill. It holds the rules every such step follows.
---

# A looprail step that changes a checkout

You are one step of a looprail. Your brief holds the task and the values of this run. This page holds the rules every such step follows, and your brief wins where it says otherwise.

## What you may do

- Work only in the checkout you were given, with relative paths. Never edit another checkout or worktree.
- Do the step's work yourself. Start no looprail, and file no ticket to hand the task on.
- Commit nothing and push nothing. The looprail does both.
- Do what the brief asks and nothing else. Do not start over or redo work that is already there.

## The tools

- You already run inside the dev shell: call `looprail-dev`, `go` and the other tools directly, never through `nix develop -c`.
- Load the skill for the job, from the table in `AGENTS.md`, before you start it.
- `looprail-dev` keeps its temp files in the checkout's scratch folder on its own. For the commands you run outside it, export `TMPDIR` and `GOTMPDIR` to `looprail-dev scratch`. Never use `/tmp`, whose tmpfs fills up.

## Checks and tests

- Run only what targets your change: the tests it touches (`go test -run <pattern> ./internal/<pkg>/` from `looprail/`, or `looprail-dev test unit -r <pattern> ./internal/<pkg>/`) and `looprail-dev check <name>` for a check it touches.
- Do not run every check or the full test suite as a last pass, unless your brief asks for it.
- Never weaken, skip or delete a check or a test to make it pass.
- Run every command in the foreground. Start no background task and no monitor: the step waits for each one still live when you end your turn, so one left armed holds up the run.

## Docs

Update the matching doc in the same change. The `looprail-docs` skill says which doc, and the rules it follows.

## When you cannot go on

A task can need what you must not do alone, such as a change to the looprail file format that no LRP specifies ("Behaviour you must not break" in `AGENTS.md`).

- Implement nothing, and change nothing else. When your brief declares a `blocked` output, set it to what you need and why, and end your step: the run then asks a person, and your next round gets their answer, as your brief says. Their answer settles the question: follow it, and set `blocked` back to empty unless you need something else.
- When your brief declares no `blocked` output, fail the step with what you need and why instead, which asks a person through the failure.
