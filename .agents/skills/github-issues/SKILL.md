---
name: github-issues
description: File GitHub issues for SkyG-Org/Looprail through the file-issue looprail, and write their bodies well. Use whenever a request is too big for a quick code run and must be turned into an issue for single-ticket or wave-tickets.
---

# GitHub issues for SkyG-Org/Looprail

A quick ask runs `code.toml` in a worktree from `worktree.toml`, with no issue. A request too big for that becomes a GitHub issue, which runs through `single-ticket`; several issues run through `wave-tickets`.

## File it with `file-issue.toml`

Never file an issue by hand with `gh issue create`. Run `.agents/looprails/file-issue.toml` from the main checkout, through the looprail MCP tools (`looprail_file-issue`) or with `looprail run`:

```
looprail run --web .agents/looprails/file-issue.toml '{"title": "...", "body": "...", "area": "cli", "type": "bug"}'
```

It looks for open duplicates, asks the person when it finds any, rates effort and priority, files the issue with its labels and issue type, and sets its Priority and Effort issue fields. [The repo's looprails](../../../docs/repo-looprails.md) says what it does. Its inputs' descriptions list the values of `area` and `type`. Pass on to the person the question it asks about duplicates; never answer it yourself.

Priority `Urgent` is only ever the person's call: the looprail never sets it. When the person says an issue is urgent, set it on the issue after it is filed, and never change an issue that already has it.

## Write the body

Write the body for an agent that has only the issue. Use these headings, in order:

1. `## Summary`: what goes wrong, with a concrete example of what a user sees today.
2. `## Why`: what it costs the user or the repo, so the priority can be judged.
3. `## Where`: the files and functions that hold the behaviour.
4. `## Proposal`: the shape of the fix, in numbered steps.
5. `## Acceptance criteria`: what must be true when it is done, so anyone can check without reading the diff.

The effort and priority agents read only the title and body. So name the user-visible symptom, how often it bites and how much code it reaches. The looprail adds `## Related issues` itself when it finds overlapping open issues.

## Always give the full link

Whenever you report an issue to the human, whether a created issue, a related one or a list someone asked you to pull up, give its full link and its state, like `#14 (open) https://github.com/SkyG-Org/Looprail/issues/14`. Never a bare number. For a pull request use `https://github.com/SkyG-Org/Looprail/pull/<N>`. A list of issues is a list of links, one per line.

Only ever show **open** issues, unless the human names a closed one. When a closed issue really is the parent of the work, such as the merged PR a follow-up came from, say so in one line without making it a list entry.

## The project and its Status

Every issue is tracked on the [Looprails: Roadmap project](https://github.com/orgs/SkyG-Org/projects/15) through its `Status`. `file-issue.toml` sets it from the issue's `type`; for the rest, use `looprail-dev project set <issue> "<status>"`.

| Status | When | How it is set |
| ------ | ---- | ------------- |
| `Follow Up` | A ticket left follow-up work: single-ticket's review findings, or anything found while working a ticket. | `file-issue.toml` with `type: follow-up`, which every looprail that files a follow-up uses. File every follow-up this way, so none is left without it. |
| `Needs Scoping` | An idea that is not fleshed out and needs clarifying first. That includes every random idea the person throws out in chat: file it, do not drop it. | `file-issue.toml` with `type: needs-scoping`. |
| `Ready for Work` | Enough scope to be worked, but not to be worked automatically yet: the person wants it held, or it waits on another ticket or an LRP that must merge first. | `looprail-dev project set <issue> "Ready for Work"` when the person asks, and `planned-next.toml`, which moves a `later` ticket here with a comment that says why. Nothing else sets it. |
| `Planned Next (Simple)` | Tickets one coder can do in one pull request. `planned-next.toml` takes them and runs them through `wave-tickets.toml`. | The person sets it. `planned-next.toml` moves a `simple` ticket here, with a comment that says why. |
| `Planned Next (Complex)` | Clear tickets that land as one pull request but are too big for one coder. `planned-next.toml` takes them and runs each through `single-ticket-wave.toml`. | The person sets it. `planned-next.toml` moves a `complex` ticket here, with a comment that says why. |

A `needs-scoping` or `follow-up` issue still takes the body headings above, as far as what is known allows. Say in `## Summary` what is not known yet.
