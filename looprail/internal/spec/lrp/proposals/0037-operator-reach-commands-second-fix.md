---
lrp: 37
title: Operator reach, commands and a second fix step
author: Ariel Sosnovsky
status: implemented
type: feature
since: 1.1.1
supersedes:
migration:
---

## Motivation

[LRP-0025](#lrp-0025-the-operator) lets the operator read the run and the working folder, and nothing else. An investigation often needs more: a worktree's git state, a file outside the working folder, whether a tool is installed, or how full the disk is. With no way to reach them, the operator kept asking for calls it could not make, and its turn ran out before it found the cause.

Some facts only a command can give, such as a failing test run with more output. The operator has no shell, and it should keep having none. A person can run the command for it.

A fix step that fails often shows what the first guess missed. Today the operator stops there, and the person has to work out a second fix alone.

This LRP widens what the operator reads, lets it ask a person to run a command, and lets it propose one more fix step after a fix step fails. It still proposes and never decides.

## Specification

### What it can reach

- It reads everything the user running looprail can read: the run, the working folder, any worktree and any other file or folder, a page at a time. It can read the state of a git repository and of the machine, such as its processes, its disks and the tools on the run's `PATH`, but never the values of the run's environment.
- Nothing it can call changes a file outside its own place in the run. It has no shell, and it runs no command of its own. A file cannot narrow what it reaches.
- What it reads hides the run's `{{ env.<NAME> }}` values, as `[env.<NAME>]`. What it reads of files, git and the machine also hides text that looks like a secret, such as a known key format or a private key, as far as looprail sees what it reads.

### Asking a person to run a command

- The operator may ask a person to run a command: it gives the command, the folder to run it in, and why. The run asks a person, in every front end, with the command in full and three choices: `run`, `run edited` and `decline`.
- Nothing runs before a person answers. `run` runs the command as the operator wrote it, and `run edited` runs it as the person edited it. `decline` runs nothing.
- The command runs with the run's environment, in the folder given. The operator gets its exit code and its output, with secrets hidden.
- Neither the run nor the operator waits for the answer. A question still open when the run ends is dropped, and nothing runs.

### A second fix step

- When a fix step it proposed fails, the operator may investigate the failure again, with the fix step's log, and propose one more fix step for the same failure. It proposes at most two fix steps per failure, and a person answers each, as for the first.
- It still never investigates the failure of a fix step as a failure of its own: the question it answers is the one of the step that first failed.

### What it does on each event

These rows are added to the table of [LRP-0025](#lrp-0025-the-operator):

| Event | What the operator does |
| --- | --- |
| a fix step it proposed fails | Investigates the failure again, with the fix step's log, and may propose a second fix step. After a second fix step fails, it proposes none. |
| a person answers its request to run a command | Gets the exit code and the output once the command ran, or that a person declined it. |

## Examples

When `test` fails, the operator finds that a fixture is missing, proposes the fix step `cp testdata/fixture.json .tmp/`, and the person answers `fix`. The fix step fails: `.tmp/` does not exist. The operator investigates again with the fix step's log and proposes `mkdir -p .tmp && cp testdata/fixture.json .tmp/`. The person answers `fix`, the fix step passes, and they answer `retry`.

To see why a test is flaky, the operator asks a person to run `go test -count=5 -run TestLogin ./auth/` in the working folder, because one run's log does not show the race. The person answers `run edited`, with `-count=3`. The run runs it, and the operator reads its exit code and output.

## Compatibility

Adds no field, and every file that loads today still loads. A file with an `[operator]` table runs as before, except that its operator reaches more, may ask a person to run a command, and may propose a second fix step after a failed one. A file without `[operator]` runs exactly as before.
