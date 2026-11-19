---
lrp: 21
title: Shell quoting
author: LoopRail maintainers
status: implemented
type: feature
since: 0.1.0
supersedes:
migration:
---

## Motivation

Values that reach a shell command often come from an agent or a caller: a title, a branch, a list of files. Pasting them into the command as text lets any value change how it parses. The value must stay one word whatever it holds, and a reference where the shell would quote it again must fail at load.

## Specification

- Each entry of `run` runs through `sh -c`, and a reference in it becomes one single-quoted word. It is written bare, and may be glued to plain text outside quotes, as in `--title={{ x }}`.
- A list must stand alone as a word. It becomes one quoted word per element, or, after a flag word such as `-x` or `--name`, the flag repeated before each element. An empty list drops the flag.
- The file fails to load, naming the command, when a reference sits inside the command's own quotes, in a here-document, right after a `\` or a `$`, anywhere after `$(`, a backtick, `${`, `$((`, `((`, `$[`, `$'` or `$"`, after a `#` comment, or after a backslash-newline.
- The check errs on the side of a load error, so it rejects some safe forms too.

The full text is [Shell quoting](#shell-quoting) and [Rules for shell quoting](#rules-for-shell-quoting).

## Examples

```toml
[[step.pr]]
kind = "shell"
description = "Opens the pull request."
run = ["X={{ inputs.title }}; gh pr create --title \"$X\" --label {{ inputs.labels }}"]
```

## Compatibility

This LRP records a part of the format as it stood in 0.1.0, the first versioned spec, and changes no file. Unversioned files from before 0.1.0 used it the same way; only the `[metadata]` table of [LRP-0001](#lrp-0001-spec-versioning) is new.
